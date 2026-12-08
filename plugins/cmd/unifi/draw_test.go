package main

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// drawnSnapshot is a small home network with two devices and a firmware
// update, so the status line has a fact to show.
func drawnSnapshot() snapshot {
	return snapshot{
		loaded:  true,
		clients: 74,
		devices: []device{
			online("Keller-AP"),
			{Name: "OG-AP", State: "ONLINE", FirmwareUpdatable: true},
		},
		wan: healthSubsystem{Status: "ok", ISPName: "Deutsche Telekom AG"},
		www: healthSubsystem{Status: "ok", Latency: int64Ptr(11)},
	}
}

func renderedPlugin() *unifi {
	p := newPlugin()
	p.snap = drawnSnapshot()
	p.wanEnabled = true
	return p
}

func statusRequest(lang string) *plugin.Request {
	return &plugin.Request{Version: plugin.Version, Language: lang}
}

func statusWidget(width, height int) plugin.WidgetRequest {
	return plugin.WidgetRequest{
		Widget: "status", Layout: plugin.Layout{Cell: plugin.CellSize{Width: width, Height: height}, PaddingPx: 8, RulePx: 1, BodyPx: 27.78},
	}
}

// renderStatus draws the status widget and returns the encoded PNG.
func renderStatus(t *testing.T, p *unifi, req *plugin.Request, w plugin.WidgetRequest, levels int) []byte {
	t.Helper()
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, levels)
	if err := p.Render(req, w, img); err != nil {
		t.Fatalf("render %dx%d: %v", w.Layout.Cell.Width, w.Layout.Cell.Height, err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return buf.Bytes()
}

func TestRenderKeepsRequestedSize(t *testing.T) {
	p := renderedPlugin()
	req := statusRequest("de")
	for _, c := range []struct {
		name          string
		width, height int
	}{
		{"2x2", 260, 116},
		{"3x2", 390, 116},
		{"6x1", 784, 58},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := statusWidget(c.width, c.height)
			data := renderStatus(t, p, req, w, 4)
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got := img.Bounds().Dx(); got != c.width {
				t.Errorf("width = %d, want %d", got, c.width)
			}
			if got := img.Bounds().Dy(); got != c.height {
				t.Errorf("height = %d, want %d", got, c.height)
			}
		})
	}
}

func TestRenderLevelsDiffer(t *testing.T) {
	p := renderedPlugin()
	req := statusRequest("de")
	w := statusWidget(390, 116)
	one := renderStatus(t, p, req, w, 2)
	four := renderStatus(t, p, req, w, 4)
	if bytes.Equal(one, four) {
		t.Error("one-bit and four-level images are identical")
	}
}

func TestRenderDefaultFocusClients(t *testing.T) {
	p := renderedPlugin()
	req := statusRequest("de")
	def := statusWidget(390, 116)
	clients := def
	clients.Args = map[string]any{"focus": "clients"}
	if !bytes.Equal(renderStatus(t, p, req, def, 4), renderStatus(t, p, req, clients, 4)) {
		t.Error("the default focus is not clients")
	}
}

func TestRenderFocusChangesValue(t *testing.T) {
	p := renderedPlugin()
	req := statusRequest("de")
	devices := statusWidget(390, 116)
	devices.Args = map[string]any{"focus": "devices"}
	clients := devices
	clients.Args = map[string]any{"focus": "clients"}
	if bytes.Equal(renderStatus(t, p, req, devices, 4), renderStatus(t, p, req, clients, 4)) {
		t.Error("focus devices and focus clients draw the same image")
	}
}

// TestRenderMinimumCell draws the declared 120 x 60 minimum at 100 % and the
// doubled 240 x 120 at 200 %. The drawing minimums follow the body text, so
// both sizes draw.
func TestRenderMinimumCell(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
		body          float64
		padding       int
	}{
		{"100 %", 120, 60, 16, 5},
		{"200 %", 240, 120, 32, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := renderedPlugin()
			w := statusWidget(tc.width, tc.height)
			w.Layout.BodyPx = tc.body
			w.Layout.PaddingPx = tc.padding
			img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
			if err := p.Render(statusRequest("de"), w, img); err != nil {
				t.Errorf("%dx%d: %v, want a drawing", tc.width, tc.height, err)
			}
		})
	}
}

// TestMinimumsFollowTheBody keeps the former pixels at a body of 16 px and
// doubles every minimum at 200 %, so a proportional cell takes the same
// branch at both scales.
func TestMinimumsFollowTheBody(t *testing.T) {
	base := design.NewScale(16, 0)
	doubled := design.NewScale(32, 0)
	for _, tc := range []struct {
		name          string
		base, doubled float64
		want, want2x  float64
	}{
		{"cell width", minCellWidth(base), minCellWidth(doubled), 80, 160},
		{"stacked height", minStackHeight(base), minStackHeight(doubled), 32, 64},
		{"row height", minRowHeight(base), minRowHeight(doubled), 24, 48},
		{"value width", minValueWidth(base), minValueWidth(doubled), 12, 24},
	} {
		if tc.base != tc.want {
			t.Errorf("%s at 100 %%: %v px, want %v", tc.name, tc.base, tc.want)
		}
		if tc.doubled != tc.want2x {
			t.Errorf("%s at 200 %%: %v px, want %v", tc.name, tc.doubled, tc.want2x)
		}
	}
	// render.MinSize stays the readability floor of the value column.
	if got := minValueWidth(design.NewScale(render.MinSize, 0)); got != 2*render.MinSize {
		t.Errorf("value width floor = %v, want %v", got, 2*render.MinSize)
	}
}

// TestRenderScalesWithTheBody draws the shapes of an 800 x 480 page at 100 %
// and of a 1600 x 960 page at 200 %. Cell, body text and padding scale
// together, so every shape takes the same branch and shows the same parts.
// TestRenderMinimumBoundaries pins the gates themselves.
func TestRenderScalesWithTheBody(t *testing.T) {
	for _, tc := range []struct {
		name          string
		widget        string
		width, height int
		row           bool
	}{
		{"status/2x2", "status", 266, 114, false},
		{"status/3x2", "status", 400, 114, false},
		{"status/6x1", "status", 800, 57, true},
		{"wan/2x2", "wan", 266, 114, false},
		{"wan/3x2", "wan", 400, 114, false},
		{"wan/6x1", "wan", 800, 57, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			small, smallInner := renderScaled(t, tc.widget, tc.width, tc.height, 16, 4)
			large, largeInner := renderScaled(t, tc.widget, 2*tc.width, 2*tc.height, 32, 9)
			if got, want := wideRow(largeInner), wideRow(smallInner); got != want {
				t.Fatalf("row branch: 100 %% = %v, 200 %% = %v", want, got)
			}
			if got := wideRow(smallInner); got != tc.row {
				t.Fatalf("row branch = %v, want %v", got, tc.row)
			}
			smallBands, largeBands := inkBands(small, smallInner, tc.row), inkBands(large, largeInner, tc.row)
			if !slices.Equal(smallBands, largeBands) {
				t.Errorf("ink bands: 100 %% = %v, 200 %% = %v", smallBands, largeBands)
			}
			if !smallBands[0] || !smallBands[2] {
				t.Errorf("ink bands = %v, want the outer bands to hold the label and the detail", smallBands)
			}
		})
	}
}

// TestRenderMinimumBoundaries draws cells at the minimum gates of the widget
// path. The inner cell after the padding decides: 60 x 40 at a body of 16 px
// and 120 x 80 at a body of 32 px are too narrow. The old fixed 80 and 32 px
// gates would draw the 120 x 80 cell. The positive cells sit exactly on a
// gate, so the comparison stays inclusive.
func TestRenderMinimumBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name          string
		widget        string
		branch        string // narrow, stacked or row
		width, height int
		body          float64
		padding       int
		tooSmall      bool
	}{
		// The width gate is 5 x body: 80 px at 100 % and 160 px at 200 %.
		{"status/narrow below 100 %", "status", "narrow", 68, 48, 16, 4, true},
		{"wan/narrow below 100 %", "wan", "narrow", 68, 48, 16, 4, true},
		{"status/narrow below 200 %", "status", "narrow", 136, 96, 32, 8, true},
		{"wan/narrow below 200 %", "wan", "narrow", 136, 96, 32, 8, true},
		// The inner cell is exactly 80 x 60, so the cell is 88 x 68 after the
		// padding. A cell of 80 x 60 keeps only 72 x 52 inside the padding and
		// stays below the width gate.
		{"status/narrow at 100 %", "status", "narrow", 88, 68, 16, 4, false},
		{"wan/narrow at 100 %", "wan", "narrow", 88, 68, 16, 4, false},
		{"status/narrow at 200 %", "status", "narrow", 176, 136, 32, 8, false},
		{"wan/narrow at 200 %", "wan", "narrow", 176, 136, 32, 8, false},
		// The stacked gate is 2 x body: 32 px at 100 % and 64 px at 200 %.
		{"status/stacked below 100 %", "status", "stacked", 88, 39, 16, 4, true},
		{"status/stacked at 100 %", "status", "stacked", 88, 40, 16, 4, false},
		{"status/stacked below 200 %", "status", "stacked", 176, 78, 32, 8, true},
		{"status/stacked at 200 %", "status", "stacked", 176, 80, 32, 8, false},
		// The wan hero shares the row minimum of 1.5 x body: 24 px at
		// 100 % and 48 px at 200 %.
		{"wan/hero below 100 %", "wan", "stacked", 88, 31, 16, 4, true},
		{"wan/hero at 100 %", "wan", "stacked", 88, 32, 16, 4, false},
		{"wan/hero below 200 %", "wan", "stacked", 176, 62, 32, 8, true},
		{"wan/hero at 200 %", "wan", "stacked", 176, 64, 32, 8, false},
		// The row gate is 1.5 x body: 24 px at 100 % and 48 px at 200 %.
		{"status/row below 100 %", "status", "row", 400, 31, 16, 4, true},
		{"wan/row below 100 %", "wan", "row", 400, 31, 16, 4, true},
		{"status/row at 100 %", "status", "row", 400, 32, 16, 4, false},
		{"wan/row at 100 %", "wan", "row", 400, 32, 16, 4, false},
		{"status/row below 200 %", "status", "row", 800, 62, 32, 8, true},
		{"wan/row below 200 %", "wan", "row", 800, 62, 32, 8, true},
		{"status/row at 200 %", "status", "row", 800, 64, 32, 8, false},
		{"wan/row at 200 %", "wan", "row", 800, 64, 32, 8, false},
		// The value column gate is 0.75 x body: 12 px at 100 % and 24 px at
		// 200 %. The provider name fills the status column of a narrow row,
		// and the wide padding leaves no room between the label and the
		// status. The old fixed 12 px gate would draw the 200 % cell.
		{"wan/value below 100 %", "wan", "row", 165, 44, 16, 10, true},
		{"wan/value below 200 %", "wan", "row", 314, 72, 32, 12, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := plugin.WidgetRequest{
				Widget: tc.widget,
				Layout: plugin.Layout{
					Cell:      plugin.CellSize{Width: tc.width, Height: tc.height},
					BodyPx:    tc.body,
					PaddingPx: tc.padding,
					RulePx:    1,
				},
			}
			inner := image.Rect(0, 0, tc.width, tc.height).Inset(tc.padding)
			if got, want := wideRow(inner), tc.branch == "row"; got != want {
				t.Fatalf("inner %v takes the row branch = %v, want %v", inner, got, want)
			}
			img := render.NewCanvas(tc.width, tc.height, 4)
			err := renderedPlugin().Render(statusRequest("de"), w, img)
			if got := errors.Is(err, plugin.ErrTooSmall); got != tc.tooSmall {
				t.Fatalf("inner %v: ErrTooSmall = %v, want %v (error %v)", inner, got, tc.tooSmall, err)
			}
			if !tc.tooSmall && !hasInk(img, img.Rect) {
				t.Errorf("inner %v: nothing drawn", inner)
			}
		})
	}
}

// renderScaled draws one widget with the layout of a scaled page and returns
// the image and its inner rectangle after the padding.
func renderScaled(t *testing.T, widget string, width, height int, body float64, padding int) (*image.Paletted, image.Rectangle) {
	t.Helper()
	w := plugin.WidgetRequest{
		Widget: widget,
		Layout: plugin.Layout{
			Cell:      plugin.CellSize{Width: width, Height: height},
			BodyPx:    body,
			PaddingPx: padding,
			RulePx:    1,
		},
	}
	img := render.NewCanvas(width, height, 4)
	if err := renderedPlugin().Render(statusRequest("de"), w, img); err != nil {
		t.Fatalf("%s at %dx%d, body %v: %v", widget, width, height, body, err)
	}
	return img, image.Rect(0, 0, width, height).Inset(padding)
}

// inkBands splits the inner cell into three bands along the layout's flow:
// three rows for the stacked shape and three columns for the row shape. It
// reports which bands hold a non-white pixel.
func inkBands(img *image.Paletted, b image.Rectangle, row bool) []bool {
	bands := make([]bool, 3)
	for i := range bands {
		r := image.Rect(b.Min.X, b.Min.Y+i*b.Dy()/3, b.Max.X, b.Min.Y+(i+1)*b.Dy()/3)
		if row {
			r = image.Rect(b.Min.X+i*b.Dx()/3, b.Min.Y, b.Min.X+(i+1)*b.Dx()/3, b.Max.Y)
		}
		bands[i] = hasInk(img, r)
	}
	return bands
}

// hasInk reports whether a region holds a non-white pixel.
func hasInk(img *image.Paletted, r image.Rectangle) bool {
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

func TestRenderDetailDropsStatusLine(t *testing.T) {
	p := renderedPlugin()
	req := statusRequest("de")
	with := statusWidget(390, 116)
	without := with
	without.Args = map[string]any{"detail": false}
	if bytes.Equal(renderStatus(t, p, req, with, 4), renderStatus(t, p, req, without, 4)) {
		t.Error("detail false draws the status line")
	}
}

func TestRenderLanguage(t *testing.T) {
	p := renderedPlugin()
	w := statusWidget(390, 116)
	de := renderStatus(t, p, statusRequest("de"), w, 4)
	en := renderStatus(t, p, statusRequest("en"), w, 4)
	if bytes.Equal(de, en) {
		t.Error("German and English draw the same image")
	}
}

func TestRenderWithoutData(t *testing.T) {
	p := newPlugin()
	w := statusWidget(390, 116)
	renderStatus(t, p, statusRequest("de"), w, 4)
}

func TestRenderTooSmall(t *testing.T) {
	p := renderedPlugin()
	w := plugin.WidgetRequest{Widget: "status", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 60, Height: 40}}}
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	if err := p.Render(statusRequest("de"), w, img); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("60x40: err = %v, want ErrTooSmall", err)
	}
}

func TestRenderUnknownWidget(t *testing.T) {
	p := renderedPlugin()
	w := statusWidget(390, 116)
	w.Widget = "nope"
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	if err := p.Render(statusRequest("de"), w, img); !errors.Is(err, plugin.ErrUnknownWidget) {
		t.Errorf("unknown widget: err = %v, want ErrUnknownWidget", err)
	}
}

func wanWidget(width, height int) plugin.WidgetRequest {
	return plugin.WidgetRequest{
		Widget: "wan", Layout: plugin.Layout{Cell: plugin.CellSize{Width: width, Height: height}, PaddingPx: 8, RulePx: 1, BodyPx: 27.78},
	}
}

func TestRenderWANKeepsRequestedSize(t *testing.T) {
	for _, size := range [][2]int{{266, 120}, {400, 120}, {800, 60}} {
		p := renderedPlugin()
		w := wanWidget(size[0], size[1])
		img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
		if err := p.Render(statusRequest("de"), w, img); err != nil {
			t.Errorf("%dx%d: %v", size[0], size[1], err)
		}
	}
}

func TestRenderWANDownDiffers(t *testing.T) {
	p := renderedPlugin()
	w := wanWidget(400, 120)
	ok := renderStatus(t, p, statusRequest("de"), w, 4)

	p.snap.www.Status = "error"
	p.snap.www.Latency = nil
	down := renderStatus(t, p, statusRequest("de"), w, 4)
	if bytes.Equal(ok, down) {
		t.Error("a down connection draws the healthy image")
	}
}

func TestRenderWANTrafficAndIP(t *testing.T) {
	p := renderedPlugin()
	p.snap.wan.TxBytesR = 4961
	p.snap.wan.RxBytesR = 1520000
	p.snap.wan.WANIP = "203.0.113.9"
	w := wanWidget(400, 120)
	plain := renderStatus(t, p, statusRequest("de"), w, 4)

	w.Args = map[string]any{"traffic": true}
	traffic := renderStatus(t, p, statusRequest("de"), w, 4)
	if bytes.Equal(plain, traffic) {
		t.Error("traffic true draws the same image")
	}

	w.Args = map[string]any{"ip": true}
	ip := renderStatus(t, p, statusRequest("de"), w, 4)
	if bytes.Equal(plain, ip) {
		t.Error("ip true draws the same image")
	}
}

func TestRenderWANNeedsTheConfig(t *testing.T) {
	p := renderedPlugin()
	p.wanEnabled = false
	w := wanWidget(400, 120)
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	err := p.Render(statusRequest("de"), w, img)
	if err == nil || !strings.Contains(err.Error(), "wan: true") {
		t.Errorf("err = %v, want a hint about wan: true", err)
	}
}

func TestRenderWANWithoutData(t *testing.T) {
	p := newPlugin()
	p.wanEnabled = true
	w := wanWidget(400, 120)
	renderStatus(t, p, statusRequest("de"), w, 4)
}

func TestRenderWANTooSmall(t *testing.T) {
	p := renderedPlugin()
	w := wanWidget(60, 40)
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	if err := p.Render(statusRequest("de"), w, img); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("60x40: err = %v, want ErrTooSmall", err)
	}
}

func TestRenderWANTwoDetailsDropTheProvider(t *testing.T) {
	p := renderedPlugin()
	last, down, up := int64(1795810000), 250.5, 50.2
	p.snap.www.SpeedtestLastRun, p.snap.www.XputDown, p.snap.www.XputUp = &last, &down, &up
	w := wanWidget(400, 120)
	w.Args = map[string]any{"traffic": true}
	withName := renderStatus(t, p, statusRequest("de"), w, 4)
	p.snap.wan.ISPName = ""
	if withoutName := renderStatus(t, p, statusRequest("de"), w, 4); !bytes.Equal(withName, withoutName) {
		t.Error("two detail lines still draw the provider name")
	}

	// One detail line keeps the provider.
	p.snap.wan.ISPName = "Deutsche Telekom AG"
	w.Args = nil
	telekom := renderStatus(t, p, statusRequest("de"), w, 4)
	p.snap.wan.ISPName = "Vodafone"
	if vodafone := renderStatus(t, p, statusRequest("de"), w, 4); bytes.Equal(telekom, vodafone) {
		t.Error("one detail line does not draw the provider name")
	}
}

func TestRenderWANSpeed(t *testing.T) {
	p := renderedPlugin()
	w := wanWidget(400, 120)
	plain := renderStatus(t, p, statusRequest("de"), w, 4)

	last, down, up := int64(1795810000), 250.5, 50.2
	p.snap.www.SpeedtestLastRun, p.snap.www.XputDown, p.snap.www.XputUp = &last, &down, &up
	speed := renderStatus(t, p, statusRequest("de"), w, 4)
	if bytes.Equal(plain, speed) {
		t.Error("a speedtest result does not change the image")
	}

	w.Args = map[string]any{"speed": false}
	without := renderStatus(t, p, statusRequest("de"), w, 4)
	if !bytes.Equal(plain, without) {
		t.Error("speed false draws the speed line")
	}
}
