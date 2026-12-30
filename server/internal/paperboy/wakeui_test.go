package paperboy

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// wakeTestEvents seeds the ring of the test device around the fixed clock.
func wakeTestEvents(now time.Time) []wakeEvent {
	page := func(name string) (string, string) { return name, "page" }
	firstPage, firstKind := page("eins")
	secondPage, secondKind := page("zwei")
	return []wakeEvent{
		{At: now.Add(-6 * time.Hour), Reason: "timer", SleepMS: 300000, AwakeMS: 8000,
			Page: firstPage, Kind: firstKind, Redraw: true},
		{At: now.Add(-5*time.Hour - 55*time.Minute), Reason: "timer", SleepMS: 300000, AwakeMS: 8000,
			Page: firstPage, Kind: firstKind},
		{At: now.Add(-3 * time.Hour), Reason: "button", Page: secondPage, Kind: secondKind, Redraw: true},
		{At: now.Add(-1 * time.Hour), Reason: "timer", SleepMS: 7200000, AwakeMS: 8000,
			Page: secondPage, Kind: secondKind},
		{At: now.Add(-30 * time.Minute), Reason: "expose", SleepMS: 1800000, AwakeMS: 12000,
			Kind: "expose", Redraw: true},
		// Outside the window and must not count.
		{At: now.Add(-25 * time.Hour), Reason: "timer", SleepMS: 300000},
	}
}

// TestWakeViewBuildsTheWindow checks the filter, the summary and the rows of
// the wake timeline (issue #998).
func TestWakeViewBuildsTheWindow(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	st := s.state["AABBCCDDEE01"]
	st.WakeEvents = wakeTestEvents(*now)

	v := s.wakeView(s.config(), *now, wakeAllSelected(t, s), false)
	if !v.HasData {
		t.Fatal("the view has no data")
	}
	if len(v.Chart.Lanes) != 1 || len(v.Chart.Lanes[0].Marks) != 5 {
		t.Fatalf("lanes: %+v", v.Chart.Lanes)
	}
	if len(v.Chart.Hours) == 0 || len(v.Chart.Nights) == 0 {
		t.Fatalf("axis: hours %d nights %d", len(v.Chart.Hours), len(v.Chart.Nights))
	}
	facts := map[string]wakeFact{}
	for _, f := range v.Facts {
		facts[f.Label] = f
	}
	if got := facts["Wakes"].Value; got != "5" {
		t.Fatalf("wakes %q", got)
	}
	if got := facts["Redraws"].Value; got != "3" {
		t.Fatalf("redraws %q", got)
	}
	if got := facts["Median sleep"].Value; got != "18 min" {
		t.Fatalf("median %q", got)
	}
	if got := facts["Longest sleep"].Value; got != "2 h" {
		t.Fatalf("longest %q", got)
	}
	if got := facts["Awake"].Value; got != "36 s" {
		t.Fatalf("awake %q", got)
	}
	if v.Chart.Lanes[0].Gap == nil || !strings.Contains(v.Chart.Lanes[0].Gap.Label, "2 h") {
		t.Fatalf("gap: %+v", v.Chart.Lanes[0].Gap)
	}
	if len(v.Reasons) != 1 || len(v.Reasons[0].Chips) != 3 {
		t.Fatalf("reason chips: %+v", v.Reasons)
	}
	counts := map[string]string{}
	for _, chip := range v.Reasons[0].Chips {
		counts[chip.Label] = chip.Count
	}
	if counts["timer"] != "3" || counts["button"] != "1" || counts["expose deadline"] != "1" {
		t.Fatalf("chips: %+v", counts)
	}
	if len(v.Recent) != 2 || v.Recent[0].Reason != "expose deadline" || v.Recent[1].Reason != "button" {
		t.Fatalf("recent: %+v", v.Recent)
	}
	if v.Recent[1].Slept != "–" {
		t.Fatalf("a resync shows a sleep: %+v", v.Recent[1])
	}
}

// TestWakeViewKeepsOneIconPerBurst checks the collision rule on a button burst.
func TestWakeViewKeepsOneIconPerBurst(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	st := s.state["AABBCCDDEE01"]
	st.WakeEvents = []wakeEvent{
		{At: now.Add(-1 * time.Hour), Reason: "button", SleepMS: 300000},
		{At: now.Add(-59 * time.Minute), Reason: "button", SleepMS: 60000},
		{At: now.Add(-58 * time.Minute), Reason: "button", SleepMS: 60000},
	}
	v := s.wakeView(s.config(), *now, wakeAllSelected(t, s), false)
	icons := 0
	for _, mark := range v.Chart.Lanes[0].Marks {
		if mark.Icon != "" {
			icons++
		}
	}
	if icons != 1 {
		t.Fatalf("%d icons on a burst of three, want 1", icons)
	}
}

// wakeAllSelected is the default selection of the test server.
func wakeAllSelected(t *testing.T, s *Server) map[string]bool {
	t.Helper()
	selected, filtered := wakeSelection(s.config(), url.Values{})
	if filtered {
		t.Fatal("the empty query is filtered")
	}
	return selected
}

// TestWakeSelection checks the checkboxes and the All and None links.
func TestWakeSelection(t *testing.T) {
	s, _ := planServer(t, testPlan)
	planDevice(t, s)
	cfg := s.config()
	selected, filtered := wakeSelection(cfg, url.Values{})
	if filtered || !selected["test"] || len(selected) != 1 {
		t.Fatalf("default: %+v filtered %v", selected, filtered)
	}
	selected, filtered = wakeSelection(cfg, url.Values{"filter": {"1"}, "device": {"test"}})
	if !filtered || !selected["test"] || len(selected) != 1 {
		t.Fatalf("one display: %+v filtered %v", selected, filtered)
	}
	selected, filtered = wakeSelection(cfg, url.Values{"filter": {"1"}})
	if !filtered || len(selected) != 0 {
		t.Fatalf("none: %+v filtered %v", selected, filtered)
	}
	selected, _ = wakeSelection(cfg, url.Values{"filter": {"1"}, "device": {"gone"}})
	if len(selected) != 0 {
		t.Fatalf("an unknown display was selected: %+v", selected)
	}
}

// TestWakeViewFiltersOneDisplay checks the view of one selected display and
// the empty state without a selection.
func TestWakeViewFiltersOneDisplay(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	st := s.state["AABBCCDDEE01"]
	st.WakeEvents = wakeTestEvents(*now)

	selected, filtered := wakeSelection(s.config(), url.Values{"filter": {"1"}, "device": {"test"}})
	v := s.wakeView(s.config(), *now, selected, filtered)
	if len(v.Filters) != 1 || !v.Filters[0].Checked {
		t.Fatalf("filters: %+v", v.Filters)
	}
	if len(v.Chart.Lanes) != 1 || v.Chart.Lanes[0].Name != "test" {
		t.Fatalf("lanes: %+v", v.Chart.Lanes)
	}
	selected, filtered = wakeSelection(s.config(), url.Values{"filter": {"1"}})
	v = s.wakeView(s.config(), *now, selected, filtered)
	if v.HasData || len(v.Filters) != 1 || v.Filters[0].Checked {
		t.Fatalf("none selected: %+v", v)
	}
	if !strings.Contains(v.EmptyNote, "No display selected") {
		t.Fatalf("empty note %q", v.EmptyNote)
	}
}

// TestWakeTimelinePageRenders checks the route, the shell and the sections.
func TestWakeTimelinePageRenders(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	st := s.state["AABBCCDDEE01"]
	st.WakeEvents = wakeTestEvents(*now)

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ui/system/stats/devices", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("page: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="wake-chart"`, "Last 24 hours",
		"What woke the display", "Latest notable wakes",
		`href="#w-button"`, `href="#w-expose"`, "test", "small",
		"Slept", "Median sleep",
		`action="/ui/system/stats/devices"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("page misses %q", want)
		}
	}
}

// TestWakeTimelinePageEmpty checks the empty state without events.
func TestWakeTimelinePageEmpty(t *testing.T) {
	s, _ := planServer(t, testPlan)
	planDevice(t, s)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ui/system/stats/devices", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("page: %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "No wakes recorded") || strings.Contains(body, `id="wake-chart"`) {
		t.Fatalf("empty state: %s", body)
	}
}
