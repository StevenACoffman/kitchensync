package kitchensync_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/StevenACoffman/kitchensync"
)

func TestCheck_inSync(t *testing.T) {
	dir := t.TempDir()
	fileA, fileB := setupSyncPair(t, dir)
	cfg := kitchensync.DefaultCheckConfig()
	result, err := kitchensync.Check([]string{fileA, fileB}, dir, cfg)
	ok(t, err)
	assert(t, len(result.Errors) == 0, "want no errors for in-sync pair")
	assert(t, result.Changed == 0, "want no changes")
}

func TestCheck_staleChecksum(t *testing.T) {
	dir := t.TempDir()
	fileA, fileB := setupSyncPair(t, dir)

	// Make fileA's body stale (different from what fileB references).
	tagsA, _, _ := kitchensync.ParseFile(fileA, dir, kitchensync.DefaultParseConfig())
	storedCk := tagsA["sync_test"][0].StoredChecksum
	newA := "# sync-start:sync_test " + storedCk + " " + filepath.Base(fileB) + "\nchanged body\n# sync-end:sync_test\n"
	os.WriteFile(fileA, []byte(newA), 0o644)

	cfg := kitchensync.DefaultCheckConfig()
	result, err := kitchensync.Check([]string{fileA, fileB}, dir, cfg)
	ok(t, err)
	assert(t, len(result.Errors) >= 1, "want at least one error for stale checksum")
}

func TestCheck_autoFix(t *testing.T) {
	dir := t.TempDir()
	fileA, fileB := setupSyncPair(t, dir)

	// Corrupt fileA's body.
	tagsA, _, _ := kitchensync.ParseFile(fileA, dir, kitchensync.DefaultParseConfig())
	storedCk := tagsA["sync_test"][0].StoredChecksum
	newA := "# sync-start:sync_test " + storedCk + " " + filepath.Base(fileB) + "\nchanged body\n# sync-end:sync_test\n"
	os.WriteFile(fileA, []byte(newA), 0o644)

	cfg := kitchensync.DefaultCheckConfig()
	cfg.AutoFix = true
	result, err := kitchensync.Check([]string{fileA, fileB}, dir, cfg)
	ok(t, err)
	assert(t, result.Changed >= 1, "want at least one change applied")
	assert(t, len(result.Fixed) >= 1, "want fixed files listed")
	// After fix, re-running should find no errors.
	result2, err := kitchensync.Check([]string{fileA, fileB}, dir, kitchensync.DefaultCheckConfig())
	ok(t, err)
	assert(t, len(result2.Errors) == 0, "want no errors after auto-fix")
}

func TestCheck_autoFixDryRun(t *testing.T) {
	dir := t.TempDir()
	fileA, fileB := setupSyncPair(t, dir)

	tagsA, _, _ := kitchensync.ParseFile(fileA, dir, kitchensync.DefaultParseConfig())
	storedCk := tagsA["sync_test"][0].StoredChecksum
	newA := "# sync-start:sync_test " + storedCk + " " + filepath.Base(fileB) + "\nchanged body\n# sync-end:sync_test\n"
	os.WriteFile(fileA, []byte(newA), 0o644)

	cfg := kitchensync.DefaultCheckConfig()
	cfg.AutoFix = true
	cfg.DryRun = true
	beforeA, _ := os.ReadFile(fileA)
	result, err := kitchensync.Check([]string{fileA, fileB}, dir, cfg)
	ok(t, err)
	assert(t, result.Changed >= 1, "want Changed > 0 even in dry-run")
	assert(t, len(result.Fixed) == 0, "want no Fixed entries in dry-run")
	afterA, _ := os.ReadFile(fileA)
	assert(t, string(beforeA) == string(afterA), "file must be unchanged in dry-run")
}

func TestCheck_targetMissing(t *testing.T) {
	dir := t.TempDir()
	p := writeFile(t, dir, "a.py", "# sync-start:x 0 missing.py\nbody\n# sync-end:x\n")
	cfg := kitchensync.DefaultCheckConfig()
	result, err := kitchensync.Check([]string{p}, dir, cfg)
	ok(t, err)
	assert(t, len(result.Errors) == 1, "want one error for missing target")
	assert(t, strings.Contains(result.Errors[0].Message, "does not exist"), "want 'does not exist'")
}

func TestCheck_parseConfigApplied(t *testing.T) {
	dir := t.TempDir()
	// Block-comment style should be recognised by default.
	content := "/* sync-start:bc 0 other.py */\nbody\n/* sync-end:bc */\n"
	p := writeFile(t, dir, "a.c", content)
	cfg := kitchensync.DefaultCheckConfig()
	result, err := kitchensync.Check([]string{p}, dir, cfg)
	ok(t, err)
	// Only a structural error (missing target), not a parse failure.
	for _, e := range result.Errors {
		assert(t, !strings.Contains(e.Message, "malformed"), "want no parse errors for valid block-comment tag")
	}
}

func TestCheck_customComments(t *testing.T) {
	dir := t.TempDir()
	// Only allow "#" comments — "//" tags should not be recognised.
	content := "// sync-start:x 0 other.py\nbody\n// sync-end:x\n"
	p := writeFile(t, dir, "a.js", content)
	cfg := kitchensync.DefaultCheckConfig()
	cfg.Comments = []string{"#"}
	result, err := kitchensync.Check([]string{p}, dir, cfg)
	ok(t, err)
	// With only "#" comments, "//" tags are invisible → no errors.
	assert(t, len(result.Errors) == 0, "want no errors when // is not a recognised comment style")
}

func TestCheck_urlInSync(t *testing.T) {
	dir := t.TempDir()
	draftPath := writeFile(t, dir, "a.py", "# sync-start:docs 0 https://example.com\nbody\n# sync-end:docs\n")
	tags, _, _ := kitchensync.ParseFile(draftPath, dir, kitchensync.DefaultParseConfig())
	selfCk := tags["docs"][0].ChecksumSelf
	p := writeFile(t, dir, "a.py", "# sync-start:docs "+selfCk+" https://example.com\nbody\n# sync-end:docs\n")
	cfg := kitchensync.DefaultCheckConfig()
	result, err := kitchensync.Check([]string{p}, dir, cfg)
	ok(t, err)
	assert(t, len(result.Errors) == 0, "want no errors for URL tag with correct self-checksum")
}

func TestCheck_stage2IOError(t *testing.T) {
	dir := t.TempDir()

	// fileB is referenced as a target by fileA but is not passed as an input file.
	// It must exist so that TargetExists (os.Stat) returns true at Stage 1 parse time,
	// allowing the tag into tagMap. Then we chmod it unreadable so Stage 2 fails.
	fileB := writeFile(t, dir, "b.py", "# not a sync tag\n")
	fileA := writeFile(t, dir, "a.py", "# sync-start:io_test 0 b.py\nbody\n# sync-end:io_test\n")

	if err := os.Chmod(fileB, 0); err != nil {
		t.Skip("cannot chmod file:", err)
	}
	defer os.Chmod(fileB, 0o644)

	// Verify the chmod actually denies access (root can always read).
	if f, err := os.Open(fileB); err == nil {
		f.Close()
		t.Skip("file is still readable after chmod 000 (running as root?)")
	}

	cfg := kitchensync.DefaultCheckConfig()
	// Pass only fileA — fileB is loaded in Stage 2 as a target.
	result, ioErr := kitchensync.Check([]string{fileA}, dir, cfg)
	ok(t, ioErr)
	assert(t, len(result.IOErrors) > 0, "want Stage 2 I/O error for unreadable target")
}

func TestCheck_fixObjectShape(t *testing.T) {
	dir := t.TempDir()
	fileA, fileB := setupSyncPair(t, dir)

	// Make fileA stale: keep the old tag checksum but change the body.
	tagsA, _, _ := kitchensync.ParseFile(fileA, dir, kitchensync.DefaultParseConfig())
	storedCk := tagsA["sync_test"][0].StoredChecksum
	staleLine := "# sync-start:sync_test " + storedCk + " " + filepath.Base(fileB) + "\n"
	newA := staleLine + "changed body\n# sync-end:sync_test\n"
	os.WriteFile(fileA, []byte(newA), 0o644)

	cfg := kitchensync.DefaultCheckConfig()
	result, err := kitchensync.Check([]string{fileA, fileB}, dir, cfg)
	ok(t, err)

	var mismatch *kitchensync.LintError
	for _, e := range result.Errors {
		if e.NewChecksum != "" {
			mismatch = e
			break
		}
	}
	assert(t, mismatch != nil, "want a mismatch error with NewChecksum set")
	assert(t, mismatch.CommentPrefix != "", "want non-empty CommentPrefix")
	assert(t, mismatch.NewChecksum != "", "want non-empty NewChecksum")

	// FormatFixLine must produce a corrected tag line containing the new checksum.
	// The mismatch is on fileB (b.go uses "//") because fileA's body changed.
	equals(t, "//", mismatch.CommentPrefix)
	tagsB, _, _ := kitchensync.ParseFile(fileB, dir, kitchensync.DefaultParseConfig())
	bStoredCk := tagsB["sync_test"][0].StoredChecksum
	bTagLine := "// sync-start:sync_test " + bStoredCk + " " + filepath.Base(fileA) + "\n"
	fixed := strings.TrimRight(kitchensync.FormatFixLine(mismatch.CommentPrefix, mismatch.Label, mismatch.NewChecksum, bTagLine), "\r\n")
	assert(t, strings.Contains(fixed, mismatch.NewChecksum), "fixed line must contain new checksum")
	assert(t, strings.HasPrefix(fixed, "// sync-start:sync_test"), "fixed line must start with correct prefix")
}

func TestCheck_symlinkAliasPartner(t *testing.T) {
	dir := t.TempDir()

	// b.py is the real file; b_link.py is a symlink to it.
	bReal := writeFile(t, dir, "b.py", "")
	bLink := filepath.Join(dir, "b_link.py")
	if err := os.Symlink(bReal, bLink); err != nil {
		t.Skip("symlinks not supported:", err)
	}

	body := "shared body\n"

	// a.py references b_link.py (the symlink path).
	draftA := "# sync-start:sym_test 0 b_link.py\n" + body + "# sync-end:sym_test\n"
	aPath := writeFile(t, dir, "a.py", draftA)
	tagsA, _, _ := kitchensync.ParseFile(aPath, dir, kitchensync.DefaultParseConfig())
	ckA := tagsA["sym_test"][0].ChecksumContent

	// b.py references a.py (its real path).
	draftB := "# sync-start:sym_test 0 a.py\n" + body + "# sync-end:sym_test\n"
	if err := os.WriteFile(bReal, []byte(draftB), 0o644); err != nil {
		t.Fatal(err)
	}
	tagsB, _, _ := kitchensync.ParseFile(bReal, dir, kitchensync.DefaultParseConfig())
	ckB := tagsB["sym_test"][0].ChecksumContent

	// Write correct cross-checksums.
	finalA := "# sync-start:sym_test " + ckB + " b_link.py\n" + body + "# sync-end:sym_test\n"
	finalB := "# sync-start:sym_test " + ckA + " a.py\n" + body + "# sync-end:sym_test\n"
	if err := os.WriteFile(aPath, []byte(finalA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bReal, []byte(finalB), 0o644); err != nil {
		t.Fatal(err)
	}

	// Pass a.py and b.py (the real file, NOT b_link.py) to Check.
	// a.py references b_link.py; b.py references a.py.
	// sameFile fallback must recognise b_link.py and b.py as the same file.
	cfg := kitchensync.DefaultCheckConfig()
	result, ioErr := kitchensync.Check([]string{aPath, bReal}, dir, cfg)
	ok(t, ioErr)
	assert(t, len(result.Errors) == 0, "want no errors: a.py ↔ b_link.py symlink alias partner")
}

func TestCheck_symlinkLoadedAsTarget(t *testing.T) {
	dir := t.TempDir()

	// Create a.py and b.py as a correct sync pair (using real paths).
	// Then create b_link.py as a symlink to b.py.
	// Pass a.py (which references b_link.py) and b_link.py to Check.
	// Check's Stage 2 reads b_link.py by following the symlink transparently,
	// so the partner is found without any special alias tracking.
	bReal := writeFile(t, dir, "b.py", "")
	bLink := filepath.Join(dir, "b_link.py")
	if err := os.Symlink(bReal, bLink); err != nil {
		t.Skip("symlinks not supported:", err)
	}

	body := "shared body\n"
	draftA := "# sync-start:sl_test 0 b_link.py\n" + body + "# sync-end:sl_test\n"
	aPath := writeFile(t, dir, "a.py", draftA)
	tagsA, _, _ := kitchensync.ParseFile(aPath, dir, kitchensync.DefaultParseConfig())
	ckA := tagsA["sl_test"][0].ChecksumContent

	draftLink := "// sync-start:sl_test 0 a.py\n" + body + "// sync-end:sl_test\n"
	if err := os.WriteFile(bReal, []byte(draftLink), 0o644); err != nil {
		t.Fatal(err)
	}
	tagsLink, _, _ := kitchensync.ParseFile(bLink, dir, kitchensync.DefaultParseConfig())
	ckLink := tagsLink["sl_test"][0].ChecksumContent

	finalA := "# sync-start:sl_test " + ckLink + " b_link.py\n" + body + "# sync-end:sl_test\n"
	finalLink := "// sync-start:sl_test " + ckA + " a.py\n" + body + "// sync-end:sl_test\n"
	if err := os.WriteFile(aPath, []byte(finalA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bReal, []byte(finalLink), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := kitchensync.DefaultCheckConfig()
	// Pass a.py and b_link.py (the symlink path, not the real path).
	// Both sides reference each other consistently via the symlink path.
	result, ioErr := kitchensync.Check([]string{aPath, bLink}, dir, cfg)
	ok(t, ioErr)
	assert(t, len(result.Errors) == 0, "want no errors: a.py ↔ b_link.py pair with consistent symlink paths")
}
