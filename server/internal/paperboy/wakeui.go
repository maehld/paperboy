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
	"text/template"
	"time"
)

// The wake timeline shows the last day of the wake ring (issue #998). The
// server builds every coordinate and text, so the template only places them.

//go:embed ui/wake.html
var wakeTemplate string

var wakeTmpl = pageTemplate("wake", wakeTemplate, template.FuncMap{
	"f1": func(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) },
})

const (
	wakeTimelineWindow = 24 * time.Hour
	wakeChartWidth     = 1080.0
	wakeChartLeft      = 178.0
	wakeChartRight     = 1064.0
	wakeLaneHeight     = 70.0
	wakeLaneTop        = 18.0
	wakeLaneBaseline   = 40.0
	// A notable icon repeats at most once per 15 pixels, so a burst stays
	// readable. The plan timer carries no icon; it is the plain line.
	wakeIconGap = 15.0
)

// wakeLaneData is one display with the events of the window.
type wakeLaneData struct {
	device *Device
	events []wakeEvent
}

// wakeView is the page. The fields are display-ready strings.
type wakeView struct {
	Version, GoVersion string
	FileHint           string
	Nav                []navItem
	Breadcrumb         []crumb
	Filters            []wakeFilter
	Start, End         string
	HasData            bool
	EmptyNote          string
	Facts              []wakeFact
	Chart              wakeChart
	Sleeps             []wakeSleepRow
	Reasons            []wakeReasonRow
	Recent             []wakeRecentRow
	RecentNote         string
}

// wakeFilter is one display checkbox of the filter row.
type wakeFilter struct {
	Label, Value string
	Checked      bool
}

type wakeFact struct {
	Label, Value, Note string
}

type wakeChart struct {
	Width, Height       float64
	Left, Right         float64
	AxisY, LabelY       float64
	NightY, NightHeight float64
	Hours               []wakeHour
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
	Marks        []wakeMark
	Gap          *wakeGap
}

type wakeMark struct {
	X, Top, Bottom float64
	Notable        bool
	Icon           string
	IconX, IconY   float64
}

type wakeGap struct {
	X1, X2, Mid, Y, TextY float64
	Label                 string
}

type wakeSleepRow struct {
	Name, Type, Median string
	Segments           []wakeSegment
}

type wakeSegment struct {
	Class string
	Width float64
	Count string
	Title string
}

type wakeReasonRow struct {
	Name, Type string
	Chips      []wakeChip
}

type wakeChip struct {
	Icon  string
	Label string
	Count string
}

type wakeRecentRow struct {
	Time, Device, Type, Reason, Icon string
	Slept, Awake, Page, Redraw       string
}

// handleWakeTimeline serves the wake history of every configured display, or
// of the selection in the filter.
func (s *Server) handleWakeTimeline(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	selected, filtered := wakeSelection(cfg, r.URL.Query())
	v := s.wakeView(cfg, s.now(), selected, filtered)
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

// wakeView copies the events of the window under the state lock and builds the
// page outside it.
func (s *Server) wakeView(cfg *Config, now time.Time, selected map[string]bool, filtered bool) *wakeView {
	loc := timezoneOf(cfg)
	start := now.Add(-wakeTimelineWindow)
	v := &wakeView{
		Nav:        navFor("Stats"),
		Breadcrumb: crumbPath(crumb{Label: "Stats", URL: "/ui/system/stats"}, crumb{Label: "Wake timeline"}),
		Start:      start.In(loc).Format("Mon 02 Jan 15:04"),
		End:        now.In(loc).Format("Mon 02 Jan 15:04"),
	}
	if len(cfg.Devices) == 0 {
		v.EmptyNote = "No devices configured."
		return v
	}
	v.Filters = wakeFilters(cfg, selected)
	if filtered && len(selected) == 0 {
		v.EmptyNote = "No display selected. Use All or tick a display."
		return v
	}
	v.EmptyNote = "No wakes recorded in the last 24 hours yet. The ring fills with the next sync."

	lanes := make([]wakeLaneData, 0, len(cfg.Devices))
	s.mu.Lock()
	for i := range cfg.Devices {
		d := &cfg.Devices[i]
		if !selected[d.ID] {
			continue
		}
		item := wakeLaneData{device: d}
		if st := s.state[d.stateKey()]; st != nil {
			for _, e := range st.WakeEvents {
				if e.At.Before(start) || e.At.After(now) {
					continue
				}
				item.events = append(item.events, e)
			}
		}
		lanes = append(lanes, item)
	}
	s.mu.Unlock()

	all := 0
	for _, lane := range lanes {
		sort.Slice(lane.events, func(i, j int) bool { return lane.events[i].At.Before(lane.events[j].At) })
		all += len(lane.events)
	}
	v.HasData = all > 0
	if !v.HasData {
		return v
	}
	v.Facts = wakeFacts(lanes, loc)
	v.Chart = wakeChartFor(lanes, start, now, loc)
	v.Sleeps = wakeSleepRows(lanes)
	v.Reasons = wakeReasonRows(lanes)
	v.Recent, v.RecentNote = wakeRecentRows(lanes, loc)
	return v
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

// wakeFacts builds the summary over every display.
func wakeFacts(lanes []wakeLaneData, loc *time.Location) []wakeFact {
	var wakes, redraws int
	var sleeps []int64
	var awakeMS int64
	longest := wakeLongest{}
	for _, lane := range lanes {
		for _, e := range lane.events {
			wakes++
			if e.Redraw {
				redraws++
			}
			if e.SleepMS > 0 {
				sleeps = append(sleeps, e.SleepMS)
			}
			awakeMS += e.AwakeMS
			if e.SleepMS > longest.sleepMS {
				longest = wakeLongest{device: lane.device.ID, at: e.At, sleepMS: e.SleepMS}
			}
		}
	}
	displayCount := 0
	for _, lane := range lanes {
		if len(lane.events) > 0 {
			displayCount++
		}
	}
	facts := []wakeFact{
		{Label: "Wakes", Value: strconv.Itoa(wakes),
			Note: fmt.Sprintf("across %d %s", displayCount, plural(displayCount, "display", "displays"))},
		{Label: "Redraws", Value: strconv.Itoa(redraws),
			Note: shareNote(redraws, wakes, "of wakes painted")},
	}
	if len(sleeps) == 0 {
		facts = append(facts, wakeFact{Label: "Median sleep", Value: "–", Note: "between two wakes"})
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
		facts = append(facts, wakeFact{Label: "Longest sleep", Value: "–", Note: "between two wakes"})
	}
	if awakeMS > 0 {
		facts = append(facts, wakeFact{Label: "Awake",
			Value: waitText(time.Duration(awakeMS) * time.Millisecond),
			Note:  fmt.Sprintf("%.1f %% of the day", 100*float64(awakeMS)/float64(wakeTimelineWindow.Milliseconds()))})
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

// wakeChartFor lays the lanes, the hour ticks and the local night on the axis.
func wakeChartFor(lanes []wakeLaneData, start, end time.Time, loc *time.Location) wakeChart {
	plotW := wakeChartRight - wakeChartLeft
	window := end.Sub(start).Seconds()
	xAt := func(t time.Time) float64 {
		return wakeChartLeft + t.Sub(start).Seconds()/window*plotW
	}
	axisY := wakeLaneTop + float64(len(lanes))*wakeLaneHeight + 8
	chart := wakeChart{
		Width: wakeChartWidth, Height: axisY + 36,
		Left: wakeChartLeft, Right: wakeChartRight,
		AxisY: axisY, LabelY: axisY + 20,
		NightY: 12, NightHeight: axisY - 12,
		Hours:  hourTicks(start, end, loc),
		Nights: nightRects(start, end, loc, xAt),
	}
	for i, lane := range lanes {
		top := wakeLaneTop + float64(i)*wakeLaneHeight
		base := top + wakeLaneBaseline
		meta := lane.device.Profile
		if len(lane.events) == 0 {
			meta += " · no wakes"
		} else {
			meta += fmt.Sprintf(" · %d %s", len(lane.events), plural(len(lane.events), "wake", "wakes"))
		}
		row := wakeChartLane{Name: lane.device.ID, Meta: meta, Top: top, Base: base,
			NameY: top + 22, MetaY: top + 38}
		lastIconX := -1000.0
		var longest *wakeEvent
		for j := range lane.events {
			e := lane.events[j]
			if e.SleepMS > 0 && (longest == nil || e.SleepMS > longest.SleepMS) {
				longest = &lane.events[j]
			}
			x := xAt(e.At)
			notable := e.Reason != "timer"
			mark := wakeMark{X: x, Bottom: base - 1, Notable: notable, Top: base - 10}
			if notable {
				mark.Top = base - 22
				if icon := wakeReasonIcon(e.Reason); icon != "" && x-lastIconX >= wakeIconGap {
					mark.Icon = icon
					mark.IconX = x - 5.5
					mark.IconY = base - 33
					lastIconX = x
				}
			}
			row.Marks = append(row.Marks, mark)
		}
		if longest != nil && longest.SleepMS >= int64(time.Hour/time.Millisecond) {
			x1 := xAt(longest.At.Add(-time.Duration(longest.SleepMS) * time.Millisecond))
			if x1 < wakeChartLeft {
				x1 = wakeChartLeft
			}
			x2 := xAt(longest.At)
			if x2-x1 >= 40 {
				row.Gap = &wakeGap{X1: x1, X2: x2, Mid: (x1 + x2) / 2, Y: base + 16, TextY: base + 13,
					Label: "slept " + waitText(time.Duration(longest.SleepMS)*time.Millisecond)}
			}
		}
		chart.Lanes = append(chart.Lanes, row)
	}
	return chart
}

// hourTicks returns the three-hour marks inside the window, on local hours.
func hourTicks(start, end time.Time, loc *time.Location) []wakeHour {
	lt := start.In(loc)
	t := time.Date(lt.Year(), lt.Month(), lt.Day(), lt.Hour(), 0, 0, 0, loc).Add(time.Hour)
	for t.Hour()%3 != 0 {
		t = t.Add(time.Hour)
	}
	var out []wakeHour
	for !t.After(end) {
		out = append(out, wakeHour{X: wakeChartLeft + t.Sub(start).Seconds()/wakeTimelineWindow.Seconds()*(wakeChartRight-wakeChartLeft),
			Label: t.Format("15:04")})
		t = t.Add(3 * time.Hour)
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

// wakeSleepRows counts the sleeps of one display in five length buckets.
func wakeSleepRows(lanes []wakeLaneData) []wakeSleepRow {
	bounds := []int64{360000, 1200000, 3600000, 14400000}
	classes := []string{"q0", "q1", "q2", "q3", "q4"}
	labels := []string{"< 6 min", "6–20 min", "20–60 min", "1–4 h", "> 4 h"}
	rows := make([]wakeSleepRow, 0, len(lanes))
	for _, lane := range lanes {
		row := wakeSleepRow{Name: lane.device.ID, Type: lane.device.Profile, Median: "–"}
		var values []int64
		for _, e := range lane.events {
			if e.SleepMS > 0 {
				values = append(values, e.SleepMS)
			}
		}
		if len(values) > 0 {
			slices.Sort(values)
			median := values[len(values)/2]
			if len(values)%2 == 0 {
				median = (values[len(values)/2-1] + values[len(values)/2]) / 2
			}
			row.Median = waitText(time.Duration(median) * time.Millisecond)
			for i := range classes {
				count := 0
				for _, v := range values {
					if i == 0 && v <= bounds[0] {
						count++
					} else if i > 0 && i < len(bounds) && v > bounds[i-1] && v <= bounds[i] {
						count++
					} else if i == len(bounds) && v > bounds[len(bounds)-1] {
						count++
					}
				}
				if count == 0 {
					continue
				}
				width := 100 * float64(count) / float64(len(values))
				seg := wakeSegment{Class: classes[i], Width: width, Title: fmt.Sprintf("%s: %d", labels[i], count)}
				if width >= 12 {
					seg.Count = strconv.Itoa(count)
				}
				row.Segments = append(row.Segments, seg)
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// wakeReasonRows builds one chip per reason that woke the display.
func wakeReasonRows(lanes []wakeLaneData) []wakeReasonRow {
	rows := make([]wakeReasonRow, 0, len(lanes))
	for _, lane := range lanes {
		counts := map[string]int{}
		for _, e := range lane.events {
			counts[e.Reason]++
		}
		row := wakeReasonRow{Name: lane.device.ID, Type: lane.device.Profile}
		seen := map[string]bool{}
		for _, reason := range wakeReasons {
			n := counts[reason]
			if n == 0 {
				continue
			}
			seen[reason] = true
			row.Chips = append(row.Chips, wakeChip{Icon: wakeReasonIcon(reason), Label: wakeReasonText(reason),
				Count: strconv.Itoa(n)})
		}
		var rest []string
		for reason, n := range counts {
			if !seen[reason] && n > 0 {
				rest = append(rest, reason)
			}
		}
		sort.Strings(rest)
		for _, reason := range rest {
			row.Chips = append(row.Chips, wakeChip{Label: reason, Count: strconv.Itoa(counts[reason])})
		}
		rows = append(rows, row)
	}
	return rows
}

// wakeRecentRows lists the newest wakes that are not the plan timer.
func wakeRecentRows(lanes []wakeLaneData, loc *time.Location) ([]wakeRecentRow, string) {
	type pair struct {
		device *Device
		event  wakeEvent
	}
	var all []pair
	for _, lane := range lanes {
		for _, e := range lane.events {
			if e.Reason != "timer" {
				all = append(all, pair{device: lane.device, event: e})
			}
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
			Slept:  wakeDuration(e.SleepMS),
			Awake:  wakeDuration(e.AwakeMS),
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
