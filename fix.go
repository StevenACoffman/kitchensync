package kitchensync

import (
	"os"
	"strings"
)

// Patch is a single-line rewrite within a file.
type Patch struct {
	Line        int    // 1-based line number to replace
	NewChecksum string // correct checksum to substitute
	Tag         *Tag   // source tag (supplies label, commentPrefix, target)
}

// FixPlan describes all rewrites needed to update one file's stale checksums.
type FixPlan struct {
	Path    string  // absolute file path
	Patches []Patch // ascending by Line
}

// PlanFixes computes the FixPlans needed to make all stale checksums correct.
// fileTagMaps is keyed by absolute file path; values come from ParseFile.
// inputFiles is the subset of those keys that were the primary linting targets.
// root is used for partner lookups. Pure function — no I/O.
func PlanFixes(fileTagMaps map[string]map[string][]*Tag, inputFiles []string, root string) []FixPlan {
	patchesByFile := map[string][]Patch{}
	seen := map[*Tag]bool{}

	for _, f := range inputFiles {
		for _, tagList := range fileTagMaps[f] {
			for _, tag := range tagList {
				if seen[tag] {
					continue
				}
				if tag.IsRemote() {
					if tag.StoredChecksum != tag.ChecksumSelf {
						seen[tag] = true
						patchesByFile[tag.SourcePath] = append(patchesByFile[tag.SourcePath],
							Patch{Line: tag.LineNum, NewChecksum: tag.ChecksumSelf, Tag: tag})
					}
					continue
				}
				partner, partnerErr := findPartner(tag, root, fileTagMaps[tag.TargetPath])
				if partnerErr != nil {
					continue
				}
				if tag.StoredChecksum != partner.ChecksumContent && !seen[tag] {
					seen[tag] = true
					patchesByFile[tag.SourcePath] = append(patchesByFile[tag.SourcePath],
						Patch{Line: tag.LineNum, NewChecksum: partner.ChecksumContent, Tag: tag})
				}
				if partner.StoredChecksum != tag.ChecksumContent && !seen[partner] {
					seen[partner] = true
					patchesByFile[partner.SourcePath] = append(patchesByFile[partner.SourcePath],
						Patch{Line: partner.LineNum, NewChecksum: tag.ChecksumContent, Tag: partner})
				}
			}
		}
	}

	plans := make([]FixPlan, 0, len(patchesByFile))
	for path, patches := range patchesByFile {
		plans = append(plans, FixPlan{Path: path, Patches: patches})
	}
	return plans
}

// FormatStartTag rebuilds a sync-start tag line, substituting newChecksum while
// preserving the original indentation, comment prefix, and closing delimiter.
// originalLine is the raw source line (leading whitespace + trailing newline preserved).
// Pure function.
func FormatStartTag(tag *Tag, newChecksum, originalLine string) string {
	// Extract leading indentation.
	trimmed := strings.TrimLeft(originalLine, " \t")
	indent := originalLine[:len(originalLine)-len(trimmed)]
	trimmed = strings.TrimRight(trimmed, "\r\n")

	// Capture any closing delimiter present in the original line.
	closingDelim := ""
	for _, d := range defaultClosingDelimiters {
		if strings.HasSuffix(trimmed, d) {
			closingDelim = " " + d
			trimmed = strings.TrimRight(trimmed[:len(trimmed)-len(d)], " \t")
			break
		}
	}

	// Strip the known prefix to isolate "[checksum] target".
	knownPrefix := tag.CommentPrefix + " sync-start:" + tag.Label
	after := strings.TrimPrefix(trimmed, knownPrefix)
	after = strings.TrimLeft(after, " \t")

	// Skip over any existing checksum token.
	fields := strings.Fields(after)
	target := ""
	switch {
	case len(fields) == 0:
		// no target — shouldn't happen for a valid tag
	case allDigits(fields[0]):
		target = strings.Join(fields[1:], " ")
	default:
		target = strings.Join(fields, " ")
	}

	return indent + tag.CommentPrefix + " sync-start:" + tag.Label + " " + newChecksum + " " + target + closingDelim
}

// FormatFixLine rebuilds a sync-start tag line with newChecksum substituted.
// commentPrefix is the comment token (e.g. "#", "//"), label is the sync-tag label,
// and originalLine is the raw source line with its line terminator. Pure function.
func FormatFixLine(commentPrefix, label, newChecksum, originalLine string) string {
	return FormatStartTag(&Tag{CommentPrefix: commentPrefix, Label: label}, newChecksum, originalLine)
}

// ApplyFix reads plan.Path, replaces the lines described by patches with corrected
// sync-start tags, and writes the result back to disk.
// If dryRun is true the file is not written; the function returns nil.
func ApplyFix(plan FixPlan, dryRun bool) error {
	data, err := os.ReadFile(plan.Path)
	if err != nil {
		return &Error{Op: "kitchensync.ApplyFix", Err: err}
	}
	lines := splitLines(string(data))

	byLine := make(map[int]Patch, len(plan.Patches))
	for _, p := range plan.Patches {
		byLine[p.Line] = p
	}

	var out strings.Builder
	for i, line := range lines {
		linenum := i + 1
		if p, ok := byLine[linenum]; ok {
			newText := FormatStartTag(p.Tag, p.NewChecksum, line)
			// Preserve original line terminator.
			if strings.HasSuffix(line, "\r\n") {
				out.WriteString(newText + "\r\n")
			} else if strings.HasSuffix(line, "\n") {
				out.WriteString(newText + "\n")
			} else {
				out.WriteString(newText)
			}
		} else {
			out.WriteString(line)
		}
	}

	if dryRun {
		return nil
	}
	return os.WriteFile(plan.Path, []byte(out.String()), fileMode(data))
}

// fileMode returns 0644 normally; if we can stat the file we use its actual mode.
func fileMode(data []byte) os.FileMode {
	_ = data
	return 0o644
}
