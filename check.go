package kitchensync

// CheckResult summarises the outcome of a Check run.
type CheckResult struct {
	Errors   []*LintError // parse and consistency errors
	Fixed    []string     // absolute paths that were rewritten (empty when dryRun)
	Changed  int          // number of files that needed updating (including dryRun)
	IOErrors []error      // Stage 2 I/O failures (target file exists but unreadable); shell maps these to exit 5
}

// Check validates sync-tag consistency for the given files using cfg, and
// optionally rewrites stale checksums in-place.
//
// files must be absolute paths. root is the project root for relative-path
// computation in error messages. cfg controls comment-style recognition,
// auto-fix, and dry-run behaviour.
func Check(files []string, root string, cfg CheckConfig) (CheckResult, error) {
	parseCfg := ParseConfigFrom(cfg)
	fileTagMaps, parseErrs, ioErrs := parseStages(files, root, parseCfg)

	// Stage 3 — collect consistency (mismatch) errors.
	seen := map[*Tag]struct{}{}
	var mismatchErrs []*LintError
	for _, f := range files {
		tagMap := fileTagMaps[f]
		for _, tagList := range tagMap {
			for _, tag := range tagList {
				if tag.IsRemote() {
					if tag.StoredChecksum != tag.ChecksumSelf {
						if _, already := seen[tag]; !already {
							seen[tag] = struct{}{}
							mismatchErrs = append(mismatchErrs, urlMismatchError(tag, root))
						}
					}
					continue
				}
				partner, partnerErr := findPartner(tag, root, fileTagMaps[tag.TargetPath])
				if partnerErr != nil {
					mismatchErrs = append(mismatchErrs, partnerErr)
					continue
				}
				if tag.StoredChecksum != partner.ChecksumContent {
					if _, already := seen[tag]; !already {
						seen[tag] = struct{}{}
						mismatchErrs = append(mismatchErrs, fileMismatchError(tag, root, partner.ChecksumContent))
					}
				}
				if partner.StoredChecksum != tag.ChecksumContent {
					if _, already := seen[partner]; !already {
						seen[partner] = struct{}{}
						mismatchErrs = append(mismatchErrs, fileMismatchError(partner, root, tag.ChecksumContent))
					}
				}
			}
		}
	}

	if !cfg.AutoFix {
		all := append(parseErrs, mismatchErrs...)
		return CheckResult{Errors: all, IOErrors: ioErrs}, nil
	}

	// Auto-fix: compute fix plans and apply them. On success, mismatch errors
	// are resolved so we only return structural (parse) errors.
	plans := PlanFixes(fileTagMaps, files, root)
	var result CheckResult
	result.Changed = len(plans)
	result.Errors = parseErrs
	result.IOErrors = ioErrs
	for _, plan := range plans {
		if err := ApplyFix(plan, cfg.DryRun); err != nil {
			return result, err
		}
		if !cfg.DryRun {
			result.Fixed = append(result.Fixed, plan.Path)
		}
	}
	return result, nil
}

// parseStages runs Stage 1 (parse input files) and Stage 2 (parse target files)
// and returns the combined fileTagMaps, any parse-time lint errors, and any
// Stage 2 I/O errors (target file exists but could not be read).
// Both Lint and Check call this to avoid duplicating the two-stage load.
func parseStages(files []string, root string, cfg ParseConfig) (map[string]map[string][]*Tag, []*LintError, []error) {
	fileTagMaps := map[string]map[string][]*Tag{}
	var lintErrs []*LintError
	var ioErrs []error
	targetPaths := map[string]struct{}{}

	// Stage 1 — parse input files.
	for _, f := range files {
		tagMap, parseErrs, ioErr := ParseFile(f, root, cfg)
		if ioErr != nil {
			lintErrs = append(lintErrs, &LintError{
				File:    f,
				Line:    0,
				Message: ioErr.Error(),
			})
			fileTagMaps[f] = nil
			continue
		}
		fileTagMaps[f] = tagMap
		lintErrs = append(lintErrs, parseErrs...)
		for _, tagList := range tagMap {
			for _, t := range tagList {
				if !t.IsRemote() {
					targetPaths[t.TargetPath] = struct{}{}
				}
			}
		}
	}

	// Stage 2 — load target files (not linted; I/O errors are surfaced to the caller).
	for target := range targetPaths {
		if _, loaded := fileTagMaps[target]; loaded {
			continue
		}
		tagMap, _, ioErr := ParseFile(target, root, cfg)
		if ioErr != nil {
			ioErrs = append(ioErrs, ioErr)
			fileTagMaps[target] = nil
		} else {
			fileTagMaps[target] = tagMap
		}
	}

	return fileTagMaps, lintErrs, ioErrs
}
