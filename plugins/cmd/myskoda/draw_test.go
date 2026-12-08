package main

import (
	"errors"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

func renderWidget(t *testing.T, m *myskoda, name string, width, height, levels int, args map[string]any) *image.Paletted {
	t.Helper()
	img := render.NewCanvas(width, height, levels)
	w := plugin.WidgetRequest{Widget: name,
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: width, Height: height}, PaddingPx: 5, RulePx: 2, BodyPx: 16},
		Args:   args}
	if err := m.Render(m.req, w, img); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return img
}

// ink is the share of pixels that are not white.
func ink(img *image.Paletted) float64 {
	white := uint8(len(img.Palette) - 1)
	marked := 0
	for _, p := range img.Pix {
		if p != white {
			marked++
		}
	}
	return float64(marked) / float64(len(img.Pix))
}

func TestRenderWidgets(t *testing.T) {
	for _, fixture := range []string{"enyaq.json", "partial.json", "motion.json"} {
		m := testPlugin(t, fixture)
		for _, name := range []string{"battery", "charging", "profiles", "location", "climate", "car"} {
			for _, size := range []image.Point{{X: 400, Y: 300}, {X: 200, Y: 120}, {X: 260, Y: 200}} {
				for _, levels := range []int{2, 4, 16} {
					img := renderWidget(t, m, name, size.X, size.Y, levels, nil)
					if got := ink(img); got < 0.001 {
						t.Errorf("%s %s %v %d levels: nothing drawn", fixture, name, size, levels)
					}
				}
			}
		}
	}
}

func TestRenderCardWithoutImage(t *testing.T) {
	m := testPlugin(t, "partial.json")
	img := renderWidget(t, m, "card", 400, 300, 4, nil)
	if got := ink(img); got < 0.001 {
		t.Fatal("card without image drew nothing")
	}
}

func TestRenderCardWithImage(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	src := image.NewGray(image.Rect(0, 0, 120, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 120; x++ {
			src.SetGray(x, y, color.Gray{Y: uint8(x * 2)})
		}
	}
	m.img = &supplement{img: src, url: m.cur.RenderURL}
	img := renderWidget(t, m, "card", 400, 300, 4, nil)
	if got := ink(img); got < 0.05 {
		t.Fatalf("card with image: ink = %.3f", got)
	}
}

func TestRenderCardArgs(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	withoutText := renderWidget(t, m, "card", 400, 300, 2, map[string]any{"name": false, "state": false})
	if got := ink(withoutText); got != 0 {
		t.Fatalf("card without text and image: ink = %.3f", got)
	}
}

func TestRenderUnknownWidget(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	img := render.NewCanvas(200, 100, 2)
	err := m.Render(m.req, plugin.WidgetRequest{Widget: "nope",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 200, Height: 100}}}, img)
	if err == nil {
		t.Fatal("unknown widget accepted")
	}
}

func TestValues(t *testing.T) {
	for _, fixture := range []string{"enyaq.json", "partial.json", "motion.json"} {
		m := testPlugin(t, fixture)
		names := []string{"battery-soc", "battery-range", "charge-state", "charge-power", "charge-remaining",
			"charge-target", "car-name", "license-plate", "lock-state", "odometer", "location",
			"latitude", "longitude", "climate-state", "climate-temperature", "climate-reach", "profiles", "captured"}
		values, err := m.Values(&plugin.Request{Language: "de", Values: names})
		if err != nil {
			t.Fatalf("%s: %v", fixture, err)
		}
		for _, name := range names {
			if v, ok := values[name]; !ok || v.Type() == "" {
				t.Errorf("%s/%s: %+v", fixture, name, v)
			}
		}
	}
	m := testPlugin(t, "enyaq.json")
	values, err := m.Values(&plugin.Request{Language: "de", Values: []string{"battery-soc", "battery-range", "charge-power", "odometer"}})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["battery-soc"]; v.Number == nil || *v.Number != 71 {
		t.Errorf("battery-soc = %+v", v)
	}
	if v := values["battery-range"]; v.Number == nil || *v.Number != 249 {
		t.Errorf("battery-range = %+v", v)
	}
	if v := values["charge-power"]; v.Number == nil || *v.Number != 20.2 {
		t.Errorf("charge-power = %+v", v)
	}
	if _, err := m.Values(&plugin.Request{Values: []string{"nope"}}); !errors.Is(err, plugin.ErrUnknownValue) {
		t.Errorf("unknown value: %v", err)
	}
}

// TestChargingDoesNotRepeatTheCable: the charging state already names whether
// the cable is connected, so no line repeats plugConnectionState.
func TestChargingDoesNotRepeatTheCable(t *testing.T) {
	for _, state := range []string{"CONNECT_CABLE", "READY_FOR_CHARGING", "CHARGING"} {
		m := testPlugin(t, "enyaq.json")
		s := state
		connected, locked := "CONNECTED", "LOCKED"
		m.cur.Charging.Status.State = &s
		m.cur.Charging.Status.PlugState = &connected
		m.cur.Charging.Status.PlugLock = &locked
		values, err := m.Values(&plugin.Request{Values: []string{"charge-state"}})
		if err != nil {
			t.Fatal(err)
		}
		if v := values["charge-state"]; v.Text == nil || strings.Contains(*v.Text, "Kabel") {
			t.Errorf("%s: charge state repeats the cable: %+v", state, v)
		}
	}
}

func TestTinyCellsReportTooSmall(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	for _, name := range []string{"battery", "charging", "profiles", "location", "climate", "card", "car"} {
		img := render.NewCanvas(12, 8, 2)
		w := plugin.WidgetRequest{Widget: name,
			Layout: plugin.Layout{Cell: plugin.CellSize{Width: 12, Height: 8}, PaddingPx: 5, RulePx: 2, BodyPx: 16}}
		err := m.Render(m.req, w, img)
		if !errors.Is(err, plugin.ErrTooSmall) {
			t.Errorf("%s in a tiny cell: error = %v, want ErrTooSmall", name, err)
		}
		if got := ink(img); got != 0 {
			t.Errorf("%s: tiny cell drew something", name)
		}
	}
}

func TestProfilesEmpty(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	m.cur.ChargingProfiles = nil
	values, err := m.Values(&plugin.Request{Values: []string{"profiles"}})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["profiles"]; v.Text == nil || *v.Text != "Keine Ladepläne" {
		t.Fatalf("profiles = %+v", v)
	}
	img := renderWidget(t, m, "profiles", 200, 100, 4, nil)
	if ink(img) == 0 {
		t.Fatal("empty profiles drew nothing")
	}
}

func TestProfileListLimit(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	if got := len(m.profileList(1)); got != 1 {
		t.Fatalf("max 1: %d", got)
	}
	if got := len(m.profileList(0)); got != 1 {
		t.Fatalf("max 0 clamps to 1: %d", got)
	}
	if got := len(m.profileList(99)); got != 2 {
		t.Fatalf("max 99: %d", got)
	}
}

// testDisplay is one example display type: its panel and the text scale of
// its view distance (ADR 0208).
type testDisplay struct {
	name          string
	width, height int
	scale         float64
	levels        int
}

var myskodaDisplays = []testDisplay{
	{"e1001", 800, 480, 1.41, 4},
	{"e1003", 1872, 1404, 1.59, 16},
}

// layout is the logical layout Paperboy derives for a cell of the display.
func (d testDisplay) layout(width, height int) plugin.Layout {
	body := max(min(16*d.scale, 0.12*float64(d.height)), 8)
	return plugin.Layout{
		Cell:      plugin.CellSize{Width: width, Height: height},
		BodyPx:    body,
		PaddingPx: max(int(math.Round(0.28*body)), 2),
		RulePx:    max(int(math.Round(0.04*body)), 1),
	}
}

// pageCell is the pixel rectangle of a widget that spans cols x rows of the
// 6 x 8 reference grid below the status bar.
func (d testDisplay) pageCell(cols, rows int) (int, int) {
	status := int(math.Round(24 * d.scale))
	return d.width * cols / 6, (d.height - status) * rows / 8
}

// previewCell is the same span in the widget preview, which uses the whole
// display height.
func (d testDisplay) previewCell(cols, rows int) (int, int) {
	return d.width * cols / 6, d.height * rows / 8
}

// renderAt draws one widget into a cell of the display.
func renderAt(t *testing.T, m *myskoda, name string, d testDisplay, width, height int) *image.Paletted {
	t.Helper()
	m.req.Page = plugin.PageInfo{Width: d.width, Height: d.height}
	img := render.NewCanvas(width, height, d.levels)
	w := plugin.WidgetRequest{Widget: name, Layout: d.layout(width, height)}
	if err := m.Render(m.req, w, img); err != nil {
		t.Fatalf("%s %dx%d: %v", name, width, height, err)
	}
	return img
}

// rectHasInk reports whether a part of the canvas holds a non-white pixel.
func rectHasInk(img *image.Paletted, r image.Rectangle) bool {
	white := uint8(len(img.Palette) - 1)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				return true
			}
		}
	}
	return false
}

// The battery stays inside its cell at the example view distances: the facts
// start at the top edge and drop from the bottom instead. The 6 x 2 preview is
// the flat case from the docs, the 2 x 3 span the cell of the auto page.
func TestBatteryFitsTheCellAtTheViewDistance(t *testing.T) {
	for _, d := range myskodaDisplays {
		t.Run(d.name, func(t *testing.T) {
			m := testPlugin(t, "enyaq.json")
			pw, ph := d.previewCell(6, 2)
			cw, ch := d.pageCell(2, 3)
			for _, c := range []struct {
				name   string
				width  int
				height int
			}{
				{"preview", pw, ph},
				{"page", cw, ch},
			} {
				w, h := c.width, c.height
				img := renderAt(t, m, "battery", d, w, h)
				if rectHasInk(img, image.Rect(0, 0, w, 1)) {
					t.Errorf("%s %dx%d: the top row is clipped", c.name, w, h)
				}
				if rectHasInk(img, image.Rect(0, h-1, w, h)) {
					t.Errorf("%s %dx%d: the bottom row is clipped", c.name, w, h)
				}
				if !rectHasInk(img, img.Rect) {
					t.Errorf("%s %dx%d: the cell stayed empty", c.name, w, h)
				}
			}
		})
	}
}

// The location leaves the coordinates their room, so the bottom page edge
// stays white.
func TestLocationFitsTheCellAtTheViewDistance(t *testing.T) {
	for _, d := range myskodaDisplays {
		t.Run(d.name, func(t *testing.T) {
			m := testPlugin(t, "enyaq.json")
			w, h := d.pageCell(3, 3)
			img := renderAt(t, m, "location", d, w, h)
			if rectHasInk(img, image.Rect(0, 0, w, 1)) {
				t.Errorf("%dx%d: the top row is clipped", w, h)
			}
			if rectHasInk(img, image.Rect(0, h-1, w, h)) {
				t.Errorf("%dx%d: the bottom row is clipped", w, h)
			}
			if !rectHasInk(img, img.Rect) {
				t.Errorf("%dx%d: the cell stayed empty", w, h)
			}
		})
	}
}

// A fact keeps its own text when the addition does not leave room: the state
// drops before it starts, the power after it.
func TestFactKeepsItsTextBeforeTheAddition(t *testing.T) {
	img := render.NewCanvas(126, 50, 2)
	drawFacts(img, img.Rect, []fact{{text: "Lädt", size: 22.56, bold: true, right: "20,2 kW"}}, 4)
	if !rectHasInk(img, image.Rect(0, 0, 20, 50)) {
		t.Fatal("the fact text is missing")
	}
	if rectHasInk(img, image.Rect(90, 0, 126, 50)) {
		t.Error("the addition kept its room and clipped the text")
	}
}

// The flat e1001 page cell leaves 99 px inside. The second fact row must draw
// there: fitting, height and drawing share the same rule.
func TestBatteryFactsFillTheFlatPageCell(t *testing.T) {
	d := myskodaDisplays[0]
	m := testPlugin(t, "enyaq.json")
	w, h := d.pageCell(6, 2)
	if w != 800 || h != 111 {
		t.Fatalf("cell = %dx%d, want 800x111", w, h)
	}
	img := renderAt(t, m, "battery", d, w, h)

	layout := d.layout(w, h)
	b := image.Rect(layout.PaddingPx, layout.PaddingPx, w-layout.PaddingPx, h-layout.PaddingPx)
	scale := design.NewScale(layout.BodyPx, b.Dy())
	gap := max(int(math.Round(layout.BodyPx*0.1)), 2)
	widget := plugin.WidgetRequest{Widget: "battery", Layout: layout}
	facts := fitFacts(m.batteryFacts(widget, scale), b.Dy(), gap)
	if len(facts) < 2 {
		t.Fatalf("only %d facts fit %d px", len(facts), b.Dy())
	}
	height := factsHeight(facts, gap)
	if height > b.Dy() {
		t.Fatalf("facts claim %d px in %d px", height, b.Dy())
	}

	meterW := b.Dx() * 45 / 100
	block := image.Rect(b.Min.X+meterW+gap*2, b.Min.Y+(b.Dy()-height)/2, b.Max.X, b.Max.Y)
	second := block.Min.Y + factLine(facts[0]) + gap
	if !rectHasInk(img, image.Rect(block.Min.X, second, block.Max.X, second+factLine(facts[1]))) {
		t.Error("the second fitted fact row is missing")
	}
	if rectHasInk(img, image.Rect(0, 0, w, 1)) || rectHasInk(img, image.Rect(0, h-1, w, h)) {
		t.Error("the meter is clipped at the cell edge")
	}
}
