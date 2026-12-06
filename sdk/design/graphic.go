package design

import (
	"image"
	"math"
)

// Canvas is the design canvas of a graphic: the reference cell whose lengths
// the drawing uses. A plugin with several shapes uses one canvas for them.
type Canvas struct {
	Width  float64
	Height float64
}

// Graphic is the geometric scale of a drawing in its cell. K is the smaller
// ratio of the cell and the design canvas, so the drawing keeps its
// proportions. Text stays on the type scale: text_scale caps the text, the
// graphic scale sizes cards, gaps, strokes and borders.
type Graphic struct {
	K float64
}

// NewGraphic fits canvas into cell. A canvas without area returns a factor of
// zero.
func NewGraphic(cell image.Rectangle, canvas Canvas) Graphic {
	if canvas.Width <= 0 || canvas.Height <= 0 || cell.Empty() {
		return Graphic{}
	}
	return Graphic{K: math.Min(float64(cell.Dx())/canvas.Width, float64(cell.Dy())/canvas.Height)}
}

// Px returns a length of the design canvas in pixels. It keeps the fraction
// until the caller draws.
func (g Graphic) Px(v float64) float64 {
	return v * g.K
}

// Border returns the pixel width of a border or stroke with the design
// thickness v. It never falls below one pixel, and it grows with the drawing,
// so a large cell gets a visibly thicker line.
func (g Graphic) Border(v float64) int {
	return max(int(math.Round(g.Px(max(v, 1)))), 1)
}
