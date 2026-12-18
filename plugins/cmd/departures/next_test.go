package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// configuredNext starts a plugin with mock stop finder and departure monitor
// answers. finders maps the stop finder query to a fixture name; dm maps the
// monitored stop id to a departure monitor fixture name.
func configuredNext(t *testing.T, cfg plugin.Values, finders, dm map[string]string) (*departures, *plugin.Request, *atomic.Int32) {
	t.Helper()
	var finds atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/XML_STOPFINDER_REQUEST":
			finds.Add(1)
			name := finders[r.URL.Query().Get("name_sf")]
			if name == "" {
				name = "stopfinder.json"
			}
			w.Write(fixture(t, name))
		case "/XML_DM_REQUEST":
			name := dm[r.URL.Query().Get("name_dm")]
			if name == "" {
				http.Error(w, "unknown stop "+r.URL.Query().Get("name_dm"), 400)
				return
			}
			w.Write(fixture(t, name))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	if cfg == nil {
		cfg = plugin.Values{}
	}
	cfg["base"] = srv.URL
	if _, ok := cfg["stops"]; !ok {
		cfg["stops"] = []any{"Beispielstadt, Marktplatz"}
	}
	p := &departures{client: srv.Client()}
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

func TestParseOnwardTargets(t *testing.T) {
	deps, _, err := parseDepartures(fixture(t, "dm_next.json"))
	if err != nil || len(deps) != 5 {
		t.Fatalf("%d %v", len(deps), err)
	}
	line := func(name string) departure {
		t.Helper()
		for _, d := range deps {
			if d.Line == name {
				return d
			}
		}
		t.Fatalf("no departure %q", name)
		return departure{}
	}
	target := targetStop{spec: stopSpec{Name: "Hauptbahnhof"}, id: "de:00000:2002", stopID: "20002002"}
	stop, ok := line("4").targetStop(target)
	if !ok {
		t.Fatal("line 4 does not reach the target")
	}
	wantArrival := time.Date(2026, 11, 7, 11, 50, 0, 0, time.UTC)
	if !stop.arrival().Equal(wantArrival) || stop.arrivalDelay() != 3 {
		t.Errorf("arrival = %v delay %d, want %v delay 3", stop.arrival(), stop.arrivalDelay(), wantArrival)
	}
	if !stop.ArrivalPlanned.Equal(time.Date(2026, 11, 7, 11, 47, 0, 0, time.UTC)) {
		t.Errorf("planned arrival = %v", stop.ArrivalPlanned)
	}

	// A departure without an estimated arrival falls back to the planned one.
	cancelled, ok := line("S 5").targetStop(target)
	if !ok || !cancelled.arrival().Equal(time.Date(2026, 11, 7, 11, 55, 0, 0, time.UTC)) || cancelled.arrivalDelay() != 0 {
		t.Errorf("cancelled arrival = %+v ok %v", cancelled, ok)
	}

	// A numeric target matches the numeric stopId even without a global id.
	numeric := targetStop{spec: stopSpec{Name: "Ziel"}, stopID: "20004004"}
	stop, ok = line("N 2").targetStop(numeric)
	if !ok || !stop.arrival().Equal(time.Date(2026, 11, 7, 11, 59, 0, 0, time.UTC)) {
		t.Errorf("numeric target = %+v ok %v", stop, ok)
	}
	if _, ok := line("4").targetStop(numeric); ok {
		t.Error("a departure without the numeric stopId matched")
	}

	// A global target id matches a platform id below the stop id.
	if !(onwardStop{ID: "de:00000:2002:0:1"}).matches(target) {
		t.Error("a platform id below the stop id did not match")
	}
}

func TestNextDescribe(t *testing.T) {
	p, _, _ := configuredNext(t, plugin.Values{
		"stops": []any{map[string]any{"name": "Markt", "stop": "de:00000:1001"}},
		"targets": []any{
			map[string]any{"name": "Hauptbahnhof", "stop": "Beispielstadt, Hauptbahnhof"},
			map[string]any{"name": "Ziel", "stop": "20004004"},
		},
	}, map[string]string{"Beispielstadt, Hauptbahnhof": "stopfinder_hbf.json"},
		map[string]string{"de:00000:1001": "dm_next.json"})
	var next *plugin.WidgetInfo
	for i := range p.Describe().Widgets {
		if p.Describe().Widgets[i].Widget == "next" {
			next = &p.Describe().Widgets[i]
		}
		if p.Describe().Widgets[i].Widget == "departures" {
			target, ok := p.Describe().Widgets[i].Args["target"]
			if !ok || !target.Allows("") || !target.Allows("Hauptbahnhof") || !target.Allows("Ziel") {
				t.Errorf("departures target arg = %+v", target)
			}
		}
	}
	if next == nil {
		t.Fatal("no next widget declared")
	}
	if len(next.Kinds) != 1 || next.Kinds[0] != plugin.KindImage || len(next.Sizes) != 4 {
		t.Errorf("next declaration = %+v", next)
	}
	for _, name := range []string{"stop", "direction", "header", "time", "locality", "locality_order", "target"} {
		if _, ok := next.Args[name]; !ok {
			t.Errorf("next misses arg %q", name)
		}
	}
	stopArg := next.Args["stop"]
	if stopArg.Default != "" || !stopArg.Allows("") || !stopArg.Allows("Markt") {
		t.Errorf("stop arg = %+v", stopArg)
	}
	targetArg := next.Args["target"]
	if !targetArg.Allows("") || !targetArg.Allows("Hauptbahnhof") || !targetArg.Allows("Ziel") {
		t.Errorf("target arg = %+v", targetArg)
	}
	for _, v := range p.Describe().Values {
		target, ok := v.Args["target"]
		if v.Name == "stop" {
			if ok {
				t.Error("stop value declares the target argument")
			}
			continue
		}
		if !ok || !target.Allows("") || !target.Allows("Hauptbahnhof") || !target.Allows("Ziel") {
			t.Errorf("value %s target arg = %+v", v.Name, target)
		}
	}
}

func TestNextConfig(t *testing.T) {
	for _, bad := range []plugin.Values{
		{"stops": []any{"X"}, "targets": "X"},
		{"stops": []any{"X"}, "targets": []any{""}},
		{"stops": []any{"X"}, "targets": []any{map[string]any{"name": "Z"}}},
		{"stops": []any{"X"}, "targets": []any{map[string]any{"stop": "Y", "id": "Z"}}},
		{"stops": []any{"X"}, "targets": []any{"Y", map[string]any{"name": "Y", "stop": "Z"}}},
	} {
		if err := (&departures{}).Configure(bad, &plugin.Request{}); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	p := &departures{}
	if err := p.Configure(plugin.Values{"stops": []any{"X"}, "targets": []any{"Z", map[string]any{"name": "Hbf", "stop": "Y"}}}, &plugin.Request{}); err != nil {
		t.Fatal(err)
	}
	if len(p.targets) != 2 || p.targets[0].spec.Name != "Z" || p.targets[0].spec.Query != "Z" ||
		p.targets[1].spec.Name != "Hbf" || p.targets[1].spec.Query != "Y" {
		t.Errorf("targets: %+v %+v", p.targets[0].spec, p.targets[1].spec)
	}
}

func TestNextSelection(t *testing.T) {
	p, req, _ := configuredNext(t, plugin.Values{
		"stops": []any{map[string]any{"name": "Markt", "stop": "de:00000:1001"}},
	}, nil, map[string]string{"de:00000:1001": "dm_next.json"})

	slide, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next"}, req.Now)
	if err != nil {
		t.Fatal(err)
	}
	if !slide.found || slide.header != "" {
		t.Errorf("slide = %+v", slide)
	}
	if slide.hero.Label != "Linie M1" || slide.hero.Value != "Rathaus" {
		t.Errorf("hero = %+v", slide.hero)
	}
	if slide.hero.Caption != "in 2 min · 12:32" {
		t.Errorf("caption = %q", slide.hero.Caption)
	}
	if len(slide.hero.Details) != 1 || slide.hero.Details[0] != "Gleis 1" || slide.hero.Note != "" {
		t.Errorf("details = %v note %q", slide.hero.Details, slide.hero.Note)
	}

	// dm_directions has two platform groups with derived labels.
	p, req, _ = configuredNext(t, plugin.Values{
		"stops": []any{map[string]any{"name": "Markt", "stop": "de:00000:1001"}},
	}, nil, map[string]string{"de:00000:1001": "dm_directions.json"})
	slide, err = p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: map[string]any{
		"header": true, "direction": []any{"Südstadt (S)"}}}, req.Now)
	if err != nil {
		t.Fatal(err)
	}
	if slide.hero.Label != "Linie 3" || slide.hero.Value != "Fern, Südstadt" || slide.hero.Caption != "in 6 min · 12:36" {
		t.Errorf("direction hero = %+v", slide.hero)
	}
	if slide.header != "Marktplatz, Beispielstadt · Südstadt (S)" {
		t.Errorf("header = %q", slide.header)
	}
	slide, err = p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: map[string]any{"header": true}}, req.Now)
	if err != nil {
		t.Fatal(err)
	}
	if slide.header != "Marktplatz, Beispielstadt" {
		t.Errorf("header without direction = %q", slide.header)
	}
	if slide.hero.Label != "Linie 1" {
		t.Errorf("next without direction = %+v", slide.hero)
	}
	if _, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: map[string]any{
		"direction": []any{"Nope (X)"}}}, req.Now); err == nil {
		t.Error("an unknown direction was accepted")
	}
}

func TestNextTarget(t *testing.T) {
	newPlugin := func(t *testing.T, cfg plugin.Values) (*departures, *plugin.Request, *atomic.Int32) {
		t.Helper()
		base := plugin.Values{
			"stops": []any{map[string]any{"name": "Markt", "stop": "de:00000:1001"}},
			"targets": []any{
				map[string]any{"name": "Hauptbahnhof", "stop": "Beispielstadt, Hauptbahnhof"},
				map[string]any{"name": "Ziel", "stop": "20004004"},
			},
		}
		for k, v := range cfg {
			base[k] = v
		}
		return configuredNext(t, base,
			map[string]string{"Beispielstadt, Hauptbahnhof": "stopfinder_hbf.json"},
			map[string]string{"de:00000:1001": "dm_next.json"})
	}
	slideOf := func(t *testing.T, p *departures, req *plugin.Request, args map[string]any) nextSlide {
		t.Helper()
		if err := p.Prepare(req); err != nil {
			t.Fatal(err)
		}
		slide, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: args}, req.Now)
		if err != nil {
			t.Fatal(err)
		}
		return slide
	}

	p, req, finds := newPlugin(t, nil)
	slide := slideOf(t, p, req, map[string]any{"target": "Hauptbahnhof"})
	if !slide.found || slide.hero.Label != "Linie 4" || slide.hero.Value != "Hauptbahnhof" {
		t.Errorf("target hero = %+v", slide.hero)
	}
	if slide.hero.Caption != "ab in 7 min · an 12:50" {
		t.Errorf("auto target caption = %q", slide.hero.Caption)
	}
	if len(slide.hero.Details) != 2 || slide.hero.Details[0] != "+2 min" || slide.hero.Details[1] != "Gleis 1" {
		t.Errorf("target details = %v", slide.hero.Details)
	}
	if slide.hero.Note != "" {
		t.Errorf("target note = %q", slide.hero.Note)
	}

	slide = slideOf(t, p, req, map[string]any{"target": "Hauptbahnhof", "time": "clock"})
	if slide.hero.Caption != "ab 12:37 · an 12:50" {
		t.Errorf("clock target caption = %q", slide.hero.Caption)
	}
	slide = slideOf(t, p, req, map[string]any{"target": "Hauptbahnhof", "time": "minutes"})
	if slide.hero.Caption != "ab in 7 min · an in 20 min" {
		t.Errorf("minutes target caption = %q", slide.hero.Caption)
	}

	// The numeric target matches the onward stop by its stopId. Its headsign
	// differs from the target name and appears as a detail.
	slide = slideOf(t, p, req, map[string]any{"target": "Ziel", "time": "clock"})
	if !slide.found || slide.hero.Label != "Linie N 2" || slide.hero.Value != "Ziel" {
		t.Errorf("numeric target hero = %+v", slide.hero)
	}
	if slide.hero.Caption != "ab 12:45 · an 12:59" {
		t.Errorf("numeric target caption = %q", slide.hero.Caption)
	}
	if len(slide.hero.Details) != 2 || slide.hero.Details[0] != "Richtung Bahnhof, Nachbarstadt" || slide.hero.Details[1] != "Gleis 2" {
		t.Errorf("numeric target details = %v", slide.hero.Details)
	}

	// The target finder ran once for the name target and not for the numeric
	// target or the stop given by id.
	if got := finds.Load(); got != 1 {
		t.Errorf("stop finder asked %d times, want 1", got)
	}

	// Without an estimated arrival the planned arrival is shown.
	p, req, _ = newPlugin(t, plugin.Values{"lines": []any{"3"}})
	slide = slideOf(t, p, req, map[string]any{"target": "Hauptbahnhof", "time": "clock"})
	if !slide.found || slide.hero.Caption != "ab 12:50 · an 13:05" {
		t.Errorf("planned target arrival = %+v", slide.hero)
	}
	if len(slide.hero.Details) != 1 || slide.hero.Details[0] != "Gleis 2" {
		t.Errorf("planned target details = %v", slide.hero.Details)
	}

	// A cancelled departure that reaches the target stays visible with the
	// cancellation note.
	p, req, _ = newPlugin(t, plugin.Values{"lines": []any{"S 5"}})
	slide = slideOf(t, p, req, map[string]any{"target": "Hauptbahnhof", "time": "clock"})
	if !slide.found || slide.hero.Label != "Linie S 5" || slide.hero.Note != "Ausfall" {
		t.Errorf("cancelled target hero = %+v", slide.hero)
	}
	if slide.hero.Caption != "ab 12:40 · an 12:55" {
		t.Errorf("cancelled target caption = %q", slide.hero.Caption)
	}
	for _, detail := range slide.hero.Details {
		if strings.HasPrefix(detail, "+") || strings.HasPrefix(detail, "-") {
			t.Errorf("a cancelled departure shows a delay detail: %v", slide.hero.Details)
		}
	}
}

func TestNextCancelledAndEmpty(t *testing.T) {
	p, req, _ := configuredNext(t, plugin.Values{"lines": []any{"S 5"}},
		nil, map[string]string{"de:00000:1001": "dm_next.json"})
	if err := p.Prepare(req); err != nil {
		t.Fatal(err)
	}
	slide, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next"}, req.Now)
	if err != nil {
		t.Fatal(err)
	}
	if !slide.found || slide.hero.Caption != "12:40" || slide.hero.Note != "Ausfall" {
		t.Errorf("cancelled slide = %+v", slide)
	}
	if slide.hero.Label != "Linie S 5" || slide.hero.Value != "Zentralstation" {
		t.Errorf("cancelled hero = %+v", slide.hero)
	}

	// No matching departure renders the localized empty state and still
	// answers ErrTooSmall in a tiny cell.
	p, req, _ = configuredNext(t, plugin.Values{"lines": []any{"NOPE"}},
		nil, map[string]string{"de:00000:1001": "dm_next.json"})
	if err := p.Prepare(req); err != nil {
		t.Fatal(err)
	}
	slide, err = p.makeNextSlide(plugin.WidgetRequest{Widget: "next"}, req.Now)
	if err != nil || slide.found {
		t.Fatalf("empty slide = %+v err %v", slide, err)
	}
	img := render.NewCanvas(400, 200, 2)
	w := plugin.WidgetRequest{Widget: "next", Layout: plugin.Layout{
		Cell: plugin.CellSize{Width: 400, Height: 200}, PaddingPx: 8, RulePx: 1, BodyPx: 28}}
	if err := p.Render(req, w, img); err != nil {
		t.Fatalf("empty render: %v", err)
	}
	if !hasInk(img) {
		t.Error("the empty state drew nothing")
	}
	tiny := plugin.WidgetRequest{Widget: "next", Layout: plugin.Layout{
		Cell: plugin.CellSize{Width: 20, Height: 8}, PaddingPx: 2, RulePx: 1, BodyPx: 16}}
	if err := p.Render(req, tiny, render.NewCanvas(20, 8, 2)); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("tiny empty cell = %v, want ErrTooSmall", err)
	}
}

func TestNextStopFilter(t *testing.T) {
	p, req, _ := configuredNext(t, plugin.Values{
		"stops": []any{
			map[string]any{"name": "Markt", "stop": "de:00000:1001"},
			map[string]any{"name": "Hbf", "stop": "de:00000:2002"},
		},
	}, nil, map[string]string{
		"de:00000:1001": "dm_next.json",
		"de:00000:2002": "dm_locality.json",
	})
	slideOf := func(t *testing.T, args map[string]any) nextSlide {
		t.Helper()
		if err := p.Prepare(req); err != nil {
			t.Fatal(err)
		}
		slide, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: args}, req.Now)
		if err != nil {
			t.Fatal(err)
		}
		return slide
	}
	// Empty stop takes the earliest departure across both configured stops.
	slide := slideOf(t, nil)
	if !slide.found || slide.hero.Label != "Linie M1" || slide.hero.Value != "Rathaus" {
		t.Errorf("all stops next = %+v", slide.hero)
	}
	// An explicit stop picks that stop's next departure and header.
	slide = slideOf(t, map[string]any{"stop": "Hbf", "header": true})
	if !slide.found || slide.hero.Label != "Linie 1" || slide.hero.Value != "Depot" {
		t.Errorf("Hbf next = %+v", slide.hero)
	}
	if slide.hero.Caption != "in 4 min · 12:34" {
		t.Errorf("Hbf caption = %q", slide.hero.Caption)
	}
	if slide.header != "Hauptbahnhof, Beispielstadt" {
		t.Errorf("Hbf header = %q", slide.header)
	}
	slide = slideOf(t, map[string]any{"stop": "Markt"})
	if !slide.found || slide.hero.Label != "Linie M1" {
		t.Errorf("Markt next = %+v", slide.hero)
	}
	if _, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: map[string]any{"stop": "Nope"}}, req.Now); err == nil {
		t.Error("an unknown stop was accepted")
	}
}

func TestNextRender(t *testing.T) {
	p, req, _ := configuredNext(t, plugin.Values{
		"targets": []any{map[string]any{"name": "Hauptbahnhof", "stop": "Beispielstadt, Hauptbahnhof"}},
	}, map[string]string{"Beispielstadt, Hauptbahnhof": "stopfinder_hbf.json"},
		map[string]string{"de:00000:1001": "dm_next.json"})
	if err := p.Prepare(req); err != nil {
		t.Fatal(err)
	}
	for _, args := range []map[string]any{
		nil,
		{"header": true},
		{"target": "Hauptbahnhof", "time": "clock"},
		{"target": "Hauptbahnhof", "header": true, "direction": []any{"Beispielstadt, Marktplatz"}},
	} {
		img := render.NewCanvas(640, 360, 4)
		w := plugin.WidgetRequest{Widget: "next", Args: args, Layout: plugin.Layout{
			Cell: plugin.CellSize{Width: 640, Height: 360}, PaddingPx: 10, RulePx: 1, BodyPx: 28}}
		if err := p.Render(req, w, img); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !hasInk(img) {
			t.Errorf("%v: empty widget", args)
		}
	}
	// A cell too small for the hero answers ErrTooSmall, also with a header.
	for _, header := range []bool{false, true} {
		img := render.NewCanvas(100, 20, 2)
		w := plugin.WidgetRequest{Widget: "next", Args: map[string]any{"header": header}, Layout: plugin.Layout{
			Cell: plugin.CellSize{Width: 100, Height: 20}, PaddingPx: 4, RulePx: 1, BodyPx: 28}}
		if err := p.Render(req, w, img); !errors.Is(err, plugin.ErrTooSmall) {
			t.Errorf("tiny cell header=%v: %v, want ErrTooSmall", header, err)
		}
	}
	if err := p.Render(req, plugin.WidgetRequest{Widget: "nope",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 100, Height: 100}}},
		render.NewCanvas(100, 100, 2)); !errors.Is(err, plugin.ErrUnknownWidget) {
		t.Errorf("unknown widget = %v", err)
	}
}
