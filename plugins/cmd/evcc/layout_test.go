package main

import (
	"errors"
	"image"
	"testing"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// The thresholds of the balance, the flow and the charts follow the body
// text, so 100 % on a cell and 200 % on the doubled cell and body pick the
// same branch (ADR 0208). The former absolute values stay the values at a
// body of 16 px.
func TestLayoutThresholdsScaleWithTheBody(t *testing.T) {
	for _, tc := range []struct {
		name  string
		share float64
		at16  int
		at32  int
	}{
		{"balance cell width", balanceCellWidthShare, 260, 520},
		{"balance cell height", balanceCellHeightShare, 120, 240},
		{"balance box width", balanceBoxWidthShare, 240, 480},
		{"balance box height", balanceBoxHeightShare, 100, 200},
		{"balance row", balanceRowShare, 18, 36},
		{"flow cell width", flowCellWidthShare, 240, 480},
		{"flow cell height", flowCellHeightShare, 180, 360},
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

// TestBalanceThresholdsKeepTheirBranch renders the balance at the smallest
// accepted cell at 100 % and 200 %. One pixel less rejects at both scales and
// both draw the same rows.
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
				t.Fatal("the balance at the minimum cell is empty")
			}
			for _, below := range []image.Point{
				{tc.cell.X - 1, tc.cell.Y},
				{tc.cell.X, tc.cell.Y - 1},
			} {
				w := widgetRequest("balance", below, tc.body, tc.pad)
				err := e.Render(e.req, w, render.NewCanvas(below.X, below.Y, 4))
				if !errors.Is(err, plugin.ErrTooSmall) {
					t.Errorf("a %dx%d balance at a body of %v: error = %v, want ErrTooSmall",
						below.X, below.Y, tc.body, err)
				}
			}
			// The content box below the padding is 240 × 100 px at 100 %.
			w := widgetRequest("balance", tc.cell, tc.body, scaledLength(tc.body, 0.6875))
			err := e.Render(e.req, w, render.NewCanvas(tc.cell.X, tc.cell.Y, 4))
			if !errors.Is(err, plugin.ErrTooSmall) {
				t.Errorf("a narrow content box at a body of %v: error = %v, want ErrTooSmall", tc.body, err)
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

// TestBalanceRowGateKeepsItsBranch renders the balance through the widget at
// a content box of exactly 240 × 100 px at 100 % and 480 × 200 px at 200 %.
// Both leave a row below 18 and 36 px, so both reject; the former absolute
// 18 px gate accepted the 200 % case. Five pixels more height pass the row
// gate at both scales, so the rejection is the row and not the cell.
func TestBalanceRowGateKeepsItsBranch(t *testing.T) {
	for _, tc := range []struct {
		name string
		body float64
		cell image.Point
		pad  int
	}{
		{"100 %", 16, image.Pt(260, 120), 10},
		{"200 %", 32, image.Pt(520, 240), 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := flowFixture(t, "flow_two_loadpoints")
			w := widgetRequest("balance", tc.cell, tc.body, tc.pad)
			err := e.Render(e.req, w, render.NewCanvas(tc.cell.X, tc.cell.Y, 4))
			if !errors.Is(err, plugin.ErrTooSmall) {
				t.Errorf("a %dx%d balance with a %dx%d content box at a body of %v: error = %v, want ErrTooSmall",
					tc.cell.X, tc.cell.Y, tc.cell.X-2*tc.pad, tc.cell.Y-2*tc.pad, tc.body, err)
			}
			higher := image.Pt(tc.cell.X, tc.cell.Y+5)
			if !hasInk(renderWidget(t, e, widgetRequest("balance", higher, tc.body, tc.pad))) {
				t.Error("the balance with room for its rows is empty")
			}
		})
	}
}

// TestFlowThresholdsKeepTheirBranch renders the flow at the smallest accepted
// cell at 100 % and 200 %. One pixel less rejects at both scales.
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
			img := renderWidget(t, e, widgetRequest("flow", tc.cell, tc.body, tc.pad))
			if ink := countInk(img); ink < tc.cell.X*tc.cell.Y/100 {
				t.Errorf("the flow at the minimum cell draws only %d pixels", ink)
			}
			for _, below := range []image.Point{
				{tc.cell.X - 1, tc.cell.Y},
				{tc.cell.X, tc.cell.Y - 1},
			} {
				w := widgetRequest("flow", below, tc.body, tc.pad)
				err := e.Render(e.req, w, render.NewCanvas(below.X, below.Y, 4))
				if !errors.Is(err, plugin.ErrTooSmall) {
					t.Errorf("a %dx%d flow at a body of %v: error = %v, want ErrTooSmall",
						below.X, below.Y, tc.body, err)
				}
			}
		})
	}
}

// TestChartPlotThresholdKeepsItsBranch checks the plot minimum of the chart.
// The 200 % cell has a plot of 37 px, above the former absolute 30 px but
// below the doubled 60 px, so it draws no plot at either scale.
func TestChartPlotThresholdKeepsItsBranch(t *testing.T) {
	e := periodFixture(t)
	small := renderWidget(t, e, widgetRequest("chart", image.Pt(100, 45), 16, 4))
	if ink := inkIn(small, image.Rect(0, 22, 100, 45)); ink != 0 {
		t.Errorf("the 100 %% chart plotted %d pixels below the title", ink)
	}
	large := renderWidget(t, e, widgetRequest("chart", image.Pt(200, 90), 32, 9))
	if ink := inkIn(large, image.Rect(0, 45, 200, 90)); ink != 0 {
		t.Errorf("the 200 %% chart plotted %d pixels below the title", ink)
	}

	// A cell that holds the doubled minimum plots at both scales.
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
