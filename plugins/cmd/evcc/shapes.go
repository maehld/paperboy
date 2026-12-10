package main

import (
	"image"
	"image/color"
	"math"

	"github.com/maehld/paperboy/sdk/render"
)

// The flow cards, the hub and the links share these drawing helpers. The
// pictograms themselves come from sdk/shopicons (ADR 0213, 0215).

// fillDisc fills a circle.
func fillDisc(img *image.Paletted, cx, cy, r float64, c color.Color) {
	if r <= 0 {
		return
	}
	pts := make([]fpt, 0, 40)
	for i := 0; i < 40; i++ {
		a := 2 * math.Pi * float64(i) / 40
		pts = append(pts, fpt{cx + r*math.Cos(a), cy + r*math.Sin(a)})
	}
	fillPolygon(img, c, pts...)
}

// fillRoundRect fills a rectangle with rounded corners.
func fillRoundRect(img *image.Paletted, r image.Rectangle, rad float64, c color.Color) {
	rad = math.Min(rad, math.Min(float64(r.Dx()), float64(r.Dy()))/2)
	render.FillColor(img, image.Rect(r.Min.X+int(rad), r.Min.Y, r.Max.X-int(rad), r.Max.Y), c)
	render.FillColor(img, image.Rect(r.Min.X, r.Min.Y+int(rad), r.Max.X, r.Max.Y-int(rad)), c)
	fillDisc(img, float64(r.Min.X)+rad, float64(r.Min.Y)+rad, rad, c)
	fillDisc(img, float64(r.Max.X)-rad, float64(r.Min.Y)+rad, rad, c)
	fillDisc(img, float64(r.Min.X)+rad, float64(r.Max.Y)-rad, rad, c)
	fillDisc(img, float64(r.Max.X)-rad, float64(r.Max.Y)-rad, rad, c)
}

// roundFrameInk draws the outline of a rounded rectangle in c. The interior
// stays white, so a dimmed frame keeps the card's white inside.
func roundFrameInk(img *image.Paletted, r image.Rectangle, rad float64, t int, c color.Color) {
	fillRoundRect(img, r, rad, c)
	inner := image.Rect(r.Min.X+t, r.Min.Y+t, r.Max.X-t, r.Max.Y-t)
	fillRoundRect(img, inner, math.Max(rad-float64(t), 0), color.White)
}

// rectAt rounds a float rectangle to pixels.
func rectAt(x, y, w, h float64) image.Rectangle {
	return image.Rect(int(math.Round(x)), int(math.Round(y)), int(math.Round(x+w)), int(math.Round(y+h)))
}
