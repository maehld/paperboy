package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// historySources are the groups of /api/history/energy the history widget
// shows. All but the loadpoints are fetched grouped, so evcc sums the devices
// of a group (its energy page does the same); a page picks one loadpoint's
// series by index.
type historySource struct {
	group   string
	grouped bool
}

var historySources = map[string]historySource{
	"pv":        {"pv", true},
	"battery":   {"battery", true},
	"grid":      {"grid", true},
	"home":      {"home", true},
	"loadpoint": {"loadpoint", false},
}

// historyOrder keeps the fetch order (and the first error) deterministic.
var historyOrder = []string{"pv", "battery", "grid", "home", "loadpoint"}

// energyPoint is one bucket of the energy history, in kWh. evcc buckets in its
// own timezone; at is the start of the bucket and its date is what the range
// comparisons use.
type energyPoint struct {
	at           time.Time
	energy       float64
	returnEnergy float64 // battery discharge, grid export, otherwise 0
}

// date is the bucket's day in evcc's timezone, YYYY-MM-DD.
func (p energyPoint) date() string { return p.at.Format("2006-01-02") }

// seriesKey disambiguates duplicate titles by their 1-based occurrence, so a
// later series does not overwrite an earlier one with the same title.
func seriesKey(title string, occurrence int) string {
	if occurrence <= 1 {
		return title
	}
	return fmt.Sprintf("%s#%d", title, occurrence)
}

// loadpointKey is the key of one loadpoint series. occurrence is the 1-based
// count of loadpoints with the same title, so duplicate titles keep their own
// series.
func loadpointKey(title string, occurrence int) string {
	return "loadpoint:" + seriesKey(title, occurrence)
}

// historyFetchRange returns the start of the day and hour buckets for a
// refresh at now. The day buckets start one day before 1 January of the
// previous year, so last_year is complete in every calendar and timezone
// situation. Two days of hours answer the charts of today and yesterday.
func historyFetchRange(now time.Time) (dayFrom, hourFrom time.Time) {
	dayFrom = time.Date(now.Year()-1, time.January, 1, 0, 0, 0, 0, now.Location()).AddDate(0, 0, -1)
	hourFrom = now.Add(-48 * time.Hour)
	return dayFrom, hourFrom
}

// fetchHistory reads the energy of every source: day buckets for the periods
// of the history and chart widgets and two days of hour buckets for the hourly
// charts.
func (e *evcc) fetchHistory(ctx context.Context) (map[string][]energyPoint, map[string][]energyPoint, error) {
	now := time.Now()
	dayFrom, hourFrom := historyFetchRange(now)

	days := map[string][]energyPoint{}
	hours := map[string][]energyPoint{}
	var first error
	for _, source := range historyOrder {
		spec := historySources[source]
		if err := e.collect(ctx, source, spec, "day", dayFrom, now, days); err != nil && first == nil {
			first = err
		}
		if err := e.collect(ctx, source, spec, "hour", hourFrom, now, hours); err != nil && first == nil {
			first = err
		}
	}
	return days, hours, first
}

// collect reads one group and adds its series to out.
func (e *evcc) collect(ctx context.Context, source string, spec historySource, aggregate string, from, to time.Time, out map[string][]energyPoint) error {
	series, err := e.fetchHistoryGroup(ctx, spec.group, spec.grouped, aggregate, from, to)
	if err != nil {
		return err
	}
	if spec.grouped {
		out[source] = mergePoints(series)
		return nil
	}
	for title, list := range series {
		out["loadpoint:"+title] = list
	}
	return nil
}

// fetchHistoryGroup reads one group; the answer is keyed by the series title.
func (e *evcc) fetchHistoryGroup(ctx context.Context, group string, grouped bool, aggregate string, from, to time.Time) (map[string][]energyPoint, error) {
	q := url.Values{
		"from":      {from.Format(time.RFC3339)},
		"to":        {to.Format(time.RFC3339)},
		"aggregate": {aggregate},
		"group":     {group},
	}
	if grouped {
		q.Set("grouped", "true")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.base+"/api/history/energy?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from /api/history/energy?group=%s", resp.StatusCode, group)
	}
	return parseHistory(body)
}

// historyAnswer is one series of the answer; evcc wraps the array in
// "result" in older versions.
type historyAnswer []struct {
	Title string `json:"title"`
	Group string `json:"group"`
	Data  []struct {
		Start        string  `json:"start"`
		Energy       float64 `json:"energy"`
		ReturnEnergy float64 `json:"returnEnergy"`
	} `json:"data"`
}

func parseHistory(body []byte) (map[string][]energyPoint, error) {
	var wrapped struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(body, &wrapped); err == nil && len(wrapped.Result) > 0 && wrapped.Result[0] == '[' {
		body = wrapped.Result
	}
	var answer historyAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("invalid /api/history/energy: %w", err)
	}
	out := map[string][]energyPoint{}
	counts := map[string]int{}
	for _, s := range answer {
		title := s.Title
		if title == "" {
			title = s.Group
		}
		counts[title]++
		key := seriesKey(title, counts[title])
		list := make([]energyPoint, 0, len(s.Data))
		for _, d := range s.Data {
			t, err := time.Parse(time.RFC3339, d.Start)
			if err != nil {
				return nil, fmt.Errorf("invalid /api/history/energy: %w", err)
			}
			list = append(list, energyPoint{at: t, energy: d.Energy, returnEnergy: d.ReturnEnergy})
		}
		out[key] = list
	}
	return out, nil
}

// mergePoints adds the series of a group bucket by bucket, as evcc's grouped
// answer would.
func mergePoints(series map[string][]energyPoint) []energyPoint {
	sums := map[time.Time]energyPoint{}
	for _, list := range series {
		for _, p := range list {
			s := sums[p.at]
			s.at = p.at
			s.energy += p.energy
			s.returnEnergy += p.returnEnergy
			sums[p.at] = s
		}
	}
	out := make([]energyPoint, 0, len(sums))
	for _, p := range sums {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at.Before(out[j].at) })
	return out
}

// historyFingerprint covers the newest day of every series, which is the only
// bucket that moves between two refreshes.
func historyFingerprint(days map[string][]energyPoint) string {
	keys := make([]string, 0, len(days))
	for k := range days {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		list := days[k]
		if len(list) == 0 {
			continue
		}
		last := list[len(list)-1]
		fmt.Fprintf(&b, "%s=%s:%.1f/%.1f;", k, last.date(), last.energy, last.returnEnergy)
	}
	return b.String()
}

// watchHistory refreshes the energy history every history_refresh; state and
// history have their own loops because a year of buckets must not delay the
// state poll.
func (e *evcc) watchHistory(ctx context.Context, notify func(widgets ...string)) {
	var last string
	var next time.Time
	for {
		if !next.IsZero() {
			if !e.histDemand.Wait(ctx, 0) {
				return
			}
			if wait := time.Until(next); wait > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
				continue
			}
		}
		days, hours, err := e.fetchHistory(ctx)
		e.mu.Lock()
		if err != nil {
			if e.histErr == nil || err.Error() != e.histErr.Error() {
				fmt.Fprintln(os.Stderr, "evcc history:", err)
			}
			e.histErr = err
			// A group that failed this time keeps the values of the last
			// successful read, like the other widgets serve stale data.
			for key, list := range e.hist {
				if _, ok := days[key]; !ok {
					days[key] = list
				}
			}
			for key, list := range e.hours {
				if _, ok := hours[key]; !ok {
					hours[key] = list
				}
			}
			e.hist, e.hours = days, hours
		} else {
			e.hist, e.hours, e.histErr, e.histAt = days, hours, nil, time.Now()
		}
		e.mu.Unlock()
		if err == nil {
			sum := historyFingerprint(days)
			if last != "" && sum != last {
				notify("history")
			}
			last = sum
		}
		select {
		case <-e.histReady:
		default:
			close(e.histReady)
		}
		next = time.Now().Add(e.historyRefresh)
	}
}

// errHistoryStale marks a failed history refresh whose data is older than
// stale_after.
var errHistoryStale = errors.New("evcc history is stale")

// historyData returns the last day and hour buckets and the error of the last
// refresh. A failed refresh older than stale_after drops the buckets and
// reports a stale error.
func (e *evcc) historyData() (map[string][]energyPoint, map[string][]energyPoint, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.histErr != nil && e.staleAfter > 0 && !e.histAt.IsZero() {
		if age := time.Since(e.histAt); age > e.staleAfter {
			return nil, nil, fmt.Errorf("%w: last update %s ago: %w", errHistoryStale, age.Round(time.Second), e.histErr)
		}
	}
	return e.hist, e.hours, e.histErr
}

// historyUnavailable returns the error of a history that cannot answer: still
// loading, the failed refresh, or stale data after a failed refresh.
func historyUnavailable(err error) error {
	if err == nil {
		return errors.New("evcc history is still loading")
	}
	if errors.Is(err, errHistoryStale) {
		return err
	}
	return fmt.Errorf("evcc history: %w", err)
}

// historyRow is one period of the widget; from is inclusive, to exclusive.
type historyRow struct {
	label, short string
	from, to     string
}

// today is the date range of the request's day, from inclusive and to
// exclusive: the widget and the daily values use the same range.
func (e *evcc) today() (from, to string) {
	now := e.req.Now.In(e.req.Location())
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return date(day), date(day.AddDate(0, 0, 1))
}

// periods are the periods of the history widgets. "now" reads /api/state; the
// rest read the day buckets of the energy history.
var periods = []any{"now", "today", "yesterday", "week", "last_week", "month", "last_month", "year", "last_year"}

// periodRange returns the date range of a period, from inclusive and to
// exclusive, the way the history widget counts its rows.
func (e *evcc) periodRange(period string) (from, to string, ok bool) {
	now := e.req.Now.In(e.req.Location())
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	monday := day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	year := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location())
	switch period {
	case "today":
		return date(day), date(day.AddDate(0, 0, 1)), true
	case "yesterday":
		return date(day.AddDate(0, 0, -1)), date(day), true
	case "week":
		return date(monday), date(day.AddDate(0, 0, 1)), true
	case "last_week":
		return date(monday.AddDate(0, 0, -7)), date(monday), true
	case "month":
		return date(month), date(day.AddDate(0, 0, 1)), true
	case "last_month":
		return date(month.AddDate(0, -1, 0)), date(month), true
	case "year":
		return date(year), date(day.AddDate(0, 0, 1)), true
	case "last_year":
		return date(year.AddDate(-1, 0, 0)), date(year), true
	}
	return "", "", false
}

func (e *evcc) historyRows() []historyRow {
	now := e.req.Now.In(e.req.Location())
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	// The week starts on Monday, like the calendar plugin does for German.
	monday := day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	year := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location())
	today, tomorrow := e.today()
	return []historyRow{
		{e.t("Heute", "Today"), e.t("Heute", "Today"), today, tomorrow},
		{e.t("Gestern", "Yesterday"), e.t("Gestern", "Yesterday"), date(day.AddDate(0, 0, -1)), today},
		{e.t("Diese Woche", "This week"), e.t("Woche", "Week"), date(monday), tomorrow},
		{e.t("Letzte Woche", "Last week"), e.t("Vorwoche", "Last week"), date(monday.AddDate(0, 0, -7)), date(monday)},
		{e.t("Dieser Monat", "This month"), e.t("Monat", "Month"), date(month), tomorrow},
		{e.t("Letzter Monat", "Last month"), e.t("Vormonat", "Last month"), date(month.AddDate(0, -1, 0)), date(month)},
		{e.t("Dieses Jahr", "This year"), e.t("Jahr", "Year"), date(year), tomorrow},
	}
}

func date(t time.Time) string { return t.Format("2006-01-02") }

// historyHeading names the source and, for a battery or the grid, which of
// the two values the rows show.
func (e *evcc) historyHeading(source, metric string) string {
	switch source {
	case "pv":
		return e.t("PV-Ertrag", "PV yield")
	case "home":
		return e.t("Hausverbrauch", "Home consumption")
	case "battery":
		if metric == "return" {
			return e.t("Akku entladen", "Battery discharged")
		}
		return e.t("Akku laden", "Battery charged")
	case "grid":
		if metric == "return" {
			return e.t("Einspeisung", "Export")
		}
		return e.t("Netzbezug", "Grid import")
	}
	return source
}

// loadpointSeriesKey returns the history key of the loadpoint at index i. The
// occurrence counts loadpoints with the same title in /api/state order, which
// matches the disambiguated series of the history answer.
func (e *evcc) loadpointSeriesKey(i int) string {
	title := e.cur.Loadpoints[i].Title
	occurrence := 0
	for j := 0; j <= i; j++ {
		if e.cur.Loadpoints[j].Title == title {
			occurrence++
		}
	}
	return loadpointKey(title, occurrence)
}

// historyValues resolves the widget's source, its heading and the values of the
// last refresh: day buckets, or hour buckets for the hourly charts.
func (e *evcc) historyValues(w plugin.WidgetRequest, hourly bool) (string, string, []energyPoint, error) {
	source := w.Arg().String("source", "pv")
	metric := w.Arg().String("metric", "energy")
	if _, ok := historySources[source]; !ok {
		return "", "", nil, fmt.Errorf("%w %q for the history widget", plugin.ErrUnknownWidget, source)
	}
	if metric == "return" && source != "battery" && source != "grid" {
		return "", "", nil, errors.New("metric: return is only available for battery and grid")
	}
	heading := e.historyHeading(source, metric)
	key := source
	if source == "loadpoint" {
		lp, err := e.loadpoint(w)
		if err != nil {
			return "", "", nil, err
		}
		key, heading = e.loadpointSeriesKey(w.Arg().Int("index", 0)), lp.Title
	}
	days, hours, histErr := e.historyData()
	values := days
	if hourly {
		values = hours
	}
	if values == nil {
		return "", "", nil, historyUnavailable(histErr)
	}
	list, ok := values[key]
	if !ok {
		if histErr != nil {
			return "", "", nil, historyUnavailable(histErr)
		}
		return "", "", nil, fmt.Errorf("evcc has no history for %s", heading)
	}
	return metric, heading, list, nil
}

// sum adds the rows of a period.
func (e *evcc) historySum(list []energyPoint, row historyRow, metric string) float64 {
	var sum float64
	for _, d := range list {
		if d.date() < row.from || d.date() >= row.to {
			continue
		}
		if metric == "return" {
			sum += d.returnEnergy
		} else {
			sum += d.energy
		}
	}
	return sum
}

// historyToday adds today's bucket of one series, the day the history widget
// shows as "Today". ok is false while the history has no such series: evcc has
// no energy database or reports no meter for it. A series without a bucket for
// today is zero, not missing.
func (e *evcc) historyToday(key, metric string) (float64, bool) {
	days, _, _ := e.historyData()
	list, ok := days[key]
	if !ok {
		return 0, false
	}
	from, to := e.today()
	return e.historySum(list, historyRow{from: from, to: to}, metric), true
}

// chargeToday is the energy charged today: one loadpoint with index, all
// loadpoints of /api/state without it (ADR 0120). A loadpoint without a series
// in the history is left out; without any series the answer is missing.
func (e *evcc) chargeToday(index int, one bool) (float64, bool) {
	if one {
		if index < 0 || index >= len(e.cur.Loadpoints) {
			return 0, false
		}
		return e.historyToday(e.loadpointSeriesKey(index), "energy")
	}
	var sum float64
	found := false
	for i := range e.cur.Loadpoints {
		if v, ok := e.historyToday(e.loadpointSeriesKey(i), "energy"); ok {
			sum += v
			found = true
		}
	}
	return sum, found
}

// kwh formats a value of the history: one decimal below 100 kWh, none above,
// with a thousand separator.
func (e *evcc) kwh(v float64) string {
	if v < 100 {
		return e.num(v, 1) + " kWh"
	}
	return e.grouped(v) + " kWh"
}

// historyWidget draws the heading and the periods: label left, value right,
// thin rules between the rows. Rows of the long periods drop first when the
// cell is too small.
func (e *evcc) historyWidget(w plugin.WidgetRequest, img *image.Paletted) error {
	metric, heading, list, err := e.historyValues(w, false)
	if err != nil {
		return err
	}
	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	base := e.req.TextPx(w)
	rule := max(w.Layout.RulePx, 1)

	head := min(base*0.9, float64(b.Dy())*0.16)
	y := b.Min.Y + int(head)
	render.Text(img, heading, b.Min.X, y, render.Style{Size: head, Bold: true, Shrink: true}, b.Dx(), color.Black, render.Left)
	top := y + int(head*0.5)

	rows := e.historyRows()
	n := len(rows)
	for n > 1 && float64(b.Max.Y-top)/float64(n) < base*1.35 {
		n--
	}
	rowH := float64(b.Max.Y-top) / float64(n)
	label := render.Style{Size: min(rowH*0.55, base*0.95), Shrink: true}
	value := render.Style{Size: min(rowH*0.62, base*1.05), Bold: true, Shrink: true}
	gap := max(w.Layout.PaddingPx, 4)
	for i := 0; i < n; i++ {
		row := rows[i]
		rowY := top + int(float64(i)*rowH)
		baseline := rowY + int(rowH*0.72)
		text := e.kwh(e.historySum(list, row, metric))
		valueW := render.Measure(text, value.Size, true)
		render.Text(img, row.label, b.Min.X, baseline, label, b.Dx()-valueW-gap, color.Black, render.Left)
		render.Text(img, text, b.Max.X, baseline, value, valueW, color.Black, render.Right)
		if i > 0 {
			render.HLine(img, b.Min.X, rowY, b.Max.X, rule)
		}
	}
	return nil
}
