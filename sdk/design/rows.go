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
		return max(height/RowPitch(size, rule), 1), size
	}
	fit := (float64(height)/float64(want) - float64(rule)) / RowLead
	rowSize = min(size, max(fit, render.MinSize))
	rows = want
	if pitch := RowPitch(rowSize, rule); pitch > 0 && rows*pitch > height {
		rows = height / pitch
	}
	return rows, rowSize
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
