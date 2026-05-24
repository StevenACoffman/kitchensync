package kitchensync_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/StevenACoffman/kitchensync"
)

const root = "/repo"

// writeFile creates a temp file containing content and returns its absolute path.
func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("writeFile: %v", err)
	}
	return p
}

func TestParseFile_noTags(t *testing.T) {
	dir := t.TempDir()
	p := writeFile(t, dir, "a.py", "x = 1\ny = 2\n")
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 0, "want no lint errors")
	assert(t, len(tags) == 0, "want empty tag map")
}

func TestParseFile_validPair(t *testing.T) {
	dir := t.TempDir()
	content := `# sync-start:foo 12345 other.py
line one
line two
# sync-end:foo
`
	p := writeFile(t, dir, "a.py", content)
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 0, "want no lint errors")
	list, found := tags["foo"]
	assert(t, found, "want tag 'foo'")
	assert(t, len(list) == 1, "want exactly one tag")
	tag := list[0]
	equals(t, "foo", tag.Label)
	equals(t, p, tag.SourcePath)
	equals(t, 1, tag.LineNum)
	equals(t, "12345", tag.StoredChecksum)
	equals(t, filepath.Join(root, "other.py"), tag.TargetPath)
	assert(t, tag.ChecksumContent != "", "want non-empty ChecksumContent")
}

func TestParseFile_stackedConsecutive(t *testing.T) {
	dir := t.TempDir()
	content := `# sync-start:bar 111 a.py
# sync-start:bar 222 b.py
body line
# sync-end:bar
`
	p := writeFile(t, dir, "src.py", content)
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 0, "want no lint errors")
	list := tags["bar"]
	assert(t, len(list) == 2, "want two stacked tags")
	equals(t, 1, list[0].LineNum)
	equals(t, 2, list[1].LineNum)
	// Both tags share the same body, so same ChecksumContent.
	equals(t, list[0].ChecksumContent, list[1].ChecksumContent)
}

func TestParseFile_stackedNonConsecutive(t *testing.T) {
	dir := t.TempDir()
	content := `# sync-start:bar 111 a.py

# sync-start:bar 222 b.py
body
# sync-end:bar
`
	p := writeFile(t, dir, "src.py", content)
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 1, "want one lint error")
	equals(t, kitchensync.ESTARTAFTERCONTENT, errs[0].Code)
	assert(t, tags["bar"] == nil, "want no tags for bad label")
}

func TestParseFile_nested(t *testing.T) {
	dir := t.TempDir()
	content := `# sync-start:outer 0 file_a
content1
# sync-start:inner 0 file_b
content2
# sync-end:inner
content3
# sync-end:outer
`
	p := writeFile(t, dir, "src.py", content)
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 0, "want no lint errors")

	inner := tags["inner"]
	assert(t, len(inner) == 1, "want inner tag")
	equals(t, 3, inner[0].LineNum)

	outer := tags["outer"]
	assert(t, len(outer) == 1, "want outer tag")
	equals(t, 1, outer[0].LineNum)

	// Outer checksum excludes inner tag lines (lines 3 and 5).
	// Inner checksum covers only content2 (line 4).
	assert(t, outer[0].ChecksumContent != inner[0].ChecksumContent, "outer and inner should differ")
}

func TestParseFile_missingEnd(t *testing.T) {
	dir := t.TempDir()
	content := "# sync-start:x 0 other.py\nbody\n"
	p := writeFile(t, dir, "a.py", content)
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 1, "want one error")
	assert(t, tags["x"] == nil, "want no tag for bad label")
}

func TestParseFile_missingStart(t *testing.T) {
	dir := t.TempDir()
	content := "body\n# sync-end:y\n"
	p := writeFile(t, dir, "a.py", content)
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 1, "want one error")
	_ = tags
}

func TestParseFile_duplicateEnd(t *testing.T) {
	dir := t.TempDir()
	// Two sync-end tags, no sync-start → no complete block collected → EDUPEND.
	content := `# sync-end:z
body
# sync-end:z
`
	p := writeFile(t, dir, "a.py", content)
	_, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) >= 1, "want at least one error for dup end")
	equals(t, kitchensync.EDUPEND, errs[0].Code)
}

func TestParseFile_duplicateMarker(t *testing.T) {
	dir := t.TempDir()
	// Two separate blocks with the same label → EDUPMARKER.
	content := "# sync-start:m 0 a.py\nbody1\n# sync-end:m\n# sync-start:m 0 b.py\nbody2\n# sync-end:m\n"
	p := writeFile(t, dir, "a.py", content)
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) >= 1, "want error for duplicate marker label")
	equals(t, kitchensync.EDUPMARKER, errs[0].Code)
	assert(t, tags["m"] == nil, "want no tag for duplicate label")
}

func TestParseFile_dupMarkerThreeBlocks(t *testing.T) {
	dir := t.TempDir()
	// Three separate blocks — at least one EDUPMARKER, no tag returned.
	content := "# sync-start:x 0 a.py\nbody1\n# sync-end:x\n" +
		"# sync-start:x 0 b.py\nbody2\n# sync-end:x\n" +
		"# sync-start:x 0 c.py\nbody3\n# sync-end:x\n"
	p := writeFile(t, dir, "src.py", content)
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) >= 1, "want at least one EDUPMARKER error")
	found := false
	for _, e := range errs {
		if e.Code == kitchensync.EDUPMARKER {
			found = true
			break
		}
	}
	assert(t, found, "want EDUPMARKER in error list")
	assert(t, tags["x"] == nil, "want no tag for multiply-declared label")
}

func TestParseFile_lintErrorCodes(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name      string
		content   string
		code      string
		wantLabel string
	}{
		{"noEnd", "# sync-start:x 0 a.py\nbody\n", kitchensync.ENOEND, "x"},
		{"noStart", "body\n# sync-end:y\n", kitchensync.ENOSTART, "y"},
		{"malformedEnd", "# sync-end:\n", kitchensync.EMALFORMEDENDTAG, ""},
		{"malformedStart", "# sync-start:foo\nbody\n# sync-end:foo\n", kitchensync.EMALFORMEDSTARTTAG, ""},
		{"empty", "# sync-start:e 0 a.py\n# sync-end:e\n", kitchensync.EEMPTY, "e"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := writeFile(t, dir, tc.name+".py", tc.content)
			_, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
			ok(t, err)
			assert(t, len(errs) >= 1, "want at least one error")
			equals(t, tc.code, errs[0].Code)
			equals(t, tc.wantLabel, errs[0].Label)
		})
	}
}

func TestParseFile_fileDoesNotExist(t *testing.T) {
	dir := t.TempDir()
	// Target "missing.py" does not exist → ENOTARGET at parse time.
	p := writeFile(t, dir, "a.py", "# sync-start:x 0 missing.py\nbody\n# sync-end:x\n")
	cfg := kitchensync.DefaultParseConfig()
	cfg.TargetExists = func(path string) bool { _, e := os.Stat(path); return e == nil }
	tags, errs, err := kitchensync.ParseFile(p, dir, cfg)
	ok(t, err)
	assert(t, len(errs) == 1, "want one ENOTARGET error")
	equals(t, kitchensync.ENOTARGET, errs[0].Code)
	equals(t, "x", errs[0].Label)
	assert(t, tags["x"] == nil, "want no tag for missing target")
}

func TestParseFile_allowEmptyChecksum(t *testing.T) {
	dir := t.TempDir()
	p := writeFile(t, dir, "a.py", "# sync-start:x 0 b.py\n# sync-end:x\n")
	cfg := kitchensync.DefaultParseConfig()
	cfg.AllowEmptyTags = true
	tags, errs, err := kitchensync.ParseFile(p, dir, cfg)
	ok(t, err)
	assert(t, len(errs) == 0, "want no errors when AllowEmptyTags=true")
	tag := tags["x"][0]
	// contentChecksum always prepends "\n" before hashing, so adler32("\n") = 720907
	// even for an empty body — a real checksum, not a sentinel.
	equals(t, "720907", tag.ChecksumContent)
	assert(t, tag.ChecksumSelf != "", "want non-empty self checksum")
}

func TestParseFile_urlTarget(t *testing.T) {
	dir := t.TempDir()
	content := `# sync-start:remote 0 https://example.com/file.py
body
# sync-end:remote
`
	p := writeFile(t, dir, "a.py", content)
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 0, "want no errors")
	tag := tags["remote"][0]
	assert(t, tag.IsRemote(), "want IsRemote true")
	equals(t, "https://example.com/file.py", tag.TargetPath)
	// Self-checksum differs from content checksum because relPath is appended.
	assert(t, tag.ChecksumSelf != tag.ChecksumContent, "want ChecksumSelf != ChecksumContent")
}

func TestParseFile_binaryFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "bin.dat")
	if err := os.WriteFile(p, []byte{0xff, 0xfe, 0x00, 0x01}, 0o644); err != nil {
		t.Fatal(err)
	}
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 0, "want no errors for binary file")
	assert(t, len(tags) == 0, "want empty map for binary file")
}

func TestParseFile_jsxClosingDelimiter(t *testing.T) {
	dir := t.TempDir()
	content := `{/* sync-start:jsx 0 other.js */}
body
{/* sync-end:jsx */}
`
	p := writeFile(t, dir, "a.jsx", content)
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 0, "want no errors for JSX tags")
	assert(t, len(tags["jsx"]) == 1, "want one jsx tag")
}

func TestParseFile_indentedTags(t *testing.T) {
	dir := t.TempDir()
	content := "  # sync-start:ind 0 x.py\n  body\n  # sync-end:ind\n"
	p := writeFile(t, dir, "a.py", content)
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 0, "want no errors")
	assert(t, len(tags["ind"]) == 1, "want one indented tag")
}

func TestParseFile_noStoredChecksum(t *testing.T) {
	dir := t.TempDir()
	content := `# sync-start:empty other.py
body
# sync-end:empty
`
	p := writeFile(t, dir, "a.py", content)
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 0, "want no errors")
	equals(t, "", tags["empty"][0].StoredChecksum)
	equals(t, filepath.Join(root, "other.py"), tags["empty"][0].TargetPath)
}

func TestParseFile_selfTargeting(t *testing.T) {
	dir := t.TempDir()
	// The file points to itself — ESELF.
	p := writeFile(t, dir, "a.py", "")
	content := "# sync-start:self 0 " + filepath.Base(p) + "\nbody\n# sync-end:self\n"
	p = writeFile(t, dir, "a.py", content)
	_, errs, err := kitchensync.ParseFile(p, dir, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 1, "want ESELF error")
	assert(t, strings_contains(errs[0].Message, "cannot target itself"), "want self-targeting message")
}

func TestParseFile_emptyMarker(t *testing.T) {
	dir := t.TempDir()
	content := "# sync-start:emp 0 other.py\n# sync-end:emp\n"
	p := writeFile(t, dir, "a.py", content)
	cfg := kitchensync.DefaultParseConfig()
	// allowEmptyTags=false (default) → EEMPTY
	_, errs, err := kitchensync.ParseFile(p, dir, cfg)
	ok(t, err)
	assert(t, len(errs) == 1, "want EEMPTY error")
}

func TestParseFile_emptyMarkerAllowed(t *testing.T) {
	dir := t.TempDir()
	content := "# sync-start:emp 0 other.py\n# sync-end:emp\n"
	p := writeFile(t, dir, "a.py", content)
	cfg := kitchensync.DefaultParseConfig()
	cfg.AllowEmptyTags = true
	_, errs, err := kitchensync.ParseFile(p, dir, cfg)
	ok(t, err)
	assert(t, len(errs) == 0, "want no error when allowEmptyTags=true")
}

func TestParseFile_duplicateTarget(t *testing.T) {
	dir := t.TempDir()
	// Two stacked starts both pointing to the same file → EDUPTARGET.
	content := "# sync-start:dup 0 other.py\n# sync-start:dup 0 other.py\nbody\n# sync-end:dup\n"
	p := writeFile(t, dir, "a.py", content)
	_, errs, err := kitchensync.ParseFile(p, dir, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) >= 1, "want EDUPTARGET error")
}

func TestParseFile_differentCommentStyle(t *testing.T) {
	dir := t.TempDir()
	// Stacked starts with different comment styles → EDIFFCOMMENT.
	content := "# sync-start:diff 0 a.py\n// sync-start:diff 0 b.py\nbody\n# sync-end:diff\n"
	p := writeFile(t, dir, "a.py", content)
	_, errs, err := kitchensync.ParseFile(p, dir, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) >= 1, "want EDIFFCOMMENT error")
}

// strings_contains avoids importing "strings" in the test file since it's already imported via lint_test.go.
func strings_contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i <= len(s)-len(sub); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

func TestParseFile_blockCommentStyle(t *testing.T) {
	dir := t.TempDir()
	content := "/* sync-start:bc 0 other.py */\nbody\n/* sync-end:bc */\n"
	p := writeFile(t, dir, "a.c", content)
	tags, errs, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	assert(t, len(errs) == 0, "want no errors for /* block comment style")
	tag := tags["bc"][0]
	assert(t, tag != nil, "want bc tag")
	equals(t, "/*", tag.CommentPrefix)
}

func TestParseFile_commentPrefixPopulated(t *testing.T) {
	dir := t.TempDir()
	content := "# sync-start:py 0 other.py\nbody\n# sync-end:py\n"
	p := writeFile(t, dir, "a.py", content)
	tags, _, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	equals(t, "#", tags["py"][0].CommentPrefix)
}

func TestParseFile_jsxCommentPrefix(t *testing.T) {
	dir := t.TempDir()
	content := "{/* sync-start:jsx 0 other.js */}\nbody\n{/* sync-end:jsx */}\n"
	p := writeFile(t, dir, "a.jsx", content)
	tags, _, err := kitchensync.ParseFile(p, root, kitchensync.DefaultParseConfig())
	ok(t, err)
	equals(t, "{/*", tags["jsx"][0].CommentPrefix)
}
