package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// After the first success, failures keep the events only within stale_after.
func TestPrepareReportsStaleData(t *testing.T) {
	p := &calendarPlugin{
		opts:    options{days: 14, refresh: 15 * time.Minute, staleAfter: 45 * time.Minute, location: berlin, language: "de"},
		loaded:  []event{{Start: "2026-11-05T08:00:00Z", End: "2026-11-05T09:00:00Z", Title: "Termin"}},
		at:      time.Now().Add(-time.Hour),
		loadErr: errors.New("caldav down"),
		ready:   make(chan struct{}),
	}
	close(p.ready)
	req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin",
		Now: time.Date(2026, 11, 5, 10, 0, 0, 0, berlin)}
	if err := p.Prepare(req); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("err = %v, want a stale-data error", err)
	}
	p.at = time.Now().Add(-time.Minute)
	if err := p.Prepare(req); err != nil {
		t.Fatalf("data within stale_after: %v", err)
	}
	// Data that is old only because no display needed the plugin stays usable.
	p.at = time.Now().Add(-time.Hour)
	p.loadErr = nil
	if err := p.Prepare(req); err != nil {
		t.Fatalf("idle data: %v", err)
	}
}
