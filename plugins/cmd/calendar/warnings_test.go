package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A malformed event makes the load return a warning, and the warning is logged
// once per change instead of on every refresh.
func TestLoadWarnsForSkippedEvent(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bad.ics")
	data := ics(vevent(
		"UID:bad",
		"DTSTART:20261105T100000Z",
		"RRULE:FREQ=HOURLY",
		"SUMMARY:Hourly",
	))
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &calendarPlugin{opts: options{
		icsFiles: []icsSource{{Name: "Bad", File: file}},
		days:     2, maxEvents: 10, language: "en", location: berlin,
	}}
	_, warnings, err := p.load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "unsupported FREQ HOURLY") {
		t.Fatalf("warnings = %q", warnings)
	}
	var out bytes.Buffer
	last := ""
	logCalendarWarnings(&last, warnings, &out)
	logCalendarWarnings(&last, warnings, &out)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "calendar: ") || !strings.Contains(lines[0], "unsupported FREQ HOURLY") {
		t.Fatalf("logged %q", out.String())
	}
}
