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

// The progress ring is a graphic with a fixed 130 x 90 pixel minimum, not a
// share of the body text. The Sticky's 3.28 text scale therefore does not
// reject a 533 x 200 cell (ADR 0208).
func TestProgressRingDrawsAtTheFixedMinimum(t *testing.T) {
	p := newPlugin()
	progress, remaining := 100.0, int64(0)
	p.snap = snapshot{loaded: true, status: statusResponse{
		Printer: printerState{State: "PRINTING"},
		Job:     &jobStatus{Progress: &progress, TimeRemaining: &remaining},
	}}
	req := &plugin.Request{Version: plugin.Version, Language: "de", Now: time.Now()}
	for _, tc := range []struct {
		name          string
		body          float64
		padding, rule int
		width, height int
	}{
		{"100 % at the ring minimum", 16, 6, 1, 130 + 2*6, 90 + 2*6},
		{"200 % at the fixed minimum", 32, 12, 2, 130 + 2*12, 90 + 2*12},
		{"Sticky at 3.28", 16 * 3.28, 15, 2, 533, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img, err := renderScaled(p, req, "progress", tc.width, tc.height, tc.body, tc.padding, tc.rule)
			if err != nil {
				t.Fatalf("%dx%d: %v", tc.width, tc.height, err)
			}
			if !hasInk(img) {
				t.Error("the cell stayed empty")
			}
		})
	}
}

// One pixel below the fixed ring minimum still rejects the cell, also at the
// Sticky's text scale.
func TestProgressBelowTheRingMinimum(t *testing.T) {
	p := newPlugin()
	progress, remaining := 100.0, int64(0)
	p.snap = snapshot{loaded: true, status: statusResponse{
		Printer: printerState{State: "PRINTING"},
		Job:     &jobStatus{Progress: &progress, TimeRemaining: &remaining},
	}}
	req := &plugin.Request{Version: plugin.Version, Language: "de", Now: time.Now()}
	for _, tc := range []struct {
		name          string
		body          float64
		padding, rule int
		width, height int
	}{
		{"100 % too narrow", 16, 6, 1, 129 + 2*6, 90 + 2*6},
		{"100 % too short", 16, 6, 1, 130 + 2*6, 89 + 2*6},
		{"Sticky too narrow", 16 * 3.28, 15, 2, 129 + 2*15, 90 + 2*15},
		{"Sticky too short", 16 * 3.28, 15, 2, 130 + 2*15, 89 + 2*15},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := renderScaled(p, req, "progress", tc.width, tc.height, tc.body, tc.padding, tc.rule); !errors.Is(err, plugin.ErrTooSmall) {
				t.Errorf("%dx%d: err = %v, want ErrTooSmall", tc.width, tc.height, err)
			}
		})
	}
}

// The side text block never leaves the inner rect. A short cell drops the file
// name first, then the remaining time, instead of clipping a line.
func TestProgressTextStaysInsideTheCell(t *testing.T) {
	p := newPlugin()
	progress, remaining := 42.0, int64(4980)
	p.snap = snapshot{loaded: true, status: statusResponse{
		Printer: printerState{State: "PRINTING"},
		Job:     &jobStatus{Progress: &progress, TimeRemaining: &remaining},
	}}
	p.snap.job.File = &struct {
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
	}{DisplayName: "Benchy_0.2mm_PLA_MK4S_1h23m.gcode"}
	req := &plugin.Request{Version: plugin.Version, Language: "de", Now: time.Now()}
	for _, tc := range []struct {
		name   string
		height int
	}{
		{"short cell", 120},
		{"dropped remaining time", 140},
		{"two lines", 150},
		{"all three lines", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img, err := renderScaled(p, req, "progress", 533, tc.height, 16*3.28, 15, 2)
			if tc.height == 120 && err != nil {
				t.Fatalf("%dx%d: err = %v, want the status line to draw", 533, tc.height, err)
			}
			if err != nil {
				if !errors.Is(err, plugin.ErrTooSmall) {
					t.Fatalf("%dx%d: err = %v, want nil or ErrTooSmall", 533, tc.height, err)
				}
				return
			}
			if !hasInk(img) {
				t.Fatal("the cell stayed empty")
			}
			inner := image.Rect(15, 15, 533-15, tc.height-15)
			if bounds := inkBounds(img); !bounds.In(inner) {
				t.Errorf("ink at %v leaves the inner rect %v", bounds, inner)
			}
			if tc.height == 120 {
				// The status line is the one line a 120 px cell keeps.
				size := min(inner.Dy(), inner.Dx()*3/5)
				x := inner.Min.X + size + int(float64(size)*0.12)
				if !rectHasInk(img, image.Rect(x, inner.Min.Y, inner.Max.X, inner.Min.Y+inner.Dy()/2)) {
					t.Error("the 120 px cell dropped the status line")
				}
			}
			if tc.height == 200 {
				// The file name is the third line; the two lines before it end
				// above this band.
				size := min(inner.Dy(), inner.Dx()*3/5)
				x := inner.Min.X + size + int(float64(size)*0.12)
				if !rectHasInk(img, image.Rect(x, inner.Max.Y-25, inner.Max.X, inner.Max.Y)) {
					t.Error("the 200 px cell dropped the file name")
				}
			}
		})
	}
}

// inkBounds returns the rectangle that holds the non-white pixels.
func inkBounds(img *image.Paletted) image.Rectangle {
	white := uint8(len(img.Palette) - 1)
	bounds := image.Rectangle{}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return bounds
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

// A page at 200 % has twice the pixels and twice the body text. Every widget
// must choose the same branch and show the same parts as at 100 %, so a cell
// doubled at 200 % keeps its proportions (ADR 0208). The progress ring is a
// graphic with a fixed pixel minimum, so its text parts keep the parity while a
// 200 % cell may draw where its 100 % logical cell is below the ring.
func TestRenderScaleParity(t *testing.T) {
	srv, _ := newPrinterServer(t)
	p := reloaded(t, srv.URL)
	p.snap = p.cur
	req := &plugin.Request{Version: plugin.Version, Language: "de", Now: time.Now()}
	for _, widget := range []string{"printer", "progress", "temperatures"} {
		t.Run(widget, func(t *testing.T) {
			for cols := 1; cols <= 6; cols++ {
				for rows := 1; rows <= 8; rows++ {
					w, h := 800*cols/6, 480*rows/8
					small, smallErr := renderScaled(p, req, widget, w, h, 16, 6, 1)
					large, largeErr := renderScaled(p, req, widget, 2*w, 2*h, 32, 12, 2)
					if widget == "progress" {
						// Doubling a cell never loses the ring. Where the
						// 100 % cell is below the fixed minimum, only the
						// 200 % cell draws and has no counterpart.
						if smallErr == nil && largeErr != nil {
							t.Errorf("%dx%d: 100 %% drew, 200 %% = %v", w, h, largeErr)
							continue
						}
						if smallErr != nil || largeErr != nil {
							continue
						}
					} else {
						if (smallErr == nil) != (largeErr == nil) {
							t.Errorf("%dx%d: 100 %% = %v, 200 %% = %v", w, h, smallErr, largeErr)
							continue
						}
						if smallErr != nil {
							continue
						}
					}
					if !hasInk(small) || !hasInk(large) {
						t.Errorf("%dx%d: one scale stayed empty", w, h)
						continue
					}
					if !equalBands(inkBands(small, 3), inkBands(large, 3)) {
						t.Errorf("%dx%d: the visible parts differ at 200 %%", w, h)
					}
				}
			}
		})
	}
}

// renderScaled draws one widget in a cell of w x h with the body text and the
// inner margin of that scale.
func renderScaled(p *prusalink, req *plugin.Request, widget string, w, h int, body float64, padding, rule int) (*image.Paletted, error) {
	layout := plugin.Layout{
		Cell:      plugin.CellSize{Width: w, Height: h},
		BodyPx:    body,
		PaddingPx: padding,
		RulePx:    rule,
	}
	img := render.NewCanvas(w, h, 4)
	err := p.Render(req, plugin.WidgetRequest{Widget: widget, Layout: layout}, img)
	return img, err
}

// inkBands splits the cell into n x n bands and marks the bands with ink. Two
// scales with the same visible parts produce the same bands.
func inkBands(img *image.Paletted, n int) []bool {
	bands := make([]bool, n*n)
	white := uint8(len(img.Palette) - 1)
	for y := 0; y < img.Rect.Dy(); y++ {
		for x := 0; x < img.Rect.Dx(); x++ {
			if img.ColorIndexAt(img.Rect.Min.X+x, img.Rect.Min.Y+y) != white {
				bands[(y*n/img.Rect.Dy())*n+x*n/img.Rect.Dx()] = true
			}
		}
	}
	return bands
}

func equalBands(a, b []bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The printer and temperatures card minimums follow the body text, so the same
// logical cell keeps its branch at 100 % and 200 % (ADR 0208). One pixel below
// the minimum still rejects the cell at both scales. The progress ring is a
// graphic with a fixed pixel minimum and has its own test.
func TestCardMinimumsFollowTheBodyScale(t *testing.T) {
	srv, _ := newPrinterServer(t)
	p := reloaded(t, srv.URL)
	p.snap = p.cur
	req := &plugin.Request{Version: plugin.Version, Language: "de", Now: time.Now()}
	for _, tc := range []struct {
		widget   string
		w16, h16 int
		w32, h32 int
	}{
		{"printer", 150, 51, 300, 102},
		{"temperatures", 140, 41, 280, 83},
	} {
		for _, scale := range []struct {
			name    string
			body    float64
			padding int
			w, h    int
		}{
			{"100 %", 16, 6, tc.w16, tc.h16},
			{"200 %", 32, 12, tc.w32, tc.h32},
		} {
			t.Run(tc.widget+" "+scale.name, func(t *testing.T) {
				rule := int(scale.body / 16)
				cellW, cellH := scale.w+2*scale.padding, scale.h+2*scale.padding
				img, err := renderScaled(p, req, tc.widget, cellW, cellH, scale.body, scale.padding, rule)
				if err != nil {
					t.Fatalf("the minimum cell did not draw: %v", err)
				}
				if !hasInk(img) {
					t.Error("the minimum cell stayed empty")
				}
				for _, below := range []struct {
					name string
					w, h int
				}{
					{"width", scale.w - 1, scale.h},
					{"height", scale.w, scale.h - 1},
				} {
					cellW, cellH := below.w+2*scale.padding, below.h+2*scale.padding
					if _, err := renderScaled(p, req, tc.widget, cellW, cellH, scale.body, scale.padding, rule); !errors.Is(err, plugin.ErrTooSmall) {
						t.Errorf("one pixel below the %s minimum: err = %v, want ErrTooSmall", below.name, err)
					}
				}
			})
		}
	}
}

// The offline notice needs the same share of the body text as the cards.
func TestOfflineNoticeWidthFollowsTheBodyScale(t *testing.T) {
	p := configured(t, "http://printer.invalid")
	p.snap = snapshot{loaded: true, failures: 2}
	req := &plugin.Request{Version: plugin.Version, Language: "de", Now: time.Now()}
	for _, tc := range []struct {
		name    string
		body    float64
		padding int
		cellH   int
		w       int
	}{
		{"100 %", 16, 6, 160, 40},
		{"200 %", 32, 12, 320, 80},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rule := int(tc.body / 16)
			img, err := renderScaled(p, req, "printer", tc.w+2*tc.padding, tc.cellH, tc.body, tc.padding, rule)
			if err != nil {
				t.Fatalf("the minimum cell did not draw: %v", err)
			}
			if !hasInk(img) {
				t.Error("the minimum cell stayed empty")
			}
			if _, err := renderScaled(p, req, "printer", tc.w-1+2*tc.padding, tc.cellH, tc.body, tc.padding, rule); !errors.Is(err, plugin.ErrTooSmall) {
				t.Errorf("one pixel below the minimum: err = %v, want ErrTooSmall", err)
			}
		})
	}
}

// The temperature row needs 2.5 times the body text, so it draws at 40 px and
// at 80 px, and stays empty one pixel below each.
func TestTemperatureRowWidthFollowsTheBodyScale(t *testing.T) {
	for _, tc := range []struct {
		name  string
		body  float64
		draws int
		stays int
	}{
		{"100 %", 16, 40, 39},
		{"200 %", 32, 80, 79},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cur, target := 215.0, 215.0
			for _, c := range []struct {
				name  string
				width int
				want  bool
			}{
				{"at the minimum", tc.draws, true},
				{"below the minimum", tc.stays, false},
			} {
				height := int(3 * tc.body)
				img := render.NewCanvas(c.width, height, 4)
				tempRow(img, img.Rect, design.NewScale(tc.body, height), render.Black, "Düse", &cur, &target)
				if got := hasInk(img); got != c.want {
					t.Errorf("%s: width %d has ink = %v, want %v", c.name, c.width, got, c.want)
				}
			}
		})
	}
}

// The bar and the gauge keep their two- and four-pixel floors relative to the
// body text: 2 and 4 px at 100 %, 4 and 8 px at 200 %.
func TestBarAndGaugeMinimumsFollowTheBodyScale(t *testing.T) {
	for _, tc := range []struct {
		name string
		body float64
		rule int
	}{
		{"100 %", 16, 1},
		{"200 %", 32, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			drew := func(draw func(*image.Paletted)) bool {
				img := render.NewCanvas(100, 100, 4)
				draw(img)
				return hasInk(img)
			}
			barMin := sharePx(tc.body, barMinShare)
			if drew(func(img *image.Paletted) {
				drawBar(img, image.Rect(0, 0, barMin, 20), 0.5, tc.rule, tc.body)
			}) {
				t.Errorf("a bar of %d px drew", barMin)
			}
			if !drew(func(img *image.Paletted) {
				drawBar(img, image.Rect(0, 0, barMin+1, 20), 0.5, tc.rule, tc.body)
			}) {
				t.Errorf("a bar above %d px stayed empty", barMin)
			}
			if drew(func(img *image.Paletted) {
				drawBar(img, image.Rect(0, 0, 100, barMin), 0.5, tc.rule, tc.body)
			}) {
				t.Errorf("a bar %d px high drew", barMin)
			}
			if !drew(func(img *image.Paletted) {
				drawBar(img, image.Rect(0, 0, 100, barMin+1), 0.5, tc.rule, tc.body)
			}) {
				t.Errorf("a bar above %d px high stayed empty", barMin)
			}

			gaugeW := sharePx(tc.body, gaugeMinWidthShare)
			gaugeH := sharePx(tc.body, gaugeMinHeightShare)
			if drew(func(img *image.Paletted) {
				drawGauge(img, image.Rect(0, 0, gaugeW, 20), 150, 200, 300, tc.rule, tc.body)
			}) {
				t.Errorf("a gauge of %d px width drew", gaugeW)
			}
			if !drew(func(img *image.Paletted) {
				drawGauge(img, image.Rect(0, 0, gaugeW+1, 20), 150, 200, 300, tc.rule, tc.body)
			}) {
				t.Errorf("a gauge above %d px width stayed empty", gaugeW)
			}
			if drew(func(img *image.Paletted) {
				drawGauge(img, image.Rect(0, 0, 100, gaugeH), 150, 200, 300, tc.rule, tc.body)
			}) {
				t.Errorf("a gauge %d px high drew", gaugeH)
			}
			if !drew(func(img *image.Paletted) {
				drawGauge(img, image.Rect(0, 0, 100, gaugeH+1), 150, 200, 300, tc.rule, tc.body)
			}) {
				t.Errorf("a gauge above %d px high stayed empty", gaugeH)
			}
		})
	}
}

// The progress text needs 50 px beside the ring at 100 % and 100 px at 200 %.
// Both scales draw the text in the wide cell and drop it in the narrow cell.
func TestProgressTextWidthFollowsTheBodyScale(t *testing.T) {
	srv, _ := newPrinterServer(t)
	p := reloaded(t, srv.URL)
	p.snap = p.cur
	req := &plugin.Request{Version: plugin.Version, Language: "de", Now: time.Now()}
	for _, tc := range []struct {
		name    string
		body    float64
		padding int
		innerH  int
		wide    int
		narrow  int
	}{
		{"100 %", 16, 6, 100, 160, 140},
		{"200 %", 32, 12, 200, 320, 280},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, c := range []struct {
				name   string
				innerW int
				text   bool
			}{
				{"text beside the ring", tc.wide, true},
				{"no room for text", tc.narrow, false},
			} {
				w, h := c.innerW+2*tc.padding, tc.innerH+2*tc.padding
				img, err := renderScaled(p, req, "progress", w, h, tc.body, tc.padding, int(tc.body/16))
				if err != nil {
					t.Fatalf("%s: %v", c.name, err)
				}
				size := min(tc.innerH, c.innerW*3/5)
				top := tc.padding + (tc.innerH-size)/2
				if !rectHasInk(img, image.Rect(tc.padding, top, tc.padding+size, top+size)) {
					t.Errorf("%s: the ring stayed empty", c.name)
				}
				x := tc.padding + size + int(float64(size)*0.12)
				if got := rectHasInk(img, image.Rect(x, tc.padding, w-tc.padding, h-tc.padding)); got != c.text {
					t.Errorf("%s: text ink = %v, want %v", c.name, got, c.text)
				}
			}
		})
	}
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

// The temperatures of a card three columns wide keep a gap between every label
// and its value at the example view distances; the value never shrinks below
// Detail for the label. A migrated e1001 has a body of 39 px, so the card needs
// more width than the two columns of the example page.
func TestTemperaturesKeepTheLabelGap(t *testing.T) {
	srv, _ := newPrinterServer(t)
	p := reloaded(t, srv.URL)
	p.snap = p.cur
	req := &plugin.Request{Version: plugin.Version, Language: "de", Now: time.Now()}
	for _, d := range prusalinkDisplays {
		t.Run(d.name, func(t *testing.T) {
			layout := d.layout()
			req.Page = plugin.PageInfo{Width: d.width, Height: d.height}
			w, h := d.pageCell(3, 4)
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
