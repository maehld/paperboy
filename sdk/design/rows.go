package design

import "github.com/maehld/paperboy/sdk/render"

// RowLead is the natural pitch of a list row in text heights: the text plus
// air for descenders and the rule between rows.
const RowLead = 1.4

// RowStretch caps a row on a tall cell: the pitch never exceeds this multiple
// of its natural pitch. A block with fewer rows is centered below the cap.
const RowStretch = 2.0

// RowPitch returns the natural pitch of a row with this text size.
func RowPitch(size float64, rule int) int {
	return int(RowLead*size) + max(rule, 0)
}

// compactRowShare is the height below which a cell is compact: its list rows
// use the Micro role instead of the Body role of a normal cell. The threshold
// follows the body text, so two panels at 100 % and 200 % choose the same role
// (ADR 0208). At a body of 16 px it is the former 120 px.
const compactRowShare = 7.5

// RowSize returns the default text size of a list row in a cell of height
// logical pixels. A cell below 7.5 times the body text uses Micro, so a short
// cell keeps its rows; a taller cell uses Body.
func RowSize(height int, s Scale) float64 {
	if float64(height) < s.Body*compactRowShare {
		return s.Micro
	}
	return s.Body
}

// FitRows fits rows of text into height. A positive want asks for exactly
// that many rows; zero asks for as many as fit at size. The text shrinks to
// fit a wanted count, never below render.MinSize, and rows drop when even the
// smallest text does not fit. It returns zero rows when not even one row
// fits.
func FitRows(height, want int, size float64, rule int) (rows int, rowSize float64) {
	size = max(size, render.MinSize)
	minPitch := RowPitch(render.MinSize, rule)
	if height < minPitch {
		return 0, render.MinSize
	}
	if want < 1 {
		pitch := RowPitch(size, rule)
		if pitch <= height {
			return height / pitch, size
		}
		// One row fits, but its natural pitch does not. Shrink that row until
		// it fits, never below the smallest text.
		rowSize = shrinkRow(height, size, rule)
		if RowPitch(rowSize, rule) > height {
			return 0, rowSize
		}
		return 1, rowSize
	}
	rowSize = fitRowSize(height, want, size, rule)
	rows = want
	if pitch := RowPitch(rowSize, rule); pitch > 0 && rows*pitch > height {
		rows = height / pitch
	}
	return rows, rowSize
}

// fitRowSize returns the largest text size up to size at which want rows fit.
func fitRowSize(height, want int, size float64, rule int) float64 {
	fit := (float64(height)/float64(want) - float64(rule)) / RowLead
	return min(size, max(fit, render.MinSize))
}

// shrinkRow returns the largest text size up to size at which one row fits.
func shrinkRow(height int, size float64, rule int) float64 {
	rowSize := min(size, max((float64(height)-float64(rule))/RowLead, render.MinSize))
	for rowSize > render.MinSize && RowPitch(rowSize, rule) > height {
		rowSize = max(rowSize-0.5, render.MinSize)
	}
	return rowSize
}

// PlaceRows distributes rows over height. It returns the row pitch and the
// top of the block. Many rows share the height; a block of fewer rows keeps
// its natural pitch up to RowStretch and is centered.
func PlaceRows(height, rows int, size float64, rule int) (rowH, top int) {
	natural := RowPitch(size, rule)
	if rows < 1 {
		return natural, 0
	}
	rowH = min(height/rows, int(float64(natural)*RowStretch))
	rowH = max(rowH, 1)
	top = max((height-rows*rowH)/2, 0)
	return rowH, top
}
