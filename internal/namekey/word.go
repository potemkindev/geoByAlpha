package namekey

import (
	"strings"
	"unicode"
)

// WordKey turns dash boundaries in a normalized name into space boundaries.
func WordKey(normalized string) string {
	mapped := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Pd, r) {
			return ' '
		}
		return r
	}, normalized)
	if mapped == normalized {
		return normalized
	}
	return strings.Join(strings.Fields(mapped), " ")
}
