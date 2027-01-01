package paperboy

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// wakeTestEvents seeds the ring of the test device around the fixed clock.
func wakeTestEvents(now time.Time) []wakeEvent {
	return []wakeEvent{
		{At: now.Add(-6 * time.Hour), Reason: "timer", SleepMS: 300000, AwakeMS: 8000,
			Page: "eins", Kind: "page", Redraw: true, RefreshS: 300, TimerSource: timerSourceCeiling},
		{At: now.Add(-5*time.Hour - 55*time.Minute), Reason: "timer", SleepMS: 300000, AwakeMS: 8000,
			Page: "eins", Kind: "page", RefreshS: 300, TimerSource: timerSourceCeiling},
		{At: now.Add(-3 * time.Hour), Reason: "button", SleepMS: 10500000, AwakeMS: 10000,
			Page: "zwei", Kind: "page", Redraw: true, RefreshS: 240, TimerSource: timerSourceHint,
			HintSource: "hint/area"},
		// A resync inside the awake phase of the button wake.
		{At: now.Add(-3*time.Hour + time.Second), Reason: "button", SleepMS: 1000,
			Page: "zwei", Kind: "page", RefreshS: 60, TimerSource: timerSourceFloor},
		{At: now.Add(-1 * time.Hour), Reason: "timer", SleepMS: 7199000, AwakeMS: 12000,
			Page: "zwei", Kind: "page", RefreshS: 1200, TimerSource: timerSourceEdge},
		{At: now.Add(-30 * time.Minute), Reason: "expose", SleepMS: 1800000, AwakeMS: 12000,
			Kind: "expose", Redraw: true, RefreshS: 1800, TimerSource: timerSourceCeiling},
		// Outside the 6 h window and must not count.
		{At: now.Add(-25 * time.Hour), Reason: "timer", SleepMS: 300000},
	}
}

func wakeWindowOf(now time.Time, key string) wakeWindow {
	return wakeWindowQuery(url.Values{"range": {key}}, now)
}

// TestWakeViewBuildsTheWindow checks the summary, the bars and the rows of
// the wake timeline (issue #998, issue #1012).
func TestWakeViewBuildsTheWindow(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	seedTestWakeEvents(t, s, "AABBCCDDEE01", wakeTestEvents(*now))

	v := s.wakeView(s.config(), *now, wakeAllSelected(t, s), false, wakeWindowOf(*now, "6h"))
	if !v.HasData {
		t.Fatal("the view has no data")
	}
	if len(v.Chart.Lanes) != 1 || len(v.Chart.Lanes[0].Marks) != 6 {
		t.Fatalf("lanes: %+v", v.Chart.Lanes)
	}
	if len(v.Chart.Ticks) == 0 {
		t.Fatalf("axis: ticks %d", len(v.Chart.Ticks))
	}
	classes := map[string]int{}
	sources := map[string]int{}
	for _, seg := range v.Chart.Lanes[0].Segments {
		fields := strings.Fields(seg.Class)
		classes[fields[0]]++
		for _, f := range fields[1:] {
			sources[f]++
		}
	}
	if classes["awake"] != 5 || classes["sleep"] != 5 {
		t.Fatalf("segments: %+v", classes)
	}
	if sources["src-ceiling"] == 0 || sources["src-floor"] == 0 || sources["src-other"] == 0 {
		t.Fatalf("timer source classes missing: %+v", sources)
	}
	facts := map[string]wakeFact{}
	for _, f := range v.Facts {
		facts[f.Label] = f
	}
	if got := facts["Wakes"].Value; got != "6" {
		t.Fatalf("wakes %q", got)
	}
	if got := facts["Redraws"].Value; got != "3" {
		t.Fatalf("redraws %q", got)
	}
	if got := facts["Median sleep"].Value; got != "1 h 15 min" {
		t.Fatalf("median %q", got)
	}
	if got := facts["Longest sleep"].Value; got != "2 h 55 min" {
		t.Fatalf("longest %q", got)
	}
	if got := facts["Awake"].Value; got != "50 s" {
		t.Fatalf("awake %q", got)
	}
	if len(v.Recent) != 3 || v.Recent[0].Reason != "expose deadline" || v.Recent[1].Reason != "button" || v.Recent[2].Reason != "button" {
		t.Fatalf("recent: %+v", v.Recent)
	}
	if v.Recent[1].Slept != "–" || v.Recent[1].Awake != "–" {
		t.Fatalf("a resync shows a duration: %+v", v.Recent[1])
	}
	if got := v.Recent[2].Slept; got != "2 h 55 min" {
		t.Fatalf("true sleep of the button wake = %q", got)
	}
	if got := v.Recent[2].Timer; got != "4 min · plugin hint · hint/area" {
		t.Fatalf("next timer of the button wake = %q", got)
	}
	var sleepTitles []string
	for _, seg := range v.Chart.Lanes[0].Segments {
		if strings.HasPrefix(seg.Class, "sleep") {
			sleepTitles = append(sleepTitles, seg.Title)
		}
	}
	floorTimer := false
	for _, title := range sleepTitles {
		if strings.Contains(title, "timer 1 min · floor") {
			floorTimer = true
		}
	}
	if !floorTimer {
		t.Fatalf("sleep bars miss the phase's last timer: %+v", sleepTitles)
	}
	marks := map[string]string{}
	for _, mark := range v.Chart.Lanes[0].Marks {
		marks[mark.Title] = mark.Title
	}
	foundHint := false
	for title := range marks {
		if strings.Contains(title, "timer 4 min · plugin hint · hint/area") {
			foundHint = true
		}
	}
	if !foundHint {
		t.Fatalf("no marker names the plugin hint timer: %+v", marks)
	}
}

// TestWakeViewDrawsDurationBars checks the awake, sleep and unknown segments.
func TestWakeViewDrawsDurationBars(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	seedTestWakeEvents(t, s, "AABBCCDDEE01", []wakeEvent{
		{At: now.Add(-50 * time.Minute), Reason: "timer", AwakeMS: 60000, Page: "eins", Kind: "page",
			RefreshS: 600, TimerSource: timerSourceFloor},
		{At: now.Add(-40 * time.Minute), Reason: "timer", SleepMS: 600000, Page: "eins", Kind: "page",
			RefreshS: 600, TimerSource: timerSourceFloor},
	})
	v := s.wakeView(s.config(), *now, wakeAllSelected(t, s), false, wakeWindowOf(*now, "1h"))
	segments := v.Chart.Lanes[0].Segments
	titles := map[string]string{}
	for _, seg := range segments {
		titles[strings.Fields(seg.Class)[0]] = seg.Title
	}
	if !strings.Contains(titles["awake"], "awake 1 min") {
		t.Fatalf("awake title %q", titles["awake"])
	}
	if !strings.Contains(titles["sleep"], "sleep 9 min") || !strings.Contains(titles["sleep"], "timer 10 min · floor") {
		t.Fatalf("sleep title %q", titles["sleep"])
	}
	if !strings.Contains(titles["unknown"], "awake unknown") {
		t.Fatalf("unknown title %q", titles["unknown"])
	}
	if len(v.Recent) != 0 || v.RecentNote == "" {
		t.Fatalf("timer wakes must not fill the notable table: %+v %q", v.Recent, v.RecentNote)
	}
}

// TestWakeViewKeepsOneIconPerBurst checks the collision rule on a button burst.
func TestWakeViewKeepsOneIconPerBurst(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	seedTestWakeEvents(t, s, "AABBCCDDEE01", []wakeEvent{
		{At: now.Add(-50 * time.Minute), Reason: "button", SleepMS: 300000},
		{At: now.Add(-50*time.Minute + 10*time.Second), Reason: "button", SleepMS: 10000},
		{At: now.Add(-50*time.Minute + 20*time.Second), Reason: "button", SleepMS: 10000},
	})
	v := s.wakeView(s.config(), *now, wakeAllSelected(t, s), false, wakeWindowOf(*now, "1h"))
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
	seedTestWakeEvents(t, s, "AABBCCDDEE01", wakeTestEvents(*now))

	selected, filtered := wakeSelection(s.config(), url.Values{"filter": {"1"}, "device": {"test"}})
	v := s.wakeView(s.config(), *now, selected, filtered, wakeWindowOf(*now, "6h"))
	if len(v.Filters) != 1 || !v.Filters[0].Checked {
		t.Fatalf("filters: %+v", v.Filters)
	}
	if len(v.Chart.Lanes) != 1 || v.Chart.Lanes[0].Name != "test" {
		t.Fatalf("lanes: %+v", v.Chart.Lanes)
	}
	for _, link := range append([]wakeRangeLink{}, v.Ranges...) {
		if !strings.Contains(link.URL, "filter=1") || !strings.Contains(link.URL, "device=test") {
			t.Fatalf("range link loses the filter: %s", link.URL)
		}
	}
	if !strings.Contains(v.EarlierURL, "filter=1") || !strings.Contains(v.EarlierURL, "device=test") {
		t.Fatalf("earlier link loses the filter: %s", v.EarlierURL)
	}
	selected, filtered = wakeSelection(s.config(), url.Values{"filter": {"1"}})
	v = s.wakeView(s.config(), *now, selected, filtered, wakeWindowOf(*now, "1h"))
	if v.HasData || len(v.Filters) != 1 || v.Filters[0].Checked {
		t.Fatalf("none selected: %+v", v)
	}
	if !strings.Contains(v.EmptyNote, "No display selected") {
		t.Fatalf("empty note %q", v.EmptyNote)
	}
}

// TestWakeWindowQuery checks the presets, a custom window and the fallback.
func TestWakeWindowQuery(t *testing.T) {
	now := time.Date(2026, time.October, 21, 8, 0, 0, 0, time.UTC)
	if w := wakeWindowQuery(url.Values{}, now); w.Key != "1h" || !w.End.Equal(now) || !w.Start.Equal(now.Add(-time.Hour)) {
		t.Fatalf("default window: %+v", w)
	}
	for _, key := range []string{"5m", "30m", "6h", "24h"} {
		w := wakeWindowQuery(url.Values{"range": {key}}, now)
		if w.Key != key || !w.Start.Equal(now.Add(-w.End.Sub(w.Start))) {
			t.Fatalf("preset %s: %+v", key, w)
		}
	}
	from, to := now.Add(-2*time.Hour).Unix(), now.Add(-time.Hour).Unix()
	w := wakeWindowQuery(url.Values{"from": {strconv.FormatInt(from, 10)}, "to": {strconv.FormatInt(to, 10)}}, now)
	if w.Key != "" || w.Start.Unix() != from || w.End.Unix() != to {
		t.Fatalf("custom window: %+v", w)
	}
	if w := wakeWindowQuery(url.Values{"from": {"bad"}, "to": {"1"}}, now); w.Key != "1h" {
		t.Fatalf("broken custom window did not fall back: %+v", w)
	}
	longFrom := now.Add(-60 * 24 * time.Hour).Unix()
	w = wakeWindowQuery(url.Values{"from": {strconv.FormatInt(longFrom, 10)}, "to": {strconv.FormatInt(now.Unix(), 10)}}, now)
	if span := w.End.Sub(w.Start); span != wakeCustomMax {
		t.Fatalf("long custom window span = %s, want %s", span, wakeCustomMax)
	}
}

// TestWakeTimerText checks the source labels and old events without a timer.
func TestWakeTimerText(t *testing.T) {
	if got := wakeTimerText(wakeEvent{}); got != "" {
		t.Fatalf("old event timer text = %q, want empty", got)
	}
	if got := wakeTimerText(wakeEvent{RefreshS: 300}); got != "5 min" {
		t.Fatalf("value only timer text = %q", got)
	}
	if got := wakeTimerText(wakeEvent{RefreshS: 240, TimerSource: timerSourceHint,
		HintSource: "hint/area"}); got != "4 min · plugin hint · hint/area" {
		t.Fatalf("hint source timer text = %q", got)
	}
	// Old plugin hint rows without a source keep the short label.
	if got := wakeTimerText(wakeEvent{RefreshS: 240, TimerSource: timerSourceHint}); got != "4 min · plugin hint" {
		t.Fatalf("old hint timer text = %q", got)
	}
	for source, want := range map[string]string{
		timerSourceFloor: "floor", timerSourceCeiling: "ceiling",
		timerSourceEdge: "plan edge", timerSourceHint: "plugin hint", timerSourceNotice: "notice",
	} {
		if got := wakeTimerSourceText(source); got != want {
			t.Fatalf("%s label = %q, want %q", source, got, want)
		}
	}
}

// TestWakeViewRangeNavigation checks the earlier, later and now links.
func TestWakeViewRangeNavigation(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	v := s.wakeView(s.config(), *now, wakeAllSelected(t, s), false, wakeWindowOf(*now, "6h"))
	if len(v.Ranges) != 5 {
		t.Fatalf("range presets: %+v", v.Ranges)
	}
	active := 0
	for _, link := range v.Ranges {
		if link.Active {
			active++
		}
	}
	if active != 1 {
		t.Fatalf("active ranges: %+v", v.Ranges)
	}
	if v.CanLater || v.LaterURL != "" {
		t.Fatalf("a window ending now offers a later link: %q", v.LaterURL)
	}
	if v.NowURL != "/ui/system/stats/devices?range=6h" {
		t.Fatalf("now link %q", v.NowURL)
	}
	if !strings.Contains(v.EarlierURL, "from=") || !strings.Contains(v.EarlierURL, "to=") {
		t.Fatalf("earlier link %q", v.EarlierURL)
	}
	past := wakeWindowQuery(url.Values{
		"from": {strconv.FormatInt(now.Add(-12*time.Hour).Unix(), 10)},
		"to":   {strconv.FormatInt(now.Add(-6*time.Hour).Unix(), 10)},
	}, *now)
	v = s.wakeView(s.config(), *now, wakeAllSelected(t, s), false, past)
	if !v.CanLater || !strings.Contains(v.LaterURL, "to=") {
		t.Fatalf("a past window must offer a later link: %q", v.LaterURL)
	}
	if !strings.Contains(v.NowURL, "from=") || !strings.Contains(v.NowURL, "to=") {
		t.Fatalf("custom now link %q", v.NowURL)
	}
}

// TestWakeViewNoData checks the generic hint when history starts late.
func TestWakeViewNoData(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	seedTestWakeEvents(t, s, "AABBCCDDEE01", []wakeEvent{{At: now.Add(-2 * time.Hour), Reason: "timer", AwakeMS: 8000}})
	v := s.wakeView(s.config(), *now, wakeAllSelected(t, s), false, wakeWindowOf(*now, "24h"))
	if !v.HasData || v.Chart.Lanes[0].NoData == nil {
		t.Fatalf("no-data band: %+v", v.Chart.Lanes[0])
	}
	if !strings.Contains(v.Chart.Lanes[0].NoData.Label, "no data before") {
		t.Fatalf("no-data label: %q", v.Chart.Lanes[0].NoData.Label)
	}
	if strings.Contains(v.Chart.Lanes[0].Meta, "ring") {
		t.Fatalf("lane meta still names the ring: %q", v.Chart.Lanes[0].Meta)
	}
	// A ring with older events but none in the last hour names the range.
	v = s.wakeView(s.config(), *now, wakeAllSelected(t, s), false, wakeWindowOf(*now, "1h"))
	if v.HasData || !strings.Contains(v.EmptyNote, "selected range") {
		t.Fatalf("empty note: %q", v.EmptyNote)
	}
}

// TestWakeViewNoDataFromOldestDay checks the no-data band over a custom range
// longer than the store retention and an old row without timer fields.
func TestWakeViewNoDataFromOldestDay(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	old := now.Add(-10 * 24 * time.Hour)
	seedTestWakeEvents(t, s, "AABBCCDDEE01", []wakeEvent{
		{At: old, Reason: "button", SleepMS: 300000, Page: "eins", Kind: "page"},
	})
	from := now.Add(-31 * 24 * time.Hour)
	win := wakeWindowQuery(url.Values{
		"from": {strconv.FormatInt(from.Unix(), 10)},
		"to":   {strconv.FormatInt(now.Unix(), 10)},
	}, *now)
	v := s.wakeView(s.config(), *now, wakeAllSelected(t, s), false, win)
	if !v.HasData || len(v.Chart.Lanes) != 1 || v.Chart.Lanes[0].NoData == nil {
		t.Fatalf("no-data band: %+v", v.Chart.Lanes)
	}
	label := v.Chart.Lanes[0].NoData.Label
	if !strings.Contains(label, "11 Oct 00:00") {
		t.Fatalf("no-data band does not start at the oldest stored day: %q", label)
	}
	for _, mark := range v.Chart.Lanes[0].Marks {
		if strings.Contains(mark.Title, "timer") {
			t.Fatalf("an old row without timer fields shows a timer: %q", mark.Title)
		}
	}
}

// TestWakeTimelinePageRenders checks the route, the shell and the sections.
func TestWakeTimelinePageRenders(t *testing.T) {
	s, now := planServer(t, testPlan)
	planDevice(t, s)
	seedTestWakeEvents(t, s, "AABBCCDDEE01", wakeTestEvents(*now))

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ui/system/stats/devices?range=6h", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("page: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="wake-chart"`, "Last 6 hours", "Latest notable wakes",
		`href="#w-button"`, `href="#w-expose"`, "test", "small",
		"Slept", "Median sleep", `action="/ui/system/stats/devices"`,
		"5 min", "30 min", "6 h", "Now", "Earlier window", "Shift-drag: pan", "Range: reset",
		`data-from-ms=`, `data-now-ms=`, "Next timer", "plugin hint", "4 min · plugin hint · hint/area",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("page misses %q", want)
		}
	}
	for _, gone := range []string{"Sleep before each wake", "What woke the display"} {
		if strings.Contains(body, gone) {
			t.Fatalf("page still has %q", gone)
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
	if !strings.Contains(body, "5 min") || !strings.Contains(body, "24 h") {
		t.Fatalf("empty state loses the range controls: %s", body)
	}
}
