# Running kitchensync on webapp

kitchensync is a Go reimplementation of `dev/linters/code_syncing_lint.py`. It detects the same sync-tag errors, emits output in the same `file:line: E314 message (linter)` format, and exits with the same codes.

## Build

```sh
cd /Users/steve/Documents/agent-orange/kitchensync
GOWORK=off go build -o /tmp/kitchensync ./cmd/kitchensync/
```

Or install to your PATH:

```sh
GOWORK=off go install ./cmd/kitchensync/
```

## Running as a drop-in replacement for the Python linter

### CI / pre-commit mode — specific files

The Python linter receives changed files via `sys.argv[1:]`. Pass the same files to kitchensync:

```sh
cd /Users/steve/khan/webapp
kitchensync check --root . --allow-empty-tags <file1> <file2> ...
```

Example — lint the same file the Python linter would lint:

```sh
kitchensync check --root /Users/steve/khan/webapp --allow-empty-tags \
    dev/server/503_server.js services/admin/generated/graphql/exec.go
```

### Full-project scan

To scan the whole project the way the Python linter would if run on every file:

```sh
cd /Users/steve/khan/webapp
kitchensync check \
  --root . \
  --allow-empty-tags \
  --no-config \
  --ignore "services/static/node_modules/**;dev/linters/testdata/**;dev/linters/code_syncing_lint.py"
```

**Why those excludes:**

| Pattern | Reason |
|---|---|
| `services/static/node_modules/**` | pnpm dependency tree; gitignored globally but not in project `.gitignore` |
| `dev/linters/testdata/**` | Intentionally malformed fixtures used by the linter's own tests |
| `dev/linters/code_syncing_lint.py` | The Python linter excludes itself via `exclude_substrings=['code_syncing_lint']`; its docstring on line 13 parses as a sync tag |

### Auto-fix stale checksums

To update stale checksums in-place (equivalent to the `perl -pli -e` command the Python linter prints):

```sh
kitchensync check --root . --allow-empty-tags --update <file>
```

Dry-run (show what would be fixed without writing):

```sh
kitchensync check --root . --allow-empty-tags --update --dry-run
```

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | No errors |
| 1 | No files found |
| 2 | Parse errors (malformed tags) |
| 3 | Checksum mismatches or missing partners |
| 5 | I/O error reading a target file |
| 6 | Bad configuration |

## Known pre-existing errors in webapp

Running a full scan currently surfaces real errors that exist in the repo. These are not false positives — the Python linter would report the same errors if given those files:

**Checksum mismatches (real desync):**
- `dev/server/503_server.js:2` — remote target at GitHub/frontend has diverged
- `genproto/go/services/analytics/learning_time.pb.go:228` — remote target at GitHub/frontend has diverged
- Several `services/*/generated/graphql/exec.go` files have remote checksum mismatches

**Missing partner tags (ENOPARTNER):**
- `services/admin/generated/graphql/exec.go` — 19 sync-starts with no reciprocal tag in the target `.go` files
- `services/ai-guide/generated/graphql/exec.go` — multiple missing partner tags
- Several other generated GraphQL `exec.go` files

**Incomplete sync-tag blocks in generated protobuf files (ENOEND/ENOSTART):**
- `genproto/go/services/ai-guide/access_plan_deactivation.pb.go:29,220`
- `genproto/go/services/edu-organizations/edu_org_dataset_version_published.pb.go:27`
- `services/assignments/generated/assignsql/querier.go:48`
- `services/rewards/generated/graphql/exec.go:904`

## Differences from the Python linter

**Detection:** Identical — same lines, same error categories.

**Message wording:** Slightly different phrasing; the error category (mismatch, no partner, no end tag, etc.) and line number match exactly.

**`--allow-empty-tags`:** Required for webapp because some sync blocks intentionally have no body lines between start and end (e.g. `dev/testing/spec.go:9`). The Python linter allows empty blocks unconditionally; kitchensync requires the flag.

**Comment styles:** kitchensync supports `/* sync-start:` (C block comment style) which the Python linter does not. This is additive — it will not produce false positives on webapp files.

**File discovery:** kitchensync skips symlinks, matching the Python linter's `[f for f in files if not os.path.islink(f)]` filter. Generated canonical paths are not used, so symlinked directories that resolve outside the project root are never added.

## Replacing the Python linter invocation in khan-linter

The Python linter is called with changed files via:

```python
lintutil.call_linters({lint_syncing_duplicated_code: r'.*'})
```

To replace it, invoke kitchensync with those same files and compare exit codes:

```sh
kitchensync check --root "$KA_ROOT" --allow-empty-tags "$@"
```

Where `"$@"` receives the changed files from the linter framework.
