package kitchensync

import "errors"

// Error codes for the sync-tag linter.
//
// Codes use Python snake_case by default (the original linter's convention).
// Use ChecksyncCode / PythonCode to translate to the appropriate external form
// when producing JSON output for a specific tool.
const (
	EMALFORMED          = "malformed"                          // generic malformed tag (legacy; prefer the two below)
	EMALFORMEDSTARTTAG  = "malformed_start_tag"               // sync-start line does not parse
	EMALFORMEDENDTAG    = "malformedEndTag"                    // sync-end line does not parse (checksync value retained)
	EMISMATCH           = "mismatch"                          // stored checksum does not match (legacy; prefer the two below)
	EMISMATCH_LOCAL     = "mismatchedChecksumForLocalTarget"  // file-target checksum mismatch
	EMISMATCH_REMOTE    = "mismatchedChecksumForRemoteTarget" // URL-target checksum mismatch
	ENOEND              = "no_end"                            // sync-start with no matching sync-end
	ENOSTART            = "no_start"                          // sync-end with no matching sync-start
	ENOTARGET           = "no_target"                         // target file does not exist or is a directory
	ENOPARTNER          = "no_partner"                        // target file has no reciprocal tag pointing back
	EDUPEND             = "dup_end"                           // multiple sync-end tags for the same label
	ECONSECUTIVE        = "consecutive"                       // stacked sync-start tags not consecutive (legacy alias)
	ESTARTAFTERCONTENT  = "startTagAfterContent"              // sync-start appears after block content
	EDIFFCOMMENT        = "diff_comment_syntax"               // stacked start tags use different comment styles
	EDUPTARGET          = "dup_target"                        // same target referenced twice in one marker
	EEMPTY              = "empty_marker"                      // marker block has no content (and allowEmptyTags=false)
	ESELF               = "self_targeting"                    // marker's target is the file itself
	EDUPMARKER          = "dup_marker"                        // same label used in two separate (non-stacked) blocks
)

// checksyncCodeMap translates kitchensync internal codes to checksync npm codes.
// Codes not present in the map are returned unchanged.
var checksyncCodeMap = map[string]string{
	EMALFORMED:         "malformedStartTag",          // legacy fallback — treat as start-tag malformed
	EMALFORMEDSTARTTAG: "malformedStartTag",
	EMALFORMEDENDTAG:   "malformedEndTag",            // already matches checksync value
	EDIFFCOMMENT:       "differentCommentSyntax",
	EEMPTY:             "emptyMarker",
	ESELF:              "selfTargeting",
	ENOTARGET:          "fileDoesNotExist",
	EDUPTARGET:         "duplicateTarget",
	EDUPMARKER:         "duplicateMarker",
	// ESTARTAFTERCONTENT, EMISMATCH_LOCAL, EMISMATCH_REMOTE already match checksync.
	// ENOEND, ENOSTART, ENOPARTNER, EDUPEND, ECONSECUTIVE are Python-linter-only;
	// checksync has no equivalent so they pass through unchanged.
}

// pythonCodeMap translates kitchensync internal codes to Python-linter codes.
// Codes not present in the map are returned unchanged.
var pythonCodeMap = map[string]string{
	EMALFORMEDSTARTTAG: "malformed", // Python linter uses a single generic code
	EMALFORMEDENDTAG:   "malformed",
	EDIFFCOMMENT:       "diff_comment_syntax",
	EEMPTY:             "empty_marker",
	ESELF:              "self_targeting",
	ENOTARGET:          "no_target",
	EDUPTARGET:         "dup_target",
	EDUPMARKER:         "dup_marker",
	// EMISMATCH_LOCAL / EMISMATCH_REMOTE have no Python equivalent;
	// the Python linter used EMISMATCH ("mismatch") for all checksum errors.
	EMISMATCH_LOCAL:  "mismatch",
	EMISMATCH_REMOTE: "mismatch",
}

// ChecksyncCode returns the checksync-compatible error code string for the
// given kitchensync internal code. If no mapping exists the code is returned
// unchanged (Python-linter-only codes pass through as-is).
func ChecksyncCode(code string) string {
	if mapped, ok := checksyncCodeMap[code]; ok {
		return mapped
	}
	return code
}

// PythonCode returns the Python-sync-linter-compatible error code string for
// the given kitchensync internal code. If no mapping exists the code is
// returned unchanged (checksync-only codes pass through as-is).
func PythonCode(code string) string {
	if mapped, ok := pythonCodeMap[code]; ok {
		return mapped
	}
	return code
}

// Error is the domain error type for kitchensync.
// A leaf error sets Code and Message; a wrapping error sets Op and Err.
// Never set both Code and Err on the same Error.
type Error struct {
	Code    string // machine-readable code; set on leaf errors
	Message string // human-readable description; set on leaf errors
	Op      string // "package.Type.Method"; set on wrapping errors
	Err     error  // nested cause; set on wrapping errors
}

func (e *Error) Error() string {
	if e.Op != "" && e.Err != nil {
		return e.Op + ": " + e.Err.Error()
	}
	if e.Code != "" {
		return e.Code + ": " + e.Message
	}
	return e.Message
}

func (e *Error) Unwrap() error { return e.Err }

// ErrorCode walks the error chain and returns the first Code found.
// Returns "" if no *Error with a Code is found.
func ErrorCode(err error) string {
	var e *Error
	for err != nil {
		if errors.As(err, &e) && e.Code != "" {
			return e.Code
		}
		err = errors.Unwrap(err)
	}
	return ""
}

// ErrorMessage walks the error chain and returns the first Message found.
// Returns "" if no *Error with a Message is found.
func ErrorMessage(err error) string {
	var e *Error
	for err != nil {
		if errors.As(err, &e) && e.Message != "" {
			return e.Message
		}
		err = errors.Unwrap(err)
	}
	return ""
}
