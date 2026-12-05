package page

import (
	"strings"
	"testing"

	"github.com/maehld/paperboy/sdk/plugin"
)

func TestLayoutPageResolvesSlots(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`title: Familie
kind: image
layout: familie-spike
cells:
  - {slot: weather, widget: weather/current, role: hero, policy: size}
  - {slot: departures, widget: departures/departures, optional: true}
  - {slot: news, widget: rss/feed, optional: true}
`))
	if err != nil {
		t.Fatal(err)
	}
	layout, err := ParseLayout(strings.NewReader(`grid: [6, 8]
slots:
  calendar: {at: [0, 0], span: [3, 8]}
  weather: {at: [3, 0], span: [3, 4]}
  departures: {at: [3, 4], span: [3, 4]}
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := tmpl.ResolveLayout(layout); err != nil {
		t.Fatal(err)
	}
	if tmpl.Grid != [2]int{6, 8} || len(tmpl.Cells) != 2 {
		t.Fatalf("grid %v cells %d, want 6x8 and 2 cells (news skipped)", tmpl.Grid, len(tmpl.Cells))
	}
	if got := tmpl.Cells[0].At; got != [2]int{3, 0} {
		t.Fatalf("weather at %v, want [3 0]", got)
	}
	if got := tmpl.Cells[0].Span; got != [2]int{3, 4} {
		t.Fatalf("weather span %v, want [3 4]", got)
	}
}

func TestLayoutPageRequiresRequiredSlot(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`kind: image
layout: familie-spike
cells:
  - {slot: weather, widget: weather/current}
`))
	if err != nil {
		t.Fatal(err)
	}
	layout, err := ParseLayout(strings.NewReader(`grid: [6, 8]
slots:
  calendar: {at: [0, 0], span: [3, 8]}
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := tmpl.ResolveLayout(layout); err == nil || !strings.Contains(err.Error(), "required slot") {
		t.Fatalf("ResolveLayout error = %v, want a missing required slot", err)
	}
}

func TestChooseLevelByUnits(t *testing.T) {
	levels := []plugin.ContentLevel{
		{Name: "full", MinUnits: [2]float64{10, 6}},
		{Name: "compact", MinUnits: [2]float64{6, 4}},
		{Name: "minimal", MinUnits: [2]float64{4, 3}},
	}
	cases := []struct {
		units plugin.SizeF
		want  string
	}{
		{plugin.SizeF{Width: 7, Height: 3}, "minimal"},
		{plugin.SizeF{Width: 14, Height: 4}, "compact"},
		{plugin.SizeF{Width: 12, Height: 6}, "full"},
		{plugin.SizeF{Width: 3, Height: 2}, "minimal"},
	}
	for _, c := range cases {
		if got := chooseLevel(levels, c.units, ""); got != c.want {
			t.Errorf("chooseLevel(%v) = %q, want %q", c.units, got, c.want)
		}
	}
	if got := chooseLevel(levels, plugin.SizeF{Width: 14, Height: 4}, "full"); got != "compact" {
		t.Errorf("forced full does not fit: got %q, want compact", got)
	}
}

func TestCellLayoutNamesSlotAndUnits(t *testing.T) {
	tmpl := &Template{Grid: [2]int{6, 8}, Layout: "familie-spike",
		Cells: []Cell{{Slot: "weather", Widget: "weather/current", At: [2]int{3, 0}, Span: [2]int{3, 4}}}}
	d := Display{Width: 800, Height: 480, PPI: 236, Levels: 4}
	info := &plugin.WidgetInfo{DefaultRole: "hero", DefaultPolicy: "size"}
	layout := tmpl.CellLayout(tmpl.Cells[0], tmpl.Rects(d)[0], d, info)
	if layout == nil || layout.Slot != "weather" || layout.Anchor != "top-right" {
		t.Fatalf("layout = %+v, want weather top-right", layout)
	}
	if layout.Role != "hero" || layout.Policy != "size" {
		t.Fatalf("role %q policy %q, want hero size", layout.Role, layout.Policy)
	}
	if layout.Units.Width < 4 || layout.Units.Height < 1 {
		t.Fatalf("units = %+v, want a positive budget", layout.Units)
	}
	if len(layout.Edges) == 0 || layout.Edges[0] != "top" {
		t.Fatalf("edges = %v, want top first", layout.Edges)
	}
}
