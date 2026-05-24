package kitchensync_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/StevenACoffman/kitchensync"
)

func TestFormatStartTag_python(t *testing.T) {
	tag := &kitchensync.Tag{
		Label:         "foo",
		CommentPrefix: "#",
	}
	got := kitchensync.FormatStartTag(tag, "999", "# sync-start:foo 123 other.py\n")
	equals(t, "# sync-start:foo 999 other.py", got)
}

func TestFormatStartTag_indented(t *testing.T) {
	tag := &kitchensync.Tag{
		Label:         "bar",
		CommentPrefix: "//",
	}
	got := kitchensync.FormatStartTag(tag, "888", "  // sync-start:bar 0 other.go\n")
	equals(t, "  // sync-start:bar 888 other.go", got)
}

func TestFormatStartTag_jsxClosingDelimiter(t *testing.T) {
	tag := &kitchensync.Tag{
		Label:         "jsx",
		CommentPrefix: "{/*",
	}
	got := kitchensync.FormatStartTag(tag, "777", "{/* sync-start:jsx 0 other.js */}\n")
	equals(t, "{/* sync-start:jsx 777 other.js */}", got)
}

func TestFormatStartTag_blockComment(t *testing.T) {
	tag := &kitchensync.Tag{
		Label:         "bc",
		CommentPrefix: "/*",
	}
	got := kitchensync.FormatStartTag(tag, "555", "/* sync-start:bc 0 other.py */\n")
	equals(t, "/* sync-start:bc 555 other.py */", got)
}

func TestFormatStartTag_noExistingChecksum(t *testing.T) {
	tag := &kitchensync.Tag{
		Label:         "x",
		CommentPrefix: "#",
	}
	// Tag with no stored checksum — target is the first field after label.
	got := kitchensync.FormatStartTag(tag, "111", "# sync-start:x other.py\n")
	equals(t, "# sync-start:x 111 other.py", got)
}

func TestPlanFixes_inSync(t *testing.T) {
	dir := t.TempDir()
	fileA, fileB := setupSyncPair(t, dir)
	cfg := kitchensync.DefaultParseConfig()
	tagsA, _, _ := kitchensync.ParseFile(fileA, dir, cfg)
	tagsB, _, _ := kitchensync.ParseFile(fileB, dir, cfg)
	maps := map[string]map[string][]*kitchensync.Tag{
		fileA: tagsA,
		fileB: tagsB,
	}
	plans := kitchensync.PlanFixes(maps, []string{fileA, fileB}, dir)
	assert(t, len(plans) == 0, "want no fix plans for in-sync pair")
}

func TestPlanFixes_staleChecksum(t *testing.T) {
	dir := t.TempDir()
	fileA, fileB := setupSyncPair(t, dir)

	// Corrupt fileA's body without updating checksums.
	tagsA, _, _ := kitchensync.ParseFile(fileA, dir, kitchensync.DefaultParseConfig())
	stored := tagsA["sync_test"][0].StoredChecksum
	newA := "# sync-start:sync_test " + stored + " " + filepath.Base(fileB) + "\nDIFFERENT\n# sync-end:sync_test\n"
	os.WriteFile(fileA, []byte(newA), 0o644)

	tagsA2, _, _ := kitchensync.ParseFile(fileA, dir, kitchensync.DefaultParseConfig())
	tagsB, _, _ := kitchensync.ParseFile(fileB, dir, kitchensync.DefaultParseConfig())
	maps := map[string]map[string][]*kitchensync.Tag{
		fileA: tagsA2,
		fileB: tagsB,
	}
	plans := kitchensync.PlanFixes(maps, []string{fileA, fileB}, dir)
	assert(t, len(plans) >= 1, "want at least one fix plan for stale checksum")
}

func TestApplyFix_rewritesFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.py")
	original := "# sync-start:x 0000000 other.py\nbody\n# sync-end:x\n"
	os.WriteFile(p, []byte(original), 0o644)

	tags, _, _ := kitchensync.ParseFile(p, dir, kitchensync.DefaultParseConfig())
	tag := tags["x"][0]

	plan := kitchensync.FixPlan{
		Path: p,
		Patches: []kitchensync.Patch{
			{Line: 1, NewChecksum: "9999999", Tag: tag},
		},
	}
	err := kitchensync.ApplyFix(plan, false)
	ok(t, err)

	data, _ := os.ReadFile(p)
	assert(t, strings.Contains(string(data), "9999999"), "want new checksum in file")
	assert(t, !strings.Contains(string(data), "0000000"), "want old checksum removed")
}

func TestApplyFix_dryRun(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.py")
	original := "# sync-start:x 0000000 other.py\nbody\n# sync-end:x\n"
	os.WriteFile(p, []byte(original), 0o644)

	tags, _, _ := kitchensync.ParseFile(p, dir, kitchensync.DefaultParseConfig())
	tag := tags["x"][0]

	plan := kitchensync.FixPlan{
		Path: p,
		Patches: []kitchensync.Patch{
			{Line: 1, NewChecksum: "9999999", Tag: tag},
		},
	}
	err := kitchensync.ApplyFix(plan, true /* dryRun */)
	ok(t, err)

	data, _ := os.ReadFile(p)
	// File must be unchanged after dry-run.
	equals(t, original, string(data))
}
