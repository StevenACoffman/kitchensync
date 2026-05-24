# kitchensync

Go implementation of the sync-tag linter used at Khan Academy. It is compatible with both the Python linter (`dev/linters/code_syncing_lint.py`) and the [checksync](https://www.npmjs.com/package/checksync) npm package, producing identical error detection and the same `file:line: E314 message (sync_tag_lint)` output format.

## What are sync tags?

Sync tags mark blocks of code that must stay identical across multiple files. Each block carries an Adler-32 checksum of the content it points to; the linter verifies the stored checksum matches the current content of the referenced block.

```python
# sync-start:my-label 123456789 path/to/other/file.go
some_value = "must match the partner block"
# sync-end:my-label
```

The partner in `other/file.go` points back:

```go
// sync-start:my-label 987654321 path/to/this/file.py
someValue := "must match the partner block"
// sync-end:my-label
```

When either block changes, the linter reports a mismatch with a `perl` one-liner to update the checksum.

**Supported comment styles:** `#`, `//`, `///` (end-only), `/*`, `{/*`, `{{/*`

**Remote targets:** a target may be a URL (`https://...`). The linter checksums the local block against itself plus the URL path, so it detects when the file moves.

## Install

```sh
go install github.com/StevenACoffman/kitchensync/cmd/kitchensync@latest
```

Or build from source:

```sh
git clone https://github.com/StevenACoffman/kitchensync
cd kitchensync
go build -o kitchensync ./cmd/kitchensync/
```

## Commands

### `check` — checksync-compatible full validation

Validates checksums and optionally rewrites stale tags in place.

```
kitchensync check [flags] [<file> ...]
```

When no files are given, files are discovered under the project root.

| Flag | Description |
|------|-------------|
| `-r, --root` | Project root (default: walk upward to find `.ka_root`) |
| `-u, --update` | Auto-fix stale checksums |
| `-n, --dry-run` | Show what `--update` would change without writing |
| `-j, --json` | Emit JSON output (checksync §7.2 schema) |
| `-a, --allow-empty-tags` | Allow blocks with no body lines |
| `-c, --comments` | Space-separated comment tokens, e.g. `"# //"` |
| `-i, --ignore` | Semicolon-separated glob patterns to exclude |
| `--ignore-files` | Semicolon-separated gitignore-style files (default: `.gitignore`) |
| `-m, --root-marker` | File that marks the project root (default: `.ka_root`) |
| `--config` | Path to `.checksyncrc.json` (default: auto-search upward) |
| `--no-config` | Skip `.checksyncrc.json` discovery |
| `--cwd` | Change working directory before any path resolution |
| `--verbose` | Log discovery and validation progress to stderr |

**Exit codes:**

| Code | Meaning |
|------|---------|
| 0 | No errors |
| 1 | No files found |
| 2 | Parse errors (malformed tags) |
| 3 | Checksum mismatches (and no `--update`) |
| 5 | I/O error reading a target file |
| 6 | Bad configuration |

### `lint` — Python-linter-compatible validation

Validates specific files passed as arguments. Prints errors in the same format as the Python linter and exits 1 if any are found.

```
kitchensync lint [--root <dir>] <file> [<file> ...]
```

The root is auto-detected by walking upward for `.ka_root` unless `--root` is given.

## Configuration: `.checksyncrc.json`

`check` reads `.checksyncrc.json` from the project root (searched upward from cwd):

```json
{
  "comments": ["#", "//"],
  "ignoreFiles": [".gitignore"],
  "includeGlobs": ["**/*.py", "**/*.go", "**/*.js"],
  "excludeGlobs": ["vendor/**", "dist/**"],
  "allowEmptyTags": false,
  "rootMarker": ".ka_root"
}
```

CLI flags override config-file values.

## Usage examples

Lint changed files (typical CI usage):

```sh
kitchensync lint --root /path/to/project file1.go file2.py
```

Scan an entire project:

```sh
kitchensync check --root /path/to/project
```

Show stale checksums without fixing:

```sh
kitchensync check --root . --dry-run
```

Fix all stale checksums in place:

```sh
kitchensync check --root . --update
```

Emit JSON for editor integration:

```sh
kitchensync check --root . --json
```

## Library API

The root package exposes the core functions for embedding in other tools:

```go
import "github.com/StevenACoffman/kitchensync"

// ParseFile reads a single file and returns its sync tags and any lint errors.
tags, lintErrs, err := kitchensync.ParseFile(absPath, projectRoot, kitchensync.DefaultParseConfig())

// Lint validates a set of files against each other.
lintErrs, err := kitchensync.Lint(files, projectRoot)

// Check validates and optionally fixes a set of files.
result, err := kitchensync.Check(files, projectRoot, kitchensync.DefaultCheckConfig())
```

`ParseConfig` and `CheckConfig` give fine-grained control over comment styles, empty-tag handling, target-existence checking, auto-fix, and dry-run behaviour.

## Differences from the Python linter

| Behavior | Python linter | kitchensync |
|----------|--------------|-------------|
| File discovery | Receives files via `sys.argv` | Discovers under root or accepts explicit paths |
| Comment styles | `#`, `//` | Adds `/*`, `{/*`, `{{/*` (no false positives on existing repos) |
| Empty blocks | Always allowed | Requires `--allow-empty-tags` |
| Symlinks | Skipped | Skipped |
| Auto-fix | Prints `perl` command | Rewrites in place with `--update` |
| JSON output | No | Yes (`--json`) |
| Exit codes | 0 / 1 | 0 / 1 / 2 / 3 / 5 / 6 (checksync-compatible) |

Error detection is identical — same lines, same categories.

## Error codes

| Code | Constant | Meaning |
|------|----------|---------|
| `malformed_start_tag` | `EMALFORMEDSTARTTAG` | sync-start line does not parse |
| `malformedEndTag` | `EMALFORMEDENDTAG` | sync-end line does not parse |
| `no_end` | `ENOEND` | sync-start with no matching sync-end |
| `no_start` | `ENOSTART` | sync-end with no matching sync-start |
| `no_target` | `ENOTARGET` | target file does not exist or is a directory |
| `no_partner` | `ENOPARTNER` | target file has no reciprocal tag pointing back |
| `mismatchedChecksumForLocalTarget` | `EMISMATCH_LOCAL` | checksum mismatch for a local target |
| `mismatchedChecksumForRemoteTarget` | `EMISMATCH_REMOTE` | checksum mismatch for a URL target |
| `empty_marker` | `EEMPTY` | block has no content |
| `self_targeting` | `ESELF` | tag targets the file it is in |
| `diff_comment_syntax` | `EDIFFCOMMENT` | stacked starts use different comment styles |
| `dup_target` | `EDUPTARGET` | same target referenced twice in one marker |
| `dup_marker` | `EDUPMARKER` | same label used in two separate blocks |
| `startTagAfterContent` | `ESTARTAFTERCONTENT` | stacked starts are not on consecutive lines |

`ChecksyncCode(code)` and `PythonCode(code)` translate between internal codes and the checksync / Python linter namespaces for JSON output.
