package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// now is shortly before the first departure in the fixtures. The requests use
// Europe/Berlin, which is one hour ahead of the UTC times in the fixtures.
var now = time.Date(2026, 11, 7, 11, 30, 0, 0, time.UTC)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseStopFinder(t *testing.T) {
	loc, err := parseStopFinder(fixture(t, "stopfinder.json"))
	if err != nil || loc.ID != "de:00000:1001" || !strings.HasPrefix(loc.Name, "Beispiel") {
		t.Fatalf("%+v %v", loc, err)
	}
	if _, err := parseStopFinder([]byte(`{"locations":[{"id":"x","type":"street"}]}`)); err == nil {
		t.Error("a street is not a stop")
	}
}

func TestParseDepartures(t *testing.T) {
	deps, loc, err := parseDepartures(fixture(t, "dm.json"))
	if err != nil || len(deps) != 10 || !strings.HasPrefix(loc.Name, "Beispiel") || loc.Parent.Name != "Beispielstadt" {
		t.Fatalf("%d %+v %v", len(deps), loc, err)
	}
	d := deps[0]
	if d.Line != "355" || d.Destination != "Beispielstadt, Depot" || d.delay() != 1 || d.Cancelled {
		t.Errorf("%+v delay %d", d, d.delay())
	}
	if !deps[3].Expected.IsZero() || deps[3].delay() != 0 {
		t.Errorf("without real-time data: %+v", deps[3])
	}

	deps, _, err = parseDepartures(fixture(t, "dm_disruption.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Sorted by the real time: delayed 355 (+7), R82 planned 11:50, then the
	// cancelled one planned 12:33.
	if deps[0].delay() != 7 || deps[1].Line != "R82" || !deps[2].Cancelled {
		t.Errorf("%+v", deps[:3])
	}
	if _, _, err := parseDepartures([]byte(`{"systemMessages":[{"type":"error","text":"boom"}]}`)); err == nil {
		t.Error("EFA error ignored")
	}
}

func TestDeriveDirectionsFromPool(t *testing.T) {
	self := stopRef{
		spec: stopSpec{Name: "Markt"}, name: "Beispielstadt, Marktplatz",
		only: "Marktplatz", locality: "Beispielstadt",
		coord: point{Lat: 50, Lon: 8}, hasCoord: true,
	}
	uni := stopRef{
		spec: stopSpec{Name: "Uni"}, id: "de:00000:2001",
		name: "Beispielstadt, Universität", only: "Universität", locality: "Beispielstadt",
		coord: point{Lat: 50.5, Lon: 8}, hasCoord: true,
	}
	klinik := stopRef{
		spec: stopSpec{Name: "Klinik"}, id: "de:00000:2002",
		name: "Beispielstadt, Klinikum", only: "Klinikum", locality: "Beispielstadt",
		coord: point{Lat: 51, Lon: 8}, hasCoord: true,
	}
	pool := []stopRef{self, uni, klinik}
	deps := []departure{
		{Line: "1", PlatformKey: "p1", PlatformName: "Gleis 1", Onward: []onwardStop{
			{ParentID: "de:00000:2001", Name: "Beispielstadt, Universität", Coord: point{Lat: 50.5, Lon: 8}, HasCoord: true},
		}},
		// Short-turner on the same platform before Universität inherits the
		// group label.
		{Line: "2", PlatformKey: "p1", PlatformName: "Gleis 1",
			Destination: "Beispielstadt, Rathaus", DestinationCoord: point{Lat: 50.1, Lon: 8}, HasDestinationCoord: true,
			Onward: []onwardStop{{ParentID: "de:00000:9001", Name: "Beispielstadt, Rathaus", Coord: point{Lat: 50.1, Lon: 8}, HasCoord: true}}},
		{Line: "3", PlatformKey: "p2", PlatformName: "Gleis 2", Onward: []onwardStop{
			{ParentID: "de:00000:2002", Name: "Beispielstadt, Klinikum", Coord: point{Lat: 51, Lon: 8}, HasCoord: true},
		}},
		// No configured stop on this route: the farthest terminus names the
		// group.
		{Line: "4", PlatformKey: "p3", PlatformName: "Gleis 3",
			Destination: "Beispielstadt, Süd", DestinationCoord: point{Lat: 49.5, Lon: 8}, HasDestinationCoord: true,
			Onward: []onwardStop{{ParentID: "de:00000:9002", Name: "Beispielstadt, Süd", Coord: point{Lat: 49.5, Lon: 8}, HasCoord: true}}},
		{Line: "5", PlatformKey: "p3", PlatformName: "Gleis 3",
			Destination: "Beispielstadt, Nord", DestinationCoord: point{Lat: 52, Lon: 8}, HasDestinationCoord: true,
			Onward: []onwardStop{{ParentID: "de:00000:9003", Name: "Beispielstadt, Nord", Coord: point{Lat: 52, Lon: 8}, HasCoord: true}}},
	}
	dirs := deriveDirections(deps, self, pool)
	if len(dirs) != 3 {
		t.Fatalf("directions = %+v", dirs)
	}
	if dirs[0].Label != "Beispielstadt, Universität" || dirs[1].Label != "Beispielstadt, Klinikum" || dirs[2].Label != "Beispielstadt, Nord" {
		t.Errorf("direction labels = %+v", dirs)
	}
	if dirs[0].Key != "p1" || dirs[1].Key != "p2" || dirs[2].Key != "p3" {
		t.Errorf("direction keys = %+v", dirs)
	}
	if dirs[0].Platform != "Gleis 1" || dirs[1].Platform != "Gleis 2" {
		t.Errorf("direction platforms = %+v", dirs)
	}

	// One platform group has the stop name as the neutral label.
	one := deriveDirections([]departure{{PlatformKey: "a", PlatformName: "1"}}, self, pool)
	if len(one) != 1 || one[0].Label != "Beispielstadt, Marktplatz" {
		t.Errorf("one platform directions = %+v", one)
	}

	// Missing coordinates fall back to the stop name and keep colliding
	// labels distinct with the platform.
	noCoord := self
	noCoord.hasCoord = false
	fallback := deriveDirections([]departure{{PlatformKey: "a", PlatformName: "Gleis 1"}, {PlatformKey: "b", PlatformName: "Gleis 2"}}, noCoord, pool)
	if len(fallback) != 2 || fallback[0].Label != "Beispielstadt, Marktplatz (Gleis 1)" ||
		fallback[1].Label != "Beispielstadt, Marktplatz (Gleis 2)" {
		t.Errorf("fallback directions = %+v", fallback)
	}
}

func TestDescribeStopPoolArgs(t *testing.T) {
	p := &departures{}
	if err := p.Configure(plugin.Values{"stops": []any{"X", map[string]any{"name": "Hbf", "stop": "Y"}}}, &plugin.Request{}); err != nil {
		t.Fatal(err)
	}
	d := p.Describe()
	var list *plugin.WidgetInfo
	for i := range d.Widgets {
		if d.Widgets[i].Widget == "departures" {
			list = &d.Widgets[i]
		}
	}
	if list == nil {
		t.Fatal("no departures widget")
	}
	loc := list.Args["locality"]
	if loc.Type != "string" || loc.Default != "city_stop" || !loc.Allows("city_stop") || !loc.Allows("stop_city") || !loc.Allows("stop") ||
		loc.Allows("auto") || loc.EnumLabels["city_stop"] != "City, Stop" || loc.EnumLabels["stop_city"] != "Stop, City" || loc.EnumLabels["stop"] != "Stop" {
		t.Errorf("locality arg = %+v", loc)
	}
	dir := list.Args["direction"]
	if dir.Type != "list" || dir.Default != nil || dir.DependsOn != "stop" {
		t.Errorf("direction arg = %+v", dir)
	}
	via := list.Args["via"]
	if via.Type != "list" || !via.Allows("X") || !via.Allows("Hbf") || via.Allows("all") {
		t.Errorf("via arg = %+v", via)
	}
	to := list.Args["to"]
	if to.Type != "string" || to.Default != "" || !to.Allows("") || !to.Allows("X") || !to.Allows("Hbf") || to.Allows("Nope") {
		t.Errorf("to arg = %+v", to)
	}
	groups := list.Args["groups"]
	if groups.Type != "bool" || groups.Default != false {
		t.Errorf("groups arg = %+v", groups)
	}
	for _, removed := range []string{"destination", "locality_order", "target"} {
		if _, ok := list.Args[removed]; ok {
			t.Errorf("departures still declares %q", removed)
		}
	}
	for _, v := range d.Values {
		if v.Name == "stop" {
			if _, ok := v.Args["direction"]; ok {
				t.Error("stop value has a direction arg")
			}
			if _, ok := v.Args["to"]; ok {
				t.Error("stop value has a to arg")
			}
			if _, ok := v.Args["via"]; ok {
				t.Error("stop value has a via arg")
			}
			continue
		}
		if _, ok := v.Args["direction"]; !ok {
			t.Errorf("%s value has no direction arg", v.Name)
		}
		if _, ok := v.Args["to"]; !ok {
			t.Errorf("%s value has no to arg", v.Name)
		}
		if _, ok := v.Args["via"]; !ok && (v.Name == "departures" || v.Name == "next") {
			t.Errorf("%s value has no via arg", v.Name)
		}
		for _, removed := range []string{"destination", "locality_order", "target"} {
			if _, ok := v.Args[removed]; ok {
				t.Errorf("%s value still declares %q", v.Name, removed)
			}
		}
	}
}

func TestGroupsRender(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm_directions.json")
	_, dirs := p.directionChoices()
	if len(dirs) == 0 {
		t.Fatal("no direction labels")
	}
	for _, args := range []map[string]any{
		{"groups": true},
		{"groups": true, "header": true},
		{"direction": []any{dirs[0]}},
		{"direction": []any{dirs[0]}, "header": true},
		{"direction": []any{dirs[0]}, "locality": "stop"},
		{"direction": []any{dirs[0]}, "locality": "stop_city"},
	} {
		img := render.NewCanvas(400, 300, 2)
		w := plugin.WidgetRequest{Widget: "departures", Args: args,
			Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 300},
				PaddingPx: 8, RulePx: 1, BodyPx: 28}}
		if err := p.Render(req, w, img); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !hasInk(img) {
			t.Errorf("%v: empty widget", args)
		}
	}
	if _, err := p.Values(&plugin.Request{Values: []string{"next", "departures"}, Now: req.Now,
		ValueArgs: plugin.Values{"direction": []any{"Nope"}}}); err == nil {
		t.Error("an unknown direction was accepted")
	}
	if _, err := p.Values(&plugin.Request{Values: []string{"next", "departures"}, Now: req.Now,
		ValueArgs: plugin.Values{"via": []any{"Nope"}}}); err == nil {
		t.Error("an unknown via stop was accepted")
	}
	if _, err := p.Values(&plugin.Request{Values: []string{"next", "departures"}, Now: req.Now,
		ValueArgs: plugin.Values{"to": "Nope"}}); err == nil {
		t.Error("an unknown destination was accepted")
	}
}

func TestDirectionSections(t *testing.T) {
	v := &stopView{
		directions: []direction{{Key: "a", Label: "A"}, {Key: "b", Label: "B"}},
		name:       "Stop",
	}
	deps := []departure{
		{Line: "1", PlatformKey: "b"},
		{Line: "2", PlatformKey: "a"},
		{Line: "3", PlatformKey: "c", PlatformName: "Gleis 3"},
	}
	secs := v.sections(deps)
	if len(secs) != 3 || secs[0].label != "A" || len(secs[0].deps) != 1 || secs[0].deps[0].Line != "2" ||
		secs[1].label != "B" || len(secs[1].deps) != 1 || secs[1].deps[0].Line != "1" ||
		secs[2].label != "Gleis 3" || secs[2].deps[0].Line != "3" {
		t.Errorf("sections = %+v", secs)
	}
}

func configured(t *testing.T, cfg plugin.Values, dm string) (*departures, *plugin.Request, *int32) {
	t.Helper()
	var finds int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/XML_STOPFINDER_REQUEST":
			atomic.AddInt32(&finds, 1)
			w.Write(fixture(t, "stopfinder.json"))
		case "/XML_DM_REQUEST":
			if r.URL.Query().Get("name_dm") != "de:00000:1001" || r.URL.Query().Get("useRealtime") != "1" ||
				r.URL.Query().Get("depType") != "stopEvents" || r.URL.Query().Get("includeCompleteStopSeq") != "1" {
				http.Error(w, "bad query "+r.URL.RawQuery, 400)
				return
			}
			w.Write(fixture(t, dm))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	p := &departures{client: srv.Client()}
	cfg["base"] = srv.URL
	if _, ok := cfg["stops"]; !ok {
		cfg["stops"] = []any{"Beispielstadt, Marktplatz"} // resolved through the stop finder fixture
	}
	req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin", Now: now,
		Page: plugin.PageInfo{Width: 400, Height: 480}}
	if err := p.Configure(cfg, req); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	p.Start(ctx, func(...string) {})
	if err := p.Prepare(req); err != nil {
		t.Fatal(err)
	}
	return p, req, &finds
}

// first is the view of the first configured stop.
func first(t *testing.T, p *departures) *stopView {
	t.Helper()
	v, ok := p.views[p.stops[0].spec.Name]
	if !ok {
		t.Fatalf("no view for %q", p.stops[0].spec.Name)
	}
	return v
}

// A failing stop keeps its last departures only within stale_after.
func TestPrepareReportsStaleData(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm.json")
	p.mu.Lock()
	s := p.stops[0]
	s.at = time.Now().Add(-p.stale / 2)
	s.err = errors.New("EFA down")
	p.mu.Unlock()
	if err := p.Prepare(req); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := p.selected(plugin.WidgetRequest{Widget: "departures"}); err != nil {
		t.Fatalf("data within stale_after: %v", err)
	}

	p.mu.Lock()
	s.at = time.Now().Add(-p.stale - time.Second)
	p.mu.Unlock()
	if err := p.Prepare(req); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := p.selected(plugin.WidgetRequest{Widget: "departures"}); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("err = %v, want a stale-data error", err)
	}
	if _, err := p.chooseNext(plugin.WidgetRequest{Widget: "next"}, req.Now); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("next err = %v, want a stale-data error", err)
	}
	// Data that is old only because no display needed the plugin stays usable.
	p.mu.Lock()
	s.err = nil
	p.mu.Unlock()
	if err := p.Prepare(req); err != nil {
		t.Fatalf("prepare idle: %v", err)
	}
	if _, err := p.selected(plugin.WidgetRequest{Widget: "departures"}); err != nil {
		t.Fatalf("idle data: %v", err)
	}
}

func TestMultipleStops(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/XML_STOPFINDER_REQUEST":
			w.Write(fixture(t, "stopfinder.json"))
		case "/XML_DM_REQUEST":
			switch r.URL.Query().Get("name_dm") {
			case "de:00000:1001":
				w.Write(fixture(t, "dm.json"))
			case "de:00000:2002":
				w.Write(fixture(t, "dm_locality.json"))
			default:
				http.Error(w, "boom", http.StatusInternalServerError)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	p := &departures{client: srv.Client()}
	req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin", Now: now,
		Page: plugin.PageInfo{Width: 400, Height: 480}}
	cfg := plugin.Values{"base": srv.URL, "stops": []any{
		map[string]any{"name": "Markt", "stop": "Beispielstadt, Marktplatz"},
		map[string]any{"name": "Hbf", "stop": "de:00000:2002"},
		map[string]any{"name": "Kaputt", "stop": "de:00000:9999"},
	}}
	if err := p.Configure(cfg, req); err != nil {
		t.Fatal(err)
	}
	names := p.Describe().Widgets[0].Args["stop"]
	if names.Default != "Markt" || len(names.Enum) != 3 || names.Enum[2] != "Kaputt" {
		t.Errorf("stop arg: %+v", names)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	p.Start(ctx, func(...string) {})
	if err := p.Prepare(req); err != nil {
		t.Fatal(err)
	}

	// Values describe the first configured stop.
	values, err := p.Values(&plugin.Request{Values: []string{"stop", "departures", "next", "next-at", "next-in"}})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["stop"]; v.Text == nil || *v.Text != "Beispielstadt, Marktplatz" {
		t.Errorf("stop = %+v", v)
	}
	if v := values["departures"]; v.Text == nil || !strings.HasPrefix(*v.Text, "355 Beispielstadt, Depot") {
		t.Errorf("departures = %+v", v)
	}
	if v := p.views["Hbf"]; v.name != "Beispielstadt, Hauptbahnhof" {
		t.Errorf("Hbf name: %q", v.name)
	}
	// One failing stop does not affect the others, but reports its own error.
	if v := p.views["Kaputt"]; v.err == nil || !strings.Contains(v.err.Error(), "HTTP 500") {
		t.Errorf("broken stop: %v", v.err)
	}

	// The value arguments pick the stop (ADR 0120).
	hbf, err := p.Values(&plugin.Request{Values: []string{"stop", "departures"}, ValueArgs: plugin.Values{"stop": "Hbf"}})
	if err != nil {
		t.Fatal(err)
	}
	if v := hbf["stop"]; v.Text == nil || *v.Text != "Beispielstadt, Hauptbahnhof" {
		t.Errorf("stop by argument = %+v", v)
	}
	if v := hbf["departures"]; v.Text == nil || *v.Text == "" {
		t.Errorf("departures of Hbf = %+v", v)
	}
	if _, err := p.Values(&plugin.Request{Values: []string{"stop"}, ValueArgs: plugin.Values{"stop": "Nope"}}); err == nil {
		t.Error("an unknown stop argument was accepted")
	}
	if _, err := p.Values(&plugin.Request{Values: []string{"stop"}, ValueArgs: plugin.Values{"nope": 1}}); err == nil {
		t.Error("an undeclared value argument was accepted")
	}
}

func TestResolveOnceAndValues(t *testing.T) {
	p, _, finds := configured(t, plugin.Values{}, "dm_disruption.json")
	if _, err := p.resolve(context.Background(), p.stops[0]); err != nil || atomic.LoadInt32(finds) != 1 {
		t.Fatalf("stop finder asked %d times: %v", atomic.LoadInt32(finds), err)
	}
	values, err := p.Values(&plugin.Request{Values: []string{"stop", "departures", "next", "next-at", "next-in"}})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["stop"]; v.Text == nil || *v.Text != "Beispielstadt, Marktplatz" {
		t.Errorf("stop = %+v", v)
	}
	lines := strings.Split(*values["departures"].Text, "\n")
	if len(lines) != 8 || lines[0] != "355 Beispielstadt, Depot +7 11" || lines[1] != "R82 Neustadt 20" {
		t.Fatalf("departures = %q", lines)
	}
	if !strings.HasSuffix(lines[2], "Ausf.") || lines[3] != "355 Beispielstadt, Depot +1 ab 14:05" {
		t.Errorf("departures = %q", lines)
	}
	if v := values["next"]; v.Text == nil || *v.Text != "355 Beispielstadt, Depot" {
		t.Errorf("next = %+v", v)
	}
	if v := values["next-at"]; v.Timestamp == nil {
		t.Errorf("next-at = %+v", v)
	}
	if v := values["next-in"]; v.Duration == nil || *v.Duration <= 0 {
		t.Errorf("next-in = %+v", v)
	}
	if _, err := p.Values(&plugin.Request{Values: []string{"nope"}}); !errors.Is(err, plugin.ErrUnknownValue) {
		t.Errorf("unknown value: %v", err)
	}
}

func TestFilters(t *testing.T) {
	p, _, _ := configured(t, plugin.Values{"lines": []any{"R82"}}, "dm_disruption.json")
	if list := first(t, p).list; len(list) != 1 || list[0].Line != "R82" {
		t.Fatalf("lines: %+v", list)
	}
	// The delayed 355 leaves at 11:41, the R82 at 11:50: 15 minutes of
	// walking hide the first only.
	p, req, _ := configured(t, plugin.Values{"walk_minutes": 15}, "dm_disruption.json")
	list := first(t, p).list
	if list[0].Line != "R82" {
		t.Fatalf("walk_minutes: first is %+v", list[0])
	}
	for _, d := range list {
		if d.when().Before(req.Now.Add(15 * time.Minute)) {
			t.Errorf("not reachable: %+v", d)
		}
	}
}

func TestFingerprintIgnoresCountdown(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm.json")
	data := p.loaded(p.stops[0])
	a := fingerprint(p.visible(data, req.Now))
	if b := fingerprint(p.visible(data, req.Now.Add(2*time.Minute))); a != b {
		t.Error("the countdown changed the fingerprint")
	}
	disrupted, _, _ := parseDepartures(fixture(t, "dm_disruption.json"))
	if a == fingerprint(p.visible(disrupted, req.Now)) {
		t.Error("a delay and a cancellation did not change the fingerprint")
	}
}

func TestRender(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm_disruption.json")
	for _, c := range []struct {
		ppi    float64
		levels int
		w, h   int
	}{{125, 4, 400, 300}, {236, 2, 400, 300}, {125, 2, 200, 120}, {227, 16, 936, 351}} {
		body := 16 * c.ppi / 72
		layout := plugin.Layout{Cell: plugin.CellSize{Width: c.w, Height: c.h},
			PaddingPx: int(4.5 * c.ppi / 72), RulePx: 1, BodyPx: body}
		img := render.NewCanvas(c.w, c.h, c.levels)
		w := plugin.WidgetRequest{Widget: "departures", Layout: layout, Args: map[string]any{"header": true}}
		if err := p.Render(req, w, img); err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		if !hasInk(img) {
			t.Errorf("%+v: empty widget", c)
		}
	}
	if err := p.Render(req, plugin.WidgetRequest{Widget: "departures",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 100, Height: 8}, BodyPx: 16}},
		render.NewCanvas(100, 8, 2)); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("tiny cell: error = %v, want ErrTooSmall", err)
	}
	// The limit argument caps the entries without changing the row role.
	if err := p.Render(req, plugin.WidgetRequest{Widget: "departures", Args: map[string]any{"limit": 2},
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 240},
			PaddingPx: 8, RulePx: 1, BodyPx: 28}}, render.NewCanvas(400, 240, 2)); err != nil {
		t.Errorf("limit: %v", err)
	}
	if err := p.Render(req, plugin.WidgetRequest{Widget: "departures", Args: map[string]any{"time": "x"},
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 100, Height: 100}}},
		render.NewCanvas(100, 100, 2)); err == nil {
		t.Error("bad time mode accepted")
	}
}

// rowLayout returns the rows and text size of a departures list at the
// display type's row role. The cell height adds rows; it does not grow the
// role (ADR 0218).
func rowLayout(avail int, role float64, rule int) (rows int, size float64) {
	pitch := design.RowPitch(role, rule)
	if avail < pitch {
		return 0, role
	}
	return avail / pitch, role
}

func TestRowLayoutAddsRows(t *testing.T) {
	const base, rule = 52.4, 2
	scale := design.NewScale(base, 390)
	// 390 px fits four Body rows, so more height adds rows.
	rows, size := rowLayout(390, scale.Body, rule)
	if rows != 4 || size != scale.Body {
		t.Errorf("390 px: %d rows at %v, want 4 at the body role %v", rows, size, scale.Body)
	}
	// A cell below one row is too small.
	rows, size = rowLayout(20, scale.Body, rule)
	if rows != 0 || size != scale.Body {
		t.Errorf("20 px: %d rows at %v, want no row at %v", rows, size, scale.Body)
	}
	// A 307 px Sticky cell fits three Body rows.
	sticky := design.NewScale(16*236.0/72, 307)
	rows, size = rowLayout(307, sticky.Body, 2)
	if rows != 3 || size != sticky.Body {
		t.Errorf("sticky: %d rows at %v, want 3 at the body role %v", rows, size, sticky.Body)
	}
	// A tall e1001 cell keeps the base text.
	e1001 := design.NewScale(16*1.40625*125.0/72, 368)
	rows, size = rowLayout(368, e1001.Body, 2)
	if rows != 6 || size != e1001.Body {
		t.Errorf("e1001: %d rows at %v, want 6 at the body role %v", rows, size, e1001.Body)
	}
	// A full-height e1003 page cell also keeps the body role.
	e1003 := design.NewScale(16*1.59375*227.0/72, 1183)
	rows, size = rowLayout(1183, e1003.Body, 3)
	if rows != 9 || size != e1003.Body {
		t.Errorf("e1003: %d rows at %v, want 9 at the body role %v", rows, size, e1003.Body)
	}
}

// The row role comes from the layout, not from the cell: an agenda and a
// departures widget in the same display draw the same rows (ADR 0218). A
// display-level Micro role is what a Sticky Familie cell gets from its
// densities.
func TestDeparturesRowRoleComesFromTheLayout(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm.json")
	v := first(t, p)
	v.list = departureList(req.Now, 5)
	v.all = v.list
	inner := image.Rect(8, 8, 362, 392)
	render := func(role float64) *image.Paletted {
		w := plugin.WidgetRequest{Widget: "departures", Layout: plugin.Layout{
			Cell:   plugin.CellSize{Width: 370, Height: 400},
			BodyPx: 48, RowPx: role, PaddingPx: 8, RulePx: 2}}
		img := render.NewCanvas(370, 400, 2)
		if err := p.Render(req, w, img); err != nil {
			t.Fatal(err)
		}
		return img
	}
	var small, large *image.Paletted
	for _, role := range []float64{24, 72} {
		img := render(role)
		if got := rowRules(img, inner); got != 0 {
			t.Errorf("row %v: %d dividers, want none between rows", role, got)
		}
		if !hasInk(img) {
			t.Errorf("row %v: empty widget", role)
		}
		if role == 24 {
			small = img
		} else {
			large = img
		}
	}
	if bytes.Equal(small.Pix, large.Pix) {
		t.Error("the row role did not change the departures render")
	}
}

func TestConfigure(t *testing.T) {
	for _, bad := range []plugin.Values{{"backend": "hafas"}, {"base": "westfalenfahrplan.de"}, {"refresh": "5s"},
		{"max": 0}, {"max": 99}, {"walk_minutes": -1}, {}, {"token": "x"},
		{"stop": "X"}, {"stops": []any{"X"}, "targets": []any{"Y"}}, {"stops": []any{"X"}, "directions": []any{"Y"}}, {"stops": []any{}}, {"stops": "X"}, {"stops": []any{""}},
		{"stops": []any{map[string]any{"name": "x"}}},
		{"stops": []any{map[string]any{"stop": "X", "id": "Y"}}},
		{"stops": []any{"X", map[string]any{"name": "X", "stop": "Y"}}}} {
		if err := (&departures{}).Configure(bad, &plugin.Request{}); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	p := &departures{}
	if err := p.Configure(plugin.Values{"stops": []any{"X", map[string]any{"name": "Hbf", "stop": "Y"}}}, &plugin.Request{}); err != nil || p.base != defaultBase {
		t.Fatalf("defaults: %+v %v", p, err)
	}
	if len(p.stops) != 2 || p.stops[0].spec.Name != "X" || p.stops[0].spec.Query != "X" ||
		p.stops[1].spec.Name != "Hbf" || p.stops[1].spec.Query != "Y" {
		t.Errorf("stops: %+v %+v", p.stops[0].spec, p.stops[1].spec)
	}
	d := p.Describe()
	arg := d.Widgets[0].Args["stop"]
	if arg.Default != "X" || len(arg.Enum) != 2 || arg.Enum[1] != "Hbf" {
		t.Errorf("stop arg: %+v", arg)
	}
	if _, ok := d.Widgets[0].Args["limit"]; !ok {
		t.Error("limit arg not declared")
	}
	if _, ok := d.Widgets[0].Args["count"]; ok {
		t.Error("count arg is still declared")
	}
}

func TestLocalityFormats(t *testing.T) {
	p, _, _ := configured(t, plugin.Values{}, "dm_locality.json")
	v := first(t, p)
	for _, c := range []struct {
		mode string
		want []string
	}{
		{"city_stop", []string{"1 Beispielstadt, Depot", "355 Nachbarstadt, Bahnhof", "RE6 Fernstadt Hbf", "4 Beispielstadt, Universität Westfriedhof Lohmannshof Wendeschleife"}},
		{"stop_city", []string{"1 Depot, Beispielstadt", "355 Bahnhof, Nachbarstadt", "RE6 Fernstadt Hbf", "4 Universität Westfriedhof Lohmannshof Wendeschleife, Beispielstadt"}},
		{"stop", []string{"1 Depot", "355 Bahnhof", "RE6 Fernstadt Hbf", "4 Universität Westfriedhof Lohmannshof Wendeschleife"}},
	} {
		for i, d := range v.list {
			got := d.Line + " " + v.destination(d, c.mode)
			if !strings.HasPrefix(got, c.want[i]) {
				t.Errorf("%s: %q does not start with %q", c.mode, got, c.want[i])
			}
		}
	}
	// The narrow form drops the last element of the chosen format.
	short := map[string][]string{
		"city_stop": {"1 Beispielstadt", "355 Nachbarstadt", "RE6 Fernstadt Hbf", "4 Beispielstadt"},
		"stop_city": {"1 Depot", "355 Bahnhof", "RE6 Fernstadt Hbf", "4 Universität Westfriedhof Lohmannshof Wendeschleife"},
		"stop":      {"1 Depot", "355 Bahnhof", "RE6 Fernstadt Hbf", "4 Universität Westfriedhof Lohmannshof Wendeschleife"},
	}
	for mode, want := range short {
		for i, d := range v.list {
			got := d.Line + " " + v.destinationShort(d, mode)
			if !strings.HasPrefix(got, want[i]) {
				t.Errorf("%s short: %q does not start with %q", mode, got, want[i])
			}
		}
	}
	for _, bad := range []string{"x", "auto", "before", "never"} {
		if _, err := localityMode(plugin.WidgetRequest{Args: map[string]any{"locality": bad}}); err == nil {
			t.Errorf("bad locality %q accepted", bad)
		}
	}
}

func TestLocalityImage(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm_locality.json")
	if v := first(t, p); v.locality != "Beispielstadt" {
		t.Fatalf("locality %q", v.locality)
	}
	short, _, _ := configured(t, plugin.Values{"lines": []any{"1", "RE6"}}, "dm_locality.json")
	for name, pp := range map[string]*departures{"DEPARTURES_PNG": p, "DEPARTURES_SHORT_PNG": short} {
		img := render.NewCanvas(400, 240, 4)
		if err := pp.Render(req, plugin.WidgetRequest{Widget: "departures",
			Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 240},
				PaddingPx: 8, RulePx: 1, BodyPx: 28}}, img); err != nil || !hasInk(img) {
			t.Fatal(err)
		}
		if out := os.Getenv(name); out != "" {
			f, _ := os.Create(out)
			png.Encode(f, img)
			f.Close()
		}
	}
}

// testDisplay is one example display type: its page, the text scale of its
// view distance and the derived page layout (ADR 0202).
type testDisplay struct {
	name          string
	width, height int
	ppi, scale    float64
	levels        int
}

var departureDisplays = []testDisplay{
	{"sticky", 800, 480, 236, 1.0, 4},
	{"e1001", 800, 480, 125, 1.41, 4},
	{"e1003", 1872, 1404, 227, 1.59, 16},
}

// layout is the page layout Paperboy derives for a widget cell of the display.
func (d testDisplay) layout(w, h int) plugin.Layout {
	base := min(16*d.scale*d.ppi/72, 0.12*float64(d.height))
	padding := max(int(math.Round(0.28*base)), 2)
	rule := max(int(math.Round(0.04*base)), 1)
	return plugin.Layout{
		Cell:      plugin.CellSize{Width: w, Height: h},
		BodyPx:    base,
		RowPx:     design.RowPx(design.NewScale(base, 0), 100*base/16/4, 100*base/16/6, rule),
		PaddingPx: padding,
		RulePx:    rule,
	}
}

// cell is the pixel rectangle of a widget that spans cols x rows of the 6 x 8
// reference grid below the status bar.
func (d testDisplay) cell(cols, rows int) (int, int) {
	status := int(math.Round(24 * d.ppi / 72))
	gridH := d.height - status
	return d.width * cols / 6, gridH * rows / 8
}

// departureList writes n departures with a long destination and some delays.
func departureList(now time.Time, n int) []departure {
	out := make([]departure, 0, n)
	for i := range n {
		planned := now.Add(time.Duration(5+i*4) * time.Minute)
		out = append(out, departure{
			Line:        fmt.Sprintf("%d", i+1),
			Destination: "Beispielstadt, Ziel mit einem langen Namen",
			Planned:     planned,
			Expected:    planned.Add(time.Duration(i%3) * time.Minute),
		})
	}
	return out
}

// The departures fill their cell at the display's base text for 4, 8 and 20
// entries on every example display type.
func TestDeparturesFillTheCell(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm.json")
	p.max = 20
	v := first(t, p)
	for _, d := range departureDisplays {
		for _, n := range []int{4, 8, 20} {
			t.Run(fmt.Sprintf("%s/%d", d.name, n), func(t *testing.T) {
				v.list = departureList(req.Now, n)
				v.all = v.list
				w, h := d.cell(6, 8)
				img := render.NewCanvas(w, h, d.levels)
				widget := plugin.WidgetRequest{Widget: "departures", Layout: d.layout(w, h),
					Args: map[string]any{"header": true}}
				if err := p.Render(req, widget, img); err != nil {
					t.Fatalf("%dx%d: %v", w, h, err)
				}
				if !hasInk(img) {
					t.Error("the cell stayed empty")
				}
			})
		}
	}
}

// The example cells of the departures do not answer ErrTooSmall on the example
// display types.
func TestDeparturesExampleCells(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm.json")
	cells := []struct {
		name string
		rows int
	}{
		{"abfahrten", 8},
		{"unterwegs", 5},
	}
	for _, d := range departureDisplays {
		for _, c := range cells {
			t.Run(d.name+"/"+c.name, func(t *testing.T) {
				w, h := d.cell(6, c.rows)
				img := render.NewCanvas(w, h, d.levels)
				widget := plugin.WidgetRequest{Widget: "departures", Layout: d.layout(w, h),
					Args: map[string]any{"header": true}}
				if err := p.Render(req, widget, img); err != nil {
					t.Fatalf("%dx%d: %v", w, h, err)
				}
				if !hasInk(img) {
					t.Error("the cell stayed empty")
				}
			})
		}
	}
}

// The same eight departures fill an 800 × 480 cell at 100 % and a 1600 × 960
// cell at 200 % with the same row role. The row floor follows the body text,
// so both pages keep the list (ADR 0208, issue #612).
func TestDeparturesScaleWithTheBody(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm.json")
	v := first(t, p)
	v.list = departureList(req.Now, 8)
	v.all = v.list

	var rowSizes []float64
	for _, tc := range []struct {
		name          string
		width, height int
		body          float64
		pad, rule     int
	}{
		{"100 % on 800 × 480", 800, 480, 16, 4, 1},
		{"200 % on 1600 × 960", 1600, 960, 32, 9, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := plugin.WidgetRequest{Widget: "departures", Layout: plugin.Layout{
				Cell:   plugin.CellSize{Width: tc.width, Height: tc.height},
				BodyPx: tc.body, PaddingPx: tc.pad, RulePx: tc.rule,
			}, Args: map[string]any{"header": true}}
			img := render.NewCanvas(tc.width, tc.height, 4)
			if err := p.Render(req, w, img); err != nil {
				t.Fatalf("%dx%d: %v", tc.width, tc.height, err)
			}
			if !hasInk(img) {
				t.Error("the cell stayed empty")
			}
			// The header leaves the list area; the same branch as Render.
			scale := design.NewScale(tc.body, tc.height-2*tc.pad)
			probe := render.NewCanvas(tc.width, tc.height, 2)
			inner := probe.Rect.Inset(tc.pad)
			top := design.RowHeader(probe, inner, "Stop", scale, tc.rule)
			rows, size := rowLayout(inner.Max.Y-top, tc.body, tc.rule)
			if size != scale.Body {
				t.Errorf("the row role is %v, want the body role %v", size, scale.Body)
			}
			if rows < len(v.list) {
				t.Errorf("%d rows fit, want all %d departures", rows, len(v.list))
			}
			rowSizes = append(rowSizes, size)
		})
	}
	if len(rowSizes) == 2 && rowSizes[1] != 2*rowSizes[0] {
		t.Errorf("the row text did not scale: 100 %% %v, 200 %% %v", rowSizes[0], rowSizes[1])
	}
}

// The display type's row role needs one row of room, so the same logical cell
// takes the same branch at 100 % and 200 % (ADR 0208, 0218).
func TestDeparturesDisplayRoleFits(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm.json")
	for _, tc := range []struct {
		name          string
		width, height int
		body          float64
		pad           int
		tooSmall      bool
	}{
		{"16 px at 100 %", 800, 24, 16, 4, true},  // 16 px of room
		{"24 px at 100 %", 800, 32, 16, 4, true},  // below one 25 px Body row
		{"25 px at 100 %", 800, 33, 16, 4, false}, // one Body row
		{"8 px at 100 %", 800, 16, 16, 4, true},   // an empty inner cell
		{"32 px at 200 %", 800, 50, 32, 9, true},  // 32 px of room
		{"46 px at 200 %", 800, 64, 32, 9, true},  // below one 49 px Body row
		{"49 px at 200 %", 800, 67, 32, 9, false}, // one Body row
		{"8 px at 200 %", 800, 17, 32, 9, true},   // an empty inner cell
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := plugin.WidgetRequest{Widget: "departures", Layout: plugin.Layout{
				Cell:   plugin.CellSize{Width: tc.width, Height: tc.height},
				BodyPx: tc.body, PaddingPx: tc.pad, RulePx: 1}}
			err := p.Render(req, w, render.NewCanvas(tc.width, tc.height, 2))
			if got := errors.Is(err, plugin.ErrTooSmall); got != tc.tooSmall {
				t.Errorf("Render = %v, want a too small cell = %v", err, tc.tooSmall)
			}
		})
	}
}

// chooseStyle builds the row style of a departures list at width.
func chooseStyle(t *testing.T, width int, delay bool) design.RowStyle {
	t.Helper()
	rows := []design.Row{{Lead: "1", Title: "", Right: "5 min"}}
	if delay {
		rows[0].RightDetail = "+2"
	}
	st, ok := design.MeasureRows(image.Rect(0, 0, width, 400), rows, design.NewScale(20, 400),
		design.RowOptions{Fixed: true})
	if !ok {
		t.Fatalf("%d px: no style", width)
	}
	return st
}

// A narrow cell drops the delay, then the last element of the place format,
// before the row shortens the destination.
func TestChooseDeparturesDropsDetailFirst(t *testing.T) {
	full := []string{"Bahnhof, Nachbarstadt"}
	short := []string{"Bahnhof"}
	fullW := render.Measure(full[0], 20, false)
	shortW := render.Measure(short[0], 20, false)
	if shortW >= fullW {
		t.Fatalf("measures: short %d, full %d", shortW, fullW)
	}
	fits := func(names []string, st design.RowStyle, width int) bool {
		return destinationsFit(names, st.Role, st.TitleWidth(width))
	}
	find := func(pred func(width int) bool) int {
		for width := 80; width < 1600; width++ {
			if pred(width) {
				return width
			}
		}
		t.Fatal("no width")
		return 0
	}
	keepDelay := find(func(width int) bool {
		return fits(full, chooseStyle(t, width, true), width)
	})
	dropDelay := find(func(width int) bool {
		return !fits(full, chooseStyle(t, width, true), width) && fits(full, chooseStyle(t, width, false), width)
	})
	dropLocality := find(func(width int) bool {
		return !fits(full, chooseStyle(t, width, false), width) && fits(short, chooseStyle(t, width, false), width)
	})
	if !(keepDelay > dropDelay && dropDelay > dropLocality) {
		t.Fatalf("widths keep %d, drop delay %d, drop locality %d", keepDelay, dropDelay, dropLocality)
	}

	names, delay := chooseDepartures(chooseStyle(t, keepDelay, true), chooseStyle(t, keepDelay, false),
		full, short, true, keepDelay)
	if !delay || names[0] != full[0] {
		t.Errorf("full fit = %v %v, want the full name with the delay", names, delay)
	}
	names, delay = chooseDepartures(chooseStyle(t, dropDelay, true), chooseStyle(t, dropDelay, false),
		full, short, true, dropDelay)
	if delay || names[0] != full[0] {
		t.Errorf("delay drop = %v %v, want the full name without a delay", names, delay)
	}
	names, delay = chooseDepartures(chooseStyle(t, dropLocality, true), chooseStyle(t, dropLocality, false),
		full, short, true, dropLocality)
	if delay || names[0] != short[0] {
		t.Errorf("locality drop = %v %v, want %q", names, delay, short[0])
	}
}

// A limit of zero is the default: it shows the same entries as an absent
// limit. A positive limit shows fewer entries at the same row role.
func TestDeparturesLimitIsAMaximum(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm.json")
	draw := func(args map[string]any) *image.Paletted {
		t.Helper()
		img := render.NewCanvas(400, 300, 2)
		w := plugin.WidgetRequest{Widget: "departures",
			Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 300},
				PaddingPx: 8, RulePx: 1, BodyPx: 28}, Args: args}
		if err := p.Render(req, w, img); err != nil {
			t.Fatal(err)
		}
		return img
	}
	absent := draw(nil)
	zero := draw(map[string]any{"limit": 0})
	one := draw(map[string]any{"limit": 1})
	if !bytes.Equal(absent.Pix, zero.Pix) {
		t.Error("limit: 0 differs from an absent limit")
	}
	if inkBottom(one) >= inkBottom(absent) {
		t.Errorf("limit 1 ends at %d, the full cell at %d; want fewer rows", inkBottom(one), inkBottom(absent))
	}
}

// A cell below the display type's row role is too small, also for the empty
// message.
func TestDeparturesShortCellIsTooSmall(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm.json")
	first(t, p).list = nil
	first(t, p).all = nil
	w := plugin.WidgetRequest{Widget: "departures",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 20},
			RulePx: 2, BodyPx: 52.4}}
	err := p.Render(req, w, render.NewCanvas(400, 20, 2))
	if !errors.Is(err, plugin.ErrTooSmall) {
		t.Fatalf("short cell = %v, want ErrTooSmall", err)
	}
	rows, size := rowLayout(20, 52.4, 2)
	if rows != 0 || size != 52.4 {
		t.Errorf("short row = %d rows at %v, want no row at 52.4", rows, size)
	}
}

// A short list keeps its natural pitch and starts at the top of its area.
func TestDeparturesShortBlockTopAligns(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm.json")
	first(t, p).list = departureList(req.Now, 2)
	first(t, p).all = first(t, p).list
	w := plugin.WidgetRequest{Widget: "departures",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 600},
			PaddingPx: 8, RulePx: 1, BodyPx: 28}}
	img := render.NewCanvas(400, 600, 2)
	if err := p.Render(req, w, img); err != nil {
		t.Fatal(err)
	}
	top, bottom := inkBounds(img)
	if top < 8 || top > 8+design.RowPitch(28, 1) {
		t.Errorf("short block starts at %d, want it at the top of the area", top)
	}
	if bottom-top > 4*design.RowPitch(28, 1) {
		t.Errorf("short block spans %d px, want the natural pitch", bottom-top)
	}
}

// A long name below the fold does not change the visible rows.
func TestHiddenDeparturesDoNotChangeTheVisibleRows(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm_locality.json")
	v := first(t, p)
	visible := departureList(req.Now, 6)
	for i := range visible {
		visible[i].Destination = "Beispielstadt, Ziel"
	}
	hidden := append([]departure{}, visible...)
	hidden = append(hidden,
		departure{Line: "7", Destination: "Nachbarstadt, Ein sehr langer Zielname", Planned: req.Now.Add(40 * time.Minute)},
		departure{Line: "8", Destination: "Nachbarstadt, Ein sehr langer Zielname", Planned: req.Now.Add(44 * time.Minute)})
	draw := func(list []departure) *image.Paletted {
		t.Helper()
		v.list = list
		v.all = list
		img := render.NewCanvas(400, 160, 4)
		w := plugin.WidgetRequest{Widget: "departures", Layout: plugin.Layout{
			Cell: plugin.CellSize{Width: 400, Height: 160}, PaddingPx: 8, RulePx: 1, BodyPx: 16}}
		if err := p.Render(req, w, img); err != nil {
			t.Fatal(err)
		}
		return img
	}
	six, eight := draw(visible), draw(hidden)
	if !bytes.Equal(six.Pix, eight.Pix) {
		t.Error("a departure below the fold changed the visible rows")
	}
}

// A long destination in a narrow cell is shortened, not dropped.
func TestDeparturesNarrowDestination(t *testing.T) {
	p, req, _ := configured(t, plugin.Values{}, "dm_locality.json")
	v := first(t, p)
	v.list = []departure{{Line: "1", Destination: "Nachbarstadt, Universität Westfriedhof Lohmannshof Wendeschleife",
		Planned: req.Now.Add(5 * time.Minute)}}
	v.all = v.list
	for _, locality := range []string{"city_stop", "stop_city", "stop"} {
		img := render.NewCanvas(200, 240, 4)
		w := plugin.WidgetRequest{Widget: "departures", Layout: plugin.Layout{
			Cell: plugin.CellSize{Width: 200, Height: 240}, PaddingPx: 8, RulePx: 1, BodyPx: 16},
			Args: map[string]any{"locality": locality}}
		if err := p.Render(req, w, img); err != nil {
			t.Fatalf("%s: %v", locality, err)
		}
		if !hasInk(img) {
			t.Errorf("%s: drew nothing", locality)
		}
	}
}

// inkBottom is the last row with ink.
func inkBottom(img *image.Paletted) int {
	_, bottom := inkBounds(img)
	return bottom
}

// inkBounds is the first and last row with ink; top is -1 for an empty image.
func inkBounds(img *image.Paletted) (top, bottom int) {
	top, bottom = -1, -1
	white := uint8(len(img.Palette) - 1)
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				if top < 0 {
					top = y
				}
				bottom = y
				break
			}
		}
	}
	return top, bottom
}

func hasInk(img *image.Paletted) bool {
	for _, px := range img.Pix {
		if px != uint8(len(img.Palette)-1) {
			return true
		}
	}
	return false
}

// rowRules counts the horizontal dividers that span the inner width, so a test
// counts the list rows: one divider separates two rows.
func rowRules(img *image.Paletted, inner image.Rectangle) int {
	white := uint8(len(img.Palette) - 1)
	rules, band := 0, false
	for y := inner.Min.Y; y < inner.Max.Y; y++ {
		dark := 0
		for x := inner.Min.X; x < inner.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				dark++
			}
		}
		full := dark >= inner.Dx()-1
		if full && !band {
			rules++
		}
		band = full
	}
	return rules
}
