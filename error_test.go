package kitchensync_test

import (
	"testing"

	"github.com/StevenACoffman/kitchensync"
)

func assert(t *testing.T, cond bool, msg string) {
	t.Helper()
	if !cond {
		t.Error(msg)
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func equals(t *testing.T, exp, got interface{}) {
	t.Helper()
	if exp != got {
		t.Errorf("want %v, got %v", exp, got)
	}
}

func TestError_Error_leaf(t *testing.T) {
	e := &kitchensync.Error{Code: kitchensync.EMALFORMED, Message: "bad tag"}
	equals(t, "malformed: bad tag", e.Error())
}

func TestError_Error_wrap(t *testing.T) {
	inner := &kitchensync.Error{Code: kitchensync.ENOTARGET, Message: "no file"}
	outer := &kitchensync.Error{Op: "kitchensync.ParseFile", Err: inner}
	equals(t, "kitchensync.ParseFile: no_target: no file", outer.Error())
}

func TestErrorCode_leaf(t *testing.T) {
	e := &kitchensync.Error{Code: kitchensync.EMISMATCH, Message: "checksum wrong"}
	equals(t, kitchensync.EMISMATCH, kitchensync.ErrorCode(e))
}

func TestErrorCode_chain(t *testing.T) {
	leaf := &kitchensync.Error{Code: kitchensync.ENOPARTNER, Message: "missing"}
	wrap := &kitchensync.Error{Op: "kitchensync.Lint", Err: leaf}
	equals(t, kitchensync.ENOPARTNER, kitchensync.ErrorCode(wrap))
}

func TestErrorCode_nil(t *testing.T) {
	equals(t, "", kitchensync.ErrorCode(nil))
}

func TestErrorMessage_leaf(t *testing.T) {
	e := &kitchensync.Error{Code: kitchensync.ENOEND, Message: "no end tag"}
	equals(t, "no end tag", kitchensync.ErrorMessage(e))
}

func TestErrorMessage_chain(t *testing.T) {
	leaf := &kitchensync.Error{Code: kitchensync.ENOEND, Message: "no end tag"}
	wrap := &kitchensync.Error{Op: "kitchensync.ParseFile", Err: leaf}
	equals(t, "no end tag", kitchensync.ErrorMessage(wrap))
}

func TestNewErrorCodes(t *testing.T) {
	equals(t, "diff_comment_syntax", kitchensync.EDIFFCOMMENT)
	equals(t, "dup_target", kitchensync.EDUPTARGET)
	equals(t, "empty_marker", kitchensync.EEMPTY)
	equals(t, "self_targeting", kitchensync.ESELF)
	equals(t, "malformed_start_tag", kitchensync.EMALFORMEDSTARTTAG)
	equals(t, "malformedEndTag", kitchensync.EMALFORMEDENDTAG)
}

func TestChecksyncCode(t *testing.T) {
	cases := []struct{ in, want string }{
		{kitchensync.EMALFORMEDSTARTTAG, "malformedStartTag"},
		{kitchensync.EMALFORMEDENDTAG, "malformedEndTag"},
		{kitchensync.EMALFORMED, "malformedStartTag"},
		{kitchensync.EDIFFCOMMENT, "differentCommentSyntax"},
		{kitchensync.EEMPTY, "emptyMarker"},
		{kitchensync.ESELF, "selfTargeting"},
		{kitchensync.ENOTARGET, "fileDoesNotExist"},
		{kitchensync.EDUPTARGET, "duplicateTarget"},
		{kitchensync.EDUPMARKER, "duplicateMarker"},
		{kitchensync.ESTARTAFTERCONTENT, "startTagAfterContent"},  // passes through unchanged
		{kitchensync.EMISMATCH_LOCAL, "mismatchedChecksumForLocalTarget"}, // passes through unchanged
		{kitchensync.ENOEND, "no_end"},                            // Python-only; passes through unchanged
		{kitchensync.ENOPARTNER, "no_partner"},
	}
	for _, tc := range cases {
		equals(t, tc.want, kitchensync.ChecksyncCode(tc.in))
	}
}

func TestPythonCode(t *testing.T) {
	cases := []struct{ in, want string }{
		{kitchensync.EMALFORMEDSTARTTAG, "malformed"},
		{kitchensync.EMALFORMEDENDTAG, "malformed"},
		{kitchensync.EDIFFCOMMENT, "diff_comment_syntax"},
		{kitchensync.EEMPTY, "empty_marker"},
		{kitchensync.ESELF, "self_targeting"},
		{kitchensync.ENOTARGET, "no_target"},
		{kitchensync.EDUPTARGET, "dup_target"},
		{kitchensync.EDUPMARKER, "dup_marker"},
		{kitchensync.EMISMATCH_LOCAL, "mismatch"},
		{kitchensync.EMISMATCH_REMOTE, "mismatch"},
		{kitchensync.ENOEND, "no_end"},      // already Python-style; passes through unchanged
		{kitchensync.ENOPARTNER, "no_partner"},
	}
	for _, tc := range cases {
		equals(t, tc.want, kitchensync.PythonCode(tc.in))
	}
}
