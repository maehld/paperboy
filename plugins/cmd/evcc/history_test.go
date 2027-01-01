package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// historyDays is the PV answer of the test server: one year around 12
// November 2026 that covers every period of the widget.
var historyDays = map[string][2]float64{ // date -> energy, returnEnergy
	"2025-12-31": {11, 0},
	"2026-01-01": {9, 0},
	"2026-10-15": {7, 0},
	"2026-11-01": {2, 0},
	"2026-11-02": {3, 0},
	"2026-11-08": {6, 0},
	"2026-11-09": {1, 0},
	"2026-11-11": {4, 0},
	"2026-11-12": {5, 0},
}

var batteryDays = map[string][2]float64{
	"2026-11-11": {2, 3},
	"2026-11-12": {1, 4},
}

var gridDays = map[string][2]float64{
	"2026-11-11": {8, 1},
	"2026-11-12": {10, 2},
}

var homeDays = map[string][2]float64{
	"2026-11-12": {20, 0},
}

var garageDays = map[string][2]float64{
	"2026-11-12": {1.5, 0},
}

// oldLoadpoint has a series in the history but no loadpoint in /api/state.
var oldLoadpointDays = map[string][2]float64{
	"2026-11-12": {99, 0},
}

// writeHistoryFixture answers like /api/history/energy, keyed by group.
func writeHistoryFixture(w http.ResponseWriter, r *http.Request) {
	type bucket struct {
		Start        string  `json:"start"`
		Energy       float64 `json:"energy"`
		ReturnEnergy float64 `json:"returnEnergy"`
	}
	type series struct {
		Title string   `json:"title"`
		Group string   `json:"group"`
		Data  []bucket `json:"data"`
	}
	mk := func(title, group string, days map[string][2]float64) series {
		dates := make([]string, 0, len(days))
		for d := range days {
			dates = append(dates, d)
		}
		sort.Strings(dates)
		s := series{Title: title, Group: group}
		for _, d := range dates {
			s.Data = append(s.Data, bucket{
				Start:        d + "T00:00:00Z",
				Energy:       days[d][0],
				ReturnEnergy: days[d][1],
			})
		}
		return s
	}
	var out []series
	switch r.URL.Query().Get("group") {
	case "pv":
		out = []series{mk("pv", "pv", historyDays)}
	case "battery":
		out = []series{mk("Akku", "battery", batteryDays)}
	case "grid":
		out = []series{mk("grid", "grid", gridDays)}
	case "home":
		out = []series{mk("home", "home", homeDays)}
	case "loadpoint":
		out = []series{
			mk("Garage", "loadpoint", garageDays),
			mk("Old", "loadpoint", oldLoadpointDays),
		}
	}
	if err := json.NewEncoder(w).Encode(out); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// newHistoryPlugin starts a plugin against a server with state and history.
func newHistoryPlugin(t *testing.T) (*evcc, *plugin.Request) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/state":
			w.Write([]byte(stateJSON))
		case "/api/history/energy":
			writeHistoryFixture(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e := &evcc{client: srv.Client()}
	req := &plugin.Request{Language: "de", Timezone: "UTC", Now: time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC),
		Page: plugin.PageInfo{Height: 480}}
	if err := e.Configure(plugin.Values{"url": srv.URL}, req); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	e.Start(ctx, func(...string) {})
	if err := e.Prepare(req); err != nil {
		t.Fatal(err)
	}
	return e, req
}

func historyValues(t *testing.T, e *evcc, args map[string]any) (string, string, []energyPoint) {
	t.Helper()
	metric, heading, list, err := e.historyValues(plugin.WidgetRequest{Widget: "history", Args: args}, false)
	if err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return metric, heading, list
}

// A failed history refresh reports stale data after stale_after while the
// state refresh keeps working.
func TestHistoryReportsStaleData(t *testing.T) {
	e, req := newHistoryPlugin(t)
	// The successful history refresh stamped histAt; the state is fresh.
	e.mu.Lock()
	if e.histAt.IsZero() {
		e.mu.Unlock()
		t.Fatal("a successful history refresh did not record histAt")
	}
	e.at = time.Now()
	e.loadErr = nil
	e.histErr = errors.New("evcc history unavailable")
	e.histAt = time.Now().Add(-e.staleAfter - time.Second)
	e.mu.Unlock()
	if err := e.Prepare(req); err != nil {
		t.Fatalf("stale history failed the state: %v", err)
	}
	if _, _, _, err := e.historyValues(plugin.WidgetRequest{Widget: "history"}, false); !errors.Is(err, errHistoryStale) {
		t.Errorf("history: %v, want a stale error", err)
	}
	if _, err := e.balancePeriod("today"); !errors.Is(err, errHistoryStale) {
		t.Errorf("balance: %v, want a stale error", err)
	}
	if _, err := e.flowPeriod("today"); !errors.Is(err, errHistoryStale) {
		t.Errorf("flow: %v, want a stale error", err)
	}
	if got := e.valueText("pv-today"); got != "–" {
		t.Errorf("pv-today = %q, want a dash", got)
	}

	// Within stale_after a failed refresh keeps the old rows.
	e.mu.Lock()
	e.histAt = time.Now().Add(-e.staleAfter / 2)
	e.mu.Unlock()
	if _, _, list := historyValues(t, e, nil); len(list) == 0 {
		t.Error("history within stale_after has no rows")
	}
	if _, err := e.balancePeriod("today"); err != nil {
		t.Errorf("balance within stale_after: %v", err)
	}
	if _, err := e.flowPeriod("today"); err != nil {
		t.Errorf("flow within stale_after: %v", err)
	}

	// Data that is old only because the history idled stays usable.
	e.mu.Lock()
	e.histAt = time.Now().Add(-e.staleAfter - time.Second)
	e.histErr = nil
	e.mu.Unlock()
	if _, _, list := historyValues(t, e, nil); len(list) == 0 {
		t.Error("idle history has no rows")
	}
}

// Repeated history failures against a successful state refresh report the old
// rows as stale; the next successful history refresh clears the error.
func TestHistoryRefreshFailuresReportStaleData(t *testing.T) {
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/state":
			w.Write([]byte(stateJSON))
		case "/api/history/energy":
			if fail.Load() {
				http.Error(w, "history unavailable", http.StatusInternalServerError)
				return
			}
			writeHistoryFixture(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e := &evcc{client: srv.Client()}
	req := &plugin.Request{Language: "de", Timezone: "UTC", Now: time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC),
		Page: plugin.PageInfo{Height: 480}}
	if err := e.Configure(plugin.Values{"url": srv.URL}, req); err != nil {
		t.Fatal(err)
	}
	// The test runs the history loop faster than the configured minute.
	e.historyRefresh = 20 * time.Millisecond
	e.staleAfter = 200 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	e.Start(ctx, func(...string) {})
	if err := e.Prepare(req); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	// The schedule wakes the history loop, which then polls at its interval.
	now := time.Now()
	e.Event(plugin.Event{Event: plugin.EventSchedule, NextRefresh: &now})
	deadline := time.Now().Add(2 * time.Second)
	for {
		_, _, _, err := e.historyValues(plugin.WidgetRequest{Widget: "history"}, false)
		if errors.Is(err, errHistoryStale) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("history after repeated failures = %v, want a stale error", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := e.Prepare(req); err != nil {
		t.Fatalf("stale history failed the state: %v", err)
	}
	fail.Store(false)
	deadline = time.Now().Add(2 * time.Second)
	for {
		_, _, _, err := e.historyValues(plugin.WidgetRequest{Widget: "history"}, false)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("history after recovery = %v, want usable data", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestHistoryValues(t *testing.T) {
	e, _ := newHistoryPlugin(t)
	// 12 November 2026 is a Thursday, the week starts on Monday.
	metric, heading, list := historyValues(t, e, nil)
	if heading != "PV-Ertrag" {
		t.Errorf("heading = %q", heading)
	}
	rows := e.historyRows()
	want := []float64{5.0, 4.0, 10.0, 9.0, 21.0, 7.0, 37.0}
	for i, row := range rows {
		if got := e.historySum(list, row, metric); got != want[i] {
			t.Errorf("%s: %v, want %v", row.short, got, want[i])
		}
	}
}

func TestHistorySources(t *testing.T) {
	e, _ := newHistoryPlugin(t)
	cases := []struct {
		args  map[string]any
		head  string
		today string
	}{
		{map[string]any{"source": "battery"}, "Akku laden", "1,0 kWh"},
		{map[string]any{"source": "battery", "metric": "return"}, "Akku entladen", "4,0 kWh"},
		{map[string]any{"source": "grid"}, "Netzbezug", "10,0 kWh"},
		{map[string]any{"source": "grid", "metric": "return"}, "Einspeisung", "2,0 kWh"},
		{map[string]any{"source": "home"}, "Hausverbrauch", "20,0 kWh"},
		{map[string]any{"source": "loadpoint"}, "Garage", "1,5 kWh"},
	}
	for _, c := range cases {
		metric, heading, list := historyValues(t, e, c.args)
		if heading != c.head {
			t.Errorf("%v: heading %q, want %q", c.args, heading, c.head)
		}
		if got := e.kwh(e.historySum(list, e.historyRows()[0], metric)); got != c.today {
			t.Errorf("%v: today %q, want %q", c.args, got, c.today)
		}
	}
}

func TestHistoryErrors(t *testing.T) {
	e, _ := newHistoryPlugin(t)
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"metric": "return"}, "only available for battery and grid"},
		{map[string]any{"source": "nonsense"}, "unknown widget"},
		{map[string]any{"source": "loadpoint", "index": 3}, "loadpoint 3"},
	} {
		_, _, _, err := e.historyValues(plugin.WidgetRequest{Widget: "history", Args: c.args}, false)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}
}

// newStateOnlyPlugin starts a plugin against a server without the energy
// history: an evcc without the energy database.
func newStateOnlyPlugin(t *testing.T) (*evcc, *plugin.Request) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/state" {
			w.Write([]byte(stateJSON))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	e := &evcc{client: srv.Client()}
	req := &plugin.Request{Language: "de", Timezone: "UTC", Now: time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC),
		Page: plugin.PageInfo{Height: 480}}
	if err := e.Configure(plugin.Values{"url": srv.URL}, req); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	e.Start(ctx, func(...string) {})
	if err := e.Prepare(req); err != nil {
		t.Fatal(err)
	}
	return e, req
}

func TestHistoryWithoutEndpoint(t *testing.T) {
	e, req := newStateOnlyPlugin(t)
	// An evcc without the history database leaves the other widgets alone.
	img := render.NewCanvas(400, 200, 4)
	if err := e.Render(req, plugin.WidgetRequest{Widget: "site", Layout: plugin.Layout{
		Cell: plugin.CellSize{Width: 400, Height: 200}, PaddingPx: 8, RulePx: 1, BodyPx: 28.8}}, img); err != nil || !hasInk(img) {
		t.Fatalf("site: %v", err)
	}
	if img := render.NewCanvas(400, 240, 4); e.Render(req, plugin.WidgetRequest{Widget: "history", Layout: plugin.Layout{
		Cell: plugin.CellSize{Width: 400, Height: 240}, PaddingPx: 8, RulePx: 1, BodyPx: 28.8}}, img) == nil {
		t.Fatal("history without endpoint drew a widget")
	}
}

func TestHistoryImage(t *testing.T) {
	e, req := newHistoryPlugin(t)
	img := render.NewCanvas(400, 240, 4)
	layout := plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 240}, PaddingPx: 8, RulePx: 1, BodyPx: 28.8}
	if err := e.Render(req, plugin.WidgetRequest{Widget: "history", Layout: layout}, img); err != nil {
		t.Fatal(err)
	}
	if !hasInk(img) {
		t.Error("empty widget")
	}
	// A cell that cannot hold a row stays empty but does not fail.
	img = render.NewCanvas(10, 10, 2)
	if err := e.Render(req, plugin.WidgetRequest{Widget: "history",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 10, Height: 10}}}, img); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryRequests(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/state":
			w.Write([]byte(stateJSON))
		case "/api/history/energy":
			queries = append(queries, r.URL.RawQuery)
			writeHistoryFixture(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e := &evcc{client: srv.Client()}
	req := &plugin.Request{Language: "de", Timezone: "UTC", Now: time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)}
	if err := e.Configure(plugin.Values{"url": srv.URL}, req); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	e.Start(ctx, func(...string) {})
	if err := e.Prepare(req); err != nil {
		t.Fatal(err)
	}
	// A day range for the periods of the table and two days of hours for the
	// charts of today and yesterday, one request per group each.
	if len(queries) != 2*len(historySources) {
		t.Fatalf("%d requests: %q", len(queries), queries)
	}
	joined := strings.Join(queries, "\n")
	for _, want := range []string{
		"aggregate=day", "aggregate=hour", "group=pv", "grouped=true",
		"group=loadpoint", "group=grid", "group=home", "group=battery",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("%q missing in\n%s", want, joined)
		}
	}
	for _, q := range queries {
		if strings.Contains(q, "group=loadpoint") && strings.Contains(q, "grouped=true") {
			t.Errorf("loadpoints must not be grouped: %s", q)
		}
	}
}

// TestHistoryFetchRangeDecember checks that a refresh in December reaches back
// to 1 January of the previous year, with one day of reserve, so last_year is
// complete. The hour buckets keep their two-day window.
func TestHistoryFetchRangeDecember(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, loc)
	dayFrom, hourFrom := historyFetchRange(now)
	wantDay := time.Date(2024, 12, 31, 0, 0, 0, 0, loc)
	if !dayFrom.Equal(wantDay) {
		t.Errorf("day from = %s, want %s", dayFrom.Format(time.RFC3339), wantDay.Format(time.RFC3339))
	}
	if dayFrom.After(time.Date(2025, 1, 1, 0, 0, 0, 0, loc)) {
		t.Errorf("day from %s omits part of the previous year", dayFrom.Format(time.RFC3339))
	}
	wantHour := now.Add(-48 * time.Hour)
	if !hourFrom.Equal(wantHour) {
		t.Errorf("hour from = %s, want %s", hourFrom.Format(time.RFC3339), wantHour.Format(time.RFC3339))
	}
}

func TestHistoryRows(t *testing.T) {
	// A Monday starts the week on the same day, a Sunday belongs to the week
	// before.
	for _, c := range []struct {
		now            time.Time
		week, lastWeek string
	}{
		{time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC), "2026-11-09", "2026-11-02"},
		{time.Date(2026, 11, 9, 0, 1, 0, 0, time.UTC), "2026-11-09", "2026-11-02"},
		{time.Date(2026, 11, 15, 23, 0, 0, 0, time.UTC), "2026-11-09", "2026-11-02"},
		{time.Date(2026, 1, 3, 12, 0, 0, 0, time.UTC), "2025-12-29", "2025-12-22"},
	} {
		e := &evcc{req: &plugin.Request{Language: "de", Timezone: "UTC", Now: c.now}}
		rows := e.historyRows()
		if rows[2].from != c.week || rows[3].from != c.lastWeek || rows[3].to != c.week {
			t.Errorf("%s: week %v last %v", c.now, rows[2], rows[3])
		}
		if rows[4].from != c.now.Format("2006-01")+"-01" {
			t.Errorf("%s: month from %s", c.now, rows[4].from)
		}
		if rows[6].from != c.now.Format("2006")+"-01-01" {
			t.Errorf("%s: year from %s", c.now, rows[6].from)
		}
	}
}

func TestHistoryDuplicateLoadpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/state":
			w.Write([]byte(`{"version":"0.322.0","loadpoints":[{"title":"Garage","mode":"pv"},{"title":"Garage","mode":"off"}]}`))
		case "/api/history/energy":
			if r.URL.Query().Get("group") != "loadpoint" {
				w.Write([]byte(`[]`))
				return
			}
			w.Write([]byte(`[
				{"title":"Garage","group":"loadpoint","data":[{"start":"2026-11-12T00:00:00Z","energy":1.5}]},
				{"title":"Garage","group":"loadpoint","data":[{"start":"2026-11-12T00:00:00Z","energy":4}]}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e := &evcc{client: srv.Client()}
	req := &plugin.Request{Language: "de", Timezone: "UTC", Now: time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC),
		Page: plugin.PageInfo{Height: 480}}
	if err := e.Configure(plugin.Values{"url": srv.URL}, req); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	e.Start(ctx, func(...string) {})
	if err := e.Prepare(req); err != nil {
		t.Fatal(err)
	}

	for index, want := range []float64{1.5, 4} {
		metric, heading, list := historyValues(t, e, map[string]any{"source": "loadpoint", "index": index})
		if heading != "Garage" {
			t.Errorf("loadpoint %d: heading = %q", index, heading)
		}
		if got := e.historySum(list, e.historyRows()[0], metric); got != want {
			t.Errorf("loadpoint %d: today = %v, want %v", index, got, want)
		}
		if got, ok := e.chargeToday(index, true); !ok || got != want {
			t.Errorf("chargeToday(%d, true) = %v, %t; want %v, true", index, got, ok, want)
		}
	}
	if got, ok := e.chargeToday(0, false); !ok || got != 5.5 {
		t.Errorf("chargeToday(0, false) = %v, %t; want 5.5, true", got, ok)
	}
}

func TestParseHistory(t *testing.T) {
	body := `[{"title":"pv","group":"pv","data":[
		{"start":"2026-11-11T00:00:00+01:00","energy":4,"returnEnergy":0},
		{"start":"2026-11-12T00:00:00+01:00","energy":5,"returnEnergy":0}]}]`
	for _, in := range []string{body, `{"result":` + body + `}`} {
		series, err := parseHistory([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		if len(series) != 1 || len(series["pv"]) != 2 || series["pv"][1].energy != 5 || series["pv"][0].date() != "2026-11-11" {
			t.Fatalf("%+v", series)
		}
	}
	duplicate := `[
		{"title":"Garage","group":"loadpoint","data":[{"start":"2026-11-12T00:00:00Z","energy":1}]},
		{"title":"Garage","group":"loadpoint","data":[{"start":"2026-11-12T00:00:00Z","energy":2}]}]`
	series, err := parseHistory([]byte(duplicate))
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != 2 || series["Garage"][0].energy != 1 || series["Garage#2"][0].energy != 2 {
		t.Fatalf("duplicate titles: %+v", series)
	}
	if _, err := parseHistory([]byte(`[{"data":[{"start":"yesterday"}]}]`)); err == nil {
		t.Error("invalid start accepted")
	}
}
