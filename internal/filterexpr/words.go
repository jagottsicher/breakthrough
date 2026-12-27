package filterexpr

import (
	"regexp"
	"strings"
)

// andSplitter matches a standalone "and" (word-bounded, so "android"
// is never split on it), case-insensitively — the one connector both
// ParseSize (chaining clauses into a range) and ParseMtime ("between X
// and Y") share.
var andSplitter = regexp.MustCompile(`(?i)\band\b`)

// splitOnAnd splits s on every standalone occurrence of "and",
// trimming whitespace from each resulting piece.
func splitOnAnd(s string) []string {
	parts := andSplitter.Split(s, -1)
	// Empty parts stay in: a dangling "and" is a mistake for the caller to
	// report, not something to quietly ignore.
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
	}
	return parts
}
