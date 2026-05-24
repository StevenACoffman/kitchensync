// Package lint implements the "lint" CLI command.
package lint

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/peterbourgon/ff/v4"

	"github.com/StevenACoffman/kitchensync"
	"github.com/StevenACoffman/kitchensync/cmd/root"
)

// Config holds the configuration for the lint command.
type Config struct {
	*root.Config
	rootPath string
	Flags    *ff.FlagSet
	Command  *ff.Command
}

// New creates and registers the lint command with the given parent config.
func New(parent *root.Config) *Config {
	var cfg Config
	cfg.Config = parent
	cfg.Flags = ff.NewFlagSet("lint").SetParent(parent.Flags)
	cfg.Flags.StringVar(&cfg.rootPath, 'r', "root", "", "project root (default: auto-detected via .ka_root)")
	cfg.Command = &ff.Command{
		Name:      "lint",
		Usage:     "kitchensync lint [--root <dir>] <file> [<file> ...]",
		ShortHelp: "validate sync-tag consistency across files",
		LongHelp: `Lint validates that sync-start/sync-end tag blocks are consistent.

Each file's stored checksums are verified against the computed content of
the blocks they reference. Errors are printed in the standard linter format:

  <relpath>:<line>: E314 <message> (sync_tag_lint)

Exit status 1 if any errors are found; 0 otherwise.`,
		Flags: cfg.Flags,
		Exec:  cfg.exec,
	}
	parent.Command.Subcommands = append(parent.Command.Subcommands, cfg.Command)
	return &cfg
}

func (cfg *Config) exec(_ context.Context, args []string) error {
	projectRoot, err := cfg.resolveRoot()
	if err != nil {
		return fmt.Errorf("lint: %w", err)
	}

	files := make([]string, 0, len(args))
	for _, a := range args {
		abs, err := filepath.Abs(a)
		if err != nil {
			return fmt.Errorf("lint: %w", err)
		}
		files = append(files, abs)
	}

	lintErrs := kitchensync.Lint(files, projectRoot)
	for _, e := range lintErrs {
		_, _ = fmt.Fprintln(cfg.Stderr, e.Format(projectRoot))
	}
	if len(lintErrs) > 0 {
		return root.ExitError(1)
	}
	return nil
}

// resolveRoot returns the project root: the explicit --root flag value if set,
// or the nearest ancestor directory containing a .ka_root file.
func (cfg *Config) resolveRoot() (string, error) {
	if cfg.rootPath != "" {
		abs, err := filepath.Abs(cfg.rootPath)
		if err != nil {
			return "", err
		}
		return abs, nil
	}
	return findKARoot()
}

// findKARoot walks upward from the working directory looking for .ka_root.
func findKARoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".ka_root")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("could not find .ka_root in any ancestor of %s; use --root to specify", dir)
		}
		dir = parent
	}
}
