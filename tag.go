// Package kitchensync implements sync-tag linters compatible with both the
// Python linter at dev/linters/code_syncing_lint.py and the checksync npm
// package used in Khan Academy's webapp.
//
// Sync tags mark blocks of code that must stay identical across multiple files.
// The linter validates that checksums stored in the tags match the current
// content of the corresponding blocks.
package kitchensync

import "strings"

// defaultSyncStartPrefixes lists the built-in comment prefixes for sync-start tags,
// matched after stripping leading whitespace. Longer prefixes precede shorter ones
// to prevent prefix-shadowing during HasPrefix checks.
var defaultSyncStartPrefixes = []string{
	"{{/* sync-start:", // Go templates  (must precede {/* and /*)
	"{/* sync-start:",  // JSX           (must precede /*)
	"/* sync-start:",   // C block comment
	"// sync-start:",   // JavaScript / Go
	"# sync-start:",    // Python / shell
}

// defaultSyncEndPrefixes lists the built-in comment prefixes for sync-end tags.
var defaultSyncEndPrefixes = []string{
	"{{/* sync-end:", // Go templates
	"{/* sync-end:",  // JSX
	"/* sync-end:",   // C block comment
	"/// sync-end:",  // C++-style doc comment (end-only, no corresponding start)
	"// sync-end:",   // JavaScript / Go
	"# sync-end:",    // Python / shell
}

// defaultClosingDelimiters are trailing tokens that close block comments.
// They are stripped from the end of a tag line before parsing fields.
// Longer forms must precede shorter ones.
var defaultClosingDelimiters = []string{"*/}}", "*/}", "*/"}

// Tag is a parsed sync-start tag.
type Tag struct {
	Label           string // identifier shared across synced blocks
	SourcePath      string // absolute path to the file containing this tag
	LineNum         int    // 1-based line number of the sync-start tag
	ChecksumContent string // adler32 of block content (no filepath)
	ChecksumSelf    string // adler32 of block content + relative source path
	TargetPath      string // absolute path (local) or raw URL (remote)
	StoredChecksum  string // checksum value written in the tag; "" if absent
	CommentPrefix   string // comment token matched (e.g. "#", "//", "/*", "{/*")
}

// IsRemote reports whether the tag's target is a URL rather than a local file.
func (t *Tag) IsRemote() bool { return strings.Contains(t.TargetPath, "://") }

// LintError is a single diagnostic produced by the linter.
type LintError struct {
	File          string
	Line          int
	Code          string // machine-readable code from the E* constants
	Label         string // sync-tag label (markerID); empty when label is unknown
	Message       string
	NewChecksum   string // correct checksum for EMISMATCH_LOCAL/REMOTE errors; "" otherwise
	CommentPrefix string // comment token from the tag (e.g. "#", "//"); set when NewChecksum != ""
}

// Format renders the error in the standard linter output format:
//
//	<relpath>:<line>: E314 <message> (sync_tag_lint)
//
// relpath is computed relative to root. If root is empty or the file path
// is not under root, the absolute path is used.
func (e *LintError) Format(root string) string {
	path := e.File
	if root != "" && strings.HasPrefix(e.File, root+"/") {
		path = e.File[len(root)+1:]
	}
	return path + ":" + itoa(e.Line) + ": E314 " + e.Message + " (sync_tag_lint)"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	buf := [20]byte{}
	pos := len(buf)
	for n > 0 {
		pos--
		buf[pos] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[pos:])
}
