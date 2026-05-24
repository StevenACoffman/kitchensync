package kitchensync_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/StevenACoffman/kitchensync"
)

// setupSyncPair writes two files in dir that mirror each other with sync-start tags.
// It computes the correct checksums so the pair starts in-sync.
func setupSyncPair(t *testing.T, dir string) (fileA, fileB string) {
	t.Helper()

	body := "shared body\n"
	aName := "a.py"
	bName := "b.go"
	aPath := filepath.Join(dir, aName)
	bPath := filepath.Join(dir, bName)

	// Write drafts with placeholder checksum "0" to get the real ChecksumContent values.
	draftA := "# sync-start:sync_test 0 " + bName + "\n" + body + "# sync-end:sync_test\n"
	if err := os.WriteFile(aPath, []byte(draftA), 0o644); err != nil {
		t.Fatal(err)
	}
	tagsA, _, err := kitchensync.ParseFile(aPath, dir, kitchensync.DefaultParseConfig())
	if err != nil {
		t.Fatal(err)
	}
	ckA := tagsA["sync_test"][0].ChecksumContent

	draftB := "// sync-start:sync_test 0 " + aName + "\n" + body + "// sync-end:sync_test\n"
	if err := os.WriteFile(bPath, []byte(draftB), 0o644); err != nil {
		t.Fatal(err)
	}
	tagsB, _, err := kitchensync.ParseFile(bPath, dir, kitchensync.DefaultParseConfig())
	if err != nil {
		t.Fatal(err)
	}
	ckB := tagsB["sync_test"][0].ChecksumContent

	// Rewrite with correct cross-checksums: A stores B's content checksum, and vice versa.
	finalA := "# sync-start:sync_test " + ckB + " " + bName + "\n" + body + "# sync-end:sync_test\n"
	finalB := "// sync-start:sync_test " + ckA + " " + aName + "\n" + body + "// sync-end:sync_test\n"
	if err := os.WriteFile(aPath, []byte(finalA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bPath, []byte(finalB), 0o644); err != nil {
		t.Fatal(err)
	}
	return aPath, bPath
}

func TestLint_inSync(t *testing.T) {
	dir := t.TempDir()
	fileA, fileB := setupSyncPair(t, dir)
	errs := kitchensync.Lint([]string{fileA, fileB}, dir)
	assert(t, len(errs) == 0, "want no errors for in-sync pair")
}

func TestLint_fileABodyChanged(t *testing.T) {
	dir := t.TempDir()
	fileA, fileB := setupSyncPair(t, dir)

	// Grab the checksum that fileA currently stores (partner B's content checksum).
	tagsA, _, _ := kitchensync.ParseFile(fileA, dir, kitchensync.DefaultParseConfig())
	storedCkInA := tagsA["sync_test"][0].StoredChecksum

	// Change fileA's body but keep the same stored checksum → stale.
	newA := "# sync-start:sync_test " + storedCkInA + " " + filepath.Base(fileB) + "\nchanged body\n# sync-end:sync_test\n"
	if err := os.WriteFile(fileA, []byte(newA), 0o644); err != nil {
		t.Fatal(err)
	}

	errs := kitchensync.Lint([]string{fileA, fileB}, dir)
	// fileB's stored checksum is now stale (no longer matches fileA's new content).
	assert(t, len(errs) == 1, "want exactly one error")
}

func TestLint_targetMissing(t *testing.T) {
	dir := t.TempDir()
	p := writeFile(t, dir, "a.py", "# sync-start:x 0 missing.py\nbody\n# sync-end:x\n")
	errs := kitchensync.Lint([]string{p}, dir)
	assert(t, len(errs) == 1, "want one error")
	assert(t, strings.Contains(errs[0].Message, "does not exist"), "want 'does not exist' in error")
}

func TestLint_noPartner(t *testing.T) {
	dir := t.TempDir()
	fileA := writeFile(t, dir, "a.py", "# sync-start:x 0 b.py\nbody\n# sync-end:x\n")
	writeFile(t, dir, "b.py", "unrelated\n")
	errs := kitchensync.Lint([]string{fileA}, dir)
	assert(t, len(errs) == 1, "want one no-partner error")
}

func TestLint_urlMatchingSelfChecksum(t *testing.T) {
	dir := t.TempDir()
	// Parse draft to discover the correct self-checksum.
	draftPath := writeFile(t, dir, "a.py", "# sync-start:docs 0 https://example.com\nbody\n# sync-end:docs\n")
	tags, _, _ := kitchensync.ParseFile(draftPath, dir, kitchensync.DefaultParseConfig())
	selfCk := tags["docs"][0].ChecksumSelf

	p := writeFile(t, dir, "a.py", "# sync-start:docs "+selfCk+" https://example.com\nbody\n# sync-end:docs\n")
	errs := kitchensync.Lint([]string{p}, dir)
	assert(t, len(errs) == 0, "want no errors for matching URL checksum")
}

func TestLint_urlStaleChecksum(t *testing.T) {
	dir := t.TempDir()
	p := writeFile(t, dir, "a.py", "# sync-start:docs 9999999 https://example.com\nbody\n# sync-end:docs\n")
	errs := kitchensync.Lint([]string{p}, dir)
	assert(t, len(errs) == 1, "want one mismatch error for stale URL checksum")
	equals(t, kitchensync.EMISMATCH_REMOTE, errs[0].Code)
}

func TestLint_mismatchCodes(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(t *testing.T, dir string) []string
		wantCode string
	}{
		{
			name: "file_target_mismatch",
			setup: func(t *testing.T, dir string) []string {
				t.Helper()
				fileA, fileB := setupSyncPair(t, dir)
				// Break fileA's stored checksum.
				tagsA, _, _ := kitchensync.ParseFile(fileA, dir, kitchensync.DefaultParseConfig())
				tag := tagsA["sync_test"][0]
				stale := "# sync-start:sync_test 9999999 " + filepath.Base(fileB) + "\nshared body\n# sync-end:sync_test\n"
				os.WriteFile(fileA, []byte(stale), 0o644)
				_ = tag
				return []string{fileA, fileB}
			},
			wantCode: kitchensync.EMISMATCH_LOCAL,
		},
		{
			name: "url_target_mismatch",
			setup: func(t *testing.T, dir string) []string {
				t.Helper()
				p := writeFile(t, dir, "a.py", "# sync-start:docs 9999999 https://example.com\nbody\n# sync-end:docs\n")
				return []string{p}
			},
			wantCode: kitchensync.EMISMATCH_REMOTE,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			files := tc.setup(t, dir)
			errs := kitchensync.Lint(files, dir)
			assert(t, len(errs) >= 1, "want at least one error")
			equals(t, tc.wantCode, errs[0].Code)
		})
	}
}

func TestLint_mismatchHasNewChecksum(t *testing.T) {
	dir := t.TempDir()
	fileA, fileB := setupSyncPair(t, dir)

	// Break fileA's stored checksum so it's stale relative to fileB's content.
	tagsB, _, _ := kitchensync.ParseFile(fileB, dir, kitchensync.DefaultParseConfig())
	partnerCk := tagsB["sync_test"][0].ChecksumContent
	stale := "# sync-start:sync_test 9999999 " + filepath.Base(fileB) + "\nshared body\n# sync-end:sync_test\n"
	if err := os.WriteFile(fileA, []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}

	errs := kitchensync.Lint([]string{fileA, fileB}, dir)
	assert(t, len(errs) >= 1, "want at least one mismatch error")
	var mismatch *kitchensync.LintError
	for _, e := range errs {
		if e.Code == kitchensync.EMISMATCH_LOCAL {
			mismatch = e
			break
		}
	}
	assert(t, mismatch != nil, "want an EMISMATCH_LOCAL error")
	assert(t, mismatch.NewChecksum != "", "want NewChecksum set on mismatch error")
	equals(t, partnerCk, mismatch.NewChecksum)
}

func TestLint_duplicateErrorSuppression(t *testing.T) {
	dir := t.TempDir()
	fileA, fileB := setupSyncPair(t, dir)

	// Store correct checksums before changing bodies.
	tagsA, _, _ := kitchensync.ParseFile(fileA, dir, kitchensync.DefaultParseConfig())
	tagsB, _, _ := kitchensync.ParseFile(fileB, dir, kitchensync.DefaultParseConfig())
	ckAContent := tagsA["sync_test"][0].ChecksumContent
	ckBContent := tagsB["sync_test"][0].ChecksumContent

	// Swap the stored checksums so both tags are simultaneously stale.
	newA := "# sync-start:sync_test " + ckAContent + " " + filepath.Base(fileB) + "\nnew body A\n# sync-end:sync_test\n"
	newB := "// sync-start:sync_test " + ckBContent + " " + filepath.Base(fileA) + "\nnew body B\n// sync-end:sync_test\n"
	os.WriteFile(fileA, []byte(newA), 0o644)
	os.WriteFile(fileB, []byte(newB), 0o644)

	errs := kitchensync.Lint([]string{fileA, fileB}, dir)
	// Each Tag pointer produces at most one error — no duplicates.
	assert(t, len(errs) <= 2, "want at most two errors, not duplicates")
	assert(t, len(errs) >= 1, "want at least one error when both sides are stale")
}

func TestLint_symlinkAliasPartner(t *testing.T) {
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

	// b.py references a.py (the real path on both sides).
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

	// Pass a.py and b.py (the real file) to Lint.
	// a.py references b_link.py; b.py references a.py.
	// sameFile fallback must recognise b_link.py and b.py as the same file.
	errs := kitchensync.Lint([]string{aPath, bReal}, dir)
	assert(t, len(errs) == 0, "want no errors: a.py ↔ b_link.py symlink alias partner")
}
