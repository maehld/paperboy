package plugin

import "testing"

func TestLayoutDefaults(t *testing.T) {
	r := &Request{}
	w := WidgetRequest{Layout: Layout{BodyPx: 31, PaddingPx: 4, RulePx: 1,
		Cell: CellSize{Width: 200, Height: 100}, Units: Units{Columns: 12, Rows: 6}}}
	if got := r.TextPx(w); got != 31 {
		t.Errorf("TextPx = %v, want the layout body", got)
	}
	if got := r.TextPx(WidgetRequest{}); got != 16 {
		t.Errorf("TextPx without layout = %v, want 16", got)
	}
	if w.Layout.Cell.Width != 200 || w.Layout.Cell.Height != 100 ||
		w.Layout.Units.Columns != 12 || w.Layout.Units.Rows != 6 {
		t.Errorf("layout = %+v", w.Layout)
	}
}

// RowPx reads the display type's row size and falls back to the base text when
// a layout does not carry it (ADR 0218).
func TestRowPx(t *testing.T) {
	r := &Request{}
	w := WidgetRequest{Layout: Layout{BodyPx: 31, RowPx: 22}}
	if got := r.RowPx(w); got != 22 {
		t.Errorf("RowPx = %v, want the layout row", got)
	}
	if got := r.RowPx(WidgetRequest{Layout: Layout{BodyPx: 31}}); got != 31 {
		t.Errorf("RowPx without a row = %v, want the base text", got)
	}
	if got := r.RowPx(WidgetRequest{}); got != 16 {
		t.Errorf("RowPx without a layout = %v, want 16", got)
	}
}
