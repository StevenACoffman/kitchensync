package kitchensync

import (
	"os"
	"path/filepath"
	"strings"
)

// Lint validates sync-tag consistency across the given files.
// files is a list of absolute paths to lint.
// root is the project root for relative-path computation in error messages.
//
// Three-stage algorithm matching the Python linter:
//
//	Stage 1: Parse all input files; collect target paths; emit parse errors.
//	Stage 2: Parse all target files not yet loaded; nil entry on I/O error.
//	Stage 3: Validate checksums bidirectionally; emit mismatch / partner errors.
//
// A Tag produces at most one error (duplicate errors are suppressed).
func Lint(files []string, root string) []*LintError {
	fileTagMaps, lintErrs, _ := parseStages(files, root, DefaultParseConfig())

	// Stage 3 — validate checksums.
	seen := map[*Tag]struct{}{} // tags that have already produced an error

	for _, f := range files {
		tagMap := fileTagMaps[f]
		for _, tagList := range tagMap {
			for _, tag := range tagList {
				if tag.IsRemote() {
					// URL target: stored checksum must equal self-checksum.
					if tag.StoredChecksum != tag.ChecksumSelf {
						if _, alreadySeen := seen[tag]; !alreadySeen {
							seen[tag] = struct{}{}
							lintErrs = append(lintErrs, urlMismatchError(tag, root))
						}
					}
					continue
				}

				// File target: bidirectional validation.
				partner, partnerErr := findPartner(tag, root, fileTagMaps[tag.TargetPath])
				if partnerErr != nil {
					lintErrs = append(lintErrs, partnerErr)
					continue
				}

				// Direction A: this tag's stored checksum vs. partner's content.
				if tag.StoredChecksum != partner.ChecksumContent {
					if _, alreadySeen := seen[tag]; !alreadySeen {
						seen[tag] = struct{}{}
						lintErrs = append(lintErrs, fileMismatchError(tag, root, partner.ChecksumContent))
					}
				}

				// Direction B: partner's stored checksum vs. this tag's content.
				if partner.StoredChecksum != tag.ChecksumContent {
					if _, alreadySeen := seen[partner]; !alreadySeen {
						seen[partner] = struct{}{}
						lintErrs = append(lintErrs, fileMismatchError(partner, root, tag.ChecksumContent))
					}
				}
			}
		}
	}

	return lintErrs
}

// findPartner locates the reciprocal Tag in the target file's tag map.
// Returns a LintError if the target is missing, or no matching tag is found.
func findPartner(tag *Tag, root string, targetTagMap map[string][]*Tag) (*Tag, *LintError) {
	if targetTagMap == nil {
		relTarget := relpath(root, tag.TargetPath)
		return nil, &LintError{
			File:    tag.SourcePath,
			Line:    tag.LineNum,
			Code:    ENOTARGET,
			Label:   tag.Label,
			Message: "Sync-start for '" + tag.Label + "' points to '" + relTarget + "', which does not exist or is a directory",
		}
	}
	for _, t := range targetTagMap[tag.Label] {
		if t.TargetPath == tag.SourcePath {
			return t, nil
		}
	}
	// Fallback: physical file identity check for symlink paths.
	for _, t := range targetTagMap[tag.Label] {
		if sameFile(t.TargetPath, tag.SourcePath) {
			return t, nil
		}
	}
	relTarget := relpath(root, tag.TargetPath)
	return nil, &LintError{
		File:    tag.SourcePath,
		Line:    tag.LineNum,
		Code:    ENOPARTNER,
		Label:   tag.Label,
		Message: "No return tag named '" + tag.Label + "' in '" + relTarget + "'",
	}
}

// sameFile reports whether paths a and b refer to the same physical file,
// following symlinks. Returns false if either path cannot be stat'd.
func sameFile(a, b string) bool {
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ia, ib)
}

// fileMismatchError builds the mismatch LintError for a file-target tag,
// including the perl one-liner to update the stored checksum.
func fileMismatchError(tag *Tag, root, correctChecksum string) *LintError {
	relTarget := relpath(root, tag.TargetPath)
	relSource := relpath(root, tag.SourcePath)
	msg := "Looks like you changed content for sync-tag '" + tag.Label + "' in " + relTarget + ".\n" +
		"Make sure you've made the parallel change here, if necessary,\n" +
		"and update the checksum by running:\n\n" +
		perlFixCommand(tag.Label, relTarget, relSource, correctChecksum)
	return &LintError{File: tag.SourcePath, Line: tag.LineNum, Code: EMISMATCH_LOCAL, Label: tag.Label, Message: msg, NewChecksum: correctChecksum, CommentPrefix: tag.CommentPrefix}
}

// urlMismatchError builds the mismatch LintError for a URL-target tag.
func urlMismatchError(tag *Tag, root string) *LintError {
	relSource := relpath(root, tag.SourcePath)
	msg := "Looks like you changed the content for sync-tag '" + tag.Label + "' in " + relSource + ",\n" +
		"or the path of " + relSource + ". Make sure you've made the parallel change at\n" +
		tag.TargetPath + " and then update the checksum by running:\n\n" +
		perlFixCommand(tag.Label, tag.TargetPath, relSource, tag.ChecksumSelf)
	return &LintError{File: tag.SourcePath, Line: tag.LineNum, Code: EMISMATCH_REMOTE, Label: tag.Label, Message: msg, NewChecksum: tag.ChecksumSelf, CommentPrefix: tag.CommentPrefix}
}

// perlFixCommand returns the perl one-liner that updates a sync-start checksum in place.
func perlFixCommand(label, target, sourceRelPath, newChecksum string) string {
	escaped := regexEscape(target)
	safeSource := strings.ReplaceAll(sourceRelPath, "'", `'\''`)
	return "perl -pli -e 's,^(\\s*(?:#|//|\\{/\\*) sync-start:" + label +
		") (\\d+ )?(" + escaped + "),\\1 " + newChecksum + " \\3,' '" + safeSource + "'"
}

// regexEscape escapes a string for use in a Perl regex, leaving '/' unescaped.
func regexEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '/' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('\\')
			b.WriteByte(c)
		}
	}
	return b.String()
}

// relpath returns path relative to root, or path unchanged if not under root.
func relpath(root, path string) string {
	prefix := root + string(filepath.Separator)
	if strings.HasPrefix(path, prefix) {
		return path[len(prefix):]
	}
	return path
}
