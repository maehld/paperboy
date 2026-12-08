// Package format holds small text helpers that Paperboy and its built-in
// plugin share, so the same content never gets two spellings.
package format

import (
	"fmt"
	"strings"
	"time"
)

// FirstLine returns s up to its first line break.
func FirstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// Runtime compacts a duration into "about 6 h" or "about 3 d". German reads
// "ca. 6 Stunden" or "ca. 3 Tage"; zero and negative answer nothing.
func Runtime(d time.Duration, lang string) string {
	switch {
	case d <= 0:
		return ""
	case d < 48*time.Hour:
		hours := int(d.Round(time.Hour) / time.Hour)
		if hours < 1 {
			hours = 1
		}
		if lang == "en" {
			return fmt.Sprintf("about %d h", hours)
		}
		return fmt.Sprintf("ca. %d Stunden", hours)
	}
	days := int(d.Round(24*time.Hour) / (24 * time.Hour))
	if lang == "en" {
		return fmt.Sprintf("about %d d", days)
	}
	return fmt.Sprintf("ca. %d Tage", days)
}
