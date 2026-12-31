package main

import (
	"fmt"
	"image"
	"image/color"
	"math"

	qrcode "rsc.io/qr"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

const (
	// quietModules is the standard quiet zone around the symbol, in modules.
	quietModules = 4
	// minModulePx keeps the modules crisp and readable on e-paper. A cell
	// that cannot reach it reports ErrTooSmall.
	minModulePx = 2
)

// drawQR draws the code with an optional caption and reports whether every
// requested part was drawn at full length. The label is dropped or shortened
// before the code falls below the minimum module size.
func drawQR(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) (bool, error) {
	c, err := argsFor(w)
	if err != nil {
		return false, err
	}
	code, err := qrcode.Encode(c.text, c.ec)
	if err != nil {
		return false, fmt.Errorf("%s: %w", w.Widget, err)
	}
	inner := img.Rect.Inset(w.Layout.PaddingPx)
	if inner.Empty() {
		return false, plugin.TooSmall(w)
	}
	total := code.Size + 2*quietModules

	label := ""
	labelSize := 0.0
	labelH, gap := 0, 0
	if c.label != "" {
		s := design.NewScale(req.TextPx(w), inner.Dy())
		labelSize = s.Detail
		labelH = int(math.Round(labelSize * 1.18))
		gap = max(int(math.Round(labelSize*0.25)), 2)
		label = render.Ellipsize(c.label, labelSize, false, inner.Dx())
	}

	module := min(inner.Dx(), inner.Dy()) / total
	labelOn := false
	complete := true
	if label != "" {
		withH := inner.Dy() - labelH - gap
		if withH > 0 {
			if m := min(inner.Dx(), withH) / total; m >= minModulePx {
				module = m
				labelOn = true
			}
		}
		if !labelOn {
			complete = false
		}
	}
	if module < minModulePx {
		return false, plugin.TooSmall(w)
	}

	qrPx := total * module
	area := inner
	if labelOn {
		area.Max.Y -= labelH + gap
	}
	x0 := area.Min.X + (area.Dx()-qrPx)/2
	y0 := area.Min.Y + (area.Dy()-qrPx)/2

	// The quiet zone stays white even on a gray palette.
	render.FillColor(img, image.Rect(x0, y0, x0+qrPx, y0+qrPx), color.White)
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if !code.Black(x, y) {
				continue
			}
			px := x0 + (x+quietModules)*module
			py := y0 + (y+quietModules)*module
			render.FillSolid(img, image.Rect(px, py, px+module, py+module))
		}
	}
	if labelOn {
		if render.Measure(c.label, labelSize, false) > inner.Dx() {
			complete = false
		}
		baseline := inner.Max.Y - labelH + int(math.Round(labelSize*0.95))
		render.Text(img, label, inner.Min.X+inner.Dx()/2, baseline,
			render.Style{Size: labelSize}, inner.Dx(), color.Black, render.Center)
	}
	return complete, nil
}
