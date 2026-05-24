// Package check implements the "check" CLI subcommand, which implements the
// checksync-compatible validation and auto-fix behaviour.
package check

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/peterbourgon/ff/v4"

	"github.com/StevenACoffman/kitchensync"
	"github.com/StevenACoffman/kitchensync/cmd/root"
)

// exit codes match the checksync npm package semantics.
const (
	exitSuccess       = root.ExitError(0)
	exitNoFiles       = root.ExitError(1)
	exitParseErrors   = root.ExitError(2)
	exitDesync        = root.ExitError(3)
	exitCatastrophic  = root.ExitError(5)
	exitBadConfig     = root.ExitError(6)
)

// Config holds the configuration for the check command.
type Config struct {
	*root.Config

	rootPath      string
	update        bool
	dryRun        bool
	jsonOut       bool
	allowEmpty    bool
	noConfig      bool
	verbose       bool
	cwd           string
	comments      string
	ignore        string
	ignoreFiles   string
	rootMarker    string
	configFile    string

	Flags   *ff.FlagSet
	Command *ff.Command
}

// New creates and registers the check command with the given parent config.
func New(parent *root.Config) *Config {
	var cfg Config
	cfg.Config = parent
	cfg.Flags = ff.NewFlagSet("check").SetParent(parent.Flags)

	cfg.Flags.StringVar(&cfg.rootPath, 'r', "root", "", "project root (overrides root-marker detection)")
	cfg.Flags.BoolVar(&cfg.update, 'u', "update", "auto-fix stale checksums")
	cfg.Flags.BoolVar(&cfg.dryRun, 'n', "dry-run", "report fixes without writing files (implies --update)")
	cfg.Flags.BoolVar(&cfg.jsonOut, 'j', "json", "emit JSON output instead of human-readable text")
	cfg.Flags.BoolVar(&cfg.allowEmpty, 'a', "allow-empty-tags", "allow sync-tag blocks with no body lines")
	cfg.Flags.BoolVar(&cfg.noConfig, 0, "no-config", "skip .checksyncrc.json discovery")
	cfg.Flags.BoolVar(&cfg.verbose, 0, "verbose", "log discovery, config, and validation progress to stderr")
	cfg.Flags.StringVar(&cfg.cwd, 0, "cwd", "", "set working directory before any path resolution")
	cfg.Flags.StringVar(&cfg.comments, 'c', "comments", "", "space-separated comment tokens (e.g. \"# // {/*\")")
	cfg.Flags.StringVar(&cfg.ignore, 'i', "ignore", "", "semicolon-separated glob patterns to exclude")
	cfg.Flags.StringVar(&cfg.ignoreFiles, 0, "ignore-files", "", "semicolon-separated ignore-file paths (default: .gitignore)")
	cfg.Flags.StringVar(&cfg.rootMarker, 'm', "root-marker", "", "file that marks the project root (default: .ka_root)")
	cfg.Flags.StringVar(&cfg.configFile, 0, "config", "", "path to .checksyncrc.json (default: auto-search)")

	cfg.Command = &ff.Command{
		Name:      "check",
		Usage:     "kitchensync check [flags] [<file> ...]",
		ShortHelp: "validate sync-tag consistency (checksync-compatible)",
		LongHelp: `Check validates that sync-start/sync-end blocks carry correct checksums.

When no files are given, files are discovered under the project root using the
configured include/exclude globs and ignore files.

Exit codes:
  0  no errors
  1  no files found
  2  parse errors
  3  checksum mismatches (and no --update)
  5  unexpected I/O error
  6  bad configuration`,
		Flags: cfg.Flags,
		Exec:  cfg.exec,
	}
	parent.Command.Subcommands = append(parent.Command.Subcommands, cfg.Command)
	return &cfg
}

func (cfg *Config) exec(_ context.Context, args []string) error {
	// --cwd: change working directory before any path resolution.
	if cfg.cwd != "" {
		abs, err := filepath.Abs(cfg.cwd)
		if err != nil {
			return exitBadConfig
		}
		if err := os.Chdir(abs); err != nil {
			return exitBadConfig
		}
	}

	// Load config from .checksyncrc.json unless --no-config.
	cc := kitchensync.DefaultCheckConfig()
	if !cfg.noConfig {
		cwd, err := os.Getwd()
		if err != nil {
			return exitCatastrophic
		}
		if cfg.configFile != "" {
			abs, err := filepath.Abs(cfg.configFile)
			if err != nil {
				return exitBadConfig
			}
			data, err := os.ReadFile(abs)
			if err != nil {
				return exitBadConfig
			}
			var loaded kitchensync.CheckConfig
			if err := json.Unmarshal(data, &loaded); err != nil {
				return exitBadConfig
			}
			cc = loaded
			cfg.logf("config: loaded from %s", abs)
		} else {
			loaded, unknown, err := kitchensync.LoadCheckConfig(cwd)
			if err == nil {
				cc = loaded
				cfg.logf("config: auto-loaded")
				for _, k := range unknown {
					cfg.logf("config: unrecognised key %q (ignored)", k)
				}
			} else {
				cfg.logf("config: not found, using defaults")
			}
		}
	}

	// CLI flags override config-file values.
	if cfg.update || cfg.dryRun {
		cc.AutoFix = true
	}
	if cfg.dryRun {
		cc.DryRun = true
	}
	if cfg.jsonOut {
		cc.JSON = true
	}
	if cfg.allowEmpty {
		cc.AllowEmptyTags = true
	}
	if cfg.comments != "" {
		cc.Comments = strings.Fields(cfg.comments)
	}
	if cfg.ignore != "" {
		cc.ExcludeGlobs = append(cc.ExcludeGlobs, splitSemicolon(cfg.ignore)...)
	}
	if cfg.ignoreFiles != "" {
		cc.IgnoreFiles = splitSemicolon(cfg.ignoreFiles)
	}
	if cfg.rootMarker != "" {
		cc.RootMarker = cfg.rootMarker
	}

	// Resolve project root.
	projectRoot, err := cfg.resolveRoot(cc)
	if err != nil {
		return exitBadConfig
	}
	cfg.logf("root: %s", projectRoot)

	// Resolve input files.
	var files []string
	if len(args) > 0 {
		files = make([]string, 0, len(args))
		for _, a := range args {
			abs, err := filepath.Abs(a)
			if err != nil {
				return exitCatastrophic
			}
			files = append(files, abs)
		}
		cfg.logf("files: %d explicit", len(files))
	} else {
		cfg.logf("discovery: include=%v exclude=%v ignoreFiles=%v",
			cc.IncludeGlobs, cc.ExcludeGlobs, cc.IgnoreFiles)
		discovered, err := kitchensync.DiscoverFiles(projectRoot, cc.IncludeGlobs, cc.ExcludeGlobs, cc.IgnoreFiles)
		if err != nil {
			return exitCatastrophic
		}
		files = discovered
		cfg.logf("discovery: found %d file(s)", len(files))
	}

	if len(files) == 0 {
		if cc.JSON {
			writeJSON(cfg.Stdout, jsonOutput{Success: true, Errors: []jsonError{}})
		}
		return exitNoFiles
	}

	result, ioErr := kitchensync.Check(files, projectRoot, cc)
	if ioErr != nil {
		return exitCatastrophic
	}
	if len(result.IOErrors) > 0 {
		for _, e := range result.IOErrors {
			_, _ = fmt.Fprintf(cfg.Stderr, "error: %v\n", e)
		}
		return exitCatastrophic
	}
	cfg.logf("check: %d error(s), %d changed", len(result.Errors), result.Changed)

	if cc.JSON {
		lineCache := make(fileLineCache)
		jerrs := make([]jsonError, 0, len(result.Errors))
		for _, e := range result.Errors {
			var fix *jsonFix
			if e.NewChecksum != "" {
				var decl, text string
				if lines, err := lineCache.get(e.File); err == nil && e.Line > 0 && e.Line <= len(lines) {
					rawLine := lines[e.Line-1]
					decl = strings.TrimRight(rawLine, "\r\n")
					text = strings.TrimRight(kitchensync.FormatFixLine(e.CommentPrefix, e.Label, e.NewChecksum, rawLine), "\r\n")
				}
				fix = &jsonFix{
					Type:        "replace",
					Line:        e.Line,
					Text:        text,
					Description: "Update checksum for sync-tag '" + e.Label + "'",
					Declaration: decl,
				}
			}
			jerrs = append(jerrs, jsonError{
				MarkerID: e.Label,
				Reason:   e.Message,
				Code:     kitchensync.ChecksyncCode(e.Code),
				Location: jsonLocation{Line: e.Line},
				Fix:      fix,
			})
		}
		out := jsonOutput{
			Success: len(result.Errors) == 0,
			Errors:  jerrs,
		}
		if len(result.Fixed) > 0 {
			out.Fixed = result.Fixed
		}
		writeJSON(cfg.Stdout, out)
		return exitCodeFor(result, cc)
	}

	// Human-readable output.
	for _, e := range result.Errors {
		_, _ = fmt.Fprintln(cfg.Stderr, e.Format(projectRoot))
	}
	if !cc.DryRun && len(result.Fixed) > 0 {
		for _, p := range result.Fixed {
			rel := relpath(projectRoot, p)
			_, _ = fmt.Fprintf(cfg.Stdout, "Fixed: %s\n", rel)
		}
	}
	if cc.DryRun && result.Changed > 0 {
		_, _ = fmt.Fprintf(cfg.Stdout, "%d file(s) would be updated\n", result.Changed)
	}

	return exitCodeFor(result, cc)
}

// logf writes a verbose progress line to stderr when --verbose is set.
func (cfg *Config) logf(format string, args ...interface{}) {
	if !cfg.verbose {
		return
	}
	_, _ = fmt.Fprintf(cfg.Stderr, "[verbose] "+format+"\n", args...)
}

func exitCodeFor(result kitchensync.CheckResult, cc kitchensync.CheckConfig) error {
	if len(result.Errors) == 0 && result.Changed == 0 {
		return nil
	}
	if cc.AutoFix && !cc.DryRun && len(result.Errors) == 0 {
		return nil // all mismatches were fixed
	}
	if cc.DryRun && result.Changed > 0 {
		return exitDesync
	}
	if len(result.Errors) == 0 {
		return nil
	}
	// Walk errors: desync codes → exit 3; parse-time codes → exit 2.
	// Highest severity wins: desync > parse.
	hasDesync := false
	hasParseErr := false
	for _, e := range result.Errors {
		switch e.Code {
		case kitchensync.EMISMATCH, kitchensync.EMISMATCH_LOCAL, kitchensync.EMISMATCH_REMOTE,
			kitchensync.ENOTARGET, kitchensync.ENOPARTNER:
			hasDesync = true
		default:
			hasParseErr = true
		}
	}
	if hasDesync {
		return exitDesync
	}
	if hasParseErr {
		return exitParseErrors
	}
	return exitDesync // unknown code — treat as desync
}

// resolveRoot returns the absolute project root: --root flag > config RootMarker > .ka_root walk.
func (cfg *Config) resolveRoot(cc kitchensync.CheckConfig) (string, error) {
	if cfg.rootPath != "" {
		return filepath.Abs(cfg.rootPath)
	}
	marker := cc.RootMarker
	if marker == "" {
		marker = ".ka_root"
	}
	return findMarkerRoot(marker)
}

// findMarkerRoot walks upward from cwd looking for a file named marker.
func findMarkerRoot(marker string) (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("could not find %q in any ancestor; use --root to specify", marker)
		}
		dir = parent
	}
}

func splitSemicolon(s string) []string {
	parts := strings.Split(s, ";")
	out := parts[:0]
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func relpath(root, path string) string {
	prefix := root + string(filepath.Separator)
	if strings.HasPrefix(path, prefix) {
		return path[len(prefix):]
	}
	return path
}

type jsonOutput struct {
	Success bool        `json:"success"`
	Errors  []jsonError `json:"errors"`
	Fixed   []string    `json:"fixed,omitempty"`
}

type jsonError struct {
	MarkerID string       `json:"markerID,omitempty"`
	Reason   string       `json:"reason"`
	Code     string       `json:"code,omitempty"`
	Location jsonLocation `json:"location"`
	Fix      *jsonFix     `json:"fix,omitempty"`
}

type jsonLocation struct {
	Line int `json:"line"`
}

type jsonFix struct {
	Type        string `json:"type"`        // always "replace"
	Line        int    `json:"line"`
	Text        string `json:"text"`
	Description string `json:"description"`
	Declaration string `json:"declaration"`
}

// fileLineCache caches file contents (split into lines) to avoid redundant reads.
type fileLineCache map[string][]string

func (c fileLineCache) get(path string) ([]string, error) {
	if lines, ok := c[path]; ok {
		return lines, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		c[path] = nil
		return nil, err
	}
	c[path] = strings.SplitAfter(string(data), "\n")
	return c[path], nil
}

func writeJSON(w interface{ Write([]byte) (int, error) }, v interface{}) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
