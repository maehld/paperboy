package design

// Pen carries the three line widths of the logical layout (ADR 0208). A
// widget draws hairlines, separators and frames from these tokens, so lines
// match on every panel at the same scale.
type Pen struct {
	Hairline int // 1 logical pixel
	Rule     int // the page's rule_px, at least 1
	Frame    int // max(1, 2 × Rule)
}

// NewPen builds the tokens from the page's rule width in logical pixels. A
// missing or zero rule falls back to one pixel.
func NewPen(rulePx int) Pen {
	rule := max(rulePx, 1)
	return Pen{Hairline: 1, Rule: rule, Frame: max(1, 2*rule)}
}
