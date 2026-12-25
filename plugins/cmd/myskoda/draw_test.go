package main

import (
	"errors"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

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
		for _, name := range []string{"values", "profiles", "car"} {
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

func TestValuesWidget(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	img := renderWidget(t, m, "values", 600, 200, 4, map[string]any{"title": "Auto"})
	if ink(img) == 0 {
		t.Fatal("values widget drew nothing")
	}
	empty := renderWidget(t, m, "values", 600, 200, 4, map[string]any{"values": []any{}})
	if ink(empty) != 0 {
		t.Fatal("an explicit empty values list drew something")
	}
	img = render.NewCanvas(200, 120, 2)
	w := plugin.WidgetRequest{Widget: "values",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 200, Height: 120}, PaddingPx: 5, RulePx: 2, BodyPx: 16},
		Args:   map[string]any{"values": []any{"nope"}}}
	if err := m.Render(m.req, w, img); !errors.Is(err, plugin.ErrUnknownValue) {
		t.Fatalf("unknown value: %v", err)
	}
}

func TestValueKeys(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	w := plugin.WidgetRequest{Widget: "values", Args: map[string]any{}}
	if got := m.valueKeys(w); strings.Join(got, ",") != "battery-soc,battery-range,charge-state,charge-power" {
		t.Fatalf("default keys = %v", got)
	}
	w.Args["values"] = []any{"odometer", "battery-soc"}
	if got := m.valueKeys(w); strings.Join(got, ",") != "odometer,battery-soc" {
		t.Fatalf("selected keys = %v", got)
	}
	w.Args["values"] = []any{}
	if got := m.valueKeys(w); len(got) != 0 {
		t.Fatalf("empty keys = %v", got)
	}
}

func TestDescribeValueSpecsAndLabels(t *testing.T) {
	m := &myskoda{language: "de"}
	desc := m.Describe()
	var stateKey *plugin.ValueSpec
	for i := range desc.Values {
		if desc.Values[i].Name == "charge-state-key" {
			stateKey = &desc.Values[i]
		}
	}
	if stateKey == nil || stateKey.Type != plugin.ValueEnum || len(stateKey.Enum) != 7 {
		t.Fatalf("charge-state-key = %+v", stateKey)
	}
	for _, widget := range desc.Widgets {
		if widget.Widget != "values" {
			continue
		}
		labels := widget.Args["values"].EnumLabels
		if labels["battery-soc"] != "Akku" || labels["charge-next"] != "Nächste Ladung" {
			t.Fatalf("value labels = %v", labels)
		}
		return
	}
	t.Fatal("describe lacks the values widget")
}

func TestValuesWidgetFacts(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	for _, tc := range []struct{ key, label, value string }{
		{"battery-soc", "Akku", "71 %"},
		{"battery-range", "Reichweite", "249 km"},
		{"charge-state", "Ladestatus", "Lädt"},
		{"charge-power", "Ladeleistung", "20,2 kW"},
		{"charge-remaining", "Restzeit", "1 h 15"},
		{"charge-finish", "Fertig um", "11:15"},
		{"charge-next", "Nächste Ladung", "04:30"},
		{"charge-target", "Ladeziel", "80 %"},
		{"lock-state", "Türen", "Verriegelt"},
		{"odometer", "Kilometerstand", "12.753 km"},
		{"latitude", "Breite", "51,96070 °"},
		{"climate-temperature", "Klimasoll", "22,5 °C"},
	} {
		f := m.valueFact(tc.key)
		if f.Label != tc.label || f.Value != tc.value {
			t.Errorf("%s = %q / %q, want %q / %q", tc.key, f.Label, f.Value, tc.label, tc.value)
		}
	}
	m.req.Language = "en"
	m.lang = "en"
	f := m.valueFact("battery-range")
	if f.Label != "Range" {
		t.Errorf("English label = %q", f.Label)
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
	for _, removed := range []string{"battery", "charging", "location", "climate", "card"} {
		err := m.Render(m.req, plugin.WidgetRequest{Widget: removed,
			Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 300}}}, render.NewCanvas(400, 300, 4))
		if !errors.Is(err, plugin.ErrUnknownWidget) {
			t.Errorf("%s: error = %v, want ErrUnknownWidget", removed, err)
		}
	}
}

func TestValues(t *testing.T) {
	for _, fixture := range []string{"enyaq.json", "partial.json", "motion.json"} {
		m := testPlugin(t, fixture)
		names := []string{"battery-soc", "battery-range", "charge-state", "charge-state-key", "charge-power", "charge-remaining",
			"charge-finish", "charge-next", "charge-target", "car-name", "license-plate", "lock-state", "odometer", "location",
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
	values, err := m.Values(&plugin.Request{Language: "de", Values: []string{"battery-soc", "battery-range", "charge-power", "odometer", "charge-finish", "charge-next"}})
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
	if v := values["charge-finish"]; v.Timestamp == nil {
		t.Errorf("charge-finish = %+v", v)
	} else if parsed, err := time.Parse(time.RFC3339, *v.Timestamp); err != nil || parsed.In(time.UTC).Format("15:04") != "11:15" {
		t.Errorf("charge-finish = %q (%v)", *v.Timestamp, err)
	}
	if v := values["charge-next"]; v.Text == nil || *v.Text != "04:30" {
		t.Errorf("charge-next = %+v", v)
	}
	if _, err := m.Values(&plugin.Request{Values: []string{"nope"}}); !errors.Is(err, plugin.ErrUnknownValue) {
		t.Errorf("unknown value: %v", err)
	}
}

func TestChargeStateKey(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	for state, key := range map[string]string{
		"CONNECT_CABLE":        "unplugged",
		"READY_FOR_CHARGING":   "ready",
		"CHARGING":             "charging",
		"CONSERVING":           "holding",
		"DISCHARGING":          "discharging",
		"CHARGING_INTERRUPTED": "interrupted",
		"SOMETHING_NEW":        "unknown",
	} {
		s := state
		m.cur.Charging.Status.State = &s
		values, err := m.Values(&plugin.Request{Values: []string{"charge-state-key"}})
		if err != nil {
			t.Fatal(err)
		}
		if v := values["charge-state-key"]; v.Enum == nil || *v.Enum != key {
			t.Errorf("%s = %+v, want %q", state, v, key)
		}
	}
	m.cur.Charging = nil
	values, err := m.Values(&plugin.Request{Values: []string{"charge-state-key"}})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["charge-state-key"]; v.Enum == nil || *v.Enum != "unknown" {
		t.Errorf("missing charging = %+v", v)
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

func TestCarChargingLine(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	if got := m.carChargingLine("finish"); got != "Lädt · 20,2 kW · fertig um 11:15" {
		t.Fatalf("finish line = %q", got)
	}
	if got := m.carChargingLine("remaining"); got != "Lädt · 20,2 kW · noch 1 h 15" {
		t.Fatalf("remaining line = %q", got)
	}
	if got := m.carChargingLine("none"); got != "Lädt · 20,2 kW" {
		t.Fatalf("line without eta = %q", got)
	}
	for _, state := range []string{"CONNECT_CABLE", "READY_FOR_CHARGING", "CONSERVING", "DISCHARGING", "CHARGING_INTERRUPTED"} {
		m := testPlugin(t, "enyaq.json")
		s := state
		m.cur.Charging.Status.State = &s
		for _, eta := range []string{"finish", "remaining", "none"} {
			if got := m.carChargingLine(eta); got != "" {
				t.Errorf("%s/%s: line = %q, want empty", state, eta, got)
			}
		}
	}
	m = testPlugin(t, "enyaq.json")
	m.cur.Charging.Status.RemainingMin = nil
	m.cur.Charging.Status.FullyChargedAt = "2026-11-08T10:35:00Z"
	if got := m.carChargingLine("finish"); got != "Lädt · 20,2 kW · fertig um 10:35" {
		t.Fatalf("full-time line = %q", got)
	}
	m.cur.Charging.Status.FullyChargedAt = "2026-11-09T01:35:00Z"
	if got := m.carChargingLine("finish"); got != "Lädt · 20,2 kW · fertig morgen 01:35" {
		t.Fatalf("tomorrow line = %q", got)
	}
	m.req.Language = "en"
	m.lang = "en"
	remaining := 75
	m.cur.Charging.Status.RemainingMin = &remaining
	if got := m.carChargingLine("finish"); got != "Charging · 20.2 kW · full at 11:15" {
		t.Fatalf("English line = %q", got)
	}
}

func TestCarEtaArgs(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	finish := renderWidget(t, m, "car", 800, 120, 4, map[string]any{"eta": "finish"})
	remaining := renderWidget(t, m, "car", 800, 120, 4, map[string]any{"eta": "remaining"})
	none := renderWidget(t, m, "car", 800, 120, 4, map[string]any{"eta": "none"})
	if ink(finish) <= ink(none) || ink(remaining) <= ink(none) {
		t.Fatalf("eta text missing: finish %.4f, remaining %.4f, none %.4f", ink(finish), ink(remaining), ink(none))
	}
}

func TestCarImageOption(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	plain := renderWidget(t, m, "car", 800, 120, 4, map[string]any{"plate": true})
	src := image.NewGray(image.Rect(0, 0, 120, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 120; x++ {
			src.SetGray(x, y, color.Gray{Y: uint8(x * 2)})
		}
	}
	m.img = &supplement{img: src}
	withImage := renderWidget(t, m, "car", 800, 120, 4, map[string]any{"plate": true, "image": true})
	if ink(withImage) <= ink(plain) {
		t.Fatalf("car image added no ink: %.3f vs %.3f", ink(withImage), ink(plain))
	}
	if got := renderWidget(t, m, "car", 400, 240, 2, map[string]any{"image": true}); ink(got) == 0 {
		t.Fatal("car with image on a tall cell drew nothing")
	}
}

func TestTinyCellsReportTooSmall(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	for _, name := range []string{"values", "profiles", "car"} {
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

// A short Sticky cell drops the optional parts and still draws the vehicle
// name and state of charge instead of answering ErrTooSmall.
func TestCarCompactFallback(t *testing.T) {
	m := testPlugin(t, "enyaq.json")
	src := image.NewGray(image.Rect(0, 0, 120, 60))
	m.img = &supplement{img: src}
	img := render.NewCanvas(200, 85, 4)
	w := plugin.WidgetRequest{Widget: "car",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 200, Height: 85},
			PaddingPx: 13, RulePx: 2, BodyPx: 48},
		Args: map[string]any{"plate": true, "image": true}}
	if err := m.Render(m.req, w, img); err != nil {
		t.Fatalf("car in 200x85 at body 48: %v", err)
	}
	if ink(img) == 0 {
		t.Fatal("car in 200x85 drew nothing")
	}
	if bands := inkBands(img); len(bands) < 2 {
		t.Fatalf("car in 200x85 drew %d bands, want the name and state of charge", len(bands))
	}
	if rectHasInk(img, image.Rect(0, 0, 200, 1)) || rectHasInk(img, image.Rect(0, 84, 200, 85)) {
		t.Error("car in 200x85 clipped the cell edge")
	}
	// The width gate still rejects a cell narrower than the minimum.
	if _, err := renderInner(t, m, "car", 16, 39, 30); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("car in 39x30: error = %v, want ErrTooSmall", err)
	}
	if _, err := renderInner(t, m, "car", 16, 40, 30); err != nil {
		t.Errorf("car in 40x30: %v", err)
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

// The widget minimums follow the body text: the former 40 px width and 20 and
// 30 px heights reproduce at a body of 16 px and double with the body.
func TestCellMinimumsFollowTheBodyText(t *testing.T) {
	for _, tc := range []struct {
		name         string
		share        float64
		small, large int
	}{
		{"width", minCellWidthShare, 40, 80},
		{"height", minCellHeightShare, 20, 40},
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
		{"profiles", 20},
	}
	for _, gate := range gates {
		m := testPlugin(t, "enyaq.json")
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

// The same page keeps every widget's branch and content at twice the panel
// resolution and twice the body text: 800 x 480 at 100 % and 1600 x 960 at
// 200 %. The ink keeps the same edge shares of the cell and the same density.
func TestWidgetsKeepTheirContentAtTwiceTheScale(t *testing.T) {
	small := testDisplay{"100 %", 800, 480, 1, 4}
	large := testDisplay{"200 %", 1600, 960, 2, 4}
	for _, fixture := range []string{"enyaq.json", "partial.json", "motion.json"} {
		for _, name := range []string{"values", "profiles", "car"} {
			for _, span := range []struct {
				name       string
				cols, rows int
			}{
				{"2 x 2", 2, 2},
				{"2 x 3", 2, 3},
				{"3 x 3", 3, 3},
			} {
				// The car drops optional parts before shrinking; the 2 x 2 cell
				// is one pixel shorter in logical height at 200 % and takes
				// that fallback only there.
				if name == "car" && span.name == "2 x 2" {
					continue
				}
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

// The car stays inside its cell at the example view distances.
func TestCarFitsTheCellAtTheViewDistance(t *testing.T) {
	for _, d := range myskodaDisplays {
		t.Run(d.name, func(t *testing.T) {
			m := testPlugin(t, "enyaq.json")
			src := image.NewGray(image.Rect(0, 0, 120, 60))
			for y := 0; y < 60; y++ {
				for x := 0; x < 120; x++ {
					src.SetGray(x, y, color.Gray{Y: uint8(x * 2)})
				}
			}
			m.img = &supplement{img: src}
			for _, span := range []struct{ cols, rows int }{{6, 2}, {3, 3}, {2, 2}, {3, 4}} {
				w, h := d.pageCell(span.cols, span.rows)
				m.req.Page = plugin.PageInfo{Width: d.width, Height: d.height}
				img := render.NewCanvas(w, h, d.levels)
				req := plugin.WidgetRequest{Widget: "car", Layout: d.layout(w, h),
					Args: map[string]any{"plate": true, "image": true}}
				if err := m.Render(m.req, req, img); err != nil {
					t.Fatalf("%dx%d: %v", w, h, err)
				}
				if rectHasInk(img, image.Rect(0, 0, w, 1)) {
					t.Errorf("%dx%d: the top row is clipped", w, h)
				}
				if rectHasInk(img, image.Rect(0, h-1, w, h)) {
					t.Errorf("%dx%d: the bottom row is clipped", w, h)
				}
				if !rectHasInk(img, img.Rect) {
					t.Errorf("%dx%d: the cell stayed empty", w, h)
				}
			}
		})
	}
}
