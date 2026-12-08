package main

import (
	"errors"
	"image"
	"math"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

func TestRenderWidgets(t *testing.T) {
	srv, _ := newPrinterServer(t)
	p := reloaded(t, srv.URL)
	p.snap = p.cur
	req := &plugin.Request{Version: plugin.Version, Language: "de", Now: time.Now()}
	cases := []struct {
		widget string
		width  int
		height int
	}{
		{"printer", 400, 120},
		{"printer", 800, 180},
		{"progress", 266, 120},
		{"progress", 400, 180},
		{"temperatures", 266, 120},
		{"temperatures", 800, 120},
	}
	for _, c := range cases {
		w := plugin.WidgetRequest{Widget: c.widget, Layout: plugin.Layout{Cell: plugin.CellSize{Width: c.width, Height: c.height}, PaddingPx: 6, RulePx: 1, BodyPx: 16}}
		img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
		if err := p.Render(req, w, img); err != nil {
			t.Errorf("%s %dx%d: %v", c.widget, c.width, c.height, err)
			continue
		}
		if !hasInk(img) {
			t.Errorf("%s %dx%d: empty image", c.widget, c.width, c.height)
		}
	}
}

func TestRenderProgressFull(t *testing.T) {
	p := newPlugin()
	progress, remaining := 100.0, int64(0)
	p.snap = snapshot{loaded: true, status: statusResponse{
		Printer: printerState{State: "PRINTING"},
		Job:     &jobStatus{Progress: &progress, TimeRemaining: &remaining},
	}}
	req := &plugin.Request{Version: plugin.Version, Language: "de", Now: time.Now()}
	for _, size := range []image.Point{{266, 120}, {400, 180}} {
		w := plugin.WidgetRequest{Widget: "progress", Layout: plugin.Layout{Cell: plugin.CellSize{Width: size.X, Height: size.Y}, PaddingPx: 6, RulePx: 1, BodyPx: 16}}
		img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
		if err := p.Render(req, w, img); err != nil {
			t.Errorf("progress %dx%d: %v", w.Layout.Cell.Width, w.Layout.Cell.Height, err)
			continue
		}
		if !hasInk(img) {
			t.Errorf("progress %dx%d: empty image", w.Layout.Cell.Width, w.Layout.Cell.Height)
		}
	}
}

func TestRenderIdle(t *testing.T) {
	srv, f := newPrinterServer(t)
	f.mu.Lock()
	f.state, f.noJob = "IDLE", true
	f.mu.Unlock()
	p := reloaded(t, srv.URL)
	p.snap = p.cur
	req := &plugin.Request{Version: plugin.Version, Language: "de", Now: time.Now()}
	for _, name := range []string{"printer", "progress", "temperatures"} {
		w := plugin.WidgetRequest{Widget: name, Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 160}, PaddingPx: 6, RulePx: 1, BodyPx: 16}}
		img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
		if err := p.Render(req, w, img); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRenderMonochrome(t *testing.T) {
	srv, _ := newPrinterServer(t)
	p := reloaded(t, srv.URL)
	p.snap = p.cur
	req := &plugin.Request{Version: plugin.Version, Language: "en", Now: time.Now()}
	for _, name := range []string{"printer", "progress", "temperatures"} {
		w := plugin.WidgetRequest{Widget: name, Layout: plugin.Layout{Cell: plugin.CellSize{Width: 300, Height: 120}, PaddingPx: 4, RulePx: 1, BodyPx: 16}}
		if err := p.Render(req, w, render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 1)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRenderTooSmall(t *testing.T) {
	srv, _ := newPrinterServer(t)
	p := reloaded(t, srv.URL)
	p.snap = p.cur
	req := &plugin.Request{Version: plugin.Version, Now: time.Now()}
	for _, name := range []string{"printer", "progress", "temperatures"} {
		w := plugin.WidgetRequest{Widget: name, Layout: plugin.Layout{Cell: plugin.CellSize{Width: 60, Height: 40}, BodyPx: 16}}
		if err := p.Render(req, w, render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)); !errors.Is(err, plugin.ErrTooSmall) {
			t.Errorf("%s: err = %v, want ErrTooSmall", name, err)
		}
	}
	w := plugin.WidgetRequest{Widget: "unknown", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 160}, BodyPx: 16}}
	if err := p.Render(req, w, render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)); !errors.Is(err, plugin.ErrUnknownWidget) {
		t.Errorf("err = %v, want ErrUnknownWidget", err)
	}
}

func TestRenderOffline(t *testing.T) {
	p := configured(t, "http://printer.invalid")
	p.snap = snapshot{loaded: true, failures: 2}
	req := &plugin.Request{Version: plugin.Version, Language: "de", Now: time.Now()}
	for _, name := range []string{"printer", "progress", "temperatures"} {
		w := plugin.WidgetRequest{Widget: name, Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 160}, PaddingPx: 6, RulePx: 1, BodyPx: 16}}
		img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
		if err := p.Render(req, w, img); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !hasInk(img) {
			t.Errorf("%s: empty image", name)
		}
	}
}

func TestRenderWithoutData(t *testing.T) {
	p := newPlugin()
	for _, name := range []string{"printer", "progress", "temperatures"} {
		w := plugin.WidgetRequest{Widget: name, Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 160}, BodyPx: 16}}
		img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
		if err := p.Render(&plugin.Request{}, w, img); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !hasInk(img) {
			t.Errorf("%s: empty image", name)
		}
	}
}

func hasInk(img *image.Paletted) bool {
	white := uint8(len(img.Palette) - 1)
	for _, px := range img.Pix {
		if px != white {
			return true
		}
	}
	return false
}

// testDisplay is one example display type: its panel, the text scale of its
// view distance and the derived page style (ADR 0202).
type testDisplay struct {
	name          string
	width, height int
	ppi, scale    float64
	levels        int
}

var prusalinkDisplays = []testDisplay{
	{"e1001", 800, 480, 125, 1.41, 4},
	{"e1003", 1872, 1404, 227, 1.59, 16},
}

// layout is the page layout Paperboy derives for the display.
func (d testDisplay) layout() plugin.Layout {
	base := min(16*d.scale*d.ppi/72, 0.12*float64(d.height))
	return plugin.Layout{
		BodyPx:    base,
		PaddingPx: max(int(math.Round(0.28*base)), 2),
		RulePx:    max(int(math.Round(0.04*base)), 1),
	}
}

// pageCell is the pixel rectangle of a widget that spans cols x rows of the
// 6 x 8 reference grid below the status bar.
func (d testDisplay) pageCell(cols, rows int) (int, int) {
	status := int(math.Round(24 * d.ppi / 72))
	return d.width * cols / 6, (d.height - status) * rows / 8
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

// The temperatures of the drucker page keep a gap between every label and its
// value at the example view distances; the value never shrinks below Detail
// for the label.
func TestTemperaturesKeepTheLabelGap(t *testing.T) {
	srv, _ := newPrinterServer(t)
	p := reloaded(t, srv.URL)
	p.snap = p.cur
	req := &plugin.Request{Version: plugin.Version, Language: "de", Now: time.Now()}
	for _, d := range prusalinkDisplays {
		t.Run(d.name, func(t *testing.T) {
			layout := d.layout()
			req.Page = plugin.PageInfo{Width: d.width, Height: d.height}
			w, h := d.pageCell(2, 4)
			layout.Cell = plugin.CellSize{Width: w, Height: h}
			img := render.NewCanvas(w, h, d.levels)
			widget := plugin.WidgetRequest{Widget: "temperatures", Layout: layout}
			if err := p.Render(req, widget, img); err != nil {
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

			innerW, innerH := w-2*layout.PaddingPx, h-2*layout.PaddingPx
			scale := design.NewScale(layout.BodyPx, innerH)
			rowH := innerH / 2
			for _, row := range []struct{ label, value string }{
				{"Düse", "215/215 °C"},
				{"Bett", "60/60 °C"},
			} {
				size := tempValueSize(scale, rowH, row.label, row.value, innerW)
				if size < scale.Detail-0.5 {
					t.Errorf("%s: value size %.2f is below the Detail role %.2f", row.label, size, scale.Detail)
				}
				need := render.Measure(row.label, scale.Detail, false) + tempGap(scale.Detail)
				if room := innerW - render.Measure(row.value, size, true); room < need {
					t.Errorf("%s: label needs %d px, has %d", row.label, need, room)
				}
			}
		})
	}
}
