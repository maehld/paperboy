// The minimum sizes of the dexcom widgets follow the body text of the layout
// (ADR 0208). Each share reproduces the former absolute value at a body of
// 16 px, so the 100 % output stays the same and a cell doubled at 200 % keeps
// the same branch. The charts are graphics and keep fixed pixels (ADR 0206).

package main

import "math"

// A share counts body-text heights. minInkPx is the deliberate one-pixel floor:
// a minimum never vanishes.
const (
	minInkPx = 1

	// glucose needs 40 x 30 px at a body of 16 px.
	minGlucoseWidthShare  = 40.0 / 16.0 // 2.5
	minGlucoseHeightShare = 30.0 / 16.0 // 1.875

	// A ranges cell takes its title and unit from 78 px at a body of 16 px.
	rangesTitleHeightShare = 78.0 / 16.0 // 4.875
	// A ranges cell takes its long title from 400 px at a body of 16 px.
	rangesWideShare = 400.0 / 16.0 // 25
	// One legend column needs 110 px of cell width at a body of 16 px.
	rangesLegendColumnShare = 110.0 / 16.0 // 6.875
	// The legend beside a column needs 40 px at a body of 16 px and 5 px per
	// entry.
	minRangeLegendWidthShare = 40.0 / 16.0 // 2.5
	rangeLegendRowShare      = 5.0 / 16.0  // 5 px per entry at a body of 16 px
	// The bar and the column keep a shape that stays visible: a height of
	// 14..44 px and a width of 16..56 px with an 8 px gap at a body of 16 px.
	minRangesBarHeightShare = 14.0 / 16.0 // 0.875
	maxRangesBarHeightShare = 44.0 / 16.0 // 2.75
	minRangesBarWidthShare  = 16.0 / 16.0 // 1
	maxRangesBarWidthShare  = 56.0 / 16.0 // 3.5
	rangesColumnGapShare    = 8.0 / 16.0  // 0.5

	// The smallest readable smiley is 24 px at a body of 16 px.
	minSignShare = 1.5

	// The glucose band bar takes its low and high labels from 100 px of cell
	// height at a body of 16 px.
	glucoseBandLabelHeightShare = 100.0 / 16.0 // 6.25

	// The glucose reading starts at its hero size and grows up to the hero's
	// share of the widget cell height (ADR 0208).
	glucoseHeroCellShare = 0.42
)

// The chart minimums are fixed pixels. The plot of the graph and of the AGP
// and the bar of the ranges are graphics with their own pixel minimum
// (ADR 0206), so they do not follow body_px. The values are the former
// absolute minimums: a large text_scale never rejects a cell that still draws,
// and the same inner cell picks the same branch at every scale.
const (
	// The graph draws from a 60 x 40 px inner cell.
	minGraphWidthPx  = 60
	minGraphHeightPx = 40
	// The plot of the graph needs 20 x 20 px between the labels.
	minGraphPlotPx = 20

	// The AGP draws from a 200 x 110 px inner cell.
	minAGPWidthPx  = 200
	minAGPHeightPx = 110
	// The plot of the AGP needs 60 x 40 px beside the scale labels.
	minAGPPlotWidthPx  = 60
	minAGPPlotHeightPx = 40

	// The ranges draw from a 160 x 36 px inner cell.
	minRangesWidthPx  = 160
	minRangesHeightPx = 36
	// The bar of the ranges keeps 12 px of room. Below it the legend shrinks
	// to the smallest text and then drops, so the bar always keeps its room.
	minRangesRoomPx = 12
	// A bar keeps 3 px, so one row of fill stays between its two outlines.
	minRangesBarPx = 3
)

// bodyPx returns a minimum length in pixels as a share of the body text,
// rounded and at least one pixel. The floor is deliberate: a minimum never
// vanishes.
func bodyPx(body, share float64) int {
	return max(minInkPx, int(math.Round(body*share)))
}
