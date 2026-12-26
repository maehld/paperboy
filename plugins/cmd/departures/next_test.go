package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// configuredNext starts a plugin with mock stop finder and departure monitor
// answers. finders maps the stop finder query to a fixture name; dm maps the
// monitored stop id to a departure monitor fixture name. Other stops in the
// pool answer without departures.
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
				w.Write([]byte(`{"version":"11.0.6.72","locations":[],"stopEvents":[]}`))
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

func TestParseOnwardStops(t *testing.T) {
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
	// The last onward stop carries the arrival times used for the route end.
	stop, ok := routeEnd(line("4"))
	if !ok {
		t.Fatal("line 4 has no route end")
	}
	wantArrival := time.Date(2026, 11, 7, 11, 50, 0, 0, time.UTC)
	if !stop.arrival().Equal(wantArrival) || stop.arrivalDelay() != 3 {
		t.Errorf("arrival = %v delay %d, want %v delay 3", stop.arrival(), stop.arrivalDelay(), wantArrival)
	}
	if !stop.ArrivalPlanned.Equal(time.Date(2026, 11, 7, 11, 47, 0, 0, time.UTC)) {
		t.Errorf("planned arrival = %v", stop.ArrivalPlanned)
	}
	if stop.Locality != "Beispielstadt" || !stop.HasCoord {
		t.Errorf("onward stop locality/coord = %+v", stop)
	}

	// A departure without an estimated arrival falls back to the planned one.
	cancelled, ok := routeEnd(line("S 5"))
	if !ok || !cancelled.arrival().Equal(time.Date(2026, 11, 7, 11, 55, 0, 0, time.UTC)) || cancelled.arrivalDelay() != 0 {
		t.Errorf("cancelled arrival = %+v ok %v", cancelled, ok)
	}

	// A numeric stop matches the numeric stopId even without a global id.
	numeric := stopRef{spec: stopSpec{Name: "Ziel"}, stopID: "20004004"}
	stop, ok = routeEnd(line("N 2"))
	if !ok || !stop.arrival().Equal(time.Date(2026, 11, 7, 11, 59, 0, 0, time.UTC)) {
		t.Errorf("numeric route end = %+v ok %v", stop, ok)
	}
	if !stop.matches(numeric) {
		t.Error("a numeric stop did not match the onward stop")
	}
	if routeEndMatches(line("4"), numeric) {
		t.Error("a departure without the numeric stopId matched")
	}

	// A global stop id matches a platform id below the stop id.
	destination := stopRef{spec: stopSpec{Name: "Hauptbahnhof"}, id: "de:00000:2002", stopID: "20002002"}
	if !(onwardStop{ID: "de:00000:2002:0:1"}).matches(destination) {
		t.Error("a platform id below the stop id did not match")
	}
}

// routeEndMatches reports whether any onward stop matches ref.
func routeEndMatches(d departure, ref stopRef) bool {
	for _, o := range d.Onward {
		if o.matches(ref) {
			return true
		}
	}
	return false
}

func TestNextDescribe(t *testing.T) {
	cfg := plugin.Values{
		"stops": []any{
			map[string]any{"name": "Markt", "stop": "de:00000:1001"},
			map[string]any{"name": "Hauptbahnhof", "stop": "Beispielstadt, Hauptbahnhof"},
			map[string]any{"name": "Ziel", "stop": "20004004"},
		},
	}
	p, _, _ := configuredNext(t, cfg,
		map[string]string{"Beispielstadt, Hauptbahnhof": "stopfinder_hbf.json"},
		map[string]string{"de:00000:1001": "dm_next.json"})
	d := p.Describe()
	var next *plugin.WidgetInfo
	for i := range d.Widgets {
		if d.Widgets[i].Widget == "next" {
			next = &d.Widgets[i]
		}
		if d.Widgets[i].Widget == "departures" {
			dir, ok := d.Widgets[i].Args["direction"]
			markt := dir.EnumBy["Markt"]
			if !ok || dir.Type != "list" || dir.DependsOn != "stop" || len(dir.Enum) != 2 ||
				len(markt) != 2 || fmt.Sprint(markt) != fmt.Sprint([]any{dirHbf, dirNachbar}) ||
				dir.EnumBy["Hauptbahnhof"] == nil || len(dir.EnumBy["Hauptbahnhof"]) != 0 ||
				!dir.Allows(dirHbf) || !dir.Allows(dirNachbar) {
				t.Errorf("departures direction arg = %+v", dir)
			}
			via, ok := d.Widgets[i].Args["via"]
			if !ok || via.Type != "list" || !via.Allows("Hauptbahnhof") {
				t.Errorf("departures via arg = %+v", via)
			}
			to, ok := d.Widgets[i].Args["to"]
			if !ok || to.Type != "string" || to.Default != "" || !to.Allows("") ||
				!to.Allows("Hauptbahnhof") || to.Allows("Nope") || to.EnumLabels[""] != "all destinations" {
				t.Errorf("departures to arg = %+v", to)
			}
			loc, ok := d.Widgets[i].Args["locality"]
			if !ok || loc.Default != "city_stop" || !loc.Allows("city_stop") || !loc.Allows("stop_city") || !loc.Allows("stop") || loc.EnumLabels["city_stop"] != "City, Stop" {
				t.Errorf("departures locality arg = %+v", loc)
			}
			for _, removed := range []string{"destination", "locality_order", "target"} {
				if _, ok := d.Widgets[i].Args[removed]; ok {
					t.Errorf("departures still declares %q", removed)
				}
			}
		}
	}
	if next == nil {
		t.Fatal("no next widget declared")
	}
	if len(next.Kinds) != 1 || next.Kinds[0] != plugin.KindImage {
		t.Errorf("next declaration = %+v", next)
	}
	for _, name := range []string{"stop", "header", "time", "locality", "direction", "to", "via"} {
		if _, ok := next.Args[name]; !ok {
			t.Errorf("next misses arg %q", name)
		}
	}
	for _, removed := range []string{"destination", "locality_order", "target"} {
		if _, ok := next.Args[removed]; ok {
			t.Errorf("next still declares %q", removed)
		}
	}
	stopArg := next.Args["stop"]
	if stopArg.Default != "" || !stopArg.Allows("") || !stopArg.Allows("Markt") || !stopArg.Allows("Hauptbahnhof") {
		t.Errorf("stop arg = %+v", stopArg)
	}
	dirArg := next.Args["direction"]
	if dirArg.Type != "list" || dirArg.DependsOn != "stop" || len(dirArg.EnumBy["Markt"]) != 2 ||
		!dirArg.Allows(dirHbf) || !dirArg.Allows(dirNachbar) || dirArg.Allows("Nope") {
		t.Errorf("direction arg = %+v", dirArg)
	}
	toArg := next.Args["to"]
	if toArg.Type != "string" || toArg.Default != "" || !toArg.Allows("") ||
		!toArg.Allows("Hauptbahnhof") || toArg.Allows("Nope") {
		t.Errorf("to arg = %+v", toArg)
	}
	platformArg := next.Args["platform"]
	if platformArg.Type != "string" || platformArg.Default != "auto" ||
		!platformArg.Allows("auto") || !platformArg.Allows("always") || !platformArg.Allows("never") ||
		platformArg.Allows("Nope") {
		t.Errorf("platform arg = %+v", platformArg)
	}
	for _, v := range d.Values {
		if v.Name == "stop" {
			if _, ok := v.Args["direction"]; ok {
				t.Error("stop value declares the direction argument")
			}
			if _, ok := v.Args["to"]; ok {
				t.Error("stop value declares the to argument")
			}
			if _, ok := v.Args["via"]; ok {
				t.Error("stop value declares the via argument")
			}
			continue
		}
		dir, ok := v.Args["direction"]
		if !ok || dir.DependsOn != "stop" || len(dir.EnumBy["Markt"]) != 2 || !dir.Allows(dirHbf) || !dir.Allows(dirNachbar) {
			t.Errorf("value %s direction arg = %+v", v.Name, dir)
		}
		to, ok := v.Args["to"]
		if !ok || to.Type != "string" || to.Default != "" || !to.Allows("") || !to.Allows("Hauptbahnhof") {
			t.Errorf("value %s to arg = %+v", v.Name, to)
		}
		if _, ok := v.Args["via"]; !ok && (v.Name == "departures" || v.Name == "next") {
			t.Errorf("value %s has no via arg", v.Name)
		}
		for _, removed := range []string{"destination", "locality_order", "target"} {
			if _, ok := v.Args[removed]; ok {
				t.Errorf("value %s still declares %q", v.Name, removed)
			}
		}
	}
}

func TestDirectionChoicesPerStop(t *testing.T) {
	p, _, _ := configuredNext(t, plugin.Values{
		"stops": []any{
			map[string]any{"name": "Markt", "stop": "de:00000:1001"},
			map[string]any{"name": "Hbf", "stop": "de:00000:2002"},
		},
	}, nil, map[string]string{
		"de:00000:1001": "dm_next.json",
		"de:00000:2002": "dm_locality.json",
	})
	d := p.Describe()
	var known map[string]plugin.Arg
	for _, w := range d.Widgets {
		if w.Widget == "departures" {
			known = w.Args
		}
	}
	dir := known["direction"]
	markt, hbf := dir.EnumBy["Markt"], dir.EnumBy["Hbf"]
	if dir.DependsOn != "stop" || len(markt) != 2 || len(hbf) != 3 || len(dir.Enum) != 5 {
		t.Fatalf("direction choices = %+v", dir)
	}
	marktLabel, hbfLabel := markt[0].(string), hbf[0].(string)
	if marktLabel == hbfLabel {
		t.Fatalf("both stops share the label %q", marktLabel)
	}
	if err := (plugin.Values{"stop": "Markt", "direction": []any{marktLabel}}).CheckEnums(known); err != nil {
		t.Errorf("the Markt direction was rejected: %v", err)
	}
	if err := (plugin.Values{"stop": "Markt", "direction": []any{hbfLabel}}).CheckEnums(known); err == nil {
		t.Errorf("the Hbf direction %q was accepted for Markt", hbfLabel)
	}
	if _, err := p.Values(&plugin.Request{Values: []string{"departures"},
		ValueArgs: plugin.Values{"stop": "Markt", "direction": []any{hbfLabel}}}); err == nil {
		t.Error("the Hbf direction was accepted for Markt by Values")
	}
}

func TestNextConfig(t *testing.T) {
	for _, bad := range []plugin.Values{
		{"stops": []any{"X"}, "targets": []any{"Z"}},
		{"stops": []any{"X"}, "directions": []any{"Z"}},
		{"stops": "X"},
		{"stops": []any{""}},
		{"stops": []any{map[string]any{"name": "Z"}}},
		{"stops": []any{map[string]any{"stop": "Y", "id": "Z"}}},
		{"stops": []any{"Y", map[string]any{"name": "Y", "stop": "Z"}}},
	} {
		if err := (&departures{}).Configure(bad, &plugin.Request{}); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	p := &departures{}
	if err := p.Configure(plugin.Values{"stops": []any{"X", map[string]any{"name": "Hbf", "stop": "Y"}}}, &plugin.Request{}); err != nil {
		t.Fatal(err)
	}
	if len(p.stops) != 2 || p.stops[0].spec.Name != "X" || p.stops[0].spec.Query != "X" ||
		p.stops[1].spec.Name != "Hbf" || p.stops[1].spec.Query != "Y" {
		t.Errorf("stops: %+v %+v", p.stops[0].spec, p.stops[1].spec)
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
	if slide.hero.Badge != "M1" || slide.hero.Label != "" || slide.hero.Value != "Beispielstadt, Rathaus" {
		t.Errorf("hero = %+v", slide.hero)
	}
	if slide.hero.Caption != "in 2 min · ab 12:32" {
		t.Errorf("caption = %q", slide.hero.Caption)
	}
	if !slide.hero.KeepCaption {
		t.Error("the next hero does not keep its departure time on a short cell")
	}
	if len(slide.hero.Details) != 2 || slide.hero.Details[0] != "direkt · an 12:36" ||
		slide.hero.Details[1] != dirHbf || slide.hero.Note != "" {
		t.Errorf("details = %v note %q", slide.hero.Details, slide.hero.Note)
	}
	slide, err = p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: map[string]any{
		"platform": "never"}}, req.Now)
	if err != nil {
		t.Fatal(err)
	}
	if len(slide.hero.Details) != 1 || slide.hero.Details[0] != "direkt · an 12:36" {
		t.Errorf("platform never details = %v", slide.hero.Details)
	}
	slide, err = p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: map[string]any{
		"platform": "always", "locality": "stop"}}, req.Now)
	if err != nil {
		t.Fatal(err)
	}
	if len(slide.hero.Details) != 2 || slide.hero.Details[0] != "direkt · an 12:36" ||
		slide.hero.Details[1] != "Hauptbahnhof" {
		t.Errorf("platform always details = %v", slide.hero.Details)
	}
	if _, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: map[string]any{
		"platform": "nope"}}, req.Now); err == nil {
		t.Error("an unknown platform mode was accepted")
	}

	slide, err = p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: map[string]any{
		"header": true}}, req.Now)
	if err != nil {
		t.Fatal(err)
	}
	if slide.header != "Beispielstadt, Marktplatz" {
		t.Errorf("header = %q", slide.header)
	}
	if _, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: map[string]any{
		"direction": []any{"Nope"}}}, req.Now); err == nil {
		t.Error("an unknown direction was accepted")
	}
	if _, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: map[string]any{
		"via": []any{"Nope"}}}, req.Now); err == nil {
		t.Error("an unknown via stop was accepted")
	}
}

// The caption names the departure in every time mode when it fits.
func TestNextCaptionNamesDeparture(t *testing.T) {
	p, req, _ := configuredNext(t, nil, nil, map[string]string{"de:00000:1001": "dm_next.json"})
	if err := p.Prepare(req); err != nil {
		t.Fatal(err)
	}
	clock := func(d time.Duration) string {
		return req.Now.Add(d).In(p.location).Format("15:04")
	}
	later := departure{Planned: req.Now.Add(2 * time.Hour)}
	if got, want := p.nextCaption(later, req.Now, "auto"), "ab "+clock(2*time.Hour); got != want {
		t.Errorf("far auto caption = %q, want %q", got, want)
	}
	if got, want := p.nextCaption(later, req.Now, "clock"), "ab "+clock(2*time.Hour); got != want {
		t.Errorf("far clock caption = %q, want %q", got, want)
	}
	cancelled := departure{Planned: later.Planned, Cancelled: true}
	if got, want := p.nextCaption(cancelled, req.Now, "auto"), "ab "+clock(2*time.Hour); got != want {
		t.Errorf("cancelled caption = %q, want %q", got, want)
	}
	near := departure{Planned: req.Now.Add(30 * time.Minute)}
	if got, want := p.nextCaption(near, req.Now, "auto"), "in 30 min · ab "+clock(30*time.Minute); got != want {
		t.Errorf("near auto caption = %q, want %q", got, want)
	}
	if got := p.nextCaption(near, req.Now, "minutes"); got != "in 30 min" {
		t.Errorf("near minutes caption = %q", got)
	}
	if got := p.nextCaption(departure{Planned: req.Now.Add(-time.Minute)}, req.Now, "minutes"); got != "jetzt" {
		t.Errorf("now minutes caption = %q", got)
	}
	if got := p.fitNextCaption("in 30 min · ab "+clock(30*time.Minute), 200, 25); got != "in 30 min · "+clock(30*time.Minute) {
		t.Errorf("narrow caption = %q", got)
	}
	if got := p.fitNextCaption("in 30 min · ab "+clock(30*time.Minute), 600, 25); got != "in 30 min · ab "+clock(30*time.Minute) {
		t.Errorf("wide caption = %q", got)
	}
}

// platformText falls back to a localized platform instead of a bare number.
func TestNextPlatformFallback(t *testing.T) {
	p, req, _ := configuredNext(t, nil, nil, nil)
	if err := p.Prepare(req); err != nil {
		t.Fatal(err)
	}
	if got := p.platformText(departure{Platform: "1", PlatformName: "1"}); got != "Gleis 1" {
		t.Errorf("platform fallback = %q, want Gleis 1", got)
	}
	if got := p.platformText(departure{PlatformName: "Gleis 2"}); got != "Gleis 2" {
		t.Errorf("platform name fallback = %q, want Gleis 2", got)
	}
	if got := p.platformText(departure{PlatformName: "1"}); got != "Gleis 1" {
		t.Errorf("numeric platform name fallback = %q, want Gleis 1", got)
	}
	if got := p.platformText(departure{}); got != "" {
		t.Errorf("empty platform = %q, want empty", got)
	}
}

func TestNextDirection(t *testing.T) {
	newPlugin := func(t *testing.T, cfg plugin.Values) (*departures, *plugin.Request, *atomic.Int32) {
		t.Helper()
		base := plugin.Values{
			"stops": []any{
				map[string]any{"name": "Markt", "stop": "de:00000:1001"},
				map[string]any{"name": "Hauptbahnhof", "stop": "Beispielstadt, Hauptbahnhof"},
				map[string]any{"name": "Zwischen", "stop": "Beispielstadt, Zwischen"},
				map[string]any{"name": "Ziel", "stop": "20004004"},
			},
		}
		for k, v := range cfg {
			base[k] = v
		}
		return configuredNext(t, base,
			map[string]string{
				"Beispielstadt, Hauptbahnhof": "stopfinder_hbf.json",
				"Beispielstadt, Zwischen":     "stopfinder_zwischen.json",
			},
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

	// The other direction starts with the cancelled S 5. Without a stop there
	// are no direction choices and a direction is an error.
	if _, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: map[string]any{
		"direction": []any{dirNachbar}}}, req.Now); err == nil {
		t.Error("a direction without a stop was accepted")
	}
	slide := slideOf(t, p, req, map[string]any{"stop": "Markt", "direction": []any{dirHbf, dirNachbar}})
	if !slide.found || len(slide.hero.Details) != 2 || slide.hero.Details[0] != "direkt · an 12:36" ||
		slide.hero.Details[1] != dirHbf {
		t.Errorf("two directions details = %v", slide.hero.Details)
	}
	slide = slideOf(t, p, req, map[string]any{"stop": "Markt", "direction": []any{dirNachbar}, "time": "clock"})
	if !slide.found || slide.hero.Badge != "S 5" || slide.hero.Label != "" || slide.hero.Value != "Beispielstadt, Zentralstation" ||
		slide.hero.Note != "Ausfall" || slide.hero.Caption != "ab 12:40" {
		t.Errorf("cancelled direction hero = %+v", slide.hero)
	}

	// The stop finder ran once for the name stops and not for the numeric
	// stop or a stop given by id.
	if got := finds.Load(); got != 2 {
		t.Errorf("stop finder asked %d times, want 2", got)
	}

	// A line filter leaves the Bus 4, which shows the direction, via stops
	// and locality formats.
	viaP, viaReq, _ := newPlugin(t, plugin.Values{"lines": []any{"4"}})
	slide = slideOf(t, viaP, viaReq, map[string]any{
		"stop":      "Markt",
		"direction": []any{dirHbf},
		"via":       []any{"Zwischen"},
		"time":      "clock",
	})
	if !slide.found || slide.hero.Badge != "4" || slide.hero.Label != "" || slide.hero.Value != "Beispielstadt, Hauptbahnhof" {
		t.Errorf("direction hero = %+v", slide.hero)
	}
	if slide.hero.Caption != "ab 12:37" {
		t.Errorf("direction caption = %q", slide.hero.Caption)
	}
	if len(slide.hero.Details) != 2 || slide.hero.Details[0] != "über Beispielstadt, Zwischen 12:44 · an 12:50 +3" ||
		slide.hero.Details[1] != "+2 min" {
		t.Errorf("direction details = %v", slide.hero.Details)
	}
	if slide.hero.Note != "" {
		t.Errorf("direction note = %q", slide.hero.Note)
	}
	slide = slideOf(t, viaP, viaReq, map[string]any{
		"stop":      "Markt",
		"direction": []any{dirHbf},
		"via":       []any{"Zwischen"},
		"time":      "clock",
		"platform":  "always",
	})
	if len(slide.hero.Details) != 3 || slide.hero.Details[2] != dirHbf {
		t.Errorf("platform always details = %v", slide.hero.Details)
	}
	slide = slideOf(t, viaP, viaReq, map[string]any{
		"stop":      "Markt",
		"direction": []any{dirHbf},
		"via":       []any{"Zwischen"},
		"locality":  "stop_city",
	})
	if slide.hero.Value != "Hauptbahnhof, Beispielstadt" {
		t.Errorf("stop_city hero = %+v", slide.hero)
	}
	if len(slide.hero.Details) == 0 || slide.hero.Details[0] != "über Zwischen, Beispielstadt 12:44 · an 12:50 +3" {
		t.Errorf("stop_city details = %v", slide.hero.Details)
	}
	slide = slideOf(t, viaP, viaReq, map[string]any{
		"stop":      "Markt",
		"direction": []any{dirHbf},
		"via":       []any{"Zwischen"},
		"locality":  "stop",
	})
	if slide.hero.Value != "Hauptbahnhof" {
		t.Errorf("stop hero = %+v", slide.hero)
	}
	if len(slide.hero.Details) == 0 || slide.hero.Details[0] != "über Zwischen 12:44 · an 12:50 +3" {
		t.Errorf("stop details = %v", slide.hero.Details)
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
	if !slide.found || slide.hero.Caption != "ab 12:40" || slide.hero.Note != "Ausfall" {
		t.Errorf("cancelled slide = %+v", slide)
	}
	if slide.hero.Badge != "S 5" || slide.hero.Label != "" || slide.hero.Value != "Beispielstadt, Zentralstation" {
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
	if !slide.found || slide.hero.Badge != "M1" || slide.hero.Label != "" || slide.hero.Value != "Beispielstadt, Rathaus" {
		t.Errorf("all stops next = %+v", slide.hero)
	}
	// An explicit stop picks that stop's next departure and header.
	slide = slideOf(t, map[string]any{"stop": "Hbf", "header": true})
	if !slide.found || slide.hero.Badge != "1" || slide.hero.Label != "" || slide.hero.Value != "Beispielstadt, Depot" {
		t.Errorf("Hbf next = %+v", slide.hero)
	}
	if slide.hero.Caption != "in 4 min · ab 12:34" {
		t.Errorf("Hbf caption = %q", slide.hero.Caption)
	}
	if slide.header != "Beispielstadt, Hauptbahnhof" {
		t.Errorf("Hbf header = %q", slide.header)
	}
	slide = slideOf(t, map[string]any{"stop": "Markt"})
	if !slide.found || slide.hero.Badge != "M1" || slide.hero.Label != "" {
		t.Errorf("Markt next = %+v", slide.hero)
	}
	if _, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next", Args: map[string]any{"stop": "Nope"}}, req.Now); err == nil {
		t.Error("an unknown stop was accepted")
	}
}

func TestNextRender(t *testing.T) {
	p, req, _ := configuredNext(t, plugin.Values{
		"stops": []any{
			map[string]any{"name": "Markt", "stop": "Beispielstadt, Marktplatz"},
			map[string]any{"name": "Hauptbahnhof", "stop": "Beispielstadt, Hauptbahnhof"},
		},
	}, map[string]string{"Beispielstadt, Hauptbahnhof": "stopfinder_hbf.json"},
		map[string]string{"de:00000:1001": "dm_next.json"})
	if err := p.Prepare(req); err != nil {
		t.Fatal(err)
	}
	dirArg := p.Describe().Widgets[0].Args["direction"]
	if len(dirArg.Enum) == 0 {
		t.Fatal("no direction enum")
	}
	dir := dirArg.Enum[0].(string)
	for _, args := range []map[string]any{
		nil,
		{"header": true},
		{"stop": "Markt", "direction": []any{dir}, "time": "clock"},
		{"stop": "Markt", "direction": []any{dir}, "via": []any{"Hauptbahnhof"}, "header": true},
		{"locality": "stop_city"},
		{"locality": "stop"},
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
	// The preferred cell holds the hero at text scale 100 %, with and without
	// a header.
	for _, args := range []map[string]any{nil, {"header": true}} {
		img := render.NewCanvas(360, 180, 4)
		w := plugin.WidgetRequest{Widget: "next", Args: args, Layout: plugin.Layout{
			Cell: plugin.CellSize{Width: 360, Height: 180}, PaddingPx: 4, RulePx: 1, BodyPx: 16, RowPx: 16}}
		if err := p.Render(req, w, img); err != nil {
			t.Errorf("preferred cell %v: %v", args, err)
		} else if !hasInk(img) {
			t.Errorf("preferred cell %v: empty widget", args)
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
	img := render.NewCanvas(640, 360, 4)
	w := plugin.WidgetRequest{Widget: "next", Layout: plugin.Layout{
		Cell: plugin.CellSize{Width: 640, Height: 360}, PaddingPx: 10, RulePx: 1, BodyPx: 28}}
	complete, known, err := p.RenderFit(req, w, img)
	if err != nil || !known || !complete {
		t.Errorf("next RenderFit at 640x360: complete=%v known=%v err=%v", complete, known, err)
	}
	if err := p.Render(req, plugin.WidgetRequest{Widget: "nope",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 100, Height: 100}}},
		render.NewCanvas(100, 100, 2)); !errors.Is(err, plugin.ErrUnknownWidget) {
		t.Errorf("unknown widget = %v", err)
	}
}
