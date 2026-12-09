package main

import (
	"image"
	"image/color"
	"testing"

	"github.com/maehld/paperboy/sdk/render"
)

func TestFlowBatteryDraws(t *testing.T) {
	for _, soc := range []float64{0, 25, 85, 100} {
		img := render.NewCanvas(64, 64, 2)
		drawFlowBattery(img, img.Rect, soc, color.Black)
		if !hasInk(img) {
			t.Errorf("%.0f %%: nothing drawn", soc)
		}
	}
}

// TestFlowIconsDraw checks every pictogram at the sizes of the cards and the
// balance, on a 1-bit and on a gray panel.
func TestFlowIconsDraw(t *testing.T) {
	for _, name := range []string{"sun", "grid", "battery", "home", "car", "hub"} {
		for _, size := range []int{20, 24, 40} {
			for _, levels := range []int{2, 4} {
				img := render.NewCanvas(size, size, levels)
				drawFlowIcon(img, name, img.Rect, color.Black)
				if !hasInk(img) {
					t.Errorf("%s at %d px on %d levels: nothing drawn", name, size, levels)
				}
			}
		}
	}
}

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

// TestFlowBatteryIdleGray checks that the shared gauge dims with the card and
// never stays black on a gray panel.
func TestFlowBatteryIdleGray(t *testing.T) {
	img := render.NewCanvas(64, 64, 4)
	drawFlowBattery(img, img.Rect, 50, render.DarkGray)
	if countIndex(img, 0) > 0 {
		t.Error("the idle battery gauge has black pixels")
	}
	if countIndex(img, 1) == 0 {
		t.Error("the idle battery gauge has no dark gray pixel")
	}
}

// TestFlowIconGray checks that a gray panel uses partial coverage as gray
// tones, so the edges of an icon are smooth.
func TestFlowIconGray(t *testing.T) {
	img := render.NewCanvas(40, 40, 4)
	drawFlowIcon(img, "home", img.Rect, color.Black)
	if countIndex(img, 1)+countIndex(img, 2) == 0 {
		t.Error("the icon has no gray edge on a four-level panel")
	}
}

// TestFlowIconIdleGray checks that the darkest tone of an idle icon is dark
// gray, never black.
func TestFlowIconIdleGray(t *testing.T) {
	img := render.NewCanvas(40, 40, 4)
	drawFlowIcon(img, "home", img.Rect, render.DarkGray)
	if countIndex(img, 0) > 0 {
		t.Error("the idle icon has black pixels")
	}
	if countIndex(img, 1) == 0 {
		t.Error("the idle icon has no dark gray pixel")
	}
}

// TestIconPaths checks that the generated table has every pictogram.
func TestIconPaths(t *testing.T) {
	for _, name := range []string{"sun", "grid", "battery", "home", "car", "hub"} {
		p, ok := iconPaths[name]
		if !ok || len(p.cmds) == 0 {
			t.Errorf("icon %q is missing or empty", name)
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
