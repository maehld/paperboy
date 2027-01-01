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
		name   string
		at     func(now time.Time) time.Time
		want   float64
		source string
		hint   string
	}{
		{"four minutes ahead", func(now time.Time) time.Time { return now.Add(4 * time.Minute) }, 240, timerSourceHint, "hint/area"},
		{"below the floor", func(now time.Time) time.Time { return now.Add(30 * time.Second) }, 60, timerSourceFloor, ""},
		{"at now", func(now time.Time) time.Time { return now }, 60, timerSourceFloor, ""},
		{"after the ceiling", func(now time.Time) time.Time { return now.Add(2 * time.Hour) }, 1800, timerSourceCeiling, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, now := hintServer(t, "eins")
			s.widgets.Builtin["hint"] = &nextHintPlugin{at: tc.at(*now)}
			dev := planDevice(t, s)
			if got := displayPage(t, s, dev)["refresh_s"].(float64); got != tc.want {
				t.Fatalf("refresh_s = %v, want %v", got, tc.want)
			}
			event := latestWakeEvent(t, s)
			if event.RefreshS != int(tc.want) || event.TimerSource != tc.source || event.HintSource != tc.hint {
				t.Fatalf("event timer = %d s %q hint %q, want %v %q hint %q",
					event.RefreshS, event.TimerSource, event.HintSource, tc.want, tc.source, tc.hint)
			}
		})
	}
}

// TestWakeEventTimerSources checks the ceiling, plan edge and alignment
// values that the wake ring keeps with their source.
func TestWakeEventTimerSources(t *testing.T) {
	s, now := planServer(t, testPlan)
	*now = time.Date(2026, time.October, 21, 8, 3, 20, 0, time.UTC)
	dev := planDevice(t, s)
	if got := displayPage(t, s, dev)["refresh_s"].(float64); got != 100 {
		t.Fatalf("aligned ceiling refresh_s = %v, want 100", got)
	}
	event := latestWakeEvent(t, s)
	if event.RefreshS != 100 || event.TimerSource != timerSourceCeiling {
		t.Fatalf("ceiling event timer = %d s %q, want 100 s ceiling", event.RefreshS, event.TimerSource)
	}

	// The refresh window ends two minutes later, above the one-minute floor.
	*now = time.Date(2026, time.October, 21, 18, 58, 0, 0, time.UTC)
	if got := displayPage(t, s, dev)["refresh_s"].(float64); got != 120 {
		t.Fatalf("plan edge refresh_s = %v, want 120", got)
	}
	event = latestWakeEvent(t, s)
	if event.RefreshS != 120 || event.TimerSource != timerSourceEdge {
		t.Fatalf("edge event timer = %d s %q, want 120 s edge", event.RefreshS, event.TimerSource)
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
	event := latestWakeEvent(t, s)
	if event.TimerSource != timerSourceHint || event.HintSource != "fake/state" {
		t.Fatalf("condition hint = %q %q, want plugin_hint fake/state", event.TimerSource, event.HintSource)
	}
	// After the hint the cached value is not reused. A failing plugin then
	// contributes no hint, so the ceiling stays.
	*now = now.Add(30 * time.Minute)
	p.err = errors.New("no data")
	if got := displayPage(t, s, dev)["refresh_s"].(float64); got != 1800 {
		t.Fatalf("failing value refresh_s = %v, want 1800", got)
	}
	event = latestWakeEvent(t, s)
	if event.TimerSource != timerSourceCeiling || event.HintSource != "" {
		t.Fatalf("failing condition source = %q %q, want ceiling and none", event.TimerSource, event.HintSource)
	}
}

// TestNextChangeUntil covers the hint merge: earliest, source, zero, ties and
// past hints.
func TestNextChangeUntil(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	if _, _, ok := nextHintUntil(now); ok {
		t.Fatal("no hints reported ok")
	}
	early, late := now.Add(time.Minute), now.Add(5*time.Minute)
	hints := []changeHint{
		{at: late, source: "late/one"},
		{},
		{at: early, source: "early/two"},
	}
	if d, source, ok := nextHintUntil(now, hints...); !ok || d != time.Minute || source != "early/two" {
		t.Fatalf("earliest = %v %q, %v", d, source, ok)
	}
	// On a tie the first hint wins.
	tie := []changeHint{
		{at: early, source: "first/one"},
		{at: early, source: "second/two"},
	}
	if _, source, ok := nextHintUntil(now, tie...); !ok || source != "first/one" {
		t.Fatalf("tie source = %q, %v", source, ok)
	}
	if d, source, ok := nextHintUntil(now, changeHint{at: now.Add(-time.Minute), source: "past/one"}); !ok || d != 0 || source != "past/one" {
		t.Fatalf("past hint = %v %q, %v", d, source, ok)
	}
}

// TestWakeEventTimerSourceNotice checks the timer source of a notice page.
func TestWakeEventTimerSourceNotice(t *testing.T) {
	s, _ := planServer(t, "pages: [textseite]\nrefresh: { default: 30m }\n")
	dev := planDevice(t, s)
	if got := displayPage(t, s, dev)["refresh_s"].(float64); got != 900 {
		t.Fatalf("notice refresh_s = %v, want 900", got)
	}
	event := latestWakeEvent(t, s)
	if event.RefreshS != 900 || event.TimerSource != timerSourceNotice {
		t.Fatalf("notice event timer = %d s %q, want 900 s notice", event.RefreshS, event.TimerSource)
	}
}
