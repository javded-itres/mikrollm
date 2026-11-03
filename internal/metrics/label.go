package metrics

import (
	"strings"
	"unicode/utf8"
)

func clipLabel(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == '"' || r == '\\' {
			return -1
		}
		return r
	}, s)
	if s == "" {
		return "-"
	}
	if utf8.RuneCountInString(s) > 120 {
		i := 0
		for n := 0; n < 120; n++ {
			_, w := utf8.DecodeRuneInString(s[i:])
			i += w
		}
		s = s[:i]
	}
	return s
}
