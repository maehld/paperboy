package design

import (
	"image"
	"image/color"
	"math"

	"github.com/maehld/paperboy/sdk/render"
)

// badgeBox returns the size of a hero badge at the Body role.
func badgeBox(text string, s Scale) (w, h int) {
	if text == "" {
		return 0, 0
	}
	pad := max(int(math.Round(s.Body*0.28)), 2)
	return render.Measure(text, s.Body, true) + 2*pad, lineHeight(s.Body)
}

// drawBadge draws a short label as bold white text in a filled rounded box.
func drawBadge(dst *image.Paletted, r image.Rectangle, text string, s Scale) {
	if text == "" || r.Empty() {
		return
	}
	fillRounded(dst, r, max(2, r.Dy()/3), render.Black)
	render.TextAt(dst, text, r.Min.X+r.Dx()/2, capBaseline(r.Min.Y, r.Dy(), s.Body),
		s.Body, true, render.White, render.Center)
}

// fillRounded fills a rounded rectangle with one color.
func fillRounded(dst *image.Paletted, r image.Rectangle, radius int, c color.Color) {
	if r.Empty() {
		return
	}
	radius = max(0, min(radius, min(r.Dx(), r.Dy())/2))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		dy := 0
		switch {
		case y < r.Min.Y+radius:
			dy = (r.Min.Y + radius) - y
		case y >= r.Max.Y-radius:
			dy = y - (r.Max.Y - radius - 1)
		}
		inset := 0
		if dy > 0 {
			inset = radius - int(math.Floor(math.Sqrt(float64(radius*radius-dy*dy))))
		}
		render.FillColor(dst, image.Rect(r.Min.X+inset, y, r.Max.X-inset, y+1), c)
	}
}
