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

func TestDestinationListSelection(t *testing.T) {
	p, _ := configuredPool(t, nil)

	v, err := p.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"destination": "Hauptbahnhof"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.list) != 3 || v.list[0].Line != "4" || v.list[1].Line != "S 5" || v.list[2].Line != "3" {
		t.Errorf("destination departures = %+v", v.list)
	}
	for _, d := range v.list {
		if _, ok := d.routeStop(*v.dest); !ok {
			t.Errorf("departure %q does not reach the destination", d.Line)
		}
	}
	if v.dest == nil || v.dest.spec.Name != "Hauptbahnhof" {
		t.Errorf("selected destination = %+v", v.dest)
	}

	v, err = p.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"destination": "Ziel"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.list) != 1 || v.list[0].Line != "N 2" {
		t.Errorf("numeric destination departures = %+v", v.list)
	}

	// Without a destination, or with all, the full list stays unchanged.
	for _, args := range []map[string]any{nil, {"destination": "all"}} {
		v, err = p.selected(plugin.WidgetRequest{Widget: "departures", Args: args})
		if err != nil {
			t.Fatal(err)
		}
		if len(v.list) != 5 || v.dest != nil {
			t.Errorf("%v: unfiltered departures = %d destination %+v", args, len(v.list), v.dest)
		}
	}

	// Via stops attribute the route and never filter.
	v, err = p.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"destination": "Hauptbahnhof", "via": []any{"Zwischen", "Ziel"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.list) != 3 {
		t.Errorf("via filtered the list: %+v", v.list)
	}
	v, err = p.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"via": []any{"Zwischen"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.list) != 5 || len(v.vias) != 1 {
		t.Errorf("via changed the unfiltered list: %d vias %d", len(v.list), len(v.vias))
	}

	// The destination filter runs before max caps the list.
	capped, _ := configuredPool(t, plugin.Values{"max": 1})
	v, err = capped.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"destination": "Hauptbahnhof"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.list) != 1 || v.list[0].Line != "4" {
		t.Errorf("capped destination departures = %+v", v.list)
	}

	if _, err := p.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"destination": "Nope"}}); err == nil {
		t.Error("an unknown destination was accepted")
	}
	if _, err := p.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"via": []any{"Nope"}}}); err == nil {
		t.Error("an unknown via stop was accepted")
	}
}

func TestDestinationListRender(t *testing.T) {
	p, req := configuredPool(t, nil)
	for _, args := range []map[string]any{
		{"destination": "Hauptbahnhof"},
		{"destination": "Hauptbahnhof", "time": "clock"},
		{"destination": "Hauptbahnhof", "header": true},
		{"destination": "Hauptbahnhof", "locality": "never"},
		{"destination": "Ziel", "time": "minutes"},
		{"destination": "Hauptbahnhof", "groups": true},
		{"destination": "Hauptbahnhof", "via": []any{"Zwischen"}},
		{"via": []any{"Zwischen", "Hauptbahnhof"}},
		{"destination": "all", "via": []any{"Zwischen"}},
		{"locality": "auto", "locality_order": "before"},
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
	if err := p.Prepare(p.req); err != nil {
		t.Fatal(err)
	}

	// All destinations: the arrival is the EFA terminus of the route.
	v := view(nil)
	if got := p.routeMeta(v, line("4"), "auto", "after"); got != "direkt · an 12:50 +3" {
		t.Errorf("direct meta = %q", got)
	}
	// Via stops appear in route order with their arrival times.
	v = view(map[string]any{"via": []any{"Zwischen", "Hauptbahnhof"}})
	if got := p.routeMeta(v, line("4"), "auto", "after"); got != "über Zwischen 12:44 · an 12:50 +3" {
		t.Errorf("via meta = %q", got)
	}
	if got := p.routeMeta(v, line("S 5"), "auto", "after"); got != "direkt · an 12:55" {
		t.Errorf("cancelled meta = %q", got)
	}
	// A via stop after the destination is not mentioned.
	v = view(map[string]any{"destination": "Zwischen", "via": []any{"Hauptbahnhof", "Zwischen"}})
	if got := p.routeMeta(v, line("4"), "auto", "after"); got != "direkt · an 12:44 +2" {
		t.Errorf("via after destination = %q", got)
	}
	// A passed via stop before the destination is named, without filtering.
	v = view(map[string]any{"destination": "Hauptbahnhof", "via": []any{"Zwischen", "Ziel"}})
	if got := p.routeMeta(v, line("4"), "auto", "after"); got != "über Zwischen 12:44 · an 12:50 +3" {
		t.Errorf("destination via meta = %q", got)
	}
	if got := p.routeMeta(v, line("3"), "auto", "after"); got != "direkt · an 13:05" {
		t.Errorf("no via meta = %q", got)
	}
	// The locality rules apply to the via stop display name.
	if got := p.routeMeta(view(map[string]any{"via": []any{"Zwischen"}, "locality": "never"}), line("4"), "never", "after"); got != "über Zwischen, Beispielstadt 12:44 · an 12:50 +3" {
		t.Errorf("via locality meta = %q", got)
	}
}

func TestDestinationValues(t *testing.T) {
	p, _ := configuredPool(t, nil)
	values, err := p.Values(&plugin.Request{
		Values:    []string{"stop", "departures", "next", "next-at", "next-in", "arrival-at", "arrival-in"},
		ValueArgs: plugin.Values{"destination": "Hauptbahnhof"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["stop"]; v.Text == nil || *v.Text != "Beispielstadt, Marktplatz" {
		t.Errorf("stop = %+v", v)
	}
	lines := strings.Split(*values["departures"].Text, "\n")
	want := []string{
		"4 Hauptbahnhof +2 7 direkt · an 12:50 +3",
		"S 5 Zentralstation Ausf. direkt · an 12:55",
		"3 Hauptbahnhof 20 direkt · an 13:05",
	}
	if len(lines) != len(want) {
		t.Fatalf("departures = %q, want %q", lines, want)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("departure %d = %q, want %q", i, lines[i], want[i])
		}
	}
	if v := values["next"]; v.Text == nil || *v.Text != "4 Hauptbahnhof direkt · an 12:50 +3" {
		t.Errorf("next = %+v", v)
	}
	if v := values["next-at"]; v.Timestamp == nil || *v.Timestamp != "2026-11-07T11:37:00Z" {
		t.Errorf("next-at = %+v", v)
	}
	if v := values["next-in"]; v.Duration == nil || *v.Duration != 420 {
		t.Errorf("next-in = %+v", v)
	}
	if v := values["arrival-at"]; v.Timestamp == nil || *v.Timestamp != "2026-11-07T11:50:00Z" {
		t.Errorf("arrival-at = %+v", v)
	}
	if v := values["arrival-in"]; v.Duration == nil || *v.Duration != 1200 {
		t.Errorf("arrival-in = %+v", v)
	}

	// Via stops appear in the value lines and never filter.
	values, err = p.Values(&plugin.Request{
		Values:    []string{"departures", "next"},
		ValueArgs: plugin.Values{"destination": "Hauptbahnhof", "via": []any{"Zwischen"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["departures"]; v.Text == nil || !strings.HasPrefix(*v.Text, "4 Hauptbahnhof +2 7 über Zwischen 12:44 · an 12:50 +3\n") {
		t.Errorf("via departures = %+v", v)
	}
	if v := values["next"]; v.Text == nil || *v.Text != "4 Hauptbahnhof über Zwischen 12:44 · an 12:50 +3" {
		t.Errorf("via next = %+v", v)
	}

	// A numeric destination matches the numeric stopId and shows its arrival
	// delay.
	values, err = p.Values(&plugin.Request{
		Values:    []string{"departures", "next", "next-at", "next-in", "arrival-at", "arrival-in"},
		ValueArgs: plugin.Values{"destination": "Ziel"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["departures"]; v.Text == nil || *v.Text != "N 2 Bahnhof, Nachbarstadt 15 direkt · an 12:59 +1" {
		t.Errorf("numeric departures = %+v", v)
	}
	if v := values["next"]; v.Text == nil || *v.Text != "N 2 Bahnhof, Nachbarstadt direkt · an 12:59 +1" {
		t.Errorf("numeric next = %+v", v)
	}
	if v := values["next-at"]; v.Timestamp == nil || *v.Timestamp != "2026-11-07T11:45:00Z" {
		t.Errorf("numeric next-at = %+v", v)
	}
	if v := values["next-in"]; v.Duration == nil || *v.Duration != 900 {
		t.Errorf("numeric next-in = %+v", v)
	}
	if v := values["arrival-at"]; v.Timestamp == nil || *v.Timestamp != "2026-11-07T11:59:00Z" {
		t.Errorf("numeric arrival-at = %+v", v)
	}
	if v := values["arrival-in"]; v.Duration == nil || *v.Duration != 1740 {
		t.Errorf("numeric arrival-in = %+v", v)
	}

	// The planned arrival is used without real-time data, and a cancelled
	// departure keeps its cancellation mark.
	cancelled, _ := configuredPool(t, plugin.Values{"lines": []any{"S 5"}})
	values, err = cancelled.Values(&plugin.Request{
		Values:    []string{"departures", "next", "arrival-at", "arrival-in"},
		ValueArgs: plugin.Values{"destination": "Hauptbahnhof"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["departures"]; v.Text == nil || *v.Text != "S 5 Zentralstation Ausf. direkt · an 12:55" {
		t.Errorf("cancelled departures = %+v", v)
	}
	if v := values["next"]; v.Text == nil || *v.Text != "S 5 Zentralstation direkt · an 12:55 Ausfall" {
		t.Errorf("cancelled next = %+v", v)
	}
	if v := values["arrival-at"]; v.Timestamp == nil || *v.Timestamp != "2026-11-07T11:55:00Z" {
		t.Errorf("cancelled arrival-at = %+v", v)
	}
	if v := values["arrival-in"]; v.Duration == nil || *v.Duration != 1500 {
		t.Errorf("cancelled arrival-in = %+v", v)
	}

	// Without a destination, a cancelled next value still names the
	// cancellation.
	values, err = cancelled.Values(&plugin.Request{Values: []string{"next"}})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["next"]; v.Text == nil || *v.Text != "S 5 Zentralstation direkt · an 12:55 Ausfall" {
		t.Errorf("cancelled next without destination = %+v", v)
	}

	// Without a destination the arrival values return a dash, and the route
	// detail still names the terminus arrival.
	values, err = p.Values(&plugin.Request{
		Values: []string{"departures", "next", "next-at", "arrival-at", "arrival-in"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["next"]; v.Text == nil || *v.Text != "M1 Rathaus direkt · an 12:36" {
		t.Errorf("next without destination = %+v", v)
	}
	if v := values["next-at"]; v.Timestamp == nil || *v.Timestamp != "2026-11-07T11:32:00Z" {
		t.Errorf("next-at without destination = %+v", v)
	}
	if v := values["arrival-at"]; v.Text == nil || *v.Text != "–" {
		t.Errorf("arrival-at without destination = %+v", v)
	}
	if v := values["arrival-in"]; v.Text == nil || *v.Text != "–" {
		t.Errorf("arrival-in without destination = %+v", v)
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
		Values:    []string{"departures", "next", "arrival-at", "arrival-in"},
		ValueArgs: plugin.Values{"destination": "Hauptbahnhof"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["departures"]; v.Text == nil || *v.Text != "S 5 Zentralstation Ausf. direkt · an 12:55" {
		t.Errorf("cancelled departures = %+v", v)
	}
	if v := values["next"]; v.Text == nil || *v.Text != "S 5 Zentralstation direkt · an 12:55 Ausfall" {
		t.Errorf("cancelled next = %+v", v)
	}
	if v := values["arrival-at"]; v.Timestamp == nil || *v.Timestamp != "2026-11-07T11:55:00Z" {
		t.Errorf("cancelled arrival-at = %+v", v)
	}
	if v := values["arrival-in"]; v.Duration == nil || *v.Duration != 1500 {
		t.Errorf("cancelled arrival-in = %+v", v)
	}

	// The list uses the planned arrival too and keeps the cancellation mark.
	v, err := p.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"destination": "Hauptbahnhof"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.list) != 1 || !v.list[0].Cancelled {
		t.Fatalf("cancelled list = %+v", v.list)
	}
	arr, ok := v.list[0].routeStop(*v.dest)
	if !ok {
		t.Fatal("the cancelled departure does not reach the destination")
	}
	if got := p.arrivalDetail(arr, v.list[0].Cancelled, true); got != "an 12:55" {
		t.Errorf("cancelled list arrival = %q", got)
	}
	img := render.NewCanvas(400, 240, 2)
	w := plugin.WidgetRequest{Widget: "departures", Args: map[string]any{"destination": "Hauptbahnhof"},
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 240},
			PaddingPx: 8, RulePx: 1, BodyPx: 16}}
	if err := p.Render(req, w, img); err != nil || !hasInk(img) {
		t.Errorf("cancelled destination list render = %v, ink %v", err, hasInk(img))
	}

	// The next widget shows the planned arrival as well.
	slide, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next",
		Args: map[string]any{"destination": "Hauptbahnhof", "time": "clock"}}, req.Now)
	if err != nil {
		t.Fatal(err)
	}
	if !slide.found || slide.hero.Note != "Ausfall" || slide.hero.Caption != "ab 12:40 · an 12:55" {
		t.Errorf("cancelled destination hero = %+v", slide.hero)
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
	destination := stopRef{spec: stopSpec{Name: "Hauptbahnhof"}, id: "de:00000:2002", stopID: "20002002"}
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
	arr, ok := line("4").routeStop(destination)
	if !ok {
		t.Fatal("line 4 does not reach the destination")
	}
	if got := p.arrivalDetail(arr, false, true); got != "an 12:50 +3" {
		t.Errorf("estimated arrival = %q", got)
	}
	if got := p.arrivalDetail(arr, false, false); got != "an 12:50" {
		t.Errorf("arrival without delay = %q", got)
	}
	cancelled, ok := line("S 5").routeStop(destination)
	if !ok {
		t.Fatal("S 5 does not reach the destination")
	}
	if got := p.arrivalDetail(cancelled, true, true); got != "an 12:55" {
		t.Errorf("cancelled arrival = %q", got)
	}
	planned, ok := line("3").routeStop(destination)
	if !ok {
		t.Fatal("line 3 does not reach the destination")
	}
	if got := p.arrivalDetail(planned, false, true); got != "an 13:05" {
		t.Errorf("planned arrival = %q", got)
	}
	if !planned.ArrivalPlanned.Equal(time.Date(2026, 11, 7, 12, 5, 0, 0, time.UTC)) {
		t.Errorf("planned arrival = %v", planned.ArrivalPlanned)
	}
}
