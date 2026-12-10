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

// The row size follows the display type's row and column densities: a role
// must fit both the target pitch and the target width (ADR 0218).
func TestRowPxKeepsTheTargets(t *testing.T) {
	s := NewScale(48, 0) // Sticky at text_scale 3.0
	for _, tc := range []struct {
		name                 string
		targetPitch, targetW float64
		want                 float64
	}{
		{"4 rows and 6 columns", 75, 50, s.Body},
		{"6 rows and 8 columns", 50, 37.5, s.Micro},
		{"7 rows and 8 columns", 100.0 / 7 * 3, 37.5, s.Tiny},
		{"8 rows and 8 columns fall back", 37.5, 37.5, s.Tiny},
		{"a wide but short row", 40, 1000, s.Tiny},
		{"a tall but narrow row", 1000, 40, s.Micro},
		{"below every role", 1, 1, s.Tiny},
	} {
		if got := RowPx(s, tc.targetPitch, tc.targetW, 2); got != tc.want {
			t.Errorf("%s: RowPx(%v, %v) = %v, want %v", tc.name, tc.targetPitch, tc.targetW, got, tc.want)
		}
	}
	// The rule adds to the pitch, so a role that fits without it may not fit
	// with it.
	if got := RowPx(s, 69, 50, 2); got != s.Body {
		t.Errorf("body with its rule = %v, want %v", got, s.Body)
	}
	if got := RowPx(s, 68, 50, 2); got != s.Micro {
		t.Errorf("body without its rule room = %v, want %v", got, s.Micro)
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
