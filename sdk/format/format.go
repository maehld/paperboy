// Package format holds the text helpers that Paperboy and its plugins share,
// so the same content never gets two spellings.
package format

import (
	"strconv"
	"strings"
)

// Number formats v with the given decimals in the request's language. German
// uses a decimal comma, English a decimal point. A value that rounds to zero
// loses its minus sign, so it never prints as -0.
func Number(v float64, decimals int, lang string) string {
	s := strconv.FormatFloat(v, 'f', decimals, 64)
	if strings.HasPrefix(s, "-") && strings.Trim(s[1:], "0.") == "" {
		s = s[1:]
	}
	if lang == "de" {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}
