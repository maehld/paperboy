package main

import (
	"math"

	"github.com/maehld/paperboy/sdk/design"
)

// Layout thresholds of the widget drawings that follow the page's body text,
// so a cell doubled at 200 % picks the same branch as at 100 % (ADR 0208).
// Each share names the former absolute value at a body of 16 px. The balance
// and the flow do not use a share: a text table and a diagram take their
// minimum from their own rows and geometry.

// A bar chart and the forecast need a plot that still reads.
const (
	chartPlotWidthShare     = 2.5   // 40 px
	chartPlotHeightShare    = 1.875 // 30 px
	forecastPlotWidthShare  = 2.5   // 40 px
	forecastPlotHeightShare = 1.25  // 20 px
)

// loadpointWall returns the wall of the state-of-charge gauge from the page's
// rule: the frame token max(1, 2 × RulePx). A rule of 1 keeps the former two
// pixels at a body of 16 px; a rule of 2 makes it four pixels, so the gauge
// follows the page.
func loadpointWall(rulePx int) int {
	return design.NewPen(rulePx).Frame
}

// scaledLength returns a length given in body-text heights as whole pixels at
// the page's body text.
func scaledLength(body, share float64) int {
	return int(math.Round(body * share))
}
