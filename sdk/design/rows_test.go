package design

import (
	"testing"

	"github.com/maehld/paperboy/sdk/render"
)

func TestRowPitch(t *testing.T) {
	if got := RowPitch(20, 2); got != 30 {
		t.Errorf("RowPitch(20, 2) = %d, want 30", got)
	}
	if got := RowPitch(20, 0); got != 28 {
		t.Errorf("RowPitch(20, 0) = %d, want 28", got)
	}
}

func TestRowSizeKeepsFourRows(t *testing.T) {
	small := NewScale(16, 400)
	large := NewScale(32, 800)
	for _, tc := range []struct {
		name   string
		height int
		scale  Scale
		want   float64
	}{
		{"body at 100 %", 92, small, small.Body},
		{"micro below the body rows", 91, small, small.Micro},
		{"tiny below the micro rows", 63, small, small.Tiny},
		{"tiny is the floor", 51, small, small.Tiny},
		{"body at 200 %", 180, large, large.Body},
		{"micro at 200 %", 179, large, large.Micro},
		{"tiny at 200 %", 127, large, large.Tiny},
		{"tall cell keeps body", 400, small, small.Body},
	} {
		if got := RowSize(10000, tc.height, tc.scale, 1, 0); got != tc.want {
			t.Errorf("%s: RowSize(%d) = %v, want %v", tc.name, tc.height, got, tc.want)
		}
	}
}

// A 160 px cell that used to sit above the absolute 120 px threshold keeps the
// body role. At 200 % the same logical cell is 320 px and must take it too.
func TestRowSizeParityAt160(t *testing.T) {
	small := NewScale(16, 320)
	large := NewScale(32, 640)
	if got := RowSize(10000, 160, small, 1, 0); got != small.Body {
		t.Errorf("160 px at 100 %% = %v, want the body role", got)
	}
	if got := RowSize(10000, 320, large, 1, 0); got != large.Body {
		t.Errorf("160 px at 200 %% = %v, want the body role", got)
	}
}

// A meta line takes room, so the role counts it when it keeps four rows.
func TestRowSizeCountsTheMetaLines(t *testing.T) {
	s := NewScale(16, 400)
	for _, tc := range []struct {
		name   string
		height int
		meta   int
		want   float64
	}{
		{"body with one meta line", 116, 1, s.Body},
		{"micro below the body rows", 115, 1, s.Micro},
		{"micro with one meta line", 96, 1, s.Micro},
		{"tiny below the micro rows", 95, 1, s.Tiny},
		{"tiny with one meta line", 88, 1, s.Tiny},
		{"body with two meta lines", 168, 2, s.Body},
		{"micro below the body rows", 167, 2, s.Micro},
		{"micro with two meta lines", 148, 2, s.Micro},
		{"tiny below the micro rows", 147, 2, s.Tiny},
		{"tiny with two meta lines", 140, 2, s.Tiny},
	} {
		if got := RowSize(10000, tc.height, s, 1, tc.meta); got != tc.want {
			t.Errorf("%s: RowSize(%d) = %v, want %v", tc.name, tc.height, got, tc.want)
		}
	}
	// A narrow cell with a meta line still drops the role.
	narrow := NewScale(48, 456)
	if got := RowSize(370, 456, narrow, 1, 1); got != narrow.Micro {
		t.Errorf("narrow with a meta line = %v, want the micro role %v", got, narrow.Micro)
	}
	if got := RowSize(335, 456, narrow, 1, 1); got != narrow.Tiny {
		t.Errorf("below the micro width with a meta line = %v, want the tiny role %v", got, narrow.Tiny)
	}
	// A rule of zero means the one-pixel rule that the lists draw.
	if got := RowSize(10000, 92, s, 0, 0); got != s.Body {
		t.Errorf("rule 0: %v, want the body role %v", got, s.Body)
	}
	if got := RowSize(10000, 91, s, 0, 0); got != s.Micro {
		t.Errorf("rule 0 below four rows: %v, want the micro role %v", got, s.Micro)
	}
}

// A compact cell drops one role before it shows fewer than four rows. The
// Sticky at the suggested scale keeps the four rows of a 3x4 cell, and a
// narrow cell stays compact even when it is tall.
func TestRowSizeCompactCell(t *testing.T) {
	sticky := NewScale(52, 240)
	for _, tc := range []struct {
		name          string
		width, height int
		want          float64
	}{
		{"3x4", 370, 240, sticky.Micro},
		{"3x3", 370, 180, sticky.Tiny},
		{"3x7", 370, 400, sticky.Micro},
		{"6x8", 800, 456, sticky.Body},
	} {
		if got := RowSize(tc.width, tc.height, sticky, 1, 0); got != tc.want {
			t.Errorf("%s: RowSize(%d, %d) = %v, want %v", tc.name, tc.width, tc.height, got, tc.want)
		}
	}
}

// The Sticky at text_scale 3.0 keeps a 3-column cell compact at any height.
// The e1001 and e1003 keep Body because their body text is smaller.
func TestRowSizeNarrowCell(t *testing.T) {
	sticky := NewScale(48, 456)
	for _, tc := range []struct {
		name          string
		width, height int
		want          float64
	}{
		{"3x8", 370, 456, sticky.Micro},
		{"3x4", 370, 228, sticky.Micro},
		{"6x8", 800, 456, sticky.Body},
		{"body width", 480, 456, sticky.Body},
		{"below the body width", 479, 456, sticky.Micro},
		{"micro width", 336, 456, sticky.Micro},
		{"below the micro width", 335, 456, sticky.Tiny},
	} {
		if got := RowSize(tc.width, tc.height, sticky, 1, 0); got != tc.want {
			t.Errorf("%s: RowSize(%d, %d) = %v, want %v", tc.name, tc.width, tc.height, got, tc.want)
		}
	}
	e1001 := NewScale(27.8, 480)
	if got := RowSize(378, 480, e1001, 1, 0); got != e1001.Body {
		t.Errorf("e1001 3x8 = %v, want the body role %v", got, e1001.Body)
	}
	e1003 := NewScale(50.6, 1404)
	if got := RowSize(912, 1404, e1003, 1, 0); got != e1003.Body {
		t.Errorf("e1003 3x8 = %v, want the body role %v", got, e1003.Body)
	}
}

func TestFitRowsFillsAtTheBaseText(t *testing.T) {
	rows, size := FitRows(390, 0, 52.4, 2)
	if rows != 5 || size != 52.4 {
		t.Errorf("default = %d rows of %v, want 5 at 52.4", rows, size)
	}
	// A wanted count takes the base text when it fits.
	rows, size = FitRows(390, 4, 52.4, 2)
	if rows != 4 || size != 52.4 {
		t.Errorf("four rows = %d of %v", rows, size)
	}
	// More rows shrink the text until all fit, not below the minimum.
	rows, size = FitRows(390, 8, 52.4, 2)
	if rows != 8 || size >= 52.4 || RowPitch(size, 2)*rows > 390 {
		t.Errorf("eight rows = %d of %v", rows, size)
	}
	// A crowded cell drops rows instead of shrinking below the minimum.
	rows, size = FitRows(20, 8, 52.4, 2)
	if rows != 2 || size != render.MinSize {
		t.Errorf("crowded = %d rows of %v, want 2 at the minimum", rows, size)
	}
	// Without room for one row nothing fits.
	if rows, _ = FitRows(8, 0, 52.4, 1); rows != 0 {
		t.Errorf("tiny cell = %d rows, want 0", rows)
	}
}

func TestFitRowsShrinksOneRowIntoAShortCell(t *testing.T) {
	// The height is below the natural pitch but above the minimum pitch.
	rows, size := FitRows(40, 0, 52.4, 2)
	if rows != 1 || size >= 52.4 || RowPitch(size, 2) > 40 {
		t.Errorf("one short row = %d rows at %v, pitch %d", rows, size, RowPitch(size, 2))
	}
	// A wanted single row follows the same rule.
	rows, size = FitRows(40, 1, 52.4, 2)
	if rows != 1 || size >= 52.4 || RowPitch(size, 2) > 40 {
		t.Errorf("wanted short row = %d rows at %v, pitch %d", rows, size, RowPitch(size, 2))
	}
	// Below the minimum pitch nothing fits.
	if rows, _ = FitRows(9, 0, 52.4, 2); rows != 0 {
		t.Errorf("tiny height = %d rows, want 0", rows)
	}
}

func TestPlaceRowsFillsAndCenters(t *testing.T) {
	// Many rows share the height.
	rowH, top := PlaceRows(390, 7, 40, 2)
	if rowH != 55 || top != 2 {
		t.Errorf("seven rows = %d px pitch, top %d; want 55, 2", rowH, top)
	}
	// Few rows keep their natural pitch and center the block.
	rowH, top = PlaceRows(390, 3, 40, 2)
	if rowH != RowPitch(40, 2) || top != (390-3*RowPitch(40, 2))/2 {
		t.Errorf("three rows = %d px pitch, top %d; want the natural pitch %d", rowH, top, RowPitch(40, 2))
	}
	// A very tall cell keeps the natural pitch too.
	rowH, top = PlaceRows(1328, 2, 80, 3)
	if rowH != RowPitch(80, 3) || top <= 0 {
		t.Errorf("two rows in a tall cell = %d px pitch, top %d", rowH, top)
	}
}
