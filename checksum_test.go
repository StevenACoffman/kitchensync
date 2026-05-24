package kitchensync_test

import (
	"testing"

	"github.com/StevenACoffman/kitchensync"
)

func TestContentChecksum_knownValue(t *testing.T) {
	lines := []string{"\n", "\n", "a test\n", "more test\n", "\n"}
	got := kitchensync.ContentChecksumForTest(lines, []int{1, 2, 3, 4, 5}, "")
	equals(t, "1043727889", got)
}

func TestContentChecksum_withFilepath(t *testing.T) {
	lines := []string{"\n", "\n", "a test\n", "more test\n", "\n"}
	got := kitchensync.ContentChecksumForTest(lines, []int{1, 2, 3, 4, 5}, "test/filepath")
	equals(t, "1315566771", got)
}

func TestContentChecksum_emptyLineNums(t *testing.T) {
	lines := []string{"anything\n"}
	// Only the "\n" salt — result must be deterministic and non-zero.
	got := kitchensync.ContentChecksumForTest(lines, nil, "")
	assert(t, got != "", "expected non-empty checksum for empty lineNums")
	assert(t, got != "0", "expected non-zero checksum for empty lineNums")
}
