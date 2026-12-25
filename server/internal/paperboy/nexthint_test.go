package paperboy

import (
	"errors"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// nextHintPlugin draws a blank cell and reports a fixed change hint.
type nextHintPlugin struct{ at time.Time }

func (*nextHintPlugin) Describe() plugin.Description {
	return plugin.Description{Title: "Hint",
		Widgets: []plugin.WidgetInfo{{Widget: "area", Kinds: []string{plugin.KindImage}}}}
}

func (*nextHintPlugin) Configure(plugin.Values, *plugin.Request) error { return nil }

func (*nextHintPlugin) Render(*plugin.Request, plugin.WidgetRequest, *image.Paletted) error {
	return nil
}

func (p *nextHintPlugin) NextChange(*plugin.Request, plugin.WidgetRequest) time.Time {
	return p.at
}

func hintServer(t *testing.T, page string) (*Server, *time.Time) {
	t.Helper()
	s, now := planServer(t, `
pages: [eins]
refresh: { default: 30m }
`)
	writePageFile(t, filepath.Join(s.config().Pages, page+".yaml"), "kind: image\nlayout: {widget: hint/area}\n")
	return s, now
}

// TestSyncNextChangeCapsSleep checks that a widget next_change shortens the
// sleep below the plan ceiling and never below the floor (ADR 0265).
func TestSyncNextChangeCapsSleep(t *testing.T) {
	cases := []struct {
		name string
		at   func(now time.Time) time.Time
		want float64
	}{
		{"four minutes ahead", func(now time.Time) time.Time { return now.Add(4 * time.Minute) }, 240},
		{"below the floor", func(now time.Time) time.Time { return now.Add(30 * time.Second) }, 60},
		{"at now", func(now time.Time) time.Time { return now }, 60},
		{"after the ceiling", func(now time.Time) time.Time { return now.Add(2 * time.Hour) }, 1800},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, now := hintServer(t, "eins")
			s.widgets.Builtin["hint"] = &nextHintPlugin{at: tc.at(*now)}
			dev := planDevice(t, s)
			if got := displayPage(t, s, dev)["refresh_s"].(float64); got != tc.want {
				t.Fatalf("refresh_s = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestSyncNextChangeFromConditionValue checks that a plan condition value's
// next_change caps the sleep even when the device shows another page (ADR
// 0265).
func TestSyncNextChangeFromConditionValue(t *testing.T) {
	s, now := planServer(t, `
pages: [eins, {page: alarm, visible: never}]
refresh: { default: 30m }
triggers:
  - when: { value: fake/state, is: [low] }
    page: alarm
`)
	p := withTriggerValue(t, s, "normal")
	p.until = now.Add(3 * time.Minute)
	dev := planDevice(t, s)
	if got := displayPage(t, s, dev)["refresh_s"].(float64); got != 180 {
		t.Fatalf("refresh_s = %v, want 180", got)
	}
	// After the hint the cached value is not reused. A failing plugin then
	// contributes no hint, so the ceiling stays.
	*now = now.Add(30 * time.Minute)
	p.err = errors.New("no data")
	if got := displayPage(t, s, dev)["refresh_s"].(float64); got != 1800 {
		t.Fatalf("failing value refresh_s = %v, want 1800", got)
	}
}

// TestNextChangeUntil covers the hint merge: earliest, zero, and past hints.
func TestNextChangeUntil(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	if _, ok := nextChangeUntil(now); ok {
		t.Fatal("no hints reported ok")
	}
	early, late := now.Add(time.Minute), now.Add(5*time.Minute)
	if d, ok := nextChangeUntil(now, late, time.Time{}, early); !ok || d != time.Minute {
		t.Fatalf("earliest = %v, %v", d, ok)
	}
	if d, ok := nextChangeUntil(now, now.Add(-time.Minute)); !ok || d != 0 {
		t.Fatalf("past hint = %v, %v", d, ok)
	}
}
