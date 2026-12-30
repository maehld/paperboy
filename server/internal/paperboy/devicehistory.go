package paperboy

import (
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"time"
)

// The device editor draws the battery history and the activity behind it
// (issue #558). The server builds the points and the display texts, so the
// template holds no arithmetic.

const (
	chartWidth  = 320.0
	chartHeight = 140.0
	chartLeft   = 42.0
	chartRight  = 8.0
	chartTop    = 10.0
	chartBottom = 20.0
)

// deviceHistory is what the editor panel shows below the device card.
type deviceHistory struct {
	Battery      *batteryChart
	BatteryNote  string
	Year         *batteryChart
	Summary      activitySummary
	Days         []activityRow
	Months       []activityRow
	ActivityNote string
	// TimelineURL links the Stats Devices page with this display preselected
	// (issue #1002).
	TimelineURL string
}

// batteryChart is one curve with its axes and its summary values.
type batteryChart struct {
	Points     []chartPoint
	Ticks      []chartTick
	Scale      string // "Charge" or "Cell voltage"
	Current    string
	Range      string
	Start      string
	End        string
	AxisX1     float64 // left edge of the grid lines
	AxisX2     float64 // right edge of the grid lines
	ViewWidth  float64
	ViewHeight float64
}

type chartPoint struct {
	X float64
	Y float64
}

type chartTick struct {
	Y     float64
	Label string
}

// activitySummary is the headline of the wake statistics.
type activitySummary struct {
	Wakes   string
	Redraws string
	Share   string
	Reasons []activityReason
}

type activityReason struct {
	Label string
	Count string
}

// activityRow is one day or one month of the activity table.
type activityRow struct {
	Period  string
	Wakes   string
	Redraws string
	Reasons string
}

// chartValue is one point of a series with a numeric scale.
type chartValue struct {
	at    time.Time
	value float64
}

// deviceHistoryOf builds the panel for one device. It copies the state under
// the lock, so the caller needs no further synchronization.
func (s *Server) deviceHistoryOf(cfg *Config, id string, now time.Time) *deviceHistory {
	loc := cfg.Timezone
	if loc == nil {
		loc = time.UTC
	}
	key := ""
	for i := range cfg.Devices {
		if cfg.Devices[i].ID == id {
			key = cfg.Devices[i].stateKey()
			break
		}
	}
	if key == "" {
		if list, err := deviceFileList(cfg.DevicesDir); err == nil {
			for _, f := range list {
				if f.ID != id || f.MAC == "" {
					continue
				}
				key, _ = deviceStateKey(f.MAC)
				break
			}
		}
	}
	var battery []batterySample
	var days []batteryDay
	var wakes []wakeDay
	var months []wakeMonth
	var legacyBattery []batterySample
	var legacyDays []batteryDay
	if key != "" {
		s.mu.Lock()
		if st := s.state[key]; st != nil {
			legacyBattery = cloneBatterySamples(st.BatteryHistory)
			legacyDays = cloneBatteryDays(st.BatteryDays)
			wakes = cloneWakeDays(st.WakeDays)
			months = cloneWakeMonths(st.WakeMonths)
		}
		s.mu.Unlock()
		battery = s.readBatterySamples(key)
		if len(battery) == 0 {
			battery = legacyBattery
		}
		days = s.readBatteryDays(key, loc, now)
		if len(days) == 0 {
			days = legacyDays
		}
	}
	h := buildDeviceHistory(battery, days, wakes, months, loc, now)
	h.TimelineURL = wakeTimelineURL(id)
	return h
}

// wakeTimelineURL is the Stats Devices page with one display preselected
// (issue #1002).
func wakeTimelineURL(id string) string {
	return "/ui/system/stats/devices?filter=1&device=" + url.QueryEscape(id)
}

// buildDeviceHistory turns the stored series into the view of the panel.
func buildDeviceHistory(battery []batterySample, days []batteryDay, wakes []wakeDay, months []wakeMonth, loc *time.Location, now time.Time) *deviceHistory {
	h := &deviceHistory{}
	h.Battery, h.BatteryNote = hourlyBatteryChart(battery, loc)
	if year := dailyBatteryChart(days, loc, now); year != nil {
		h.Year = year
	}
	h.Summary, h.Days, h.Months = activityView(wakes, months, loc)
	if len(h.Days) == 0 && len(h.Months) == 0 {
		h.ActivityNote = "No syncs recorded yet."
	}
	return h
}

// hourlyBatteryChart draws the last month of hourly samples. It prefers the
// fuel gauge's percentage and falls back to the cell voltage.
func hourlyBatteryChart(samples []batterySample, loc *time.Location) (*batteryChart, string) {
	if len(samples) == 0 {
		return nil, "No battery samples yet."
	}
	var charges, volts []chartValue
	for _, sample := range samples {
		if sample.Percent != nil {
			charges = append(charges, chartValue{at: sample.Time, value: *sample.Percent})
		}
		if value, ok := parseVoltage(sample.Volts); ok {
			volts = append(volts, chartValue{at: sample.Time, value: value})
		}
	}
	switch {
	case len(charges) >= 2:
		return newBatteryChart(charges, "Charge", loc), ""
	case len(volts) >= 2:
		return newBatteryChart(volts, "Cell voltage", loc), ""
	case len(charges)+len(volts) == 0:
		return nil, "No readable battery value in the samples yet."
	}
	return nil, "Waiting for the second hourly sample."
}

// dailyBatteryChart draws the daily averages once they reach back further than
// the hourly month. It answers nil while the hourly curve covers the whole
// history.
func dailyBatteryChart(days []batteryDay, loc *time.Location, now time.Time) *batteryChart {
	if len(days) < 2 {
		return nil
	}
	oldest, err := time.ParseInLocation("2006-01-02", days[0].Day, loc)
	for _, day := range days[1:] {
		at, parseErr := time.ParseInLocation("2006-01-02", day.Day, loc)
		if parseErr == nil && (err != nil || at.Before(oldest)) {
			oldest, err = at, nil
		}
	}
	if err != nil || !oldest.Before(now.In(loc).AddDate(0, 0, -30)) {
		return nil
	}
	var charges, volts []chartValue
	for _, day := range days {
		at, err := time.ParseInLocation("2006-01-02", day.Day, loc)
		if err != nil {
			continue
		}
		if day.Percent != nil {
			charges = append(charges, chartValue{at: at, value: *day.Percent})
		}
		if value, ok := parseVoltage(day.Volts); ok {
			volts = append(volts, chartValue{at: at, value: value})
		}
	}
	switch {
	case len(charges) >= 2:
		return newBatteryChart(charges, "Charge", loc)
	case len(volts) >= 2:
		return newBatteryChart(volts, "Cell voltage", loc)
	}
	return nil
}

// newBatteryChart maps a series into the chart rectangle and builds its axes.
func newBatteryChart(values []chartValue, scale string, loc *time.Location) *batteryChart {
	sort.Slice(values, func(i, j int) bool { return values[i].at.Before(values[j].at) })
	low, high := values[0].value, values[0].value
	for _, v := range values[1:] {
		low = math.Min(low, v.value)
		high = math.Max(high, v.value)
	}
	lo, hi := paddedRange(low, high, scale == "Charge")
	decimals := 2
	if scale == "Charge" {
		decimals = 0
		if high-low < 3 {
			decimals = 1
		}
	}
	valueText := func(v float64) string { return chartValueText(v, scale, decimals) }
	first, last := values[0].at, values[len(values)-1].at
	span := last.Sub(first).Hours()
	plotW := chartWidth - chartLeft - chartRight
	plotH := chartHeight - chartTop - chartBottom
	xAt := func(t time.Time) float64 {
		if span <= 0 {
			return chartLeft
		}
		return chartLeft + t.Sub(first).Hours()/span*plotW
	}
	yAt := func(v float64) float64 {
		if hi <= lo {
			return chartTop + plotH/2
		}
		return chartTop + (hi-v)/(hi-lo)*plotH
	}
	format := "02 Jan 15:04"
	if last.Sub(first) > 60*24*time.Hour {
		format = "02 Jan 2006"
	}
	chart := &batteryChart{Scale: scale, Current: valueText(values[len(values)-1].value),
		Range: chartRangeText(low, high, scale, decimals),
		Start: first.In(loc).Format(format), End: last.In(loc).Format(format),
		AxisX1: chartLeft, AxisX2: chartWidth - chartRight,
		ViewWidth: chartWidth, ViewHeight: chartHeight}
	for _, v := range values {
		chart.Points = append(chart.Points, chartPoint{X: xAt(v.at), Y: yAt(v.value)})
	}
	for _, v := range []float64{lo, (lo + hi) / 2, hi} {
		chart.Ticks = append(chart.Ticks, chartTick{Y: yAt(v), Label: valueText(v)})
	}
	return chart
}

// paddedRange widens the measured values so the curve does not touch the frame.
// A percentage stays inside 0 and 100.
func paddedRange(low, high float64, percent bool) (float64, float64) {
	pad := math.Max(0.02, (high-low)*0.1)
	if percent {
		pad = math.Max(1, (high-low)*0.1)
	}
	lo, hi := low-pad, high+pad
	if percent {
		lo = math.Max(0, lo)
		hi = math.Min(100, hi)
	}
	if hi-lo < 1 {
		if lo <= 0 {
			hi = lo + 1
		} else {
			lo = hi - 1
		}
	}
	return lo, hi
}

// chartValueText prints one value with the unit of its scale.
func chartValueText(v float64, scale string, decimals int) string {
	if scale == "Charge" {
		return fmt.Sprintf("%.*f %%", decimals, v)
	}
	return fmt.Sprintf("%.2f V", v)
}

// chartRangeText names the measured minimum and maximum without repeating the
// unit.
func chartRangeText(low, high float64, scale string, decimals int) string {
	if scale == "Charge" {
		return fmt.Sprintf("%.*f–%.*f %%", decimals, low, decimals, high)
	}
	return fmt.Sprintf("%.2f–%.2f V", low, high)
}

// activityView builds the headline and the daily and monthly rows, newest
// first.
func activityView(days []wakeDay, months []wakeMonth, loc *time.Location) (activitySummary, []activityRow, []activityRow) {
	total := wakeDay{Reasons: map[string]int{}}
	for _, day := range days {
		total.Wakes += day.Wakes
		total.Redraws += day.Redraws
		total.Reasons = addCounts(total.Reasons, day.Reasons)
	}
	summary := activitySummary{
		Wakes:   strconv.Itoa(total.Wakes),
		Redraws: strconv.Itoa(total.Redraws),
		Share:   shareText(total.Redraws, total.Wakes),
		Reasons: reasonRows(total.Reasons),
	}
	daily := make([]activityRow, 0, len(days))
	for i := len(days) - 1; i >= 0; i-- {
		day := days[i]
		at, err := time.ParseInLocation("2006-01-02", day.Day, loc)
		label := day.Day
		if err == nil {
			label = at.Format("Mon 02 Jan")
		}
		daily = append(daily, activityRow{Period: label, Wakes: strconv.Itoa(day.Wakes),
			Redraws: strconv.Itoa(day.Redraws), Reasons: reasonText(day.Reasons)})
	}
	monthly := make([]activityRow, 0, len(months))
	for i := len(months) - 1; i >= 0; i-- {
		month := months[i]
		at, err := time.ParseInLocation("2006-01", month.Month, loc)
		label := month.Month
		if err == nil {
			label = at.Format("Jan 2006")
		}
		monthly = append(monthly, activityRow{Period: label, Wakes: strconv.Itoa(month.Wakes),
			Redraws: strconv.Itoa(month.Redraws), Reasons: reasonText(month.Reasons)})
	}
	return summary, daily, monthly
}

// reasonRows lists the wake reasons in the order the firmware uses them.
func reasonRows(counts map[string]int) []activityReason {
	if len(counts) == 0 {
		return nil
	}
	var rows []activityReason
	for _, reason := range wakeReasons {
		if n := counts[reason]; n > 0 {
			rows = append(rows, activityReason{Label: reasonLabel(reason), Count: strconv.Itoa(n)})
		}
	}
	var rest []string
	for reason, n := range counts {
		if n > 0 && !knownWakeReason(reason) {
			rest = append(rest, reason)
		}
	}
	sort.Strings(rest)
	for _, reason := range rest {
		rows = append(rows, activityReason{Label: reason, Count: strconv.Itoa(counts[reason])})
	}
	return rows
}

// reasonText joins the reasons of one day or month for the table.
func reasonText(counts map[string]int) string {
	rows := reasonRows(counts)
	if len(rows) == 0 {
		return "–"
	}
	text := ""
	for i, row := range rows {
		if i > 0 {
			text += " · "
		}
		text += row.Label + " " + row.Count
	}
	return text
}

// shareText prints the redraw share of all wakes.
func shareText(redraws, wakes int) string {
	if wakes <= 0 {
		return "–"
	}
	return fmt.Sprintf("%.0f %%", 100*float64(redraws)/float64(wakes))
}

// addCounts adds the counts of src to dst and returns dst.
func addCounts(dst map[string]int, src map[string]int) map[string]int {
	if dst == nil {
		dst = map[string]int{}
	}
	for reason, n := range src {
		dst[reason] += n
	}
	return dst
}

// knownWakeReason reports whether the firmware names this reason.
func knownWakeReason(reason string) bool {
	for _, known := range wakeReasons {
		if known == reason {
			return true
		}
	}
	return false
}

// normalizeWakeReason maps an unknown or empty reason to "other", so the ring
// and the daily buckets name the same reason.
func normalizeWakeReason(reason string) string {
	if !knownWakeReason(reason) || reason == "" {
		return "other"
	}
	return reason
}

// reasonLabel prints a wake reason for the operator.
func reasonLabel(reason string) string {
	switch reason {
	case "powercycle":
		return "power cycle"
	}
	return reason
}

// cloneBatterySamples detaches the panel from the state lock.
func cloneBatterySamples(source []batterySample) []batterySample {
	out := make([]batterySample, len(source))
	for i, sample := range source {
		out[i] = sample
		out[i].MAH = copyFloat(sample.MAH)
		out[i].Percent = copyFloat(sample.Percent)
	}
	return out
}

// cloneBatteryDays detaches the daily archive from the state lock.
func cloneBatteryDays(source []batteryDay) []batteryDay {
	out := make([]batteryDay, len(source))
	for i, day := range source {
		out[i] = day
		out[i].Percent = copyFloat(day.Percent)
	}
	return out
}

// cloneWakeDays detaches the daily counters and their maps.
func cloneWakeDays(source []wakeDay) []wakeDay {
	out := make([]wakeDay, len(source))
	for i, day := range source {
		out[i] = day
		out[i].Reasons = copyCounts(day.Reasons)
	}
	return out
}

// cloneWakeMonths detaches the monthly counters and their maps.
func cloneWakeMonths(source []wakeMonth) []wakeMonth {
	out := make([]wakeMonth, len(source))
	for i, month := range source {
		out[i] = month
		out[i].Reasons = copyCounts(month.Reasons)
	}
	return out
}

func copyCounts(source map[string]int) map[string]int {
	if source == nil {
		return nil
	}
	out := make(map[string]int, len(source))
	for key, n := range source {
		out[key] = n
	}
	return out
}
