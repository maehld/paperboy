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

// RowPx returns the row text size of a display type: the largest role of Body,
// Micro and Tiny whose width fits targetWidth and whose pitch fits
// targetPitch, and Tiny when none does. The display type's row and column
// densities give the targets (ADR 0218).
func RowPx(s Scale, targetPitch, targetWidth float64, rule int) float64 {
	for _, role := range [...]float64{s.Body, s.Micro, s.Tiny} {
		if role <= targetWidth && float64(RowPitch(role, rule)) <= targetPitch {
			return role
		}
	}
	return s.Tiny
}

// rowMetaLead is the baseline distance of one meta line in meta sizes.
const rowMetaLead = 1.5

// rowMetaAirShare is the air below the last meta line as a share of the row
// role. It separates the meta group from the next row.
const rowMetaAirShare = 0.2

// rowMetaStep is the baseline distance of one meta line.
func rowMetaStep(meta float64) int { return int(meta * rowMetaLead) }

// rowMetaAir is the air below the last meta line of a row.
func rowMetaAir(role float64) int { return max(int(role*rowMetaAirShare), 1) }

// rowPitch returns the pitch of a row with this role and its meta lines. It
// matches RowStyle.pitch.
func rowPitch(role, meta float64, rule, metaLines int) int {
	titleH := int(role * 0.95)
	content := titleH + metaLines*rowMetaStep(meta) + max(rule, 0)
	if metaLines > 0 {
		content += rowMetaAir(role)
	}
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
