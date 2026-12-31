package main

import (
	"image"
	"math"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/render"
)

// Digit proportions follow the height of the digits, so a seven-segment
// display keeps the same shape at every text scale. The floors keep a segment
// and a gap visible in the smallest accepted digit.
const (
	digitWidthShare     = 0.60
	digitThickShare     = 0.13
	digitGapShare       = 0.025
	colonWidthShare     = 0.22
	charGapShare        = 0.12
	prefixSizeShare     = 0.42
	prefixGapShare      = 0.10
	minDigitHeightShare = 1.25 // times Body, 20 px at a body of 16 px
)

const (
	segA uint8 = 1 << iota
	segB
	segC
	segD
	segE
	segF
	segG
)

// segments are the seven-segment patterns: a top, b upper right, c lower
// right, d bottom, e lower left, f upper left and g middle.
var segments = map[rune]uint8{
	'0': segA | segB | segC | segD | segE | segF,
	'1': segB | segC,
	'2': segA | segB | segG | segE | segD,
	'3': segA | segB | segG | segC | segD,
	'4': segF | segG | segB | segC,
	'5': segA | segF | segG | segC | segD,
	'6': segA | segF | segG | segE | segC | segD,
	'7': segA | segB | segC,
	'8': segA | segB | segC | segD | segE | segF | segG,
	'9': segA | segB | segC | segD | segF | segG,
	'-': segG,
}

// minDigitHeight follows the body text, so both scales take the same branch.
func minDigitHeight(s design.Scale) int {
	return bodyPx(s.Body, minDigitHeightShare)
}

// sevenSegPlan is one candidate geometry for a seven-segment text.
type sevenSegPlan struct {
	height    int
	thick     int
	segGap    int
	digitW    int
	colonW    int
	charGap   int
	prefix    string
	prefixSz  float64
	prefixW   int
	prefixGap int
	totalW    int
}

// planSevenSeg sizes the digits for a rectangle. The largest height not above
// the rectangle and the hero role wins. It returns false when the smallest
// readable digits do not fit.
func planSevenSeg(r image.Rectangle, prefix, text string, s design.Scale) (sevenSegPlan, bool) {
	if r.Empty() || text == "" {
		return sevenSegPlan{}, false
	}
	minH := minDigitHeight(s)
	maxH := min(r.Dy(), int(math.Round(s.Hero)))
	if maxH < minH {
		return sevenSegPlan{}, false
	}
	for h := maxH; h >= minH; h-- {
		p := sevenSegPlan{height: h, prefix: prefix}
		p.thick = max(1, int(math.Round(float64(h)*digitThickShare)))
		p.segGap = max(1, int(math.Round(float64(h)*digitGapShare)))
		p.digitW = max(p.thick+2, int(math.Round(float64(h)*digitWidthShare)))
		p.colonW = max(p.thick, int(math.Round(float64(h)*colonWidthShare)))
		p.charGap = max(1, int(math.Round(float64(h)*charGapShare)))
		w := 0
		for i, ch := range []rune(text) {
			if i > 0 {
				w += p.charGap
			}
			if ch == ':' {
				w += p.colonW
				continue
			}
			if _, ok := segments[ch]; !ok {
				return sevenSegPlan{}, false
			}
			w += p.digitW
		}
		if prefix != "" {
			p.prefixSz = max(float64(render.MinSize), float64(h)*prefixSizeShare)
			p.prefixW = render.Measure(prefix, p.prefixSz, true)
			p.prefixGap = max(2, int(math.Round(float64(h)*prefixGapShare)))
			w += p.prefixW + p.prefixGap
		}
		p.totalW = w
		if w <= r.Dx() {
			return p, true
		}
	}
	return sevenSegPlan{}, false
}

// drawSevenSeg draws a seven-segment text centered in r. A prefix such as T-
// stands in the regular bold face before the digits. It returns false when
// the cell cannot hold readable digits, so the caller can fall back to text.
func drawSevenSeg(img *image.Paletted, r image.Rectangle, prefix, text string, s design.Scale) bool {
	p, ok := planSevenSeg(r, prefix, text, s)
	if !ok {
		return false
	}
	x := r.Min.X + (r.Dx()-p.totalW)/2
	y := r.Min.Y + (r.Dy()-p.height)/2
	if prefix != "" {
		baseline := y + p.height/2 + int(math.Round(p.prefixSz*0.36))
		render.TextAt(img, prefix, x, baseline, p.prefixSz, true, render.Black, render.Left)
		x += p.prefixW + p.prefixGap
	}
	for _, ch := range []rune(text) {
		if ch == ':' {
			drawColon(img, image.Rect(x, y, x+p.colonW, y+p.height), p.thick)
		} else {
			drawDigit(img, image.Rect(x, y, x+p.digitW, y+p.height), ch, p.thick, p.segGap)
		}
		if ch == ':' {
			x += p.colonW + p.charGap
		} else {
			x += p.digitW + p.charGap
		}
	}
	return true
}

// drawColon paints the two dots of a clock colon.
func drawColon(img *image.Paletted, r image.Rectangle, thick int) {
	dot := max(thick, 2)
	cx := r.Min.X + r.Dx()/2
	for _, cy := range []int{r.Min.Y + r.Dy()/3, r.Min.Y + r.Dy()*2/3} {
		render.FillSolid(img, image.Rect(cx-dot/2, cy-dot/2, cx-dot/2+dot, cy-dot/2+dot).Intersect(r))
	}
}

// drawDigit paints one seven-segment glyph in r. gap separates the segments
// so they do not merge into a block at a small size.
func drawDigit(img *image.Paletted, r image.Rectangle, ch rune, thick, gap int) {
	mask, ok := segments[ch]
	if !ok || r.Empty() {
		return
	}
	t := min(thick, min(r.Dx(), r.Dy()))
	if t < 1 {
		t = 1
	}
	gap = max(gap, 1)
	left, right := r.Min.X, r.Max.X
	top, bottom := r.Min.Y, r.Max.Y
	mid := top + r.Dy()/2
	// Horizontal bars run between the vertical bars, with a gap at both ends.
	hx0 := left + t/2 + gap
	hx1 := right - t/2 - gap
	if hx1 <= hx0+2 {
		hx0, hx1 = left+gap, right-gap
	}
	if mask&segA != 0 {
		hSeg(img, hx0, hx1, top+t/2, t)
	}
	if mask&segG != 0 {
		hSeg(img, hx0, hx1, mid, t)
	}
	if mask&segD != 0 {
		hSeg(img, hx0, hx1, bottom-t/2, t)
	}
	// Vertical bars sit at the sides, split above and below the middle.
	vy0 := top + t/2 + gap
	vy1 := mid - t/2 - gap
	ly0, ly1 := mid+t/2+gap, bottom-t/2-gap
	if mask&segF != 0 {
		vSeg(img, left+t/2, vy0, vy1, t)
	}
	if mask&segB != 0 {
		vSeg(img, right-t/2, vy0, vy1, t)
	}
	if mask&segE != 0 {
		vSeg(img, left+t/2, ly0, ly1, t)
	}
	if mask&segC != 0 {
		vSeg(img, right-t/2, ly0, ly1, t)
	}
}

// segInset is the taper of a bar at row or column i of t: zero in the middle
// and half the thickness at both edges.
func segInset(i, t int) int {
	d := 2*i - (t - 1)
	if d < 0 {
		d = -d
	}
	return d / 2
}

// hSeg paints a horizontal bar centered at cy from x0 to x1, with tapered
// ends.
func hSeg(img *image.Paletted, x0, x1, cy, t int) {
	if x1 <= x0 || t < 1 {
		return
	}
	for dy := 0; dy < t; dy++ {
		y := cy - t/2 + dy
		inset := segInset(dy, t)
		if x0+inset >= x1-inset {
			continue
		}
		render.FillSolid(img, image.Rect(x0+inset, y, x1-inset, y+1))
	}
}

// vSeg paints a vertical bar centered at cx from y0 to y1, with tapered ends.
func vSeg(img *image.Paletted, cx, y0, y1, t int) {
	if y1 <= y0 || t < 1 {
		return
	}
	for dx := 0; dx < t; dx++ {
		x := cx - t/2 + dx
		inset := segInset(dx, t)
		if y0+inset >= y1-inset {
			continue
		}
		render.FillSolid(img, image.Rect(x, y0+inset, x+1, y1-inset))
	}
}
