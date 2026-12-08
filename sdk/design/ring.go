package design

import (
	"image"
	"image/color"
	"math"

	"github.com/maehld/paperboy/sdk/render"
)

// ProgressRing is a circular fraction gauge with a value inside. Fraction runs
// from 0 to 1; the ring starts at the top and fills clockwise. Value and Unit
// stand on one baseline, the unit smaller than the value.
type ProgressRing struct {
	Fraction float64
	Value    string
	Unit     string
}

// MinRingShare is the smallest ring diameter that holds a readable value, as
// a multiple of the body text. At a body of 16 px it is the former 56 px. A
// plugin that reserves room uses MinRingDiameter, which rounds this share up.
const MinRingShare = 3.5

// MinRingDiameter returns the smallest ring diameter in pixels. It rounds up,
// so a caller that reserves this many pixels never reserves less than
// DrawProgressRing needs.
func MinRingDiameter(s Scale) int {
	return int(math.Ceil(s.Body * MinRingShare))
}

// DrawProgressRing draws the gauge into r. It uses the largest circle that
// fits and returns false when r has no room for the ring and the value. The
// minimum diameter follows the body text, so both scales take the same branch.
//
// A panel with four or more levels shows a light track behind the progress. A
// one-bit panel draws a thin outline instead, so the track stays visible
// without a gray tone.
func DrawProgressRing(dst *image.Paletted, r image.Rectangle, p ProgressRing, s Scale) bool {
	r = r.Intersect(dst.Rect)
	if r.Empty() {
		return false
	}
	diameter := float64(min(r.Dx(), r.Dy()))
	if diameter < float64(MinRingDiameter(s)) {
		return false
	}
	cx := float64(r.Min.X) + float64(r.Dx())/2
	cy := float64(r.Min.Y) + float64(r.Dy())/2
	outer := diameter/2 - 2
	thickness := max(diameter*0.14, 4)
	if outer-thickness < 4 {
		return false
	}
	from := -math.Pi / 2
	full := 2 * math.Pi
	if render.Levels(dst.Palette) >= 4 {
		fillRing(dst, cx, cy, outer-thickness, outer, from, from+full, render.LightGray)
	} else {
		fillRing(dst, cx, cy, outer-2, outer, from, from+full, render.Black)
	}
	fillRing(dst, cx, cy, outer-thickness, outer, from, from+full*clamp01(p.Fraction), render.Black)
	if p.Value != "" {
		drawRingValue(dst, cx, cy, diameter, p.Value, p.Unit, s)
	}
	return true
}

// drawRingValue writes the value and its unit on one baseline inside the ring.
// The group shrinks until it fits the opening, so 100% still reads on a small
// ring.
func drawRingValue(dst *image.Paletted, cx, cy, diameter float64, value, unit string, s Scale) {
	p := layoutRingValue(diameter, value, unit, s)
	if p.width == 0 {
		return
	}
	baseline := int(cy) + int(p.valueSize*0.28)
	x := int(cx) - p.width/2
	render.TextAt(dst, value, x, baseline, p.valueSize, true, render.Black, render.Left)
	if unit != "" {
		x += render.Measure(value, p.valueSize, true) + p.space
		render.TextAt(dst, unit, x, baseline, p.unitSize, true, render.Black, render.Left)
	}
}

// ringValuePlan is the fitted value and unit of one ring.
type ringValuePlan struct {
	valueSize float64
	unitSize  float64
	space     int
	width     int
}

// layoutRingValue fits the value and the unit into the ring's opening.
func layoutRingValue(diameter float64, value, unit string, s Scale) ringValuePlan {
	valueSize := max(min(s.Hero, diameter*0.28), render.MinSize)
	unitSize := max(min(s.Detail, valueSize*0.5), render.MinSize)
	space := ringGap(valueSize)
	width := func() int {
		w := render.Measure(value, valueSize, true)
		if unit != "" {
			w += space + render.Measure(unit, unitSize, true)
		}
		return w
	}
	available := int(diameter * 0.7)
	for width() > available && valueSize > render.MinSize {
		valueSize *= 0.94
		unitSize = max(min(s.Detail, valueSize*0.5), render.MinSize)
		space = ringGap(valueSize)
	}
	return ringValuePlan{valueSize: valueSize, unitSize: unitSize, space: space, width: width()}
}

// ringGap keeps the unit clear of the digits at the ring's small text size.
func ringGap(valueSize float64) int {
	return max(int(math.Round(valueSize*0.12)), 2)
}

// fillRing fills the ring between two radii from one angle to another, in
// radians, clockwise on the screen. It draws no anti-aliasing: the palette of
// a display has no more than 16 tones.
func fillRing(dst *image.Paletted, cx, cy, inner, outer, from, to float64, c color.Color) {
	if outer <= inner || to <= from {
		return
	}
	index := uint8(dst.Palette.Index(c))
	x0 := max(int(math.Floor(cx-outer)), dst.Rect.Min.X)
	x1 := min(int(math.Ceil(cx+outer)), dst.Rect.Max.X-1)
	y0 := max(int(math.Floor(cy-outer)), dst.Rect.Min.Y)
	y1 := min(int(math.Ceil(cy+outer)), dst.Rect.Max.Y-1)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			d := math.Hypot(dx, dy)
			if d < inner || d > outer {
				continue
			}
			a := math.Atan2(dy, dx)
			for a < from {
				a += 2 * math.Pi
			}
			for a >= from+2*math.Pi {
				a -= 2 * math.Pi
			}
			if a <= to {
				dst.SetColorIndex(x, y, index)
			}
		}
	}
}
