package namekey

import (
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
	"strings"
)

// Normalize returns the common search key while preserving display names elsewhere.
func Normalize(value string) string {
	value = cases.Fold().String(norm.NFKC.String(value))
	value = strings.ReplaceAll(value, "ё", "е")
	return strings.Join(strings.Fields(value), " ")
}
