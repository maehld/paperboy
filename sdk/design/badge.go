package design

import (
	"image"
	"image/color"
	"math"

	"github.com/maehld/paperboy/sdk/render"
)

// badgeBox returns the size of a hero badge at the Body role.
func badgeBox(text string, s Scale) (w, h int) {
	return badgeBoxAt(text, s.Body)
}

// badgeBoxAt returns the size of a badge at a role size.
func badgeBoxAt(text string, size float64) (w, h int) {
	if text == "" {
		return 0, 0
	}
	pad := badgePad(size)
	return render.Measure(text, size, true) + 2*pad, lineHeight(size)
}

// badgePad is the horizontal padding inside a badge.
func badgePad(size float64) int {
	return max(int(math.Round(size*0.28)), 2)
}

// drawBadge draws a hero badge at the Body role.
func drawBadge(dst *image.Paletted, r image.Rectangle, text string, s Scale) {
	drawBadgeAt(dst, r, text, s.Body)
}

// drawBadgeAt draws a short label as bold white text in a filled rounded box.
// A box narrower than the text shortens the label with an ellipsis.
func drawBadgeAt(dst *image.Paletted, r image.Rectangle, text string, size float64) {
	if text == "" || r.Empty() {
		return
	}
	fillRounded(dst, r, max(2, r.Dy()/3), render.Black)
	inner := max(r.Dx()-2*badgePad(size), 1)
	text = render.Ellipsize(text, size, true, inner)
	render.TextAt(dst, text, r.Min.X+r.Dx()/2, capBaseline(r.Min.Y, r.Dy(), size),
		size, true, render.White, render.Center)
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
