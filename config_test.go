package kitchensync_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/StevenACoffman/kitchensync"
)

func TestDefaultCheckConfig(t *testing.T) {
	cfg := kitchensync.DefaultCheckConfig()
	assert(t, !cfg.AutoFix, "AutoFix should default false")
	assert(t, !cfg.AllowEmptyTags, "AllowEmptyTags should default false")
	equals(t, ".ka_root", cfg.RootMarker)
	assert(t, len(cfg.IgnoreFiles) > 0, "IgnoreFiles should have defaults")
}

func TestDefaultParseConfig(t *testing.T) {
	pc := kitchensync.DefaultParseConfig()
	assert(t, len(pc.StartPrefixes) > 0, "StartPrefixes should be non-empty")
	assert(t, len(pc.EndPrefixes) > 0, "EndPrefixes should be non-empty")
}

func TestParseConfigFromTokens_ordering(t *testing.T) {
	// {{/* must appear before {/* to avoid false matches.
	pc := kitchensync.ParseConfigFromTokens([]string{"#", "//", "{/*", "{{/*"}, false)
	assert(t, len(pc.StartPrefixes) >= 2, "want at least two start prefixes")
	first := pc.StartPrefixes[0]
	second := pc.StartPrefixes[1]
	assert(t, len(first) >= len(second), "longer prefix must come first")
}

func TestParseConfigFromTokens_empty(t *testing.T) {
	// Empty tokens → defaults.
	pc := kitchensync.ParseConfigFromTokens(nil, false)
	assert(t, len(pc.StartPrefixes) > 0, "empty tokens → default prefixes")
}

func TestParseConfigFromTokens_blockComment(t *testing.T) {
	pc := kitchensync.ParseConfigFromTokens([]string{"/*"}, false)
	found := false
	for _, p := range pc.StartPrefixes {
		if p == "/* sync-start:" {
			found = true
		}
	}
	assert(t, found, "want /* sync-start: in prefixes when token is /*")
	// Closing delim must include "*/"
	foundDelim := false
	for _, d := range pc.ClosingDelims {
		if d == "*/" {
			foundDelim = true
		}
	}
	assert(t, foundDelim, "want */ in closing delims for /* token")
}

func TestLoadCheckConfig_notFound(t *testing.T) {
	dir := t.TempDir()
	cfg, _, err := kitchensync.LoadCheckConfig(dir)
	ok(t, err)
	// Should return defaults.
	equals(t, ".ka_root", cfg.RootMarker)
}

func TestLoadCheckConfig_valid(t *testing.T) {
	dir := t.TempDir()
	content := `{
		"autoFix": true,
		"comments": ["#", "//"],
		"rootMarker": ".myroot",
		"allowEmptyTags": true
	}`
	if err := os.WriteFile(filepath.Join(dir, ".checksyncrc.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, unknown, err := kitchensync.LoadCheckConfig(dir)
	ok(t, err)
	assert(t, cfg.AutoFix, "want AutoFix true")
	equals(t, ".myroot", cfg.RootMarker)
	assert(t, cfg.AllowEmptyTags, "want AllowEmptyTags true")
	equals(t, 2, len(cfg.Comments))
	equals(t, 0, len(unknown))
}

func TestLoadCheckConfig_malformed(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".checksyncrc"), []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, err := kitchensync.LoadCheckConfig(dir)
	assert(t, err != nil, "want error for malformed config")
}

func TestLoadCheckConfig_unknownKeys(t *testing.T) {
	dir := t.TempDir()
	content := `{"rootMarker": ".myroot", "unknownField": true, "anotherBadKey": 42}`
	if err := os.WriteFile(filepath.Join(dir, ".checksyncrc.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, unknown, err := kitchensync.LoadCheckConfig(dir)
	ok(t, err)
	equals(t, ".myroot", cfg.RootMarker)
	equals(t, 2, len(unknown))
}

func TestParseconfigFrom(t *testing.T) {
	cc := kitchensync.CheckConfig{
		Comments:       []string{"#", "//"},
		AllowEmptyTags: true,
	}
	pc := kitchensync.ParseConfigFrom(cc)
	assert(t, pc.AllowEmptyTags, "want AllowEmptyTags propagated")
	assert(t, len(pc.StartPrefixes) > 0, "want start prefixes from tokens")
}
