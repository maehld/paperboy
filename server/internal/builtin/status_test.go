package builtin

import (
	"bytes"
	"errors"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
	"github.com/maehld/paperboy/sdk/shopicons"
)

var testStatusTime = time.Date(2026, 11, 15, 9, 5, 0, 0, time.UTC)

func testStatus() *plugin.ServerStatus {
	percent := 84.0
	low := 21.0
	return &plugin.ServerStatus{
		CurrentDeviceStatus: &plugin.DeviceStatus{ID: "kueche", Status: "ok", SeenS: 30,
			Battery: &plugin.BatteryStatus{Volts: 3.75, Percent: &percent}, RuntimeS: 12 * 24 * 3600},
		SelectedDevicesStatus: map[string]plugin.DeviceStatus{
			"wohnzimmer": {ID: "wohnzimmer", Status: "late", SeenS: 7440,
				Battery: &plugin.BatteryStatus{Volts: 3.41, Percent: &low}},
			"flur": {ID: "flur", Status: "never", SeenS: -1},
		},
	}
}

func TestBatteryTextFollowsLanguage(t *testing.T) {
	percent := 84.0
	dev := &plugin.DeviceStatus{Battery: &plugin.BatteryStatus{Volts: 3.75, Percent: &percent}}
	for _, c := range []struct {
		lang, label, want string
	}{
		{"de", "auto", "84 %"},
		{"en", "auto", "84%"},
		{"de", "volts", "3,75 V"},
		{"en", "volts", "3.75 V"},
		{"de", "none", ""},
	} {
		req := &plugin.Request{Language: c.lang}
		if got := batteryText(req, dev, c.label); got != c.want {
			t.Errorf("%s/%s: got %q, want %q", c.lang, c.label, got, c.want)
		}
	}
	if got := batteryText(&plugin.Request{Language: "de"}, nil, "auto"); got != "-" {
		t.Errorf("missing battery: %q", got)
	}
}

// TestRuntimeFollowsLanguage checks that the device status names the runtime in
// the request's language.
func TestRuntimeFollowsLanguage(t *testing.T) {
	d := plugin.DeviceStatus{ID: "kueche", RuntimeS: 12 * 24 * 3600}
	for _, c := range []struct{ lang, want string }{
		{"de", "ca. 12 Tage"},
		{"en", "about 12 d"},
	} {
		req := &plugin.Request{Language: c.lang}
		if got := strings.Join(statusParts(req, d, nil), " · "); !strings.Contains(got, c.want) {
			t.Errorf("%s: %q", c.lang, got)
		}
	}
}

func TestDeviceStatusAndBatteryDraw(t *testing.T) {
	for _, c := range []struct {
		name   string
		widget string
		args   map[string]any
		w, h   int
	}{
		{"status", "device-status", nil, 300, 100},
		{"status-selected", "device-status", map[string]any{"devices": []any{"wohnzimmer", "flur"}}, 300, 100},
		{"battery", "battery", nil, 120, 40},
		{"battery-icon", "battery", map[string]any{"label": "none"}, 80, 40},
	} {
		req := &plugin.Request{Language: "de", ServerStatus: testStatus()}
		w := plugin.WidgetRequest{Widget: c.widget, Layout: plugin.Layout{Cell: plugin.CellSize{Width: c.w, Height: c.h}, PaddingPx: 4, RulePx: 1, BodyPx: 16}, Args: c.args}
		img := render.NewCanvas(c.w, c.h, 2)
		if err := (Plugin{}).Render(req, w, img); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		ink := false
		for _, p := range img.Pix {
			if p != 1 {
				ink = true
				break
			}
		}
		if !ink {
			t.Errorf("%s: nothing drawn", c.name)
		}
	}
}

// batteryRequest returns a request that shows one device with the given
// charge. A nil percent is a device without a battery reading.
func batteryRequest(percent *float64, level string, charging bool) *plugin.Request {
	dev := &plugin.DeviceStatus{ID: "kueche", Status: "ok"}
	if percent != nil {
		dev.Battery = &plugin.BatteryStatus{Volts: 3.75, Percent: percent, Level: level, Charging: charging}
	}
	return &plugin.Request{Language: "de", ServerStatus: &plugin.ServerStatus{CurrentDeviceStatus: dev}}
}

// renderBattery draws the battery widget and returns the canvas and the padded
// cell, the area the widget must stay inside.
func renderBattery(t *testing.T, req *plugin.Request, w, h int, args map[string]any) (*image.Paletted, image.Rectangle) {
	t.Helper()
	layout := plugin.Layout{Cell: plugin.CellSize{Width: w, Height: h}, PaddingPx: 4, RulePx: 1, BodyPx: 16}
	img := render.NewCanvas(w, h, 2)
	wr := plugin.WidgetRequest{Widget: "battery", Layout: layout, Args: args}
	if err := (Plugin{}).Render(req, wr, img); err != nil {
		t.Fatalf("battery %dx%d: %v", w, h, err)
	}
	return img, image.Rect(0, 0, w, h).Inset(layout.PaddingPx)
}

// inkCount counts the black pixels in r.
func inkCount(img *image.Paletted, r image.Rectangle) int {
	r = r.Intersect(img.Rect)
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) == 0 {
				n++
			}
		}
	}
	return n
}

// inkBox is the bounding box of the black pixels in r.
func inkBox(img *image.Paletted, r image.Rectangle) (image.Rectangle, bool) {
	r = r.Intersect(img.Rect)
	var box image.Rectangle
	found := false
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) != 0 {
				continue
			}
			if !found {
				box, found = image.Rect(x, y, x+1, y+1), true
				continue
			}
			box = box.Union(image.Rect(x, y, x+1, y+1))
		}
	}
	return box, found
}

func TestBatteryIconLevels(t *testing.T) {
	steps := []struct {
		percent float64
		want    string
	}{
		{0, shopicons.Empty},
		{12.5, shopicons.Quarter},
		{37.5, shopicons.Half},
		{62.5, shopicons.ThreeQuarters},
		{87.5, shopicons.Full},
		{100, shopicons.Full},
	}
	for _, step := range steps {
		percent := step.percent
		if got := batteryIcon(&plugin.BatteryStatus{Percent: &percent}); got != step.want {
			t.Errorf("%.1f %%: %q, want %q", step.percent, got, step.want)
		}
	}

	// The widget draws a different icon for an empty and a full battery.
	zero, full := 0.0, 100.0
	const w, h = 240, 80
	empty, _ := renderBattery(t, batteryRequest(&zero, "", false), w, h, map[string]any{"label": "none"})
	filled, _ := renderBattery(t, batteryRequest(&full, "", false), w, h, map[string]any{"label": "none"})
	if bytes.Equal(empty.Pix, filled.Pix) {
		t.Error("0 % and 100 % draw the same icon")
	}
}

func TestBatteryStaysInPadding(t *testing.T) {
	percent := 84.0
	for _, c := range []struct {
		name string
		w, h int
		args map[string]any
	}{
		{"3x1", 200, 50, nil},
		{"1x1-volts", 103, 30, map[string]any{"label": "volts"}},
		{"1x1", 312, 175, nil},
		{"2x2", 624, 348, nil},
		{"2x2-volts", 133, 75, map[string]any{"label": "volts"}},
		{"narrow", 60, 40, map[string]any{"label": "volts"}},
		{"3x1-right", 200, 50, map[string]any{"align": "right"}},
		{"icon-only-square", 120, 120, map[string]any{"label": "none"}},
	} {
		img, cell := renderBattery(t, batteryRequest(&percent, "", false), c.w, c.h, c.args)
		box, ok := inkBox(img, img.Rect)
		if !ok {
			t.Fatalf("%s: nothing drawn", c.name)
		}
		if !box.In(cell) {
			t.Errorf("%s: ink %v leaves the padded cell %v", c.name, box, cell)
		}
	}
}

func TestBatteryKeepsValue(t *testing.T) {
	percent := 84.0
	const w, h = 103, 30
	img, cell := renderBattery(t, batteryRequest(&percent, "", false), w, h, map[string]any{"label": "volts"})
	bl := layoutBattery(cell, "3,75 V", render.Center, 16)
	if bl.icon.Empty() {
		t.Fatal("no gauge in a narrow cell")
	}
	if bl.icon.Dy() > cell.Dy() {
		t.Errorf("gauge %v is taller than the cell %v", bl.icon, cell)
	}
	if bl.icon.Dx() > 2*bl.icon.Dy()+1 {
		t.Errorf("gauge %v does not keep its shape", bl.icon)
	}
	if inkCount(img, image.Rect(bl.icon.Max.X+1, cell.Min.Y, cell.Max.X, cell.Max.Y)) == 0 {
		t.Error("the value is missing beside the gauge")
	}

	// A cell that is too narrow for both keeps the value and drops the gauge.
	if bl := layoutBattery(image.Rect(0, 0, 4, 60), "3,75 V", render.Center, 16); !bl.icon.Empty() || bl.text == "" {
		t.Errorf("narrow cell: gauge %v, value %q", bl.icon, bl.text)
	}
}

func TestBatteryChargingIcon(t *testing.T) {
	percent := 62.0
	idle := &plugin.BatteryStatus{Percent: &percent}
	charging := &plugin.BatteryStatus{Percent: &percent, Charging: true}
	if got, want := batteryIcon(idle), shopicons.Half; got != want {
		t.Errorf("idle icon %q, want %q", got, want)
	}
	if got, want := batteryIcon(charging), shopicons.Charge; got != want {
		t.Errorf("charging icon %q, want %q", got, want)
	}

	// A charge of 100 % ends the charge icon.
	full := 100.0
	if got, want := batteryIcon(&plugin.BatteryStatus{Percent: &full, Charging: true}), shopicons.Full; got != want {
		t.Errorf("full charging icon %q, want %q", got, want)
	}

	// The widget draws the charge icon instead of the level.
	const w, h = 240, 80
	plain, _ := renderBattery(t, batteryRequest(&percent, "", false), w, h, map[string]any{"label": "none"})
	withCharge, _ := renderBattery(t, batteryRequest(&percent, "", true), w, h, map[string]any{"label": "none"})
	if bytes.Equal(plain.Pix, withCharge.Pix) {
		t.Error("the charging state does not change the icon")
	}
}

func TestBatteryMissingHasNoIcon(t *testing.T) {
	if got := batteryIcon(nil); got != "" {
		t.Errorf("no device: icon %q, want none", got)
	}
	if got := batteryIcon(&plugin.BatteryStatus{Volts: 3.75}); got != "" {
		t.Errorf("no percentage: icon %q, want none", got)
	}

	// The widget keeps the value and draws no icon.
	const w, h = 240, 80
	img, cell := renderBattery(t, batteryRequest(nil, "", false), w, h, nil)
	left := image.Rect(cell.Min.X, cell.Min.Y, cell.Min.X+cell.Dx()/4, cell.Max.Y)
	if inkCount(img, left) != 0 {
		t.Error("a missing reading draws an icon")
	}
	if inkCount(img, cell) == 0 {
		t.Error("a missing reading draws no value")
	}
}

func TestBatteryLevelDoesNotChangeTheIcon(t *testing.T) {
	percent := 5.0
	for _, level := range []string{"", "warn", "critical"} {
		if got, want := batteryIcon(&plugin.BatteryStatus{Percent: &percent, Level: level}), shopicons.Empty; got != want {
			t.Errorf("level %q: icon %q, want %q", level, got, want)
		}
	}
}

func TestStatusBarBatteryIconOnly(t *testing.T) {
	req := &plugin.Request{Language: "de", Now: testStatusTime, Page: plugin.PageInfo{Title: ""}, ServerStatus: testStatus()}
	for _, tc := range []struct {
		name          string
		width, height int
		body          float64
	}{
		{"100 %", 400, 60, 16},
		{"200 %", 800, 120, 32},
	} {
		w := plugin.WidgetRequest{Widget: "status-bar", Layout: plugin.Layout{Cell: plugin.CellSize{Width: tc.width, Height: tc.height}, RulePx: 1, BodyPx: tc.body},
			Args: map[string]any{"page_indicator": false, "clock": "none", "battery": true}}
		img := render.NewCanvas(tc.width, tc.height, 2)
		if err := (Plugin{}).Render(req, w, img); err != nil {
			t.Fatal(err)
		}
		// The status bar draws only the icon; the rule comes from the page. The
		// glyph keeps a small margin inside its slot, so it does not reach the
		// right edge exactly.
		box, ok := inkBox(img, image.Rect(0, 0, tc.width, tc.height))
		if !ok {
			t.Fatalf("%s: nothing drawn", tc.name)
		}
		iconH := float64(tc.height) * statusBarTextShare
		iconW := int(iconH * 2)
		slot := image.Rect(tc.width-iconW, 0, tc.width, tc.height)
		if !box.In(slot) {
			t.Errorf("%s: ink %v leaves the icon slot %v", tc.name, box, slot)
		}
		mid := tc.height/2 + int(iconH*0.36) - int(capHeight(iconH)/2)
		if center := (box.Min.Y + box.Max.Y) / 2; center < mid-2 || center > mid+2 {
			t.Errorf("%s: icon centre %d, want %d", tc.name, center, mid)
		}
		if box.Dx() > 2*box.Dy()+2 {
			t.Errorf("%s: the status bar draws a value beside the icon: ink %v", tc.name, box)
		}
	}
}

// TestStatusBarBatteryUsesTheTextSize keeps the battery icon at the text size
// when the status bar is tall, as on the E1003.
func TestStatusBarBatteryUsesTheTextSize(t *testing.T) {
	// The E1003's status bar at 500 %: 80 px base text, 120 px bar. The cell
	// keeps the old test height to compare the icon with a tall line.
	layout := plugin.Layout{Cell: plugin.CellSize{Width: 1872, Height: 1404 / 8}, PaddingPx: 14, RulePx: 2, BodyPx: 80}
	req := &plugin.Request{Language: "de", Now: testStatusTime,
		Page:         plugin.PageInfo{Title: "", Width: 1872, Height: 1404},
		ServerStatus: testStatus()}
	w := plugin.WidgetRequest{Widget: "status-bar", Layout: layout,
		Args: map[string]any{"page_indicator": false, "clock": "none", "battery": true}}
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	if err := (Plugin{}).Render(req, w, img); err != nil {
		t.Fatal(err)
	}
	box, ok := inkBox(img, image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height-layout.RulePx))
	if !ok {
		t.Fatal("nothing drawn")
	}
	textSize := int(float64(w.Layout.Cell.Height) * 0.5)
	if box.Dy() < textSize*8/10 || box.Dy() > textSize+1 {
		t.Errorf("the icon is %d px high, the text is %d px", box.Dy(), textSize)
	}
}

// TestStatusBarScalesWithTheBody renders the bar strip of a 800 × 480 page at
// 100 % and of the same page at 1600 × 960 and 200 %. Both keep the unshrunk
// BarText size, so the bar shows the same title and right group.
func TestStatusBarScalesWithTheBody(t *testing.T) {
	req := &plugin.Request{Language: "de", Now: testStatusTime,
		Page:         plugin.PageInfo{Title: "Übersicht", Number: 2, Count: 3},
		ServerStatus: testStatus()}
	args := map[string]any{"page_indicator": true, "temperature": true, "humidity": true, "clock": "time", "battery": true}
	title, items, battery := statusBarContent(req, args)
	for _, tc := range []struct {
		name       string
		width, bar int
		body       float64
		pad        int
		text       float64 // BarText, 0.75 × Body at the default bar
	}{
		{"100 % on 800 × 480", 800, 24, 16, 4, 12},
		{"200 % on 1600 × 960", 1600, 48, 32, 9, 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			layout := plugin.Layout{Cell: plugin.CellSize{Width: tc.width, Height: tc.bar},
				BodyPx: tc.body, PaddingPx: tc.pad, RulePx: 1}
			w := plugin.WidgetRequest{Widget: "status-bar", Layout: layout, Args: args}
			img := render.NewCanvas(tc.width, tc.bar, 2)
			if err := (Plugin{}).Render(req, w, img); err != nil {
				t.Fatal(err)
			}
			size := fitStatusBarSize(title, items, battery, tc.width-2*tc.pad, tc.bar, tc.bar-2*tc.pad, tc.body)
			if size != tc.text {
				t.Errorf("BarText %v px, want %v px", size, tc.text)
			}
			if want := float64(tc.bar) * statusBarTextShare; size != want {
				t.Errorf("BarText %v px does not follow the bar share: %v", size, want)
			}
			box, ok := inkBox(img, img.Rect)
			if !ok {
				t.Fatal("nothing drawn")
			}
			if box.Max.X > tc.width-tc.pad || box.Max.X < tc.width/2 {
				t.Errorf("ink %v does not end in the right group at %d", box, tc.width-tc.pad)
			}
			if inkCount(img, image.Rect(tc.pad, 0, tc.width/2, tc.bar)) == 0 {
				t.Error("the title is missing")
			}
			if inkCount(img, image.Rect(tc.width/2, 0, tc.width-tc.pad, tc.bar)) == 0 {
				t.Error("the right group is missing")
			}
		})
	}
}

// TestStatusBarMinimumInnerFollowsTheBody keeps the old four-pixel minimum
// inside the padding at 100 % and doubles it at 200 %.
func TestStatusBarMinimumInnerFollowsTheBody(t *testing.T) {
	req := &plugin.Request{Language: "de", Now: testStatusTime, Page: plugin.PageInfo{Title: "Übersicht"}}
	for _, tc := range []struct {
		name     string
		width    int
		body     float64
		pad      int
		inner    int
		tooSmall bool
	}{
		{"4 px at 100 %", 800, 16, 4, 4, false},
		{"3 px at 100 %", 800, 16, 4, 3, true},
		{"8 px at 200 %", 1600, 32, 9, 8, false},
		{"7 px at 200 %", 1600, 32, 9, 7, true},
	} {
		height := tc.inner + 2*tc.pad
		layout := plugin.Layout{Cell: plugin.CellSize{Width: tc.width, Height: height},
			BodyPx: tc.body, PaddingPx: tc.pad}
		w := plugin.WidgetRequest{Widget: "status-bar", Layout: layout}
		err := (Plugin{}).Render(req, w, render.NewCanvas(tc.width, height, 2))
		if got := errors.Is(err, plugin.ErrTooSmall); got != tc.tooSmall {
			t.Errorf("%s: ErrTooSmall = %v, want %v (error %v)", tc.name, got, tc.tooSmall, err)
		}
	}
}

// TestStatusBarGapFollowsTheBody checks the gap between the parts: half the
// text size, with a floor that doubles from 100 % to 200 %.
func TestStatusBarGapFollowsTheBody(t *testing.T) {
	for _, tc := range []struct {
		name string
		body float64
		size float64
		want int
	}{
		{"text size at 100 %", 16, 12, 6},
		{"text size at 200 %", 32, 24, 12},
		{"floor at 100 %", 16, 1, 2},
		{"floor at 200 %", 32, 1, 4},
	} {
		if got := statusBarGap(tc.body, tc.size); got != tc.want {
			t.Errorf("%s: gap %d, want %d", tc.name, got, tc.want)
		}
	}
}

// TestBatteryIconMinimumFollowsTheBody keeps the old 4 × 3 pixel floor for the
// gauge at 100 % and doubles it at 200 %.
func TestBatteryIconMinimumFollowsTheBody(t *testing.T) {
	for _, tc := range []struct {
		name string
		body float64
		w, h int
		icon bool
	}{
		{"3 px high at 100 %", 16, 100, 3, true},
		{"2 px high at 100 %", 16, 100, 2, false},
		{"6 px high at 200 %", 32, 200, 6, true},
		{"4 px high at 200 %", 32, 200, 4, false},
	} {
		if bl := layoutBattery(image.Rect(0, 0, tc.w, tc.h), "", render.Center, tc.body); !bl.icon.Empty() != tc.icon {
			t.Errorf("%s: icon = %v, want %v", tc.name, !bl.icon.Empty(), tc.icon)
		}
	}
	// A tall cell with a value drops the gauge below the same floor.
	for _, tc := range []struct {
		name string
		body float64
		w, h int
		icon bool
	}{
		{"tall at 100 %", 16, 12, 8, true},
		{"below at 100 %", 16, 12, 6, false},
		{"tall at 200 %", 32, 24, 16, true},
		{"below at 200 %", 32, 24, 12, false},
	} {
		if bl := layoutBattery(image.Rect(0, 0, tc.w, tc.h), "84 %", render.Center, tc.body); !bl.icon.Empty() != tc.icon {
			t.Errorf("%s: icon = %v, want %v", tc.name, !bl.icon.Empty(), tc.icon)
		}
	}
}

// TestDeviceStatusRowCapFollowsTheBody keeps seven rows in a 100 px cell at
// 100 % and in the same 200 px cell at 200 %.
func TestDeviceStatusRowCapFollowsTheBody(t *testing.T) {
	for _, tc := range []struct {
		name  string
		body  float64
		inner int
		want  int
	}{
		{"100 %, 100 px cell", 16, 92, 7},
		{"200 %, 200 px cell", 32, 182, 7},
		{"100 %, 50 px cell", 16, 42, 3},
		{"200 %, 100 px cell", 32, 82, 3},
	} {
		if got := statusRows(tc.body, tc.inner); got != tc.want {
			t.Errorf("%s: %d rows, want %d", tc.name, got, tc.want)
		}
	}
	// The same cell shows the same rows at both scales.
	for _, tc := range []struct {
		name string
		w, h int
		body float64
		pad  int
	}{
		{"100 %", 200, 100, 16, 4},
		{"200 %", 400, 200, 32, 9},
	} {
		ids := make([]any, 10)
		for i := range ids {
			ids[i] = string(rune('a' + i))
		}
		req := &plugin.Request{Language: "de", ServerStatus: testStatus()}
		layout := plugin.Layout{Cell: plugin.CellSize{Width: tc.w, Height: tc.h},
			BodyPx: tc.body, PaddingPx: tc.pad, RulePx: 1}
		w := plugin.WidgetRequest{Widget: "device-status", Layout: layout, Args: map[string]any{"devices": ids}}
		img := render.NewCanvas(tc.w, tc.h, 2)
		if err := (Plugin{}).Render(req, w, img); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if rows := inkRows(img, img.Rect); rows != 7 {
			t.Errorf("%s: %d ink rows, want 7", tc.name, rows)
		}
	}
}

// inkRows counts the bands of pixel rows that contain ink. A text row leaves
// a blank gap before the next one.
func inkRows(img *image.Paletted, r image.Rectangle) int {
	r = r.Intersect(img.Rect)
	rows, inBand := 0, false
	for y := r.Min.Y; y < r.Max.Y; y++ {
		ink := false
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) == 0 {
				ink = true
				break
			}
		}
		if ink && !inBand {
			rows++
		}
		inBand = ink
	}
	return rows
}

func TestBatterySpans(t *testing.T) {
	want := []plugin.Span{{Columns: 1, Rows: 1}, {Columns: 2, Rows: 1}, {Columns: 3, Rows: 1}, {Columns: 2, Rows: 2}}
	for _, d := range (Plugin{}).Describe().Widgets {
		if d.Widget != "battery" {
			continue
		}
		if !slices.Equal(d.Sizes, want) {
			t.Errorf("battery spans: %v, want %v", d.Sizes, want)
		}
		return
	}
	t.Fatal("the battery widget is not described")
}
