package kitchensync

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// ParseConfig controls which comment styles are recognised and how edge cases are handled.
type ParseConfig struct {
	// StartPrefixes is the ordered list of comment prefix strings that begin a sync-start tag.
	// Longer (more-specific) prefixes must precede shorter ones to avoid false matches.
	StartPrefixes []string
	// EndPrefixes is the ordered list of comment prefix strings that begin a sync-end tag.
	EndPrefixes []string
	// ClosingDelims lists suffix tokens that close block comments; stripped before field parsing.
	ClosingDelims []string
	// AllowEmptyTags disables the EEMPTY error for markers with no content between tags.
	AllowEmptyTags bool
	// TargetExists, when non-nil, is called for each local (non-URL) target to check whether
	// the file exists. A non-nil return triggers ENOTARGET at parse time. When nil, existence
	// checking is skipped (the lint Stage 3 still catches missing files via findPartner).
	TargetExists func(string) bool
}

// DefaultParseConfig returns a ParseConfig that recognises all built-in comment styles.
func DefaultParseConfig() ParseConfig {
	return ParseConfig{
		StartPrefixes: defaultSyncStartPrefixes,
		EndPrefixes:   defaultSyncEndPrefixes,
		ClosingDelims: defaultClosingDelimiters,
		AllowEmptyTags: false,
	}
}

// ParseConfigFromTokens builds a ParseConfig from a list of comment tokens
// (e.g. ["#", "//", "/*", "{/*", "{{/*"]). Unknown tokens are silently ignored.
// The ordering invariant (longer prefixes first) is maintained automatically.
func ParseConfigFromTokens(tokens []string, allowEmptyTags bool) ParseConfig {
	if len(tokens) == 0 {
		return ParseConfig{
			StartPrefixes:  defaultSyncStartPrefixes,
			EndPrefixes:    defaultSyncEndPrefixes,
			ClosingDelims:  defaultClosingDelimiters,
			AllowEmptyTags: allowEmptyTags,
		}
	}

	// Build prefix slices in specificity order (longer tokens first).
	ordered := []string{"{{/*", "{/*", "/*", "///", "//", "#"}
	seen := make(map[string]bool, len(tokens))
	for _, t := range tokens {
		seen[t] = true
	}

	var startPfx, endPfx []string
	var closingDelims []string
	closingSet := map[string]bool{}

	for _, tok := range ordered {
		if !seen[tok] {
			continue
		}
		switch tok {
		case "{{/*":
			startPfx = append(startPfx, "{{/* sync-start:")
			endPfx = append(endPfx, "{{/* sync-end:")
			if !closingSet["*/}}"] {
				closingDelims = append(closingDelims, "*/}}")
				closingSet["*/}}"] = true
			}
		case "{/*":
			startPfx = append(startPfx, "{/* sync-start:")
			endPfx = append(endPfx, "{/* sync-end:")
			if !closingSet["*/}"] {
				closingDelims = append(closingDelims, "*/}")
				closingSet["*/}"] = true
			}
		case "/*":
			startPfx = append(startPfx, "/* sync-start:")
			endPfx = append(endPfx, "/* sync-end:")
			if !closingSet["*/"] {
				closingDelims = append(closingDelims, "*/")
				closingSet["*/"] = true
			}
		case "///":
			// end-only prefix
			endPfx = append(endPfx, "/// sync-end:")
		case "//":
			startPfx = append(startPfx, "// sync-start:")
			endPfx = append(endPfx, "// sync-end:")
		case "#":
			startPfx = append(startPfx, "# sync-start:")
			endPfx = append(endPfx, "# sync-end:")
		}
	}
	return ParseConfig{
		StartPrefixes:  startPfx,
		EndPrefixes:    endPfx,
		ClosingDelims:  closingDelims,
		AllowEmptyTags: allowEmptyTags,
	}
}

// CheckConfig is the full configuration for the check command, mirroring the
// .checksyncrc.json schema used by the checksync npm package.
type CheckConfig struct {
	AutoFix        bool
	Comments       []string         // comment tokens; nil = default set
	IgnoreFiles    []string         // gitignore-style ignore file paths
	IncludeGlobs   []string         // glob patterns for file discovery
	ExcludeGlobs   []string         // glob patterns to exclude
	RootMarker     string           // filename marking project root
	AllowEmptyTags bool
	DryRun         bool
	JSON           bool
	Migration      *MigrationConfig
}

// MigrationConfig defines path-migration mappings (checksync migration mode).
type MigrationConfig struct {
	Mode     string            // "all" | "missing"
	Mappings map[string]string // old-prefix → new-prefix or URL
}

// DefaultCheckConfig returns a CheckConfig with all checksync defaults applied.
func DefaultCheckConfig() CheckConfig {
	return CheckConfig{
		Comments:    nil, // resolved to default set in ParseConfigFrom
		IgnoreFiles: []string{".gitignore"},
		RootMarker:  ".ka_root",
	}
}

// ParseConfigFrom derives a ParseConfig from a CheckConfig.
func ParseConfigFrom(cc CheckConfig) ParseConfig {
	cfg := ParseConfigFromTokens(cc.Comments, cc.AllowEmptyTags)
	cfg.TargetExists = func(p string) bool {
		info, e := os.Stat(p)
		return e == nil && !info.IsDir()
	}
	return cfg
}

// checksyncrcJSON is the JSON schema for .checksyncrc / .checksyncrc.json.
type checksyncrcJSON struct {
	AutoFix        *bool             `json:"autoFix"`
	Comments       []string          `json:"comments"`
	IgnoreFiles    []string          `json:"ignoreFiles"`
	IncludeGlobs   []string          `json:"includeGlobs"`
	ExcludeGlobs   []string          `json:"excludeGlobs"`
	RootMarker     string            `json:"rootMarker"`
	AllowEmptyTags *bool             `json:"allowEmptyTags"`
	DryRun         *bool             `json:"dryRun"`
	JSON           *bool             `json:"json"`
	Migration      *migrationJSON    `json:"migration"`
}

type migrationJSON struct {
	Mode     string            `json:"mode"`
	Mappings map[string]string `json:"mappings"`
}

// LoadCheckConfig searches for .checksyncrc or .checksyncrc.json starting at startDir,
// walking upward to the filesystem root. Returns DefaultCheckConfig if no file is found.
// Returns an error if a file is found but cannot be parsed.
// The second return value lists any unrecognised JSON keys found in the config file.
func LoadCheckConfig(startDir string) (CheckConfig, []string, error) {
	cfg := DefaultCheckConfig()
	path, err := findConfigFile(startDir)
	if err != nil || path == "" {
		return cfg, nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, nil, &Error{Op: "kitchensync.LoadCheckConfig", Err: err}
	}
	var rc checksyncrcJSON
	if err := json.Unmarshal(data, &rc); err != nil {
		return cfg, nil, &Error{Code: EMALFORMED, Message: "config file " + path + ": " + err.Error()}
	}
	applyChecksyncrc(&cfg, rc)
	unknown := unknownConfigKeys(data)
	return cfg, unknown, nil
}

// unknownConfigKeys returns JSON keys in data that are not recognised by checksyncrcJSON.
func unknownConfigKeys(data []byte) []string {
	known := map[string]bool{
		"autoFix": true, "comments": true, "ignoreFiles": true,
		"includeGlobs": true, "excludeGlobs": true, "rootMarker": true,
		"allowEmptyTags": true, "dryRun": true, "json": true, "migration": true,
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	var keys []string
	for k := range raw {
		if !known[k] {
			keys = append(keys, k)
		}
	}
	return keys
}

func applyChecksyncrc(cfg *CheckConfig, rc checksyncrcJSON) {
	if rc.AutoFix != nil {
		cfg.AutoFix = *rc.AutoFix
	}
	if len(rc.Comments) > 0 {
		cfg.Comments = rc.Comments
	}
	if len(rc.IgnoreFiles) > 0 {
		cfg.IgnoreFiles = rc.IgnoreFiles
	}
	if len(rc.IncludeGlobs) > 0 {
		cfg.IncludeGlobs = rc.IncludeGlobs
	}
	if len(rc.ExcludeGlobs) > 0 {
		cfg.ExcludeGlobs = rc.ExcludeGlobs
	}
	if rc.RootMarker != "" {
		cfg.RootMarker = rc.RootMarker
	}
	if rc.AllowEmptyTags != nil {
		cfg.AllowEmptyTags = *rc.AllowEmptyTags
	}
	if rc.DryRun != nil {
		cfg.DryRun = *rc.DryRun
	}
	if rc.JSON != nil {
		cfg.JSON = *rc.JSON
	}
	if rc.Migration != nil {
		cfg.Migration = &MigrationConfig{
			Mode:     rc.Migration.Mode,
			Mappings: rc.Migration.Mappings,
		}
	}
}

func findConfigFile(startDir string) (string, error) {
	names := []string{".checksyncrc", ".checksyncrc.json"}
	dir := startDir
	for {
		for _, name := range names {
			p := filepath.Join(dir, name)
			if _, err := os.Stat(p); err == nil {
				return p, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil // reached filesystem root
		}
		dir = parent
	}
}

// commentTokenFromPrefix extracts the comment token from a full sync-start prefix.
// E.g. "// sync-start:" → "//".
func commentTokenFromPrefix(prefix string) string {
	return strings.TrimSuffix(prefix, " sync-start:")
}
