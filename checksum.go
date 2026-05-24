package kitchensync

import (
	"hash/adler32"
	"strconv"
	"strings"
)

// contentChecksum computes the Adler-32 checksum used by the Python sync-tag linter.
//
// lines is the full file split with splitlines(True) semantics (preserves terminators).
// lineNums is a list of 1-based line numbers to include.
// relPath, when non-empty, is appended after the content (produces a self-checksum).
//
// The algorithm prepends a "\n" salt for Python 2 backward compatibility,
// then interprets the uint32 result as int32 and strips any minus sign.
func contentChecksum(lines []string, lineNums []int, relPath string) string {
	parts := make([]string, 0, 1+len(lineNums)+1)
	parts = append(parts, "\n")
	for _, n := range lineNums {
		parts = append(parts, lines[n-1])
	}
	if relPath != "" {
		parts = append(parts, relPath)
	}
	h := adler32.Checksum([]byte(strings.Join(parts, "")))
	s := int32(h)
	if s < 0 {
		s = -s
	}
	return strconv.Itoa(int(s))
}
