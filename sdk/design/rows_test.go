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

func TestRowSizeFollowsTheBodyScale(t *testing.T) {
	small := NewScale(16, 400)
	large := NewScale(32, 800)
	for _, tc := range []struct {
		name   string
		height int
		scale  Scale
		want   float64
	}{
		{"compact at 100 %", 119, small, small.Micro},
		{"body at 100 %", 120, small, small.Body},
		{"compact at 200 %", 239, large, large.Micro},
		{"body at 200 %", 240, large, large.Body},
		{"80 px at 100 %", 80, small, small.Micro},
		{"80 px at 200 %", 160, large, large.Micro},
	} {
		if got := RowSize(tc.height, tc.scale); got != tc.want {
			t.Errorf("%s: RowSize(%d) = %v, want %v", tc.name, tc.height, got, tc.want)
		}
	}
}

// A 160 px cell that used to sit above the absolute 120 px threshold keeps the
// body role. At 200 % the same logical cell is 320 px and must take it too.
func TestRowSizeParityAt160(t *testing.T) {
	small := NewScale(16, 320)
	large := NewScale(32, 640)
	if got := RowSize(160, small); got != small.Body {
		t.Errorf("160 px at 100 %% = %v, want the body role", got)
	}
	if got := RowSize(320, large); got != large.Body {
		t.Errorf("160 px at 200 %% = %v, want the body role", got)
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
	// Few rows stretch up to the cap and center the block.
	rowH, top = PlaceRows(390, 3, 40, 2)
	if rowH != 116 || top != 21 {
		t.Errorf("three rows = %d px pitch, top %d; want 116, 21", rowH, top)
	}
	// A very tall cell does not stretch a row beyond twice its pitch.
	rowH, top = PlaceRows(1328, 2, 80, 3)
	if rowH != 2*RowPitch(80, 3) || top <= 0 {
		t.Errorf("two rows in a tall cell = %d px pitch, top %d", rowH, top)
	}
}
