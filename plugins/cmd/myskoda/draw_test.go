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

func TestMeterTargetAndFill(t *testing.T) {
	if got := meterHeight(400, design.NewScale(25, 400)); got != 88 {
		t.Fatalf("meterHeight(400) = %d, want 88", got)
	}
	if got := meterHeight(10, design.NewScale(16, 10)); got != 4 {
		t.Fatalf("meterHeight(10) = %d, want 4", got)
	}
	m := testPlugin(t, "enyaq.json")
	got := m.meter(71)
	if got.Fraction != 0.71 || got.Target != 0.8 || got.Fill != "solid" {
		t.Fatalf("charging meter = %+v", got)
	}
	state := "CONSERVING"
	m.cur.Charging.Status.State = &state
	if got := m.meter(71); got.Fill != "shade" || got.Target != 0.8 {
		t.Fatalf("idle meter = %+v", got)
	}
	m.cur.Charging.Settings.TargetSoC = nil
	if got := m.meter(71); got.Target != 0 {
		t.Fatalf("meter without target = %+v", got)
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

// renderInner draws one widget into a cell that is already its inner
// rectangle: no padding, so a test names the gate after the padding.
func renderInner(t *testing.T, m *myskoda, name string, body float64, width, height int) (*image.Paletted, error) {
	t.Helper()
	img := render.NewCanvas(width, height, 4)
	w := plugin.WidgetRequest{Widget: name, Layout: plugin.Layout{
		Cell:   plugin.CellSize{Width: width, Height: height},
		RulePx: 1, BodyPx: body,
	}}
	return img, m.Render(m.req, w, img)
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

// inkBox is the bounding box of the non-white pixels.
func inkBox(img *image.Paletted) image.Rectangle {
	white := uint8(len(img.Palette) - 1)
	var box image.Rectangle
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) == white {
				continue
			}
			if box.Empty() {
				box = image.Rect(x, y, x+1, y+1)
			} else {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return box
}

// inkBand is one contiguous run of rows that holds ink. Bands separate the
// text lines of a widget.
type inkBand struct {
	top, bottom int
}

// inkBands returns the ink bands of the canvas, top to bottom.
func inkBands(img *image.Paletted) []inkBand {
	white := uint8(len(img.Palette) - 1)
	var bands []inkBand
	top := -1
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		row := false
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				row = true
				break
			}
		}
		if row && top < 0 {
			top = y
		}
		if !row && top >= 0 {
			bands = append(bands, inkBand{top: top, bottom: y})
			top = -1
		}
	}
	if top >= 0 {
		bands = append(bands, inkBand{top: top, bottom: img.Rect.Max.Y})
	}
	return bands
}

// The widget minimums follow the body text: the former 40 px width and 20, 24
// and 30 px heights reproduce at a body of 16 px and double with the body.
func TestCellMinimumsFollowTheBodyText(t *testing.T) {
	for _, tc := range []struct {
		name         string
		share        float64
		small, large int
	}{
		{"width", minCellWidthShare, 40, 80},
		{"height", minCellHeightShare, 20, 40},
		{"charging height", minChargingHeightShare, 24, 48},
		{"tall height", minTallCellHeightShare, 30, 60},
		{"gap", minGapShare, 2, 4},
		{"tight gap", minTightGapShare, 1, 2},
	} {
		if got := bodyPx(16, tc.share); got != tc.small {
			t.Errorf("%s at a body of 16 px = %d, want %d", tc.name, got, tc.small)
		}
		if got := bodyPx(32, tc.share); got != tc.large {
			t.Errorf("%s at a body of 32 px = %d, want %d", tc.name, got, tc.large)
		}
	}
	if got := lineGap(16, 0.05, minTightGapShare); got != 1 {
		t.Errorf("tight gap at a body of 16 px = %d, want 1", got)
	}
	if got := lineGap(32, 0.05, minTightGapShare); got != 2 {
		t.Errorf("tight gap at a body of 32 px = %d, want 2", got)
	}
	// A cell exactly at the old floor keeps its widget; one pixel less does
	// not, at either scale.
	for _, tc := range []struct {
		name           string
		share          float64
		smallW, smallH int
	}{
		{"20 px height", minCellHeightShare, 40, 20},
		{"24 px height", minChargingHeightShare, 40, 24},
		{"30 px height", minTallCellHeightShare, 40, 30},
	} {
		for _, cell := range []struct {
			name          string
			body          float64
			width, height int
		}{
			{"100 %", 16, tc.smallW, tc.smallH},
			{"200 %", 32, tc.smallW * 2, tc.smallH * 2},
		} {
			if !cellFits(image.Rect(0, 0, cell.width, cell.height), cell.body, tc.share) {
				t.Errorf("%s at %s: a cell at the minimum does not fit", tc.name, cell.name)
			}
			if cellFits(image.Rect(0, 0, cell.width-1, cell.height), cell.body, tc.share) {
				t.Errorf("%s at %s: a cell below the minimum fits", tc.name, cell.name)
			}
			if cellFits(image.Rect(0, 0, cell.width, cell.height-1), cell.body, tc.share) {
				t.Errorf("%s at %s: a cell below the minimum fits", tc.name, cell.name)
			}
		}
	}
}

// The old absolute 40 px width and 20 to 30 px height gates would draw a
// 79 x 39 inner cell at a body of 32 px, because both sides pass 40 x 30. The
// body-relative gates reject it and keep the doubled 80 x 60 cell. Every
// widget renders at both positive boundaries and answers ErrTooSmall one
// pixel below each gate.
func TestWidgetGatesKeepTheBodyScale(t *testing.T) {
	gates := []struct {
		widget string
		height int // at a body of 16 px, doubled at 32 px
	}{
		{"battery", 30},
		{"charging", 24},
		{"profiles", 20},
		{"location", 20},
		{"climate", 20},
		{"card", 30},
		{"car", 20},
	}
	src := image.NewGray(image.Rect(0, 0, 120, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 120; x++ {
			src.SetGray(x, y, color.Gray{Y: uint8(x * 2)})
		}
	}
	for _, gate := range gates {
		m := testPlugin(t, "enyaq.json")
		m.img = &supplement{img: src}
		for _, tc := range []struct {
			name          string
			body          float64
			width, height int
			draws         bool
		}{
			{"40 x 30 at 100 %", 16, 40, 30, true},
			{"80 x 60 at 200 %", 32, 80, 60, true},
			{"79 x 39 at 200 %", 32, 79, 39, false},
			{"39 x 29 at 100 %", 16, 39, 29, false},
			{"one pixel below the height at 100 %", 16, 40, gate.height - 1, false},
			{"one pixel below the height at 200 %", 32, 80, gate.height*2 - 1, false},
		} {
			img, err := renderInner(t, m, gate.widget, tc.body, tc.width, tc.height)
			if tc.draws {
				if err != nil {
					t.Errorf("%s %s: %v", gate.widget, tc.name, err)
					continue
				}
				if ink(img) == 0 {
					t.Errorf("%s %s: the cell stayed empty", gate.widget, tc.name)
				}
				continue
			}
			if !errors.Is(err, plugin.ErrTooSmall) {
				t.Errorf("%s %s: error = %v, want ErrTooSmall", gate.widget, tc.name, err)
			}
			if ink(img) != 0 {
				t.Errorf("%s %s: the rejected cell drew something", gate.widget, tc.name)
			}
		}
	}
}

// The two Detail lines of the climate widget have the same top ink edge, so
// their distance is one line pitch: 31 px at a body of 32 px plus the 4 px
// gap. The old 3 px gap would put the second line one pixel higher.
func TestClimateLineGapAtTwiceTheBody(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	m.req.Page = plugin.PageInfo{Width: 800, Height: 480}
	img, err := renderInner(t, m, "climate", 32, 300, 300)
	if err != nil {
		t.Fatal(err)
	}
	bands := inkBands(img)
	if len(bands) < 3 {
		t.Fatalf("only %d ink bands, want the Body, Detail and Detail lines", len(bands))
	}
	detail := fact{size: design.NewScale(32, 300).Detail}
	want := factLine(detail) + 4
	if got := bands[2].top - bands[1].top; got != want {
		t.Errorf("the Detail lines are %d px apart, want %d: %d px line plus the 4 px gap",
			got, want, factLine(detail))
	}
}

// The same page keeps every widget's branch and content at twice the panel
// resolution and twice the body text: 800 x 480 at 100 % and 1600 x 960 at
// 200 %. The ink keeps the same edge shares of the cell and the same density.
func TestWidgetsKeepTheirContentAtTwiceTheScale(t *testing.T) {
	small := testDisplay{"100 %", 800, 480, 1, 4}
	large := testDisplay{"200 %", 1600, 960, 2, 4}
	for _, fixture := range []string{"enyaq.json", "partial.json", "motion.json"} {
		for _, name := range []string{"battery", "charging", "profiles", "location", "climate", "card", "car"} {
			for _, span := range []struct {
				name       string
				cols, rows int
			}{
				{"2 x 2", 2, 2},
				{"2 x 3", 2, 3},
				{"3 x 3", 3, 3},
			} {
				m := testPlugin(t, fixture)
				sw, sh := small.pageCell(span.cols, span.rows)
				lw, lh := large.pageCell(span.cols, span.rows)
				si := renderAt(t, m, name, small, sw, sh)
				li := renderAt(t, m, name, large, lw, lh)
				sBox, lBox := inkBox(si), inkBox(li)
				if sBox.Empty() || lBox.Empty() {
					t.Errorf("%s %s %s: nothing drawn", fixture, name, span.name)
					continue
				}
				for _, edge := range []struct {
					name                               string
					small, large, smallSize, largeSize int
				}{
					{"left", sBox.Min.X, lBox.Min.X, sw, lw},
					{"top", sBox.Min.Y, lBox.Min.Y, sh, lh},
					{"right", sBox.Max.X, lBox.Max.X, sw, lw},
					{"bottom", sBox.Max.Y, lBox.Max.Y, sh, lh},
				} {
					s := float64(edge.small) / float64(edge.smallSize)
					l := float64(edge.large) / float64(edge.largeSize)
					if math.Abs(s-l) > 0.05 {
						t.Errorf("%s %s %s: the %s edge sits at %.2f at 100 %% and %.2f at 200 %%",
							fixture, name, span.name, edge.name, s, l)
					}
				}
				if sInk := ink(si); sInk > 0 {
					if ratio := ink(li) / sInk; ratio < 0.6 || ratio > 1.4 {
						t.Errorf("%s %s %s: the ink share changed by %.2f", fixture, name, span.name, ratio)
					}
				}
			}
		}
	}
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
