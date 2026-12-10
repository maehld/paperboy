package design

import "github.com/maehld/paperboy/sdk/render"

// RowLead is the natural pitch of a list row in text heights: the text plus
// air for descenders and the rule between rows.
const RowLead = 1.4

// RowStretch caps a row on a tall cell. The shipped list rows keep the natural
// pitch; a later "larger" policy may use the cap.
const RowStretch = 2.0

// RowPitch returns the natural pitch of a row with this text size.
func RowPitch(size float64, rule int) int {
	return int(RowLead*size) + max(rule, 0)
}

// RowMinRows is the smallest number of rows a list keeps when it picks its
// role. A compact cell drops from Body to Micro or Tiny before it shows fewer
// rows (ADR 0216).
const RowMinRows = 4

// RowMinUnits is the smallest row area of a list row in widths of its role. A
// narrow cell drops from Body to Micro or Tiny before it shortens every title
// (ADR 0217).
const RowMinUnits = 10

// RowSize returns the default text size of a list row in a row area of width
// and height logical pixels. It takes the largest role that keeps RowMinUnits
// widths of the role and fits RowMinRows rows: Body, then Micro, then Tiny. It
// counts the meta lines, so four rows keep their meta. The width caps the role.
// A short cell can reduce it below the cap. More height restores the role up
// to the cap and then adds rows. A cell too short for four rows at Tiny shows
// fewer.
func RowSize(width, height int, s Scale, rule, metaLines int) float64 {
	rule = max(rule, 1)
	for _, role := range [...]float64{s.Body, s.Micro, s.Tiny} {
		if float64(width) >= RowMinUnits*role &&
			height >= RowMinRows*rowPitch(role, s.Tiny, rule, metaLines) {
			return role
		}
	}
	return s.Tiny
}

// rowPitch returns the pitch of a row with this role and its meta lines. It
// matches RowStyle.pitch.
func rowPitch(role, meta float64, rule, metaLines int) int {
	titleH := int(role * 0.95)
	metaStep := int(meta * 1.5)
	content := titleH + metaLines*metaStep + max(rule, 0)
	return max(RowPitch(role, rule), content)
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
// top of the block. Rows keep their natural pitch when they fit; a block with
// fewer rows is centered. More height adds rows, never a taller row.
func PlaceRows(height, rows int, size float64, rule int) (rowH, top int) {
	natural := RowPitch(size, rule)
	if rows < 1 {
		return natural, 0
	}
	rowH = max(min(height/rows, natural), 1)
	top = max((height-rows*rowH)/2, 0)
	return rowH, top
}
