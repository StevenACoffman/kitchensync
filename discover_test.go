package kitchensync_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/StevenACoffman/kitchensync"
)

func TestDiscoverFiles_noGlobs(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.py", "")
	writeFile(t, dir, "b.go", "")

	got, err := kitchensync.DiscoverFiles(dir, nil, nil, nil)
	ok(t, err)
	assert(t, len(got) == 2, "want 2 files")
}

func TestDiscoverFiles_includeGlob(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.py", "")
	writeFile(t, dir, "b.go", "")

	got, err := kitchensync.DiscoverFiles(dir, []string{"*.py"}, nil, nil)
	ok(t, err)
	assert(t, len(got) == 1, "want 1 file")
	assert(t, filepath.Base(got[0]) == "a.py", "want a.py")
}

func TestDiscoverFiles_excludeGlob(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.py", "")
	writeFile(t, dir, "b.go", "")

	got, err := kitchensync.DiscoverFiles(dir, nil, []string{"*.go"}, nil)
	ok(t, err)
	assert(t, len(got) == 1, "want 1 file after exclude")
	assert(t, filepath.Base(got[0]) == "a.py", "want a.py")
}

func TestDiscoverFiles_excludeDir(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.py", "")
	subdir := filepath.Join(dir, "node_modules")
	os.MkdirAll(subdir, 0o755)
	writeFile(t, subdir, "c.js", "")

	got, err := kitchensync.DiscoverFiles(dir, nil, []string{"node_modules"}, nil)
	ok(t, err)
	assert(t, len(got) == 1, "want 1 file; node_modules pruned")
}

func TestDiscoverFiles_doubleStarGlob(t *testing.T) {
	dir := t.TempDir()
	subdir := filepath.Join(dir, "pkg", "sub")
	os.MkdirAll(subdir, 0o755)
	writeFile(t, subdir, "a.py", "")
	writeFile(t, dir, "b.go", "")

	got, err := kitchensync.DiscoverFiles(dir, []string{"**/*.py"}, nil, nil)
	ok(t, err)
	assert(t, len(got) == 1, "want only .py via **")
	assert(t, filepath.Base(got[0]) == "a.py", "want a.py")
}

func TestDiscoverFiles_ignoreFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.py", "")
	writeFile(t, dir, "ignored.py", "")
	writeFile(t, dir, ".gitignore", "ignored.py\n")

	got, err := kitchensync.DiscoverFiles(dir, nil, nil, []string{".gitignore"})
	ok(t, err)
	for _, p := range got {
		assert(t, filepath.Base(p) != "ignored.py", "ignored.py must be excluded")
	}
}

func TestDiscoverFiles_ignoreNegation(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.py", "")
	writeFile(t, dir, "keep.py", "")
	// Ignore all .py but un-ignore keep.py.
	writeFile(t, dir, ".gitignore", "*.py\n!keep.py\n")

	got, err := kitchensync.DiscoverFiles(dir, nil, nil, []string{".gitignore"})
	ok(t, err)
	var names []string
	for _, p := range got {
		names = append(names, filepath.Base(p))
	}
	found := false
	for _, n := range names {
		assert(t, n != "a.py", "a.py should be ignored")
		if n == "keep.py" {
			found = true
		}
	}
	assert(t, found, "keep.py should be un-ignored")
}

func TestDiscoverFiles_globIgnoreFile(t *testing.T) {
	dir := t.TempDir()
	subdir := filepath.Join(dir, "pkg")
	os.MkdirAll(subdir, 0o755)
	writeFile(t, subdir, "a.py", "")
	writeFile(t, subdir, "skip.py", "")
	writeFile(t, subdir, "ignorelist.txt", "skip.py\n")
	writeFile(t, dir, "b.py", "")

	// Use glob pattern for ignore file.
	got, err := kitchensync.DiscoverFiles(dir, []string{"**/*.py"}, nil, []string{"**/ignorelist.txt"})
	ok(t, err)
	for _, p := range got {
		assert(t, filepath.Base(p) != "skip.py", "skip.py must be excluded")
	}
}

func TestDiscoverFiles_symlinkDedup(t *testing.T) {
	dir := t.TempDir()
	real := writeFile(t, dir, "real.py", "content\n")
	link := filepath.Join(dir, "link.py")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	got, err := kitchensync.DiscoverFiles(dir, nil, nil, nil)
	ok(t, err)
	// Both real.py and link.py resolve to the same canonical path; expect one result.
	equals(t, 1, len(got))
}

func TestDiscoverFiles_emptyRoot(t *testing.T) {
	dir := t.TempDir()
	got, err := kitchensync.DiscoverFiles(dir, nil, nil, nil)
	ok(t, err)
	assert(t, len(got) == 0, "want empty result for empty dir")
}
