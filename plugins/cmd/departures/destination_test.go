package main

import (
	"strings"
	"testing"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

func TestDestinationListSelection(t *testing.T) {
	p, _ := configuredPool(t, nil)
	lines := func(args map[string]any) []string {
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

	// A destination keeps only departures whose route reaches that stop,
	// including a short-turner and a cancelled trip.
	if got := strings.Join(lines(map[string]any{"to": "Hauptbahnhof"}), ","); got != "4,S 5,3" {
		t.Errorf("to Hauptbahnhof = %s", got)
	}
	// A numeric stop id matches the onward stop id.
	if got := strings.Join(lines(map[string]any{"to": "Ziel"}), ","); got != "N 2" {
		t.Errorf("to Ziel = %s", got)
	}
	// The destination combines with the direction filter.
	if got := strings.Join(lines(map[string]any{"direction": []any{dirHbf}, "to": "Hauptbahnhof"}), ","); got != "4" {
		t.Errorf("direction and to = %s", got)
	}
	if got := strings.Join(lines(map[string]any{"direction": []any{dirNachbar}, "to": "Ziel"}), ","); got != "N 2" {
		t.Errorf("other direction and to = %s", got)
	}
	// An empty destination shows all departures.
	if got := strings.Join(lines(map[string]any{"to": ""}), ","); got != "M1,4,S 5,N 2,3" {
		t.Errorf("empty to = %s", got)
	}
	// The destination filter runs before max caps the list.
	capped, _ := configuredPool(t, plugin.Values{"max": 1})
	v, err := capped.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"to": "Ziel"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.list) != 1 || v.list[0].Line != "N 2" {
		t.Errorf("capped to Ziel = %+v", v.list)
	}
	if _, err := p.selected(plugin.WidgetRequest{Widget: "departures",
		Args: map[string]any{"to": "Nope"}}); err == nil {
		t.Error("an unknown destination was accepted")
	}
}

func TestDestinationNext(t *testing.T) {
	p, req := configuredPool(t, nil)
	slideOf := func(args map[string]any) nextSlide {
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

	slide := slideOf(map[string]any{"stop": "Markt", "to": "Hauptbahnhof"})
	if !slide.found || slide.hero.Badge != "4" || slide.hero.Label != "" ||
		slide.hero.Value != "Beispielstadt, Hauptbahnhof" || slide.hero.Caption != "Abfahrt in 7 min · 12:37" {
		t.Errorf("next to Hauptbahnhof = %+v", slide)
	}
	slide = slideOf(map[string]any{"stop": "Markt", "to": "Ziel"})
	if !slide.found || slide.hero.Badge != "N 2" || slide.hero.Label != "" ||
		slide.hero.Value != "Nachbarstadt, Bahnhof" || slide.hero.Caption != "Abfahrt in 15 min · 12:45" {
		t.Errorf("next to Ziel = %+v", slide)
	}
	// Without a stop the destination filter searches across all stops.
	slide = slideOf(map[string]any{"to": "Ziel"})
	if !slide.found || slide.hero.Badge != "N 2" || slide.hero.Label != "" {
		t.Errorf("all stops next to Ziel = %+v", slide)
	}
	// No departure reaches the destination in the other direction.
	slide = slideOf(map[string]any{"stop": "Markt", "direction": []any{dirHbf}, "to": "Ziel"})
	if slide.found {
		t.Errorf("no match = %+v", slide)
	}
	// Via stops still attribute the route and never filter.
	slide = slideOf(map[string]any{"stop": "Markt", "to": "Hauptbahnhof", "via": []any{"Zwischen"}})
	if !slide.found || len(slide.hero.Details) == 0 ||
		slide.hero.Details[0] != "über Beispielstadt, Zwischen 12:44 · an 12:50 +3" {
		t.Errorf("to with via = %+v", slide.hero)
	}
	if _, err := p.makeNextSlide(plugin.WidgetRequest{Widget: "next",
		Args: map[string]any{"to": "Nope"}}, req.Now); err == nil {
		t.Error("an unknown destination was accepted")
	}
}

func TestDestinationValues(t *testing.T) {
	p, _ := configuredPool(t, nil)
	values, err := p.Values(&plugin.Request{
		Values:    []string{"departures", "next", "next-at", "next-in", "arrival-at", "arrival-in"},
		ValueArgs: plugin.Values{"to": "Hauptbahnhof"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"4 Beispielstadt, Hauptbahnhof +2 7 direkt · an 12:50 +3",
		"S 5 Beispielstadt, Zentralstation Ausf. direkt · an 12:55",
		"3 Beispielstadt, Hauptbahnhof 20 direkt · an 13:05",
	}
	if got := strings.Split(*values["departures"].Text, "\n"); len(got) != len(want) ||
		strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("departures = %q, want %q", got, want)
	}
	if v := values["next"]; v.Text == nil || *v.Text != "4 Beispielstadt, Hauptbahnhof direkt · an 12:50 +3" {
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

	// The numeric destination picks the other departure and its arrival.
	values, err = p.Values(&plugin.Request{
		Values:    []string{"departures", "next", "arrival-at"},
		ValueArgs: plugin.Values{"to": "Ziel"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["departures"]; v.Text == nil || *v.Text != "N 2 Nachbarstadt, Bahnhof 15 direkt · an 12:59 +1" {
		t.Errorf("Ziel departures = %q", *v.Text)
	}
	if v := values["next"]; v.Text == nil || *v.Text != "N 2 Nachbarstadt, Bahnhof direkt · an 12:59 +1" {
		t.Errorf("Ziel next = %+v", v)
	}
	if v := values["arrival-at"]; v.Timestamp == nil || *v.Timestamp != "2026-11-07T11:59:00Z" {
		t.Errorf("Ziel arrival-at = %+v", v)
	}
	if _, err := p.Values(&plugin.Request{Values: []string{"departures"},
		ValueArgs: plugin.Values{"to": "Nope"}}); err == nil {
		t.Error("an unknown destination was accepted")
	}
}

func TestDestinationRender(t *testing.T) {
	p, req := configuredPool(t, nil)
	for _, tc := range []struct {
		widget string
		args   map[string]any
	}{
		{"departures", map[string]any{"to": "Hauptbahnhof"}},
		{"departures", map[string]any{"to": "Ziel", "direction": []any{dirNachbar}}},
		{"next", map[string]any{"stop": "Markt", "to": "Hauptbahnhof", "header": true}},
		{"next", map[string]any{"stop": "Markt", "to": "Ziel"}},
	} {
		img := render.NewCanvas(400, 240, 4)
		w := plugin.WidgetRequest{Widget: tc.widget, Args: tc.args,
			Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 240},
				PaddingPx: 8, RulePx: 1, BodyPx: 16}}
		if err := p.Render(req, w, img); err != nil {
			t.Fatalf("%s %v: %v", tc.widget, tc.args, err)
		}
		if !hasInk(img) {
			t.Errorf("%s %v: empty widget", tc.widget, tc.args)
		}
	}
}
