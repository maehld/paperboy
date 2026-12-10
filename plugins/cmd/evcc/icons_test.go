package main

import (
	"image"
	"image/color"
	"testing"

	"github.com/maehld/paperboy/sdk/render"
	"github.com/maehld/paperboy/sdk/shopicons"
)

// TestFlowInkDimsIdle checks the idle ink: dark gray on a gray panel, black on
// a 1-bit panel.
func TestFlowInkDimsIdle(t *testing.T) {
	idle := &flowNode{idle: true}
	active := &flowNode{}
	mono := render.NewCanvas(4, 4, 2)
	gray := render.NewCanvas(4, 4, 4)
	if c := flowInk(mono, idle); c != color.Black {
		t.Errorf("idle ink on 1 bit = %v, want black", c)
	}
	if c := flowInk(gray, idle); c != render.DarkGray {
		t.Errorf("idle ink on gray = %v, want dark gray", c)
	}
	if c := flowInk(gray, active); c != color.Black {
		t.Errorf("active ink = %v, want black", c)
	}
}

// TestFlowBatteryUsesTheLevel checks that the flow shows the state of charge
// with the shared Shopicons level.
func TestFlowBatteryUsesTheLevel(t *testing.T) {
	steps := []struct {
		fixture string
		want    string
	}{
		{"flow_import", shopicons.Empty},
		{"flow_battery_charging", shopicons.Half},
		{"flow_battery_discharging", shopicons.ThreeQuarters},
	}
	for _, step := range steps {
		m := flowFixture(t, step.fixture).flowNow()
		if m.battery < 0 {
			t.Fatalf("%s: no battery", step.fixture)
		}
		if got := m.nodes[m.battery].icon; got != step.want {
			t.Errorf("%s: battery icon %q, want %q", step.fixture, got, step.want)
		}
	}
}

// TestFlowIdleCardsDim renders a flow with an idle PV and an idle battery and
// checks that the cards use the dark gray of the panel.
func TestFlowIdleCardsDim(t *testing.T) {
	e := flowFixture(t, "flow_import")
	img := render.NewCanvas(400, 300, 4)
	w := widgetRequest("flow", image.Pt(400, 300), 16, 2)
	if err := e.Render(e.req, w, img); err != nil {
		t.Fatal(err)
	}
	if countIndex(img, 1) == 0 {
		t.Error("the flow has no dark gray pixel, want the idle cards dimmed")
	}
}

func countIndex(img *image.Paletted, index uint8) int {
	n := 0
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) == index {
				n++
			}
		}
	}
	return n
}
