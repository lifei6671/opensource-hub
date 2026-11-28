package search

import (
	"strings"
	"unicode"
)

// Match treats query tokens as literals; user input cannot become FTS operators.
func Match(tokens string) string {
	parts := []string{}
	for _, s := range strings.Fields(tokens) {
		if strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) < 0 {
			continue
		}
		parts = append(parts, `"`+strings.ReplaceAll(s, `"`, `""`)+`"`)
	}
	return strings.Join(parts, " OR ")
}
