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
