package paperboy

import (
	_ "embed"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/template"
	"time"
)

// The wake timeline shows the wake stream of every display over a selectable
// range (issue #998, issue #1012). The server builds every coordinate and text,
// so the template only places them.

//go:embed ui/wake.html
var wakeTemplate string

var wakeTmpl = pageTemplate("wake", wakeTemplate, template.FuncMap{
	"f1": func(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) },
})

const (
	wakeChartWidth      = 1080.0
	wakeChartLeft       = 178.0
	wakeChartRight      = 1064.0
	wakeLaneHeight      = 78.0
	wakeLaneTop         = 18.0
	wakeLaneBaseOffset  = 52.0
	wakeAwakeHeight     = 12.0
	wakeSleepHeight     = 8.0
	wakeUnknownHeight   = 8.0
	wakeIconGap         = 15.0
	wakeTimelineDefault = time.Hour
	// wakeTimelineMax is the longest range the wake page offers as a preset. A
	// custom window is capped at wakeCustomMax so a shared link stays bounded.
	wakeTimelineMax = 24 * time.Hour
	wakeCustomMax   = 31 * 24 * time.Hour
)

type wakeRangePreset struct {
	Key   string
	Label string
	Span  time.Duration
	Title string
}

var wakeRangePresets = []wakeRangePreset{
	{Key: "5m", Label: "5 min", Span: 5 * time.Minute, Title: "Last 5 minutes"},
	{Key: "30m", Label: "30 min", Span: 30 * time.Minute, Title: "Last 30 minutes"},
	{Key: "1h", Label: "1 h", Span: time.Hour, Title: "Last hour"},
	{Key: "6h", Label: "6 h", Span: 6 * time.Hour, Title: "Last 6 hours"},
	{Key: "24h", Label: "24 h", Span: 24 * time.Hour, Title: "Last 24 hours"},
}

// wakeWindow is the visible time range of the page. Key is a preset key or
// empty for an explicit custom range.
type wakeWindow struct {
	Start, End time.Time
	Key        string
}

// wakeLaneData is one display with its stored stream and derived phases.
type wakeLaneData struct {
	device *Device
	events []wakeEvent
	phases []wakePhase
	oldest time.Time // UTC start of the oldest stored day
}

// wakePhase is one wake from sleep with the resyncs inside its awake phase.
// The awake time belongs to the event that started the phase; sleepBeforeMS is
// the sleep from the previous phase's awake end to this phase start.
type wakePhase struct {
	startIndex    int
	start         wakeEvent
	resyncs       []int
	awakeEnd      time.Time
	sleepBeforeMS int64
}

// wakeView is the page. The fields are display-ready strings.
type wakeView struct {
	Version, GoVersion  string
	FileHint            string
	Nav                 []navItem
	Breadcrumb          []crumb
	WakeURL, BatteryURL string
	Filters             []wakeFilter
	Ranges              []wakeRangeLink
	RangeTitle          string
	AllURL, NoneURL     string
	WindowParams        []wakeParam
	EarlierURL          string
	LaterURL            string
	NowURL              string
	CanLater            bool
	Start, End          string
	HasData             bool
	EmptyNote           string
	Facts               []wakeFact
	Chart               wakeChart
	Recent              []wakeRecentRow
	RecentNote          string
}

// wakeFilter is one display checkbox of the filter row.
type wakeFilter struct {
	Label, Value string
	Checked      bool
}

// wakeRangeLink is one preset button of the range row.
type wakeRangeLink struct {
	Key, Label, URL string
	Active          bool
}

// wakeParam is a hidden query parameter preserved across the display filter.
type wakeParam struct {
	Name, Value string
}

type wakeFact struct {
	Label, Value, Note string
}

type wakeChart struct {
	Width, Height       float64
	Left, Right         float64
	AxisY, LabelY       float64
	NightY, NightHeight float64
	FromMS, ToMS, NowMS int64
	Ticks               []wakeHour
	Nights              []wakeNight
	Lanes               []wakeChartLane
}

type wakeHour struct {
	X     float64
	Label string
}

type wakeNight struct {
	X, Width float64
}

type wakeChartLane struct {
	Name, Meta   string
	Top, Base    float64
	NameY, MetaY float64
	NoData       *wakeNoData
	Segments     []wakeSegment
	Marks        []wakeMark
}

// wakeNoData marks a part of a lane before the available history begins.
type wakeNoData struct {
	X, Y, Width, Height float64
	LabelX, LabelY      float64
	Label               string
}

type wakeSegment struct {
	X, Y, Width, Height float64
	Class, Title        string
	LabelX, LabelY      float64
	Label               string
}

type wakeMark struct {
	X, Top, Bottom float64
	Notable        bool
	Resync         bool
	SourceClass    string
	Icon           string
	IconX, IconY   float64
	Title          string
}

type wakeRecentRow struct {
	Time, Device, Type, Reason, Icon  string
	Slept, Awake, Timer, Page, Redraw string
}

// handleWakeTimeline serves the wake history of every configured display, or
// of the selection in the filter, over the selected range.
func (s *Server) handleWakeTimeline(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("view") == "battery" {
		s.handleBatteryTimeline(w, r)
		return
	}
	cfg := s.config()
	q := r.URL.Query()
	selected, filtered := wakeSelection(cfg, q)
	win := wakeWindowQuery(q, s.now())
	v := s.wakeView(cfg, s.now(), selected, filtered, win)
	v.Version, v.GoVersion = editorVersion(cfg)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := wakeTmpl.Execute(w, v); err != nil {
		slog.Error("wake timeline rendering failed", "error", err)
	}
}

// wakeSelection reads the display filter. Without filter=1 every configured
// display is selected. With it, only the named devices are, so an empty
// selection means none.
func wakeSelection(cfg *Config, q url.Values) (map[string]bool, bool) {
	selected := map[string]bool{}
	filtered := q.Get("filter") == "1"
	if !filtered {
		for i := range cfg.Devices {
			selected[cfg.Devices[i].ID] = true
		}
		return selected, false
	}
	wanted := map[string]bool{}
	for _, id := range q["device"] {
		wanted[id] = true
	}
	for i := range cfg.Devices {
		if wanted[cfg.Devices[i].ID] {
			selected[cfg.Devices[i].ID] = true
		}
	}
	return selected, true
}

// wakeWindowQuery reads the time range. An explicit from/to pair (Unix seconds)
// wins; otherwise range names a preset and defaults to the last hour.
func wakeWindowQuery(q url.Values, now time.Time) wakeWindow {
	if from, ferr := strconv.ParseInt(q.Get("from"), 10, 64); ferr == nil {
		if to, terr := strconv.ParseInt(q.Get("to"), 10, 64); terr == nil && to > from {
			if to-from > int64(wakeCustomMax/time.Second) {
				from = to - int64(wakeCustomMax/time.Second)
			}
			return wakeWindow{Start: time.Unix(from, 0), End: time.Unix(to, 0)}
		}
	}
	for _, p := range wakeRangePresets {
		if q.Get("range") == p.Key {
			return wakeWindow{Start: now.Add(-p.Span), End: now, Key: p.Key}
		}
	}
	return wakeWindow{Start: now.Add(-wakeTimelineDefault), End: now, Key: "1h"}
}

// wakeView reads the wake stream of the selected devices from the store and
// builds the page without the state lock.
func (s *Server) wakeView(cfg *Config, now time.Time, selected map[string]bool, filtered bool, win wakeWindow) *wakeView {
	loc := timezoneOf(cfg)
	span := win.End.Sub(win.Start)
	v := &wakeView{
		Nav:        navFor("Stats devices"),
		Breadcrumb: crumbPath(crumb{Label: "Stats"}, crumb{Label: "Devices"}),
		WakeURL:    "/ui/system/stats/devices",
		BatteryURL: "/ui/system/stats/devices?view=battery",
		RangeTitle: wakeRangeTitle(win.Key),
		Start:      win.Start.In(loc).Format("Mon 02 Jan 15:04"),
		End:        win.End.In(loc).Format("Mon 02 Jan 15:04"),
	}
	if len(cfg.Devices) == 0 {
		v.EmptyNote = "No devices configured."
		return v
	}
	v.Filters = wakeFilters(cfg, selected)
	v.Ranges = wakeRangeLinks(cfg, selected, filtered, win)
	v.AllURL = wakeLink(cfg, map[string]bool{}, false, win, "")
	v.NoneURL = wakeLink(cfg, map[string]bool{}, true, win, "")
	v.WakeURL = wakeLink(cfg, selected, filtered, win, win.Key)
	v.BatteryURL = batteryTabURL(selected, filtered, win)
	v.WindowParams = wakeWindowParams(win)
	v.EarlierURL = wakeTimeLink(cfg, selected, filtered, win.Start.Add(-span), win.Start)
	laterStart, laterEnd := win.End, win.End.Add(span)
	if laterEnd.After(now) {
		laterEnd, laterStart = now, now.Add(-span)
	}
	if laterEnd.After(win.End) {
		v.CanLater = true
		v.LaterURL = wakeTimeLink(cfg, selected, filtered, laterStart, laterEnd)
	}
	if win.Key != "" {
		v.NowURL = wakeLink(cfg, selected, filtered, win, win.Key)
	} else {
		v.NowURL = wakeTimeLink(cfg, selected, filtered, now.Add(-span), now)
	}
	if filtered && len(selected) == 0 {
		v.EmptyNote = "No display selected. Use All or tick a display."
		return v
	}

	lanes := make([]wakeLaneData, 0, len(cfg.Devices))
	historyTotal := 0
	for i := range cfg.Devices {
		d := &cfg.Devices[i]
		if !selected[d.ID] {
			continue
		}
		item := wakeLaneData{device: d, oldest: s.oldestWakeDay(d.stateKey())}
		item.events = s.readWakeEvents(d.stateKey())
		lanes = append(lanes, item)
	}

	inWindow := 0
	for i := range lanes {
		lane := &lanes[i]
		sort.SliceStable(lane.events, func(a, b int) bool { return lane.events[a].At.Before(lane.events[b].At) })
		lane.phases = wakePhases(lane.events)
		historyTotal += len(lane.events)
		for _, e := range lane.events {
			if !e.At.Before(win.Start) && !e.At.After(win.End) {
				inWindow++
			}
		}
	}
	v.HasData = inWindow > 0
	if !v.HasData {
		if historyTotal > 0 {
			v.EmptyNote = "No wakes in the selected range. Choose a longer range."
		} else {
			v.EmptyNote = "No wakes recorded yet."
		}
		return v
	}
	v.Facts = wakeFacts(lanes, win, loc)
	v.Chart = wakeChartFor(lanes, win, loc)
	v.Chart.NowMS = now.UnixMilli()
	v.Recent, v.RecentNote = wakeRecentRows(lanes, win, loc)
	return v
}

// wakeRangeTitle names the selected range in the panel head.
func wakeRangeTitle(key string) string {
	for _, p := range wakeRangePresets {
		if p.Key == key {
			return p.Title
		}
	}
	return "Selected range"
}

// wakeRangeLinks builds the preset links and preserves the display filter.
func wakeRangeLinks(cfg *Config, selected map[string]bool, filtered bool, win wakeWindow) []wakeRangeLink {
	out := make([]wakeRangeLink, 0, len(wakeRangePresets))
	for _, p := range wakeRangePresets {
		out = append(out, wakeRangeLink{
			Key: p.Key, Label: p.Label, Active: win.Key == p.Key,
			URL: wakeLink(cfg, selected, filtered, win, p.Key),
		})
	}
	return out
}

// wakeLink builds a page URL with the filter and the chosen window. rangeKey
// selects a preset; empty keeps the current window.
func wakeLink(cfg *Config, selected map[string]bool, filtered bool, win wakeWindow, rangeKey string) string {
	q := url.Values{}
	if filtered {
		q.Set("filter", "1")
		ids := make([]string, 0, len(selected))
		for id := range selected {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			q.Add("device", id)
		}
	}
	switch {
	case rangeKey != "":
		if rangeKey != "1h" {
			q.Set("range", rangeKey)
		}
	case win.Key != "":
		if win.Key != "1h" {
			q.Set("range", win.Key)
		}
	default:
		q.Set("from", strconv.FormatInt(win.Start.Unix(), 10))
		q.Set("to", strconv.FormatInt(win.End.Unix(), 10))
	}
	if len(q) == 0 {
		return "/ui/system/stats/devices"
	}
	return "/ui/system/stats/devices?" + q.Encode()
}

// wakeTimeLink builds a page URL for an explicit time window, preserving the
// display filter.
func wakeTimeLink(cfg *Config, selected map[string]bool, filtered bool, from, to time.Time) string {
	q := url.Values{}
	if filtered {
		q.Set("filter", "1")
		ids := make([]string, 0, len(selected))
		for id := range selected {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			q.Add("device", id)
		}
	}
	q.Set("from", strconv.FormatInt(from.Unix(), 10))
	q.Set("to", strconv.FormatInt(to.Unix(), 10))
	return "/ui/system/stats/devices?" + q.Encode()
}

// wakeWindowParams returns the hidden fields that keep the window in the
// display filter form.
func wakeWindowParams(win wakeWindow) []wakeParam {
	if win.Key == "" {
		return []wakeParam{
			{Name: "from", Value: strconv.FormatInt(win.Start.Unix(), 10)},
			{Name: "to", Value: strconv.FormatInt(win.End.Unix(), 10)},
		}
	}
	if win.Key == "1h" {
		return nil
	}
	return []wakeParam{{Name: "range", Value: win.Key}}
}

// wakeFilters builds the display checkboxes of the filter row.
func wakeFilters(cfg *Config, selected map[string]bool) []wakeFilter {
	filters := make([]wakeFilter, 0, len(cfg.Devices))
	for i := range cfg.Devices {
		d := &cfg.Devices[i]
		filters = append(filters, wakeFilter{Label: d.ID, Value: d.ID, Checked: selected[d.ID]})
	}
	return filters
}

// wakePhases groups the stream into awake phases and derives the sleep before
// each phase from the previous phase's awake time.
func wakePhases(events []wakeEvent) []wakePhase {
	var phases []wakePhase
	for i, e := range events {
		if i == 0 || e.SleepMS >= wakeResyncGapMS {
			phases = append(phases, wakePhase{startIndex: i, start: e})
			continue
		}
		if len(phases) > 0 {
			phases[len(phases)-1].resyncs = append(phases[len(phases)-1].resyncs, i)
		}
	}
	for i := range phases {
		p := &phases[i]
		if p.start.AwakeMS > 0 {
			p.awakeEnd = p.start.At.Add(time.Duration(p.start.AwakeMS) * time.Millisecond)
		}
		if i+1 < len(phases) && !p.awakeEnd.IsZero() {
			if sleep := phases[i+1].start.At.Sub(p.awakeEnd); sleep > 0 {
				phases[i+1].sleepBeforeMS = sleep.Milliseconds()
			}
		}
	}
	return phases
}

// wakeFacts builds the summary over the selected window and displays.
func wakeFacts(lanes []wakeLaneData, win wakeWindow, loc *time.Location) []wakeFact {
	var wakes, redraws int
	var sleeps []int64
	var awakeMS int64
	var longest wakeLongest
	anyAwake := false
	for _, lane := range lanes {
		for _, e := range lane.events {
			if e.At.Before(win.Start) || e.At.After(win.End) {
				continue
			}
			wakes++
			if e.Redraw {
				redraws++
			}
		}
		for _, p := range lane.phases {
			if !p.awakeEnd.IsZero() {
				anyAwake = true
				a, b := p.start.At, p.awakeEnd
				if a.Before(win.Start) {
					a = win.Start
				}
				if b.After(win.End) {
					b = win.End
				}
				if b.After(a) {
					awakeMS += b.Sub(a).Milliseconds()
				}
			}
			if p.start.At.Before(win.Start) || p.start.At.After(win.End) {
				continue
			}
			if p.sleepBeforeMS > 0 {
				sleeps = append(sleeps, p.sleepBeforeMS)
				if p.sleepBeforeMS > longest.sleepMS {
					longest = wakeLongest{device: lane.device.ID, at: p.start.At, sleepMS: p.sleepBeforeMS}
				}
			}
		}
	}
	displayCount := 0
	for _, lane := range lanes {
		for _, e := range lane.events {
			if !e.At.Before(win.Start) && !e.At.After(win.End) {
				displayCount++
				break
			}
		}
	}
	facts := []wakeFact{
		{Label: "Wakes", Value: strconv.Itoa(wakes),
			Note: fmt.Sprintf("across %d %s", displayCount, plural(displayCount, "display", "displays"))},
		{Label: "Redraws", Value: strconv.Itoa(redraws),
			Note: shareNote(redraws, wakes, "of wakes painted")},
	}
	if len(sleeps) == 0 {
		note := "between two wakes"
		if !anyAwake {
			note = "needs awake time from the firmware"
		}
		facts = append(facts, wakeFact{Label: "Median sleep", Value: "–", Note: note})
	} else {
		slices.Sort(sleeps)
		median := sleeps[len(sleeps)/2]
		if len(sleeps)%2 == 0 {
			median = (sleeps[len(sleeps)/2-1] + sleeps[len(sleeps)/2]) / 2
		}
		facts = append(facts, wakeFact{Label: "Median sleep",
			Value: waitText(time.Duration(median) * time.Millisecond), Note: "between two wakes"})
	}
	if longest.sleepMS > 0 {
		from := longest.at.Add(-time.Duration(longest.sleepMS) * time.Millisecond).In(loc)
		facts = append(facts, wakeFact{Label: "Longest sleep",
			Value: waitText(time.Duration(longest.sleepMS) * time.Millisecond),
			Note:  longest.device + ", " + from.Format("15:04") + "–" + longest.at.In(loc).Format("15:04")})
	} else {
		note := "between two wakes"
		if !anyAwake {
			note = "needs awake time from the firmware"
		}
		facts = append(facts, wakeFact{Label: "Longest sleep", Value: "–", Note: note})
	}
	if awakeMS > 0 {
		facts = append(facts, wakeFact{Label: "Awake",
			Value: waitText(time.Duration(awakeMS) * time.Millisecond),
			Note:  fmt.Sprintf("%.1f %% of the range", 100*float64(awakeMS)/float64(win.End.Sub(win.Start).Milliseconds()))})
	} else {
		facts = append(facts, wakeFact{Label: "Awake", Value: "–", Note: "the firmware reports no awake time yet"})
	}
	return facts
}

type wakeLongest struct {
	device  string
	at      time.Time
	sleepMS int64
}

// shareNote prints a percentage when there is something to compare.
func shareNote(part, total int, suffix string) string {
	if total <= 0 {
		return suffix
	}
	return fmt.Sprintf("%d %% %s", 100*part/total, suffix)
}

// plural picks the singular or plural word.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// wakeClockFormat picks the time format for a window span.
func wakeClockFormat(span time.Duration) string {
	if span >= 24*time.Hour {
		return "Mon 02 Jan 15:04"
	}
	return "15:04"
}

// wakeChartFor lays the lanes, the bars, the marks and the ticks of the window.
func wakeChartFor(lanes []wakeLaneData, win wakeWindow, loc *time.Location) wakeChart {
	start, end := win.Start, win.End
	plotW := wakeChartRight - wakeChartLeft
	span := end.Sub(start)
	spanSec := span.Seconds()
	xAt := func(t time.Time) float64 {
		return wakeChartLeft + t.Sub(start).Seconds()/spanSec*plotW
	}
	axisY := wakeLaneTop + float64(len(lanes))*wakeLaneHeight + 8
	chart := wakeChart{
		Width: wakeChartWidth, Height: axisY + 36,
		Left: wakeChartLeft, Right: wakeChartRight,
		AxisY: axisY, LabelY: axisY + 20,
		NightY: 12, NightHeight: axisY - 12,
		FromMS: start.UnixMilli(), ToMS: end.UnixMilli(),
		Ticks: wakeTimeTicks(start, end, loc),
	}
	if span <= wakeTimelineMax {
		chart.Nights = nightRects(start, end, loc, xAt)
	}
	for i, lane := range lanes {
		top := wakeLaneTop + float64(i)*wakeLaneHeight
		base := top + wakeLaneBaseOffset
		meta := lane.device.Profile
		count := laneWindowCount(lane, start, end)
		if count == 0 {
			meta += " · no wakes"
		} else {
			meta += fmt.Sprintf(" · %d %s", count, plural(count, "wake", "wakes"))
		}
		row := wakeChartLane{Name: lane.device.ID, Meta: meta, Top: top, Base: base,
			NameY: top + 16, MetaY: top + 30}
		oldest := lane.oldest
		if oldest.IsZero() && len(lane.events) > 0 {
			oldest = lane.events[0].At
		}
		if !oldest.IsZero() && oldest.After(start) {
			to := oldest
			if to.After(end) {
				to = end
			}
			width := xAt(to) - wakeChartLeft
			if width > 0 {
				row.NoData = &wakeNoData{
					X: wakeChartLeft, Y: top + 4, Width: width, Height: wakeLaneHeight - 10,
					LabelX: wakeChartLeft + 5, LabelY: top + 17,
					Label: "no data before " + oldest.In(loc).Format(wakeClockFormat(span)),
				}
			}
		}
		for pi, p := range lane.phases {
			nextAt := end
			hasNext := false
			if pi+1 < len(lane.phases) {
				nextAt = lane.phases[pi+1].start.At
				hasNext = true
			}
			// The last sync of the phase decides the timer value that ends
			// its awake time.
			timerEvent := p.start
			if len(p.resyncs) > 0 {
				timerEvent = lane.events[p.resyncs[len(p.resyncs)-1]]
			}
			timer := wakeTimerText(timerEvent)
			timerNote := ""
			if timer != "" {
				timerNote = " · timer " + timer
			}
			sourceClass := wakeTimerSourceClass(timerEvent.TimerSource)
			batteryNote := ""
			if hasNext {
				if delta := wakeBatteryDelta(p.start, lane.phases[pi+1].start); delta != "" {
					batteryNote = " · " + delta
				}
			}
			if !p.awakeEnd.IsZero() {
				awakeTitle := fmt.Sprintf("%s %s · awake %s",
					p.start.At.In(loc).Format("15:04:05"), wakeReasonText(p.start.Reason),
					waitText(time.Duration(p.start.AwakeMS)*time.Millisecond))
				row.Segments = appendWakeSegment(row.Segments, xAt, start, end, p.start.At, p.awakeEnd,
					"awake", wakeAwakeHeight, base, awakeTitle, "")
				sleepFrom, sleepTo := p.awakeEnd, nextAt
				if sleepTo.After(sleepFrom) {
					sleepTitle := fmt.Sprintf("sleep %s until %s",
						waitText(sleepTo.Sub(sleepFrom)), sleepTo.In(loc).Format("15:04:05"))
					label := ""
					if !hasNext {
						sleepTitle = fmt.Sprintf("sleeping for %s", waitText(sleepTo.Sub(sleepFrom)))
					}
					if timer != "" {
						label = "timer " + timer
					}
					if batteryNote != "" {
						label += batteryNote
					}
					sleepTitle += timerNote + batteryNote
					row.Segments = appendWakeSegment(row.Segments, xAt, start, end, sleepFrom, sleepTo,
						"sleep "+sourceClass, wakeSleepHeight, base, sleepTitle, label)
				}
			} else {
				unknownTo := nextAt
				unknownTitle := fmt.Sprintf("awake unknown · %s between syncs",
					waitText(unknownTo.Sub(p.start.At)))
				if !hasNext {
					unknownTitle = "awake unknown · since the last sync"
				}
				label := ""
				if timer != "" {
					label = "timer " + timer
				}
				if batteryNote != "" {
					label += batteryNote
				}
				unknownTitle += timerNote + batteryNote
				row.Segments = appendWakeSegment(row.Segments, xAt, start, end, p.start.At, unknownTo,
					"unknown "+sourceClass, wakeUnknownHeight, base, unknownTitle, label)
			}
		}
		lastIconX := -1000.0
		for j, e := range lane.events {
			if e.At.Before(start) || e.At.After(end) {
				continue
			}
			resync := j > 0 && e.SleepMS < wakeResyncGapMS
			notable := e.Reason != "timer"
			x := xAt(e.At)
			title := fmt.Sprintf("%s %s", e.At.In(loc).Format("15:04:05"), wakeReasonText(e.Reason))
			if resync {
				title += " · resync"
			}
			if timer := wakeTimerText(e); timer != "" {
				title += " · timer " + timer
			}
			mark := wakeMark{X: x, Top: base - 12, Bottom: base + 8, Notable: notable, Resync: resync,
				SourceClass: wakeTimerSourceClass(e.TimerSource), Title: title}
			if resync {
				mark.Top, mark.Bottom = base-6, base+6
			}
			if notable && !resync {
				mark.Top = base - 24
				if icon := wakeReasonIcon(e.Reason); icon != "" && x-lastIconX >= wakeIconGap {
					mark.Icon = icon
					mark.IconX = x - 5.5
					mark.IconY = base - 36
					lastIconX = x
				}
			}
			row.Marks = append(row.Marks, mark)
		}
		chart.Lanes = append(chart.Lanes, row)
	}
	return chart
}

// appendWakeSegment clips one time segment to the window and appends it. A
// label shows inside the bar only when the bar has room for it.
func appendWakeSegment(out []wakeSegment, xAt func(time.Time) float64,
	start, end, from, to time.Time, class string, height, base float64, title, label string) []wakeSegment {
	a, b := from, to
	if a.Before(start) {
		a = start
	}
	if b.After(end) {
		b = end
	}
	if !b.After(a) {
		return out
	}
	x1, x2 := xAt(a), xAt(b)
	width := x2 - x1
	if width < 0.8 {
		width = 0.8
	}
	seg := wakeSegment{
		X: x1, Y: base - height/2, Width: width, Height: height,
		Class: class, Title: title,
	}
	if label != "" && width >= float64(len(label))*6+12 {
		seg.Label = label
		seg.LabelX = x1 + width/2
		seg.LabelY = base + 21
	}
	return append(out, seg)
}

// laneWindowCount counts the events of one lane inside the window.
func laneWindowCount(lane wakeLaneData, start, end time.Time) int {
	n := 0
	for _, e := range lane.events {
		if !e.At.Before(start) && !e.At.After(end) {
			n++
		}
	}
	return n
}

// wakeTimeTicks returns local time marks inside the window, at most about eight.
func wakeTimeTicks(start, end time.Time, loc *time.Location) []wakeHour {
	span := end.Sub(start)
	if span <= 0 {
		return nil
	}
	steps := []time.Duration{
		time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute,
		15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour,
		3 * time.Hour, 4 * time.Hour, 6 * time.Hour, 12 * time.Hour,
		24 * time.Hour, 7 * 24 * time.Hour, 14 * 24 * time.Hour,
		30 * 24 * time.Hour, 60 * 24 * time.Hour, 90 * 24 * time.Hour,
		180 * 24 * time.Hour,
	}
	step := steps[len(steps)-1]
	for _, s := range steps {
		if span/s <= 7 {
			step = s
			break
		}
	}
	lt := start.In(loc)
	t := time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, loc)
	for t.Before(start) {
		t = t.Add(step)
	}
	plotW := wakeChartRight - wakeChartLeft
	var out []wakeHour
	for !t.After(end) {
		x := wakeChartLeft + t.Sub(start).Seconds()/span.Seconds()*plotW
		label := t.Format("15:04")
		if span > wakeTimelineMax {
			if step >= 24*time.Hour {
				label = t.Format("02 Jan")
			} else {
				label = t.Format("02 Jan 15:04")
			}
		}
		out = append(out, wakeHour{X: x, Label: label})
		t = t.Add(step)
	}
	return out
}

// nightRects shades the local night, 23:00 to 06:30, where it meets the window.
func nightRects(start, end time.Time, loc *time.Location, xAt func(time.Time) float64) []wakeNight {
	day := start.In(loc).AddDate(0, 0, -1)
	var out []wakeNight
	for day.Before(end.In(loc).AddDate(0, 0, 1)) {
		from := time.Date(day.Year(), day.Month(), day.Day(), 23, 0, 0, 0, loc)
		to := from.Add(7*time.Hour + 30*time.Minute)
		a, b := from, to
		if a.Before(start) {
			a = start
		}
		if b.After(end) {
			b = end
		}
		if b.After(a) {
			out = append(out, wakeNight{X: xAt(a), Width: xAt(b) - xAt(a)})
		}
		day = day.AddDate(0, 0, 1)
	}
	return out
}

// wakeRecentRows lists the newest wakes that are not the plan timer.
func wakeRecentRows(lanes []wakeLaneData, win wakeWindow, loc *time.Location) ([]wakeRecentRow, string) {
	type pair struct {
		device *Device
		event  wakeEvent
		sleep  int64
	}
	var all []pair
	for _, lane := range lanes {
		sleeps := make(map[int]int64, len(lane.phases))
		for _, p := range lane.phases {
			sleeps[p.startIndex] = p.sleepBeforeMS
		}
		for j, e := range lane.events {
			if e.At.Before(win.Start) || e.At.After(win.End) || e.Reason == "timer" {
				continue
			}
			all = append(all, pair{device: lane.device, event: e, sleep: sleeps[j]})
		}
	}
	if len(all) == 0 {
		return nil, "No button, motion, touch, expose or power cycle wake in the window."
	}
	sort.Slice(all, func(i, j int) bool { return all[i].event.At.After(all[j].event.At) })
	if len(all) > 10 {
		all = all[:10]
	}
	rows := make([]wakeRecentRow, 0, len(all))
	for _, p := range all {
		e := p.event
		row := wakeRecentRow{
			Time:   e.At.In(loc).Format("15:04:05"),
			Device: p.device.ID,
			Type:   p.device.Profile,
			Reason: wakeReasonText(e.Reason),
			Icon:   wakeReasonIcon(e.Reason),
			Slept:  wakeDuration(p.sleep),
			Awake:  wakeDuration(e.AwakeMS),
			Timer:  wakeTimerText(e),
			Page:   wakePageText(e),
			Redraw: "no",
		}
		if e.Redraw {
			row.Redraw = "yes"
		}
		rows = append(rows, row)
	}
	return rows, ""
}

// wakeTimerSourceClass groups the timer source for the chart styling: the
// plan interval, the minimum and everything shorter (plan edge, hint, notice).
func wakeTimerSourceClass(source string) string {
	switch source {
	case timerSourceCeiling:
		return "src-ceiling"
	case timerSourceFloor:
		return "src-floor"
	case timerSourceEdge, timerSourceHint, timerSourceNotice:
		return "src-other"
	}
	return ""
}

// wakeBatteryDelta names the battery a phase from one wake to the next used.
// It stays empty when either row lacks a reading, the device charges, or the
// value did not fall.
func wakeBatteryDelta(from, to wakeEvent) string {
	if from.BatteryCharging != nil && *from.BatteryCharging {
		return ""
	}
	if to.BatteryCharging != nil && *to.BatteryCharging {
		return ""
	}
	if from.BatteryPercent != nil && to.BatteryPercent != nil {
		delta := *to.BatteryPercent - *from.BatteryPercent
		if delta >= 0 {
			return ""
		}
		if delta > -1 {
			return fmt.Sprintf("%.1f %%", delta)
		}
		return fmt.Sprintf("%.0f %%", delta)
	}
	fromV, okFrom := parseVoltage(from.BatteryVolts)
	toV, okTo := parseVoltage(to.BatteryVolts)
	if okFrom && okTo {
		delta := toV - fromV
		if delta >= 0 {
			return ""
		}
		return fmt.Sprintf("%.2f V", delta)
	}
	return ""
}

// wakeTimerText names the timer value and its source of one sync.
func wakeTimerText(e wakeEvent) string {
	var parts []string
	if e.RefreshS > 0 {
		parts = append(parts, waitText(time.Duration(e.RefreshS)*time.Second))
	}
	if source := wakeTimerSourceText(e.TimerSource); source != "" {
		parts = append(parts, source)
	}
	return strings.Join(parts, " · ")
}

// wakeTimerSourceText names the decision that set the refresh value.
func wakeTimerSourceText(source string) string {
	switch source {
	case timerSourceFloor:
		return "floor"
	case timerSourceCeiling:
		return "ceiling"
	case timerSourceEdge:
		return "plan edge"
	case timerSourceHint:
		return "plugin hint"
	case timerSourceNotice:
		return "notice"
	}
	return ""
}

// wakeDuration prints milliseconds, or a dash when the value is unknown.
func wakeDuration(ms int64) string {
	if ms <= 0 {
		return "–"
	}
	return waitText(time.Duration(ms) * time.Millisecond)
}

// wakePageText names the served page or, when none exists, its kind.
func wakePageText(e wakeEvent) string {
	if e.Page != "" {
		return e.Page
	}
	switch e.Kind {
	case "notice":
		return "notice"
	case "battery":
		return "battery warning"
	case "expose":
		return "expose view"
	}
	return "–"
}

// wakeReasonText names a reason in the wake timeline. The shared label keeps
// "expose"; the page names the deadline, because the button that opens the
// view is a button wake (ADR 0226).
func wakeReasonText(reason string) string {
	if reason == "expose" {
		return "expose deadline"
	}
	return reasonLabel(reason)
}

// wakeReasonIcon names the sprite symbol of a wake reason. The plan timer and
// an unknown reason have no icon.
func wakeReasonIcon(reason string) string {
	switch reason {
	case "button", "motion", "touch", "expose", "powercycle":
		return reason
	}
	return ""
}
