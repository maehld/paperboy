package paperboy

import (
	_ "embed"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/maehld/paperboy/server/internal/plan"
)

// The Battery view of Stats > Devices reads the battery streams of the metric
// store and draws one SoC or voltage curve per selected display (issue #1028).
// It shares the display filter with the wake timeline and is reachable with
// view=battery on the same route.

//go:embed ui/battery.html
var batteryTemplate string

var batteryTmpl = pageTemplate("battery", batteryTemplate, template.FuncMap{
	"f1": func(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) },
})

const (
	batteryTimelineDefault     = 24 * time.Hour
	batteryCustomMax           = 366 * 24 * time.Hour
	batteryTimelineChartHeight = 46.0
	batteryLaneHeight          = 96.0
	batteryLaneTop             = 18.0
)

type batteryRangePreset struct {
	Key, Label, Title string
	Span              time.Duration
}

var batteryRangePresets = []batteryRangePreset{
	{Key: "24h", Label: "24 h", Title: "Last 24 hours", Span: 24 * time.Hour},
	{Key: "7d", Label: "7 d", Title: "Last 7 days", Span: 7 * 24 * time.Hour},
	{Key: "30d", Label: "30 d", Title: "Last 30 days", Span: 30 * 24 * time.Hour},
	{Key: "1y", Label: "1 y", Title: "Last year", Span: 365 * 24 * time.Hour},
}

type batteryLaneData struct {
	device  *Device
	plan    *plan.Plan
	samples []batterySample
	charges []batteryChargeRow
	wakes   []wakeEvent
}

type batteryView struct {
	Version, GoVersion  string
	FileHint            string
	Nav                 []navItem
	Breadcrumb          []crumb
	View                string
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
	Chart               batteryTimelineChart
	Recent              []batteryPhaseRow
	RecentNote          string
}

type batteryTimelineChart struct {
	Width, Height       float64
	Left, Right         float64
	AxisY, LabelY       float64
	NightY, NightHeight float64
	FromMS, ToMS, NowMS int64
	Ticks               []wakeHour
	Lanes               []batteryTimelineLane
}

type batteryTimelineLane struct {
	Name, Meta          string
	Top, Base           float64
	NameY, MetaY        float64
	PlotTop, PlotBottom float64
	Windows             []planWindowBand
	Points              string
	StartLabel          string
	StartX, StartY      float64
	EndLabel            string
	EndX, EndY          float64
	Charges             []batteryTimelineCharge
	NoData              *wakeNoData
}

type batteryTimelineCharge struct {
	X, Y, Width, Height float64
	Title               string
}

type batteryPhaseRow struct {
	at                                                         time.Time
	Time, Device, Type, Phase, Awake, Sleep, Used, Timer, Page string
}

// batteryWindowQuery reads the range of the Battery view. An explicit from/to
// pair wins; a preset defaults to the last 24 hours.
func batteryWindowQuery(q url.Values, now time.Time) wakeWindow {
	if from, ferr := strconv.ParseInt(q.Get("from"), 10, 64); ferr == nil {
		if to, terr := strconv.ParseInt(q.Get("to"), 10, 64); terr == nil && to > from {
			if to-from > int64(batteryCustomMax/time.Second) {
				from = to - int64(batteryCustomMax/time.Second)
			}
			return wakeWindow{Start: time.Unix(from, 0), End: time.Unix(to, 0)}
		}
	}
	for _, p := range batteryRangePresets {
		if q.Get("range") == p.Key {
			return wakeWindow{Start: now.Add(-p.Span), End: now, Key: p.Key}
		}
	}
	return wakeWindow{Start: now.Add(-batteryTimelineDefault), End: now, Key: "24h"}
}

func batteryRangeTitle(key string) string {
	for _, p := range batteryRangePresets {
		if p.Key == key {
			return p.Title
		}
	}
	return "Selected range"
}

func addDeviceFilter(q url.Values, selected map[string]bool, filtered bool) {
	if !filtered {
		return
	}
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

func statsDevicesURL(q url.Values) string {
	if len(q) == 0 {
		return "/ui/system/stats/devices"
	}
	return "/ui/system/stats/devices?" + q.Encode()
}

func batteryLink(selected map[string]bool, filtered bool, win wakeWindow, rangeKey string) string {
	q := url.Values{"view": {"battery"}}
	addDeviceFilter(q, selected, filtered)
	if rangeKey != "" {
		if rangeKey != "24h" {
			q.Set("range", rangeKey)
		}
	} else if win.Key == "" {
		q.Set("from", strconv.FormatInt(win.Start.Unix(), 10))
		q.Set("to", strconv.FormatInt(win.End.Unix(), 10))
	}
	return statsDevicesURL(q)
}

func batteryTimeLink(selected map[string]bool, filtered bool, from, to time.Time) string {
	q := url.Values{"view": {"battery"}}
	addDeviceFilter(q, selected, filtered)
	q.Set("from", strconv.FormatInt(from.Unix(), 10))
	q.Set("to", strconv.FormatInt(to.Unix(), 10))
	return statsDevicesURL(q)
}

// batteryTabURL links to the Battery view without a preset range: a custom
// window stays, a preset starts the new view at its own default.
func batteryTabURL(selected map[string]bool, filtered bool, win wakeWindow) string {
	return batteryLink(selected, filtered, win, "")
}

// wakeTabURL links back from the Battery view to the wake timeline.
func wakeTabURL(selected map[string]bool, filtered bool, win wakeWindow) string {
	q := url.Values{}
	addDeviceFilter(q, selected, filtered)
	if win.Key == "" {
		q.Set("from", strconv.FormatInt(win.Start.Unix(), 10))
		q.Set("to", strconv.FormatInt(win.End.Unix(), 10))
	}
	return statsDevicesURL(q)
}

func (s *Server) handleBatteryTimeline(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	q := r.URL.Query()
	selected, filtered := wakeSelection(cfg, q)
	win := batteryWindowQuery(q, s.now())
	v := s.batteryView(cfg, s.now(), selected, filtered, win)
	v.Version, v.GoVersion = editorVersion(cfg)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := batteryTmpl.Execute(w, v); err != nil {
		slog.Error("battery view rendering failed", "error", err)
	}
}

func (s *Server) batteryView(cfg *Config, now time.Time, selected map[string]bool, filtered bool, win wakeWindow) *batteryView {
	loc := timezoneOf(cfg)
	span := win.End.Sub(win.Start)
	v := &batteryView{
		Nav:        navFor("Stats devices"),
		Breadcrumb: crumbPath(crumb{Label: "Stats"}, crumb{Label: "Devices"}),
		View:       "battery",
		WakeURL:    "/ui/system/stats/devices",
		BatteryURL: "/ui/system/stats/devices?view=battery",
		RangeTitle: batteryRangeTitle(win.Key),
		Start:      win.Start.In(loc).Format("Mon 02 Jan 15:04"),
		End:        win.End.In(loc).Format("Mon 02 Jan 15:04"),
	}
	if len(cfg.Devices) == 0 {
		v.EmptyNote = "No devices configured."
		return v
	}
	v.Filters = wakeFilters(cfg, selected)
	v.AllURL = batteryLink(map[string]bool{}, false, win, win.Key)
	v.NoneURL = batteryLink(map[string]bool{}, true, win, win.Key)
	v.BatteryURL = batteryLink(selected, filtered, win, win.Key)
	v.WakeURL = wakeTabURL(selected, filtered, win)
	v.WindowParams = wakeWindowParams(win)
	v.EarlierURL = batteryTimeLink(selected, filtered, win.Start.Add(-span), win.Start)
	laterStart, laterEnd := win.End, win.End.Add(span)
	if laterEnd.After(now) {
		laterEnd, laterStart = now, now.Add(-span)
	}
	if laterEnd.After(win.End) {
		v.CanLater = true
		v.LaterURL = batteryTimeLink(selected, filtered, laterStart, laterEnd)
	}
	if win.Key != "" {
		v.NowURL = batteryLink(selected, filtered, win, win.Key)
	} else {
		v.NowURL = batteryTimeLink(selected, filtered, now.Add(-span), now)
	}
	for _, p := range batteryRangePresets {
		v.Ranges = append(v.Ranges, wakeRangeLink{
			Key: p.Key, Label: p.Label, Active: win.Key == p.Key,
			URL: batteryLink(selected, filtered, win, p.Key),
		})
	}
	if filtered && len(selected) == 0 {
		v.EmptyNote = "No display selected. Use All or tick a display."
		return v
	}

	useDays := span > 30*24*time.Hour
	var lanes []batteryLaneData
	totalPoints := 0
	for i := range cfg.Devices {
		d := &cfg.Devices[i]
		if !selected[d.ID] {
			continue
		}
		lane := batteryLaneData{device: d, plan: s.devicePlan(cfg, d, loc),
			charges: s.readBatteryCharges(d.stateKey()), wakes: s.readWakeEvents(d.stateKey())}
		if useDays {
			for _, day := range s.readBatteryDays(d.stateKey(), loc, now) {
				t, err := time.ParseInLocation(metricDayLayout, day.Day, loc)
				if err != nil {
					continue
				}
				at := t.Add(12 * time.Hour).UTC()
				lane.samples = append(lane.samples, batterySample{Time: at, Percent: day.Percent, Volts: day.Volts})
			}
		} else {
			lane.samples = s.readBatterySamples(d.stateKey())
		}
		sort.SliceStable(lane.samples, func(a, b int) bool { return lane.samples[a].Time.Before(lane.samples[b].Time) })
		if batterySamplesIn(lane.samples, win.Start, win.End) > 0 {
			totalPoints++
		}
		lanes = append(lanes, lane)
	}
	v.HasData = totalPoints > 0
	if !v.HasData {
		v.EmptyNote = "No battery samples in the selected range."
		return v
	}
	v.Facts = batteryFacts(lanes, win, loc)
	v.Chart = batteryTimelineChartFor(lanes, win, loc)
	v.Chart.NowMS = now.UnixMilli()
	v.Recent, v.RecentNote = batteryPhaseRows(lanes, win, loc)
	return v
}

func batterySamplesIn(samples []batterySample, start, end time.Time) int {
	n := 0
	for _, sample := range samples {
		if !sample.Time.Before(start) && !sample.Time.After(end) {
			n++
		}
	}
	return n
}

// batterySeries picks the samples of one window and their start and end
// reading. It answers the in-window samples, the anchor before the window and
// whether percent readings exist.
func batterySeries(samples []batterySample, start, end time.Time) (in []batterySample, before *batterySample, hasPercent bool) {
	for i := range samples {
		sample := samples[i]
		if sample.Percent != nil {
			hasPercent = true
		}
		if sample.Time.After(end) {
			break
		}
		if sample.Time.Before(start) {
			cp := sample
			before = &cp
			continue
		}
		in = append(in, sample)
	}
	return in, before, hasPercent
}

func batteryValue(sample batterySample, percent bool) (float64, bool) {
	if percent {
		if sample.Percent == nil {
			return 0, false
		}
		return *sample.Percent, true
	}
	return parseVoltage(sample.Volts)
}

func batteryValueText(value float64, percent bool) string {
	if percent {
		return fmt.Sprintf("%.0f %%", value)
	}
	return fmt.Sprintf("%.2f V", value)
}

func batteryDeltaText(delta float64, percent bool) string {
	if percent {
		return fmt.Sprintf("%+.0f %%", delta)
	}
	return fmt.Sprintf("%+.2f V", delta)
}

func batteryTimelineChartFor(lanes []batteryLaneData, win wakeWindow, loc *time.Location) batteryTimelineChart {
	start, end := win.Start, win.End
	span := end.Sub(start)
	plotW := wakeChartRight - wakeChartLeft
	xAt := func(t time.Time) float64 {
		return wakeChartLeft + t.Sub(start).Seconds()/span.Seconds()*plotW
	}
	axisY := batteryLaneTop + float64(len(lanes))*batteryLaneHeight + 8
	chart := batteryTimelineChart{
		Width: wakeChartWidth, Height: axisY + 36,
		Left: wakeChartLeft, Right: wakeChartRight,
		AxisY: axisY, LabelY: axisY + 20,
		NightY: 12, NightHeight: axisY - 12,
		FromMS: start.UnixMilli(), ToMS: end.UnixMilli(),
		Ticks: wakeTimeTicks(start, end, loc),
	}
	for i, lane := range lanes {
		top := batteryLaneTop + float64(i)*batteryLaneHeight
		plotTop, plotBottom := top+42, top+42+batteryTimelineChartHeight
		in, before, hasPercent := batterySeries(lane.samples, start, end)
		row := batteryTimelineLane{
			Name: lane.device.ID, Meta: lane.device.Profile + " · no data",
			Top: top, Base: plotBottom, NameY: top + 16, MetaY: top + 30,
			PlotTop: plotTop, PlotBottom: plotBottom,
			Windows: planWindowBands(lane.plan, start, end, loc, xAt, plotTop-4, plotBottom-plotTop+8),
		}
		for _, charge := range lane.charges {
			a, b := charge.Start, charge.End
			if !b.After(a) || b.Before(start) || a.After(end) {
				continue
			}
			if a.Before(start) {
				a = start
			}
			if b.After(end) {
				b = end
			}
			title := "charging " + a.In(loc).Format("15:04") + "–" + b.In(loc).Format("15:04")
			row.Charges = append(row.Charges, batteryTimelineCharge{
				X: xAt(a), Y: plotTop, Width: xAt(b) - xAt(a), Height: plotBottom - plotTop, Title: title,
			})
		}
		if len(in) == 0 {
			row.NoData = &wakeNoData{
				X: wakeChartLeft, Y: plotTop, Width: plotW, Height: plotBottom - plotTop,
				LabelX: wakeChartLeft + 5, LabelY: plotTop + 14, Label: "no battery samples",
			}
			chart.Lanes = append(chart.Lanes, row)
			continue
		}
		values := make([]struct {
			at    time.Time
			value float64
		}, 0, len(in))
		for _, sample := range in {
			if value, ok := batteryValue(sample, hasPercent); ok {
				values = append(values, struct {
					at    time.Time
					value float64
				}{sample.Time, value})
			}
		}
		if len(values) == 0 {
			row.NoData = &wakeNoData{
				X: wakeChartLeft, Y: plotTop, Width: plotW, Height: plotBottom - plotTop,
				LabelX: wakeChartLeft + 5, LabelY: plotTop + 14, Label: "no battery samples",
			}
			chart.Lanes = append(chart.Lanes, row)
			continue
		}
		minV, maxV := 0.0, 100.0
		if !hasPercent {
			minV, maxV = values[0].value, values[0].value
			for _, p := range values[1:] {
				if p.value < minV {
					minV = p.value
				}
				if p.value > maxV {
					maxV = p.value
				}
			}
			pad := 0.1
			if maxV-minV < 0.2 {
				pad = 0.05
			}
			minV -= pad
			maxV += pad
		}
		yAt := func(v float64) float64 {
			if maxV <= minV {
				return (plotTop + plotBottom) / 2
			}
			return plotBottom - (v-minV)/(maxV-minV)*(plotBottom-plotTop)
		}
		var pts []string
		for _, p := range values {
			x, y := xAt(p.at), yAt(p.value)
			pts = append(pts, strconv.FormatFloat(x, 'f', 1, 64)+","+strconv.FormatFloat(y, 'f', 1, 64))
		}
		row.Points = strings.Join(pts, " ")
		startV, startOK := batteryValue(in[0], hasPercent)
		if before != nil {
			if v, ok := batteryValue(*before, hasPercent); ok {
				startV, startOK = v, true
			}
		}
		if !startOK {
			startV = 0
		}
		endSample := in[len(in)-1]
		endV, endOK := batteryValue(endSample, hasPercent)
		if !endOK {
			endV = startV
		}
		row.StartLabel = batteryValueText(startV, hasPercent)
		row.EndLabel = batteryValueText(endV, hasPercent)
		row.StartX, row.StartY = wakeChartLeft+4, plotTop-5
		row.EndX, row.EndY = wakeChartRight-4, plotTop-5
		row.Meta = lane.device.Profile + " · " + batteryDeltaText(endV-startV, hasPercent)
		chart.Lanes = append(chart.Lanes, row)
	}
	return chart
}

func batteryFacts(lanes []batteryLaneData, win wakeWindow, loc *time.Location) []wakeFact {
	count := 0
	charges := 0
	lowest := 0.0
	lowDevice, lowAt := "", time.Time{}
	foundLowest := false
	for _, lane := range lanes {
		in, _, hasPercent := batterySeries(lane.samples, win.Start, win.End)
		if len(in) == 0 {
			continue
		}
		hasValue := false
		for _, sample := range in {
			if value, ok := batteryValue(sample, hasPercent); ok {
				hasValue = true
				if hasPercent && (!foundLowest || value < lowest) {
					lowest, lowDevice, lowAt, foundLowest = value, lane.device.ID, sample.Time, true
				}
			}
		}
		if hasValue {
			count++
		}
		for _, charge := range lane.charges {
			if charge.Start.Before(win.End) && charge.End.After(win.Start) {
				charges++
			}
		}
	}
	facts := []wakeFact{
		{Label: "Displays", Value: strconv.Itoa(count), Note: "with battery samples"},
		{Label: "Charges", Value: strconv.Itoa(charges), Note: "in range"},
	}
	if lowDevice != "" {
		facts = append(facts, wakeFact{Label: "Lowest SoC", Value: fmt.Sprintf("%.0f %%", lowest),
			Note: lowDevice + ", " + lowAt.In(loc).Format("15:04")})
	}
	return facts
}

// batteryPhaseRows lists the newest wake phases whose two wake rows carry a
// battery reading, with the battery the phase used.
func batteryPhaseRows(lanes []batteryLaneData, win wakeWindow, loc *time.Location) ([]batteryPhaseRow, string) {
	var rows []batteryPhaseRow
	for _, lane := range lanes {
		events := append([]wakeEvent(nil), lane.wakes...)
		sort.SliceStable(events, func(a, b int) bool { return events[a].At.Before(events[b].At) })
		phases := wakePhases(events)
		for i := 0; i+1 < len(phases); i++ {
			p, next := phases[i], phases[i+1]
			if p.start.At.Before(win.Start) || p.start.At.After(win.End) {
				continue
			}
			used := wakeBatteryDelta(p.start, next.start)
			if used == "" {
				continue
			}
			dur := next.start.At.Sub(p.start.At)
			sleep := dur
			if p.start.AwakeMS > 0 {
				sleep -= time.Duration(p.start.AwakeMS) * time.Millisecond
			}
			if sleep < 0 {
				sleep = 0
			}
			timeLayout := "15:04:05"
			if win.End.Sub(win.Start) > 24*time.Hour {
				timeLayout = "02 Jan 15:04"
			}
			rows = append(rows, batteryPhaseRow{
				at: p.start.At, Time: p.start.At.In(loc).Format(timeLayout), Device: lane.device.ID, Type: lane.device.Profile,
				Phase: waitText(dur), Awake: wakeDuration(p.start.AwakeMS), Sleep: waitText(sleep),
				Used: used, Timer: wakeTimerText(p.start), Page: wakePageText(p.start),
			})
		}
	}
	if len(rows) == 0 {
		return nil, "No wake phase carries a battery reading yet. They start with the next sync."
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].at.After(rows[j].at) })
	if len(rows) > 10 {
		rows = rows[:10]
	}
	return rows, ""
}
