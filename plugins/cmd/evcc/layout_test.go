package main

import (
	"errors"
	"image"
	"testing"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// The thresholds of the charts follow the body text, so 100 % on a cell and
// 200 % on the doubled cell and body pick the same branch (ADR 0208). The
// former absolute values stay the values at a body of 16 px. The balance and
// the flow have no share: their minimum follows the rows and the geometry.
func TestLayoutThresholdsScaleWithTheBody(t *testing.T) {
	for _, tc := range []struct {
		name  string
		share float64
		at16  int
		at32  int
	}{
		{"chart plot width", chartPlotWidthShare, 40, 80},
		{"chart plot height", chartPlotHeightShare, 30, 60},
		{"forecast plot width", forecastPlotWidthShare, 40, 80},
		{"forecast plot height", forecastPlotHeightShare, 20, 40},
	} {
		if got := scaledLength(16, tc.share); got != tc.at16 {
			t.Errorf("%s at a body of 16 px = %d, want %d", tc.name, got, tc.at16)
		}
		if got := scaledLength(32, tc.share); got != tc.at32 {
			t.Errorf("%s at a body of 32 px = %d, want %d", tc.name, got, tc.at32)
		}
	}
	// The flow label floor is a readability floor, not a layout threshold.
	if flowLabelMin != render.MinSize {
		t.Errorf("flow label floor = %v, want render.MinSize %d", flowLabelMin, render.MinSize)
	}
	// The gauge wall follows the page rule: the former two pixels at a rule
	// of 1, four at a rule of 2.
	for _, tc := range []struct{ rule, wall int }{
		{0, 2},
		{1, 2},
		{2, 4},
		{3, 6},
	} {
		if got := loadpointWall(tc.rule); got != tc.wall {
			t.Errorf("gauge wall at rule_px %d = %d, want %d", tc.rule, got, tc.wall)
		}
	}
}

// TestBalanceDrawnMinimum renders the balance at its measured minimum at
// 100 % and 200 %. The content box holds the header, the total and one line per
// row at the smallest text. One pixel less in either direction rejects.
func TestBalanceDrawnMinimum(t *testing.T) {
	for _, tc := range []struct {
		name string
		body float64
		pad  int
	}{
		{"100 %", 16, 2},
		{"200 %", 32, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := flowFixture(t, "flow_two_loadpoints")
			cell := balanceMinimumCell(t, e, tc.body, tc.pad)
			if !hasInk(renderWidget(t, e, widgetRequest("balance", cell, tc.body, tc.pad))) {
				t.Fatal("the balance at its measured minimum is empty")
			}
			for _, below := range []image.Point{
				{cell.X - 1, cell.Y},
				{cell.X, cell.Y - 1},
			} {
				w := widgetRequest("balance", below, tc.body, tc.pad)
				err := e.Render(e.req, w, render.NewCanvas(below.X, below.Y, 4))
				if !errors.Is(err, plugin.ErrTooSmall) {
					t.Errorf("a %dx%d balance at a body of %v: error = %v, want ErrTooSmall",
						below.X, below.Y, tc.body, err)
				}
			}
		})
	}
}

// TestBalanceStickyCellDraws renders the balance in the Sticky's 800 × 421
// cell at text_scale 3.28 (body 52.48). The old 16.25 × 7.5 body gate rejected
// the cell, although the table's rows and columns fit.
func TestBalanceStickyCellDraws(t *testing.T) {
	e := flowFixture(t, "flow_two_loadpoints")
	cell := image.Pt(800, 421)
	img := renderWidget(t, e, widgetRequest("balance", cell, 52.48, 15))
	if ink := countInk(img); ink < cell.X*cell.Y/100 {
		t.Errorf("the Sticky balance draws only %d pixels", ink)
	}
}

// TestBalanceRowFloorRejects renders a four-row balance in 800 × 57 at the
// e1001 body. A 2 px padding leaves 53 px of content, which held the former
// six-pixel rows but not the eight-pixel row box. The rules would cross the
// descenders, so the cell answers ErrTooSmall. The Sticky cell and the former
// 260 × 120 cell still draw.
func TestBalanceRowFloorRejects(t *testing.T) {
	e := flowFixture(t, "flow_two_loadpoints")
	small := widgetRequest("balance", image.Pt(800, 57), 39, 2)
	if err := e.Render(e.req, small, render.NewCanvas(800, 57, 4)); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("a 800x57 balance at the e1001 body: error = %v, want ErrTooSmall", err)
	}
	for _, tc := range []struct {
		name string
		body float64
		cell image.Point
		pad  int
	}{
		{"Sticky", 52.48, image.Pt(800, 421), 15},
		{"former minimum", 16, image.Pt(260, 120), 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !hasInk(renderWidget(t, e, widgetRequest("balance", tc.cell, tc.body, tc.pad))) {
				t.Errorf("the balance in %v is empty", tc.cell)
			}
		})
	}
}

// TestBalanceThresholdsKeepTheirBranch renders the balance at the former
// 260 × 120 minimum at 100 % and at the doubled 520 × 240 cell at 200 %. Both
// draw the same rows, because the table follows the body text.
func TestBalanceThresholdsKeepTheirBranch(t *testing.T) {
	var rules []int
	for _, tc := range []struct {
		name string
		body float64
		cell image.Point
		pad  int
	}{
		{"100 %", 16, image.Pt(260, 120), 2},
		{"200 %", 32, image.Pt(520, 240), 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := flowFixture(t, "flow_two_loadpoints")
			img := renderWidget(t, e, widgetRequest("balance", tc.cell, tc.body, tc.pad))
			if !hasInk(img) {
				t.Fatal("the balance at the former minimum cell is empty")
			}
			rules = append(rules, fullWidthRows(img))
		})
	}
	if len(rules) == 2 && rules[0] != rules[1] {
		t.Errorf("the balance draws %d row rules at 100 %% and %d at 200 %%", rules[0], rules[1])
	}
	if len(rules) > 0 && rules[0] == 0 {
		t.Error("the balance draws no row rule")
	}
}

// TestFlowDrawnMinimum finds the smallest width at a fixed height and the
// smallest height at a fixed width that still draw the flow. The floor is a
// property of the drawing, not of the body text: one pixel less rejects.
func TestFlowDrawnMinimum(t *testing.T) {
	e := flowFixture(t, "flow_two_loadpoints")
	draws := func(width, height int) bool {
		w := widgetRequest("flow", image.Pt(width, height), 16, 2)
		err := e.Render(e.req, w, render.NewCanvas(width, height, 4))
		if err != nil && !errors.Is(err, plugin.ErrTooSmall) {
			t.Fatalf("a %dx%d flow: %v", width, height, err)
		}
		return err == nil
	}
	smallest := func(from, to int, size func(int) image.Point) int {
		for n := from; n <= to; n++ {
			p := size(n)
			if draws(p.X, p.Y) {
				return n
			}
		}
		t.Fatalf("no flow draws between %d and %d", from, to)
		return 0
	}
	minW := smallest(40, 240, func(n int) image.Point { return image.Pt(n, 180) })
	if !hasInk(renderWidget(t, e, widgetRequest("flow", image.Pt(minW, 180), 16, 2))) {
		t.Errorf("the flow at its minimum width %d is empty", minW)
	}
	if draws(minW-1, 180) {
		t.Errorf("a %dx180 flow draws below the minimum width %d", minW-1, minW)
	}
	minH := smallest(40, 180, func(n int) image.Point { return image.Pt(240, n) })
	if !hasInk(renderWidget(t, e, widgetRequest("flow", image.Pt(240, minH), 16, 2))) {
		t.Errorf("the flow at its minimum height %d is empty", minH)
	}
	if draws(240, minH-1) {
		t.Errorf("a 240x%d flow draws below the minimum height %d", minH-1, minH)
	}
}

// TestFlowLoadpointRowFloor checks the row floor of the flow. A 133 × 180 cell
// cannot hold a charger row at one text line, so a flow with loadpoints answers
// ErrTooSmall. The same cell without loadpoints draws, and 240 × 180 holds a
// row with one or no loadpoint.
func TestFlowLoadpointRowFloor(t *testing.T) {
	e := flowFixture(t, "flow_two_loadpoints")
	e.cur.Loadpoints[2].Charging = true
	e.cur.Loadpoints[2].ChargePower = 1500
	narrow := widgetRequest("flow", image.Pt(133, 180), 16, 2)
	if err := e.Render(e.req, narrow, render.NewCanvas(133, 180, 4)); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("a 133x180 flow with loadpoints: error = %v, want ErrTooSmall", err)
	}

	none := flowFixture(t, "flow_no_loadpoint")
	if !hasInk(renderWidget(t, none, narrow)) {
		t.Error("the narrow flow without loadpoints is empty")
	}
	for _, tc := range []struct {
		name string
		e    *evcc
	}{
		{"with one loadpoint", flowFixture(t, "flow_import")},
		{"without loadpoints", none},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !hasInk(renderWidget(t, tc.e, widgetRequest("flow", image.Pt(240, 180), 16, 2))) {
				t.Error("the 240x180 flow is empty")
			}
		})
	}
}

// TestFlowThresholdsKeepTheirBranch renders the flow at the former 240 × 180
// minimum at 100 % and at the doubled 480 × 360 cell at 200 %. The graphic
// scale doubles the diagram, so both cells draw.
func TestFlowThresholdsKeepTheirBranch(t *testing.T) {
	for _, tc := range []struct {
		name string
		body float64
		cell image.Point
		pad  int
	}{
		{"100 %", 16, image.Pt(240, 180), 2},
		{"200 %", 32, image.Pt(480, 360), 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := flowFixture(t, "flow_two_loadpoints")
			e.cur.Loadpoints[2].Charging = true
			e.cur.Loadpoints[2].ChargePower = 1500
			img := renderWidget(t, e, widgetRequest("flow", tc.cell, tc.body, tc.pad))
			if ink := countInk(img); ink < tc.cell.X*tc.cell.Y/100 {
				t.Errorf("the flow at %v draws only %d pixels", tc.cell, ink)
			}
		})
	}
}

// TestFlowStickyCellDraws renders the flow in the Sticky's 800 × 421 cell at
// text_scale 3.28 (body 52.48). The old 15 × 11.25 body gate rejected the cell,
// although the diagram's own geometry fits.
func TestFlowStickyCellDraws(t *testing.T) {
	e := flowFixture(t, "flow_two_loadpoints")
	e.cur.Loadpoints[2].Charging = true
	e.cur.Loadpoints[2].ChargePower = 1500
	cell := image.Pt(800, 421)
	img := renderWidget(t, e, widgetRequest("flow", cell, 52.48, 15))
	if ink := countInk(img); ink < cell.X*cell.Y/100 {
		t.Errorf("the Sticky flow draws only %d pixels", ink)
	}
}

// balanceMinimumCell returns the cell that holds the table's measured content
// box at a body text and a cell padding.
func balanceMinimumCell(t *testing.T, e *evcc, body float64, pad int) image.Point {
	t.Helper()
	left, right := e.balanceRows(e.balanceNow())
	w, h := balanceMinimum(body, left, right)
	return image.Pt(w+2*pad, h+2*pad)
}

// TestChartDropsChromeBeforeTooSmall checks the chart fallback: a short cell
// drops optional chrome and still plots, while a cell with no readable plot
// answers ErrTooSmall instead of leaving a heading-only image.
func TestChartDropsChromeBeforeTooSmall(t *testing.T) {
	e := periodFixture(t)
	for _, tc := range []struct {
		name    string
		body    float64
		cell    image.Point
		pad     int
		wantErr bool
	}{
		{"short 100 %", 16, image.Pt(100, 45), 4, false},
		{"short 200 %", 32, image.Pt(200, 90), 9, false},
		{"short e1001 pane", 29.6, image.Pt(400, 87), 8, false},
		{"no plot", 16, image.Pt(100, 30), 4, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := widgetRequest("chart", tc.cell, tc.body, tc.pad)
			img := render.NewCanvas(tc.cell.X, tc.cell.Y, 4)
			err := e.Render(e.req, w, img)
			if tc.wantErr {
				if !errors.Is(err, plugin.ErrTooSmall) {
					t.Fatalf("%s: error = %v, want ErrTooSmall", tc.name, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if !hasInk(img) {
				t.Errorf("%s: the chart is empty", tc.name)
			}
		})
	}

	// A cell that holds the doubled minimum plots a full chart at both scales.
	if !hasInk(renderWidget(t, e, widgetRequest("chart", image.Pt(400, 300), 16, 4))) {
		t.Error("the 100 % chart is empty")
	}
	if !hasInk(renderWidget(t, e, widgetRequest("chart", image.Pt(800, 600), 32, 9))) {
		t.Error("the 200 % chart is empty")
	}
}

// TestForecastPlotThresholdKeepsItsBranch checks the plot minimum of the
// forecast. The 200 % cell has a plot of 36 px, above the former absolute
// 20 px but below the doubled 40 px, so it rejects at both scales.
func TestForecastPlotThresholdKeepsItsBranch(t *testing.T) {
	e := flowFixture(t, "flow_two_loadpoints")
	for _, tc := range []struct {
		name string
		body float64
		cell image.Point
		pad  int
	}{
		{"100 %", 16, image.Pt(100, 45), 4},
		{"200 %", 32, image.Pt(200, 90), 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := widgetRequest("forecast", tc.cell, tc.body, tc.pad)
			err := e.Render(e.req, w, render.NewCanvas(tc.cell.X, tc.cell.Y, 4))
			if !errors.Is(err, plugin.ErrTooSmall) {
				t.Errorf("a %dx%d forecast at a body of %v: error = %v, want ErrTooSmall",
					tc.cell.X, tc.cell.Y, tc.body, err)
			}
		})
	}
	if !hasInk(renderWidget(t, e, widgetRequest("forecast", image.Pt(400, 300), 16, 4))) {
		t.Error("the 100 % forecast is empty")
	}
	if !hasInk(renderWidget(t, e, widgetRequest("forecast", image.Pt(800, 600), 32, 9))) {
		t.Error("the 200 % forecast is empty")
	}
}

// widgetRequest builds one widget in a cell at a body text size.
func widgetRequest(name string, cell image.Point, body float64, pad int) plugin.WidgetRequest {
	return plugin.WidgetRequest{Widget: name, Layout: plugin.Layout{
		Cell:      plugin.CellSize{Width: cell.X, Height: cell.Y},
		PaddingPx: pad, RulePx: 1, BodyPx: body,
	}}
}

// renderWidget draws a widget that must fit and returns its canvas.
func renderWidget(t *testing.T, e *evcc, w plugin.WidgetRequest) *image.Paletted {
	t.Helper()
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	if err := e.Render(e.req, w, img); err != nil {
		t.Fatalf("%s in %dx%d at a body of %v: %v",
			w.Widget, w.Layout.Cell.Width, w.Layout.Cell.Height, w.Layout.BodyPx, err)
	}
	return img
}

// fullWidthRows counts rules that span almost the whole image, the row
// separators of the balance.
func fullWidthRows(img *image.Paletted) int {
	white := uint8(len(img.Palette) - 1)
	rows := 0
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		run := 0
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) == white {
				run = 0
				continue
			}
			run++
			if run*20 >= img.Rect.Dx()*19 {
				rows++
				break
			}
		}
	}
	return rows
}
