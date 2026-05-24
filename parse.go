package kitchensync

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// ParseFile reads the file at absPath and returns all sync-tag blocks found.
// root is the project root for relative-path computation in checksums.
// cfg controls which comment styles are recognised and edge-case behaviour.
//
// Returns (nil, nil, err) on I/O error.
// Returns (empty map, nil, nil) for binary / non-UTF-8 files.
func ParseFile(absPath, root string, cfg ParseConfig) (map[string][]*Tag, []*LintError, error) {
	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil, nil, err
	}
	if !utf8.Valid(data) {
		return map[string][]*Tag{}, nil, nil
	}
	tagMap, lintErrs := parseContents(absPath, root, string(data), cfg)
	return tagMap, lintErrs, nil
}

// parseContents implements the backward-scan algorithm on in-memory content.
// cfg.TargetExists, when non-nil, is called for each local target; nil skips existence checking.
func parseContents(absPath, root, content string, cfg ParseConfig) (map[string][]*Tag, []*LintError) {
	lines := splitLines(content)

	endTagLines   := map[string]int{}     // label → 1-based line of sync-end
	tagLineNums   := map[int]struct{}{}   // all tag line numbers (start + end)
	invalidLabels := map[string]struct{}{} // labels with unrecoverable parse errors
	result        := map[string][]*Tag{}
	var lintErrs []*LintError

	relSelf := strings.TrimPrefix(absPath, root+string(filepath.Separator))

	for i := len(lines) - 1; i >= 0; i-- {
		linenum := i + 1
		stripped := strings.TrimRight(strings.TrimLeft(lines[i], " \t\r\n"), "\r\n")

		switch {
		case isEndTagWith(stripped, cfg.EndPrefixes):
			label, ok := parseEndLine(stripped, cfg.EndPrefixes, cfg.ClosingDelims)
			if !ok {
				lintErrs = append(lintErrs, &LintError{
					File:    absPath,
					Line:    linenum,
					Code:    EMALFORMEDENDTAG,
					Message: "Malformed end-tag: format should be `end-tag:<label>`",
				})
				continue
			}
			if _, dup := endTagLines[label]; dup {
				// A non-empty result[label] means a complete block was already
				// collected below this line — this is a separate second block.
				code, msg := EDUPEND, "Sync-tag '"+label+"' has duplicate sync-end tags"
				if len(result[label]) > 0 {
					code = EDUPMARKER
					msg = "Sync-tag '" + label + "' is declared in multiple separate blocks"
				}
				delete(result, label)
				invalidLabels[label] = struct{}{}
				lintErrs = append(lintErrs, &LintError{
					File:    absPath,
					Line:    linenum,
					Code:    code,
					Label:   label,
					Message: msg,
				})
				continue
			}
			endTagLines[label] = linenum
			tagLineNums[linenum] = struct{}{}

		case isStartTagWith(stripped, cfg.StartPrefixes):
			label, storedCksum, target, commentPrefix, ok := parseStartLine(stripped, cfg.StartPrefixes, cfg.ClosingDelims)
			if !ok {
				lintErrs = append(lintErrs, &LintError{
					File:    absPath,
					Line:    linenum,
					Code:    EMALFORMEDSTARTTAG,
					Message: "Malformed start-tag: format should be `start-tag:<label> [checksum] <filename>`",
				})
				continue
			}
			if _, invalid := invalidLabels[label]; invalid {
				continue
			}
			endLineNum, hasEnd := endTagLines[label]
			if !hasEnd {
				invalidLabels[label] = struct{}{}
				lintErrs = append(lintErrs, &LintError{
					File:    absPath,
					Line:    linenum,
					Code:    ENOEND,
				Label:   label,
					Message: "Sync-start '" + label + "' has no corresponding sync-end",
				})
				continue
			}
			tagLineNums[linenum] = struct{}{}

			// Body: lines strictly between start and end, excluding all tag lines.
			var bodyNums []int
			for n := linenum + 1; n < endLineNum; n++ {
				if _, isTag := tagLineNums[n]; !isTag {
					bodyNums = append(bodyNums, n)
				}
			}

			// EEMPTY: block has no content.
			if len(bodyNums) == 0 && !cfg.AllowEmptyTags {
				invalidLabels[label] = struct{}{}
				lintErrs = append(lintErrs, &LintError{
					File:    absPath,
					Line:    linenum,
					Code:    EEMPTY,
				Label:   label,
					Message: "Sync-tag '" + label + "' has no content",
				})
				continue
			}

			var targetAbsPath string
			if strings.Contains(target, "://") {
				targetAbsPath = target
			} else {
				targetAbsPath = filepath.Join(root, target)
			}

			// ESELF: target is the file itself.
			if targetAbsPath == absPath {
				invalidLabels[label] = struct{}{}
				lintErrs = append(lintErrs, &LintError{
					File:    absPath,
					Line:    linenum,
					Code:    ESELF,
					Label:   label,
					Message: "Sync-tag '" + label + "' cannot target itself",
				})
				continue
			}

			// ENOTARGET: local target does not exist.
			if cfg.TargetExists != nil && !strings.Contains(target, "://") && !cfg.TargetExists(targetAbsPath) {
				invalidLabels[label] = struct{}{}
				relTarget := strings.TrimPrefix(targetAbsPath, root+string(filepath.Separator))
				lintErrs = append(lintErrs, &LintError{
					File:    absPath,
					Line:    linenum,
					Code:    ENOTARGET,
					Label:   label,
					Message: "Sync-start for '" + label + "' points to '" + relTarget + "', which does not exist or is a directory",
				})
				continue
			}

			// Always compute the checksum, even when bodyNums is empty.
			// contentChecksum always prepends "\n" before hashing (Python backward-
			// compat salt), so adler32("\n") = 720907 for an empty body — a real
			// numeric checksum, not a sentinel string.
			ckContent := contentChecksum(lines, bodyNums, "")
			ckSelf := contentChecksum(lines, bodyNums, relSelf)
			tag := &Tag{
				Label:           label,
				SourcePath:      absPath,
				LineNum:         linenum,
				ChecksumContent: ckContent,
				ChecksumSelf:    ckSelf,
				TargetPath:      targetAbsPath,
				StoredChecksum:  storedCksum,
				CommentPrefix:   commentPrefix,
			}

			// Stacked multi-start validations.
			if existing := result[label]; len(existing) > 0 {
				// Consecutive-line requirement: content between stacked starts is forbidden.
				if existing[0].LineNum != linenum+1 {
					delete(result, label)
					invalidLabels[label] = struct{}{}
					lintErrs = append(lintErrs, &LintError{
						File:    absPath,
						Line:    linenum,
						Code:    ESTARTAFTERCONTENT,
						Label:   label,
						Message: "Multiple start-tags with the same label must appear on consecutive lines",
					})
					continue
				}
				// EDIFFCOMMENT: all stacked starts must use the same comment style.
				if existing[0].CommentPrefix != commentPrefix {
					delete(result, label)
					invalidLabels[label] = struct{}{}
					lintErrs = append(lintErrs, &LintError{
						File:    absPath,
						Line:    linenum,
						Code:    EDIFFCOMMENT,
				Label:   label,
						Message: "Sync-start tags for '" + label + "' given in different comment styles. Please use the same style for all sync-start tags that have identical identifiers.",
					})
					continue
				}
				// EDUPTARGET: same target referenced twice.
				for _, ex := range existing {
					if ex.TargetPath == targetAbsPath {
						delete(result, label)
						invalidLabels[label] = struct{}{}
						lintErrs = append(lintErrs, &LintError{
							File:    absPath,
							Line:    linenum,
							Code:    EDUPTARGET,
				Label:   label,
							Message: "Duplicate target for sync-tag '" + label + "'",
						})
						goto nextLine
					}
				}
			}
			result[label] = append([]*Tag{tag}, result[label]...)
		nextLine:
		}
	}

	// Any end-tag with no matching start-tag (and not already invalid) → ENOSTART.
	for label, endLineNum := range endTagLines {
		if _, invalid := invalidLabels[label]; invalid {
			continue
		}
		if _, ok := result[label]; !ok {
			lintErrs = append(lintErrs, &LintError{
				File:    absPath,
				Line:    endLineNum,
				Code:    ENOSTART,
				Label:   label,
				Message: "Sync-end for '" + label + "' found, but there was no corresponding sync-start",
			})
		}
	}

	return result, lintErrs
}

// splitLines splits s into lines, preserving line terminators (like Python's splitlines(True)).
func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	var lines []string
	for {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			lines = append(lines, s)
			break
		}
		lines = append(lines, s[:i+1])
		s = s[i+1:]
	}
	return lines
}

func isStartTagWith(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func isEndTagWith(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// parseStartLine parses a sync-start tag line.
// Returns (label, storedChecksum, target, commentPrefix, ok). storedChecksum may be "".
func parseStartLine(stripped string, startPfxs, closingDelims []string) (label, storedCksum, target, commentPrefix string, ok bool) {
	var after string
	for _, p := range startPfxs {
		if strings.HasPrefix(stripped, p) {
			after = stripped[len(p):]
			commentPrefix = commentTokenFromPrefix(p)
			break
		}
	}
	after = stripDelimiters(after, closingDelims)
	parts := strings.Fields(after)
	if len(parts) == 0 {
		return "", "", "", "", false
	}
	label = parts[0]
	parts = parts[1:]
	if len(parts) > 0 && allDigits(parts[0]) {
		storedCksum = parts[0]
		parts = parts[1:]
	}
	if len(parts) == 0 {
		return "", "", "", "", false
	}
	target = strings.Join(parts, " ")
	return label, storedCksum, target, commentPrefix, true
}

// parseEndLine parses a sync-end tag line.
// Returns (label, ok). The label must be the sole token on the line.
func parseEndLine(stripped string, endPfxs, closingDelims []string) (label string, ok bool) {
	var after string
	for _, p := range endPfxs {
		if strings.HasPrefix(stripped, p) {
			after = stripped[len(p):]
			break
		}
	}
	after = stripDelimiters(after, closingDelims)
	parts := strings.Fields(after)
	if len(parts) != 1 || parts[0] == "" {
		return "", false
	}
	return parts[0], true
}

func stripDelimiters(s string, delims []string) string {
	for _, d := range delims {
		if strings.HasSuffix(s, d) {
			return strings.TrimRight(s[:len(s)-len(d)], " \t")
		}
	}
	return s
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
