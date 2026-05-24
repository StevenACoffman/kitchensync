package kitchensync

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// DiscoverFiles returns all files under root matching at least one includeGlob,
// not matching any excludeGlob, and not excluded by any ignoreFile.
// Results are sorted (via WalkDir's deterministic order) and contain absolute paths.
//
// If includeGlobs is empty, all files are included.
// Glob patterns support both path.Match conventions and "**" for recursive matching.
// ignoreFiles are paths (relative to root or absolute) to gitignore-style files.
func DiscoverFiles(root string, includeGlobs, excludeGlobs, ignoreFiles []string) ([]string, error) {
	ignorePatterns, err := loadIgnorePatterns(root, ignoreFiles)
	if err != nil {
		return nil, &Error{Op: "kitchensync.DiscoverFiles", Err: err}
	}

	var results []string
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil // skip unreadable entries silently
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel) // normalize separators for matching

		if d.IsDir() {
			// Prune excluded or ignored directories before descending, so WalkDir
			// never reads their contents.
			if matchesAny(rel, excludeGlobs) || isIgnored(rel, ignorePatterns) {
				return filepath.SkipDir
			}
			return nil
		}

		// Skip symlinks — a symlink to a directory outside the project root would
		// produce incorrect relative paths in checksums, and symlinks to files
		// inside it would be linted twice.
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}

		// Apply include filter.
		if len(includeGlobs) > 0 && !matchesAny(rel, includeGlobs) {
			return nil
		}
		// Apply exclude filter.
		if matchesAny(rel, excludeGlobs) {
			return nil
		}
		// Apply ignore-file patterns.
		if isIgnored(rel, ignorePatterns) {
			return nil
		}

		results = append(results, path)
		return nil
	})
	return results, err
}

// matchesAny reports whether relPath matches any pattern in patterns.
// Patterns may use "**" for cross-directory matching.
func matchesAny(relPath string, patterns []string) bool {
	for _, pattern := range patterns {
		if matchGlob(relPath, pattern) {
			return true
		}
	}
	return false
}

// matchGlob matches relPath against a single glob pattern.
// Supports "**" (matches any number of path components including zero).
func matchGlob(path, pattern string) bool {
	// Strip leading "./" from pattern.
	pattern = strings.TrimPrefix(pattern, "./")
	pattern = strings.TrimPrefix(pattern, "/")

	if !strings.Contains(pattern, "**") {
		// Simple case: no "**" — use filepath.Match with forward-slash normalisation.
		matched, _ := filepath.Match(pattern, path)
		if matched {
			return true
		}
		// Also check if path starts with pattern as a directory prefix.
		if strings.HasPrefix(path, strings.TrimSuffix(pattern, "/")+"/") {
			return true
		}
		return false
	}

	// "**" case: split pattern on "**" and match prefix/suffix.
	parts := strings.SplitN(pattern, "**", 2)
	prefix := strings.TrimSuffix(parts[0], "/")
	suffix := strings.TrimPrefix(parts[1], "/")

	if prefix != "" && !strings.HasPrefix(path, prefix) {
		return false
	}
	remaining := path
	if prefix != "" {
		remaining = strings.TrimPrefix(path, prefix)
		remaining = strings.TrimPrefix(remaining, "/")
	}
	if suffix == "" {
		return true // "prefix/**" matches everything under prefix
	}
	// suffix must match the end of remaining, or remaining must end with suffix after any path.
	if matched, _ := filepath.Match(suffix, remaining); matched {
		return true
	}
	// Allow suffix to match a final path component.
	parts2 := strings.Split(remaining, "/")
	for i := 0; i < len(parts2); i++ {
		candidate := strings.Join(parts2[i:], "/")
		if matched, _ := filepath.Match(suffix, candidate); matched {
			return true
		}
	}
	return false
}

// ignoreRule is a parsed line from a gitignore-style ignore file.
type ignoreRule struct {
	pattern string
	negate  bool // lines starting with "!" un-ignore
}

// loadIgnorePatterns reads each ignoreFile (relative to root if not absolute)
// and returns the parsed rules.
func loadIgnorePatterns(root string, ignoreFiles []string) ([]ignoreRule, error) {
	var rules []ignoreRule
	for _, ignoreFile := range ignoreFiles {
		// ignoreFile may be a glob pattern itself (e.g. "**/lint_ignorelist.txt").
		// Expand it under root.
		candidates, err := findIgnoreFiles(root, ignoreFile)
		if err != nil {
			return nil, err
		}
		for _, p := range candidates {
			fileRules, err := parseIgnoreFile(p)
			if err != nil {
				continue // silently skip unreadable ignore files
			}
			rules = append(rules, fileRules...)
		}
	}
	return rules, nil
}

// findIgnoreFiles resolves an ignore file path or pattern under root.
func findIgnoreFiles(root, pattern string) ([]string, error) {
	if !strings.Contains(pattern, "*") {
		// Plain path.
		p := pattern
		if !filepath.IsAbs(p) {
			p = filepath.Join(root, p)
		}
		if _, err := os.Stat(p); err == nil {
			return []string{p}, nil
		}
		return nil, nil
	}
	// Pattern with glob — walk to find matches.
	var matches []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, _ error) error {
		if d != nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, path)
			if matchGlob(filepath.ToSlash(rel), pattern) {
				matches = append(matches, path)
			}
		}
		return nil
	})
	return matches, nil
}

// parseIgnoreFile reads a gitignore-style file and returns its rules.
func parseIgnoreFile(path string) ([]ignoreRule, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var rules []ignoreRule
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		negate := strings.HasPrefix(line, "!")
		if negate {
			line = line[1:]
		}
		rules = append(rules, ignoreRule{pattern: line, negate: negate})
	}
	return rules, scanner.Err()
}

// isIgnored reports whether relPath is excluded by the ignore rules.
// Later rules override earlier ones (gitignore semantics).
func isIgnored(relPath string, rules []ignoreRule) bool {
	ignored := false
	for _, rule := range rules {
		if matchIgnoreGlob(relPath, rule.pattern) {
			ignored = !rule.negate
		}
	}
	return ignored
}

// matchIgnoreGlob wraps matchGlob with gitignore basename semantics:
// a pattern without "/" or "**" matches against any path component at any depth,
// not just the final element. This matches the gitignore spec: a pattern with no
// slash is treated as a shell glob and matched against the file name relative to
// the location of the .gitignore file, so it applies at every directory level.
func matchIgnoreGlob(relPath, pattern string) bool {
	if matchGlob(relPath, pattern) {
		return true
	}
	if !strings.Contains(pattern, "/") && !strings.Contains(pattern, "**") {
		for _, component := range strings.Split(relPath, "/") {
			if matched, _ := filepath.Match(pattern, component); matched {
				return true
			}
		}
	}
	return false
}
