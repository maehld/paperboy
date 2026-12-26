package main

import (
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

func configuredPool(t *testing.T, extra plugin.Values) (*departures, *plugin.Request) {
	t.Helper()
	cfg := plugin.Values{
		"stops": []any{
			map[string]any{"name": "Markt", "stop": "de:00000:1001"},
			map[string]any{"name": "Hauptbahnhof", "stop": "Beispielstadt, Hauptbahnhof"},
			map[string]any{"name": "Zwischen", "stop": "Beispielstadt, Zwischen"},
			map[string]any{"name": "Ziel", "stop": "20004004"},
		},
	}
	for k, v := range extra {
		cfg[k] = v
	}
	p, req, _ := configuredNext(t, cfg,
		map[string]string{
			"Beispielstadt, Hauptbahnhof": "stopfinder_hbf.json",
			"Beispielstadt, Zwischen":     "stopfinder_zwischen.json",
		},
		map[string]string{"de:00000:1001": "dm_next.json"})
	if err := p.Prepare(req); err != nil {
		t.Fatal(err)
	}
	return p, req
}

const (
	dirHbf     = "Beispielstadt, Hauptbahnhof"
	dirNachbar = "Nachbarstadt, Bahnhof"
)

func TestDirectionListSelection(t *testing.T) {
	p, _ := configuredPool(t, nil)
	selectLines := func(args map[string]any) []string {
		t.Helper()
		v, err := p.selected(plugin.WidgetRequest{Widget: "departures", Args: args})
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, len(v.list))
		for i, d := range v.list {
			out[i] = d.Line
		}
		return out
	}

	// A direction selects one platform group; a second direction may be added.
	if got := strings.Join(selectLines(map[string]any{"direction": []any{dirHbf}}), ","); got != "M1,4" {
		t.Errorf("first direction = %s", got)
	}
	if got := strings.Join(selectLines(map[string]any{"direction": []any{dirNachbar}}), ","); got != "S 5,N 2,3" {
		t.Errorf("second direction = %s", got)
	}
	if got := strings.Join(selectLines(map[string]any{"direction": []any{dirHbf, dirNachbar}}), ","); got != "M1,4,S 5,N 2,3" {
		t.Errorf("both directions = %s", got)
	}
	if got := strings.Join(selectLines(nil), ","); got != "M1,4,S 5,N 2,3" {
		t.Errorf("no direction = %s", got)
	}

	// Via stops attribute the route and never filter.
	v, err := p.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"direction": []any{dirHbf}, "via": []any{"Zwischen"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.list) != 2 || len(v.vias) != 1 {
		t.Errorf("via changed the direction list: %d departures, %d vias", len(v.list), len(v.vias))
	}

	// The direction filter runs before max caps the list.
	capped, _ := configuredPool(t, plugin.Values{"max": 1})
	v, err = capped.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"direction": []any{dirHbf}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.list) != 1 || v.list[0].Line != "M1" {
		t.Errorf("capped direction departures = %+v", v.list)
	}

	if _, err := p.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"direction": []any{"Nope"}}}); err == nil {
		t.Error("an unknown direction was accepted")
	}
	if _, err := p.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"via": []any{"Nope"}}}); err == nil {
		t.Error("an unknown via stop was accepted")
	}
}

func TestDirectionListRender(t *testing.T) {
	p, req := configuredPool(t, nil)
	for _, args := range []map[string]any{
		{"direction": []any{dirHbf}},
		{"direction": []any{dirNachbar}, "time": "clock"},
		{"direction": []any{dirHbf}, "header": true},
		{"direction": []any{dirHbf}, "locality": "stop_city"},
		{"direction": []any{dirNachbar}, "time": "minutes"},
		{"direction": []any{dirHbf}, "groups": true},
		{"direction": []any{dirHbf}, "via": []any{"Zwischen"}},
		{"via": []any{"Zwischen", "Hauptbahnhof"}},
		{"direction": []any{dirHbf, dirNachbar}, "locality": "stop"},
	} {
		for _, width := range []int{220, 400} {
			img := render.NewCanvas(width, 240, 4)
			w := plugin.WidgetRequest{Widget: "departures", Args: args,
				Layout: plugin.Layout{Cell: plugin.CellSize{Width: width, Height: 240},
					PaddingPx: 8, RulePx: 1, BodyPx: 16}}
			if err := p.Render(req, w, img); err != nil {
				t.Fatalf("%v at %d px: %v", args, width, err)
			}
			if !hasInk(img) {
				t.Errorf("%v at %d px: empty widget", args, width)
			}
		}
	}
}

func TestTwoLineMeta(t *testing.T) {
	p, _ := configuredPool(t, nil)
	deps := p.loaded(p.stops[0])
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
	view := func(args map[string]any) *stopView {
		t.Helper()
		v, err := p.selected(plugin.WidgetRequest{Widget: "departures", Args: args})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	// The arrival is the EFA terminus of the route.
	v := view(nil)
	if got := p.routeMeta(v, line("4"), "city_stop"); got != "direkt · an 12:50 +3" {
		t.Errorf("direct meta = %q", got)
	}
	// Via stops appear in route order with their arrival times and follow the
	// locality format.
	v = view(map[string]any{"via": []any{"Zwischen", "Hauptbahnhof"}})
	if got := p.routeMeta(v, line("4"), "stop"); got != "über Zwischen 12:44 · an 12:50 +3" {
		t.Errorf("via meta = %q", got)
	}
	if got := p.routeMeta(v, line("4"), "stop_city"); got != "über Zwischen, Beispielstadt 12:44 · an 12:50 +3" {
		t.Errorf("via stop_city meta = %q", got)
	}
	if got := p.routeMeta(v, line("4"), "city_stop"); got != "über Beispielstadt, Zwischen 12:44 · an 12:50 +3" {
		t.Errorf("via city_stop meta = %q", got)
	}
	if got := p.routeMeta(v, line("S 5"), "city_stop"); got != "direkt · an 12:55" {
		t.Errorf("cancelled meta = %q", got)
	}
	if got := p.routeMeta(v, line("3"), "city_stop"); got != "direkt · an 13:05" {
		t.Errorf("no via meta = %q", got)
	}
}

func TestDirectionValues(t *testing.T) {
	p, _ := configuredPool(t, nil)
	values, err := p.Values(&plugin.Request{
		Values:    []string{"stop", "departures", "next", "next-at", "next-in", "arrival-at", "arrival-in"},
		ValueArgs: plugin.Values{"direction": []any{dirHbf}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["stop"]; v.Text == nil || *v.Text != "Beispielstadt, Marktplatz" {
		t.Errorf("stop = %+v", v)
	}
	lines := strings.Split(*values["departures"].Text, "\n")
	want := []string{
		"M1 Beispielstadt, Rathaus 2 direkt · an 12:36",
		"4 Beispielstadt, Hauptbahnhof +2 7 direkt · an 12:50 +3",
	}
	if len(lines) != len(want) {
		t.Fatalf("departures = %q, want %q", lines, want)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("departure %d = %q, want %q", i, lines[i], want[i])
		}
	}
	if v := values["next"]; v.Text == nil || *v.Text != "M1 Beispielstadt, Rathaus direkt · an 12:36" {
		t.Errorf("next = %+v", v)
	}
	if v := values["next-at"]; v.Timestamp == nil || *v.Timestamp != "2026-11-07T11:32:00Z" {
		t.Errorf("next-at = %+v", v)
	}
	if v := values["next-in"]; v.Duration == nil || *v.Duration != 120 {
		t.Errorf("next-in = %+v", v)
	}
	if v := values["arrival-at"]; v.Timestamp == nil || *v.Timestamp != "2026-11-07T11:36:00Z" {
		t.Errorf("arrival-at = %+v", v)
	}
	if v := values["arrival-in"]; v.Duration == nil || *v.Duration != 360 {
		t.Errorf("arrival-in = %+v", v)
	}

	// The other direction starts with the cancelled departure and keeps its
	// planned arrival at the route end.
	values, err = p.Values(&plugin.Request{
		Values:    []string{"departures", "next", "arrival-at", "arrival-in"},
		ValueArgs: plugin.Values{"direction": []any{dirNachbar}},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantLines := []string{
		"S 5 Beispielstadt, Zentralstation Ausf. direkt · an 12:55",
		"N 2 Nachbarstadt, Bahnhof 15 direkt · an 12:59 +1",
		"3 Beispielstadt, Hauptbahnhof 20 direkt · an 13:05",
	}
	if got := strings.Split(*values["departures"].Text, "\n"); len(got) != len(wantLines) ||
		strings.Join(got, "|") != strings.Join(wantLines, "|") {
		t.Errorf("second direction departures = %q, want %q", got, wantLines)
	}
	if v := values["next"]; v.Text == nil || *v.Text != "S 5 Beispielstadt, Zentralstation direkt · an 12:55 Ausfall" {
		t.Errorf("second direction next = %+v", v)
	}
	if v := values["arrival-at"]; v.Timestamp == nil || *v.Timestamp != "2026-11-07T11:55:00Z" {
		t.Errorf("second direction arrival-at = %+v", v)
	}
	if v := values["arrival-in"]; v.Duration == nil || *v.Duration != 1500 {
		t.Errorf("second direction arrival-in = %+v", v)
	}

	// Via stops appear in the value lines and never filter.
	viaP, _ := configuredPool(t, plugin.Values{"lines": []any{"4"}})
	values, err = viaP.Values(&plugin.Request{
		Values:    []string{"departures", "next"},
		ValueArgs: plugin.Values{"direction": []any{dirHbf}, "via": []any{"Zwischen"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["departures"]; v.Text == nil ||
		*v.Text != "4 Beispielstadt, Hauptbahnhof +2 7 über Beispielstadt, Zwischen 12:44 · an 12:50 +3" {
		t.Errorf("via departures = %+v", v)
	}
	if v := values["next"]; v.Text == nil ||
		*v.Text != "4 Beispielstadt, Hauptbahnhof über Beispielstadt, Zwischen 12:44 · an 12:50 +3" {
		t.Errorf("via next = %+v", v)
	}

	// The locality combo changes the destination and via names.
	values, err = viaP.Values(&plugin.Request{
		Values:    []string{"departures"},
		ValueArgs: plugin.Values{"locality": "stop_city"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["departures"]; v.Text == nil ||
		!strings.HasPrefix(*v.Text, "4 Hauptbahnhof, Beispielstadt +2 7 direkt · an 12:50 +3") {
		t.Errorf("stop_city departures = %+v", v)
	}
	values, err = viaP.Values(&plugin.Request{
		Values:    []string{"departures"},
		ValueArgs: plugin.Values{"locality": "stop"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["departures"]; v.Text == nil ||
		!strings.HasPrefix(*v.Text, "4 Hauptbahnhof +2 7 direkt · an 12:50 +3") {
		t.Errorf("stop departures = %+v", v)
	}

	// A removed argument and an unknown direction fail loudly.
	if _, err := p.Values(&plugin.Request{Values: []string{"departures"},
		ValueArgs: plugin.Values{"destination": "Hauptbahnhof"}}); err == nil {
		t.Error("the removed destination argument was accepted")
	}
	if _, err := p.Values(&plugin.Request{Values: []string{"departures"},
		ValueArgs: plugin.Values{"direction": []any{"Nope"}}}); err == nil {
		t.Error("an unknown direction was accepted")
	}
}

func TestCancelledUsesPlannedArrival(t *testing.T) {
	p, req, _ := configuredNext(t, plugin.Values{
		"stops": []any{
			map[string]any{"name": "Markt", "stop": "de:00000:1001"},
			map[string]any{"name": "Hauptbahnhof", "stop": "Beispielstadt, Hauptbahnhof"},
		},
	}, map[string]string{"Beispielstadt, Hauptbahnhof": "stopfinder_hbf.json"},
		map[string]string{"de:00000:1001": "dm_cancelled_estimate.json"})
	if err := p.Prepare(req); err != nil {
		t.Fatal(err)
	}

	values, err := p.Values(&plugin.Request{
		Values: []string{"departures", "next", "arrival-at", "arrival-in"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["departures"]; v.Text == nil || *v.Text != "S 5 Beispielstadt, Zentralstation Ausf. direkt · an 12:55" {
		t.Errorf("cancelled departures = %+v", v)
	}
	if v := values["next"]; v.Text == nil || *v.Text != "S 5 Beispielstadt, Zentralstation direkt · an 12:55 Ausfall" {
		t.Errorf("cancelled next = %+v", v)
	}
	if v := values["arrival-at"]; v.Timestamp == nil || *v.Timestamp != "2026-11-07T11:55:00Z" {
		t.Errorf("cancelled arrival-at = %+v", v)
	}
	if v := values["arrival-in"]; v.Duration == nil || *v.Duration != 1500 {
		t.Errorf("cancelled arrival-in = %+v", v)
	}

	// The list uses the planned arrival too and keeps the cancellation mark.
	v, err := p.selected(plugin.WidgetRequest{Widget: "departures"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.list) != 1 || !v.list[0].Cancelled {
		t.Fatalf("cancelled list = %+v", v.list)
	}
	end, ok := routeEnd(v.list[0])
	if !ok {
		t.Fatal("the cancelled departure has no route end")
	}
	if got := p.arrivalDetail(end, v.list[0].Cancelled, true); got != "an 12:55" {
		t.Errorf("cancelled list arrival = %q", got)
	}
	img := render.NewCanvas(400, 240, 2)
	w := plugin.WidgetRequest{Widget: "departures",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 240},
			PaddingPx: 8, RulePx: 1, BodyPx: 16}}
	if err := p.Render(req, w, img); err != nil || !hasInk(img) {
		t.Errorf("cancelled list render = %v, ink %v", err, hasInk(img))
	}

	// The next widget shows the planned departure time and the cancellation
	// note.
	slide, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next",
		Args: map[string]any{"time": "clock"}}, req.Now)
	if err != nil {
		t.Fatal(err)
	}
	if !slide.found || slide.hero.Note != "Ausfall" || slide.hero.Caption != "Abfahrt 12:40" ||
		slide.hero.Value != "Beispielstadt, Zentralstation" {
		t.Errorf("cancelled hero = %+v", slide.hero)
	}
}

func TestArrivalDetail(t *testing.T) {
	p, _ := configuredPool(t, nil)
	p.mu.Lock()
	deps := append([]departure(nil), p.stops[0].data...)
	p.mu.Unlock()
	if len(deps) != 5 {
		t.Fatalf("departures = %d", len(deps))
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
	arr, ok := routeEnd(line("4"))
	if !ok {
		t.Fatal("line 4 has no route end")
	}
	if got := p.arrivalDetail(arr, false, true); got != "an 12:50 +3" {
		t.Errorf("estimated arrival = %q", got)
	}
	if got := p.arrivalDetail(arr, false, false); got != "an 12:50" {
		t.Errorf("arrival without delay = %q", got)
	}
	cancelled, ok := routeEnd(line("S 5"))
	if !ok {
		t.Fatal("S 5 has no route end")
	}
	if got := p.arrivalDetail(cancelled, true, true); got != "an 12:55" {
		t.Errorf("cancelled arrival = %q", got)
	}
	planned, ok := routeEnd(line("3"))
	if !ok {
		t.Fatal("line 3 has no route end")
	}
	if got := p.arrivalDetail(planned, false, true); got != "an 13:05" {
		t.Errorf("planned arrival = %q", got)
	}
	if !planned.ArrivalPlanned.Equal(time.Date(2026, 11, 7, 12, 5, 0, 0, time.UTC)) {
		t.Errorf("planned arrival = %v", planned.ArrivalPlanned)
	}
}
