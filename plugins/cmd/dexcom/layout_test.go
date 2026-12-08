package main

import (
	"errors"
	"image"
	"math"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// scaleLayout builds the layout of a display: a body of 16 px takes 8 px of
// padding and a one-pixel rule, so 200 % doubles all three.
func scaleLayout(width, height int, body float64) plugin.Layout {
	return plugin.Layout{
		Cell:      plugin.CellSize{Width: width, Height: height},
		BodyPx:    body,
		PaddingPx: int(math.Round(body / 2)),
		RulePx:    max(1, int(math.Round(body/16))),
	}
}

// The shares reproduce the former absolute values at a body of 16 px and
// double at 200 %. They cover the minimums and the gates that decide whether
// optional content is drawn.
func TestMinimumSharesFollowTheBody(t *testing.T) {
	cases := []struct {
		name       string
		share      float64
		at16, at32 int
	}{
		{"glucose width", minGlucoseWidthShare, 40, 80},
		{"glucose height", minGlucoseHeightShare, 30, 60},
		{"glucose band labels", glucoseBandLabelHeightShare, 100, 200},
		{"graph width", minGraphWidthShare, 60, 120},
		{"graph height", minGraphHeightShare, 40, 80},
		{"graph plot width", minGraphPlotWidthShare, 20, 40},
		{"graph plot height", minGraphPlotHeightShare, 20, 40},
		{"agp width", minAGPWidthShare, 200, 400},
		{"agp height", minAGPHeightShare, 110, 220},
		{"agp plot width", minAGPPlotWidthShare, 60, 120},
		{"agp plot height", minAGPPlotHeightShare, 40, 80},
		{"ranges width", minRangesWidthShare, 160, 320},
		{"ranges height", minRangesHeightShare, 36, 72},
		{"ranges room", minRangesRoomShare, 12, 24},
		{"ranges title height", rangesTitleHeightShare, 78, 156},
		{"ranges title width", rangesWideShare, 400, 800},
		{"legend column", rangesLegendColumnShare, 110, 220},
		{"legend width", minRangeLegendWidthShare, 40, 80},
		{"legend row", rangeLegendRowShare, 5, 10},
		{"bar height", minRangesBarHeightShare, 14, 28},
		{"bar height cap", maxRangesBarHeightShare, 44, 88},
		{"bar width", minRangesBarWidthShare, 16, 32},
		{"bar width cap", maxRangesBarWidthShare, 56, 112},
		{"column gap", rangesColumnGapShare, 8, 16},
		{"sign", minSignShare, 24, 48},
	}
	for _, c := range cases {
		if got := bodyPx(16, c.share); got != c.at16 {
			t.Errorf("%s at a body of 16 px = %d, want %d", c.name, got, c.at16)
		}
		if got := bodyPx(32, c.share); got != c.at32 {
			t.Errorf("%s at a body of 32 px = %d, want %d", c.name, got, c.at32)
		}
	}
	// A length never vanishes, even in a tiny cell.
	if got := bodyPx(0.1, 0.01); got != minInkPx {
		t.Errorf("a tiny share = %d px, want the floor %d", got, minInkPx)
	}
}

// renderWidget draws one widget into a cell of the given layout.
func renderWidget(t *testing.T, d *dexcom, req *plugin.Request, widget string, args map[string]any, width, height int, body float64) *image.Paletted {
	t.Helper()
	img := render.NewCanvas(width, height, 4)
	w := plugin.WidgetRequest{Widget: widget, Layout: scaleLayout(width, height, body), Args: args}
	if err := d.Render(req, w, img); err != nil {
		t.Fatalf("%s at %dx%d with a body of %v px: %v", widget, width, height, body, err)
	}
	if inkCount(img) == 0 {
		t.Fatalf("%s at %dx%d with a body of %v px drew nothing", widget, width, height, body)
	}
	return img
}

// inkBlocks marks the blocks of a coarse grid that hold ink, so a dropped
// title, legend or plot shows as a missing block.
func inkBlocks(img *image.Paletted, cols, rows int) []bool {
	out := make([]bool, cols*rows)
	white := uint8(len(img.Palette) - 1)
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) == white {
				continue
			}
			col := (x - img.Rect.Min.X) * cols / img.Rect.Dx()
			row := (y - img.Rect.Min.Y) * rows / img.Rect.Dy()
			out[row*cols+col] = true
		}
	}
	return out
}

// inkRowRuns returns the runs of rows that hold ink, in order. A text line,
// the bar and each legend row form one run, so the count names the content.
func inkRowRuns(img *image.Paletted) [][2]int {
	white := uint8(len(img.Palette) - 1)
	var runs [][2]int
	start := -1
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		ink := false
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				ink = true
				break
			}
		}
		if ink && start < 0 {
			start = y
		}
		if !ink && start >= 0 {
			runs = append(runs, [2]int{start, y - 1})
			start = -1
		}
	}
	if start >= 0 {
		runs = append(runs, [2]int{start, img.Rect.Max.Y - 1})
	}
	return runs
}

// barRun returns the tallest ink row run, which is the ranges bar. The bar is
// many times taller than a text line.
func barRun(runs [][2]int) [2]int {
	bar := runs[0]
	for _, r := range runs[1:] {
		if r[1]-r[0] > bar[1]-bar[0] {
			bar = r
		}
	}
	return bar
}

// A widget at 200 % draws the same content in the same places as at 100 %:
// every block of a coarse grid carries ink at both scales. The boundary tests
// below check the branches that a minimum or a gate decides.
func TestWidgetsKeepTheLayoutScale(t *testing.T) {
	now := time.Date(2026, 11, 27, 20, 0, 0, 0, time.UTC)
	d := &dexcom{unit: unitMGDL, set: map[string]float64{}}
	d.readings = foldSeries(now, 14)
	req := &plugin.Request{Language: "de", Timezone: "UTC", Now: now}

	widgets := []struct {
		name string
		args map[string]any
	}{
		{"glucose", map[string]any{"sign": "solid"}},
		{"graph", nil},
		{"agp", nil},
		{"ranges", nil},
		{"values", map[string]any{"values": []any{"now", "avg", "in-band", "cv", "gmi", "band"}}},
	}
	for _, wg := range widgets {
		small := renderWidget(t, d, req, wg.name, wg.args, 800, 480, 16)
		large := renderWidget(t, d, req, wg.name, wg.args, 1600, 960, 32)
		smallBlocks, largeBlocks := inkBlocks(small, 12, 8), inkBlocks(large, 12, 8)
		for i := range smallBlocks {
			if smallBlocks[i] != largeBlocks[i] {
				t.Errorf("%s: block %d holds ink %v at 100 %% and %v at 200 %%",
					wg.name, i, smallBlocks[i], largeBlocks[i])
				break
			}
		}
	}
}

// A cell just below the minimum stays too small when it doubles with the body,
// so a page never gains a widget branch at 200 %.
func TestWidgetMinimumsScale(t *testing.T) {
	now := time.Date(2026, 11, 27, 20, 0, 0, 0, time.UTC)
	d := &dexcom{unit: unitMGDL, set: map[string]float64{}}
	d.readings = foldSeries(now, 14)
	req := &plugin.Request{Language: "de", Timezone: "UTC", Now: now}
	cases := []struct {
		widget         string
		smallW, smallH int
		largeW, largeH int
	}{
		{"glucose", 55, 45, 110, 90},
		{"graph", 75, 55, 150, 110},
		{"agp", 215, 125, 430, 250},
		{"ranges", 175, 51, 350, 102},
	}
	for _, c := range cases {
		for _, size := range []struct {
			body          float64
			width, height int
		}{
			{16, c.smallW, c.smallH},
			{32, c.largeW, c.largeH},
		} {
			img := render.NewCanvas(size.width, size.height, 4)
			w := plugin.WidgetRequest{Widget: c.widget, Layout: scaleLayout(size.width, size.height, size.body)}
			err := d.Render(req, w, img)
			if !errors.Is(err, plugin.ErrTooSmall) {
				t.Errorf("%s at %dx%d with a body of %v px = %v, want ErrTooSmall",
					c.widget, size.width, size.height, size.body, err)
			}
		}
	}
}

// The smiley and the column legend drop below the same share of the body text
// at both scales.
func TestSignAndLegendMinimumsScale(t *testing.T) {
	if minSign(16) != 24 || minSign(32) != 48 {
		t.Errorf("minSign = %d and %d, want 24 and 48", minSign(16), minSign(32))
	}
	hasInk := func(img *image.Paletted) bool { return inkCount(img) > 0 }
	for _, tc := range []struct {
		body  float64
		width int
		ink   bool
	}{
		{16, 23, false},
		{16, 24, true},
		{32, 47, false},
		{32, 48, true},
	} {
		img := render.NewCanvas(tc.width, tc.width, 4)
		drawSign(img, img.Rect, "high", false, ink, tc.body)
		if got := hasInk(img); got != tc.ink {
			t.Errorf("a %d px sign at a body of %v px drew %v, want %v", tc.width, tc.body, got, tc.ink)
		}
	}

	shares := []rangeShare{
		{label: "<55", share: 5, kind: rangeVeryLow},
		{label: "55–69", share: 10, kind: rangeLow},
		{label: "70–180", share: 70, kind: rangeTarget},
		{label: "181–250", share: 10, kind: rangeHigh},
		{label: ">250", share: 5, kind: rangeVeryHigh},
	}
	for _, tc := range []struct {
		body          float64
		width, height int
		ink           bool
	}{
		{16, 63, 60, false},
		{16, 64, 60, true},
		{32, 127, 120, false},
		{32, 128, 120, true},
	} {
		img := render.NewCanvas(tc.width, tc.height, 4)
		rangesColumn(img, img.Rect, shares, render.MinSize, tc.body)
		if got := hasInk(img); got != tc.ink {
			t.Errorf("a %d px column legend at a body of %v px drew %v, want %v",
				tc.width, tc.body, got, tc.ink)
		}
	}

	for _, tc := range []struct {
		body          float64
		width, height int
		ink           bool
	}{
		{16, 800, 21, false},
		{16, 800, 22, true},
		{32, 1600, 33, false},
		{32, 1600, 34, true},
	} {
		img := render.NewCanvas(tc.width, tc.height, 4)
		rangesBar(img, img.Rect, shares, render.MinSize, tc.body)
		if got := hasInk(img); got != tc.ink {
			t.Errorf("a %d px bar room at a body of %v px drew %v, want %v",
				tc.height, tc.body, got, tc.ink)
		}
	}
}

// rangesFrame builds a dexcom with two weeks of readings for the gate tests.
func rangesFrame(t *testing.T) (*dexcom, *plugin.Request) {
	t.Helper()
	now := time.Date(2026, 11, 27, 20, 0, 0, 0, time.UTC)
	d := &dexcom{unit: unitMGDL, set: map[string]float64{}}
	d.readings = foldSeries(now, 14)
	return d, &plugin.Request{Language: "de", Timezone: "UTC", Now: now}
}

// The title and the unit of the ranges follow the body text: the 78 px gate at
// a body of 16 px becomes 156 px at 32 px. A render just below and just above
// the gate draws the same title and unit at both scales.
func TestRangesTitleGateScales(t *testing.T) {
	d, req := rangesFrame(t)
	for _, tc := range []struct {
		name          string
		body          float64
		width, height int
		title         bool
	}{
		{"below at 100 %", 16, 800, 93, false},
		{"above at 100 %", 16, 800, 94, true},
		{"below at 200 %", 32, 1600, 186, false},
		{"above at 200 %", 32, 1600, 188, true},
	} {
		img := renderWidget(t, d, req, "ranges", nil, tc.width, tc.height, tc.body)
		// One body height covers the title row at both scales. A short cell
		// starts its bar below that band.
		band := bodyPx(tc.body, 1)
		title := hasInk(img, image.Rect(0, 0, tc.width/2, band))
		unit := hasInk(img, image.Rect(tc.width/2, 0, tc.width, band))
		if title != tc.title || unit != tc.title {
			t.Errorf("%s: title %v, unit %v, want %v", tc.name, title, unit, tc.title)
		}
	}
}

// The low and high labels of the glucose band bar follow the body text: the
// 100 px gate at a body of 16 px becomes 200 px at 32 px. A render just below
// and just above the gate draws the labels at both scales.
func TestGlucoseBandLabelGateScales(t *testing.T) {
	d, req := rangesFrame(t)
	for _, tc := range []struct {
		name          string
		body          float64
		width, height int
		labels        bool
	}{
		{"below at 100 %", 16, 800, 115, false},
		{"above at 100 %", 16, 800, 116, true},
		{"below at 200 %", 32, 1600, 230, false},
		{"above at 200 %", 32, 1600, 232, true},
	} {
		img := renderWidget(t, d, req, "glucose", nil, tc.width, tc.height, tc.body)
		runs := inkRowRuns(img)
		// The age, the value, the sub line and the bar are four runs. The two
		// labels add one run directly above the bar.
		want := 4
		if tc.labels {
			want = 5
		}
		if len(runs) != want {
			t.Errorf("%s: %d ink runs, want %d: %v", tc.name, len(runs), want, runs)
			continue
		}
		if !tc.labels {
			continue
		}
		label := runs[len(runs)-2]
		if !hasInk(img, image.Rect(0, label[0], tc.width/2, label[1]+1)) ||
			!hasInk(img, image.Rect(tc.width/2, label[0], tc.width, label[1]+1)) {
			t.Errorf("%s: the low and high labels are not on both sides: %v", tc.name, label)
		}
	}
}

// The legend of the ranges bar takes one column per 110 px of cell width at a
// body of 16 px and per 220 px at 32 px. A render just below and just above
// the gate draws the same column count at both scales, and the bar grows with
// the cell instead of a fixed height.
func TestRangesLegendColumnGateScales(t *testing.T) {
	d, req := rangesFrame(t)
	shares, _ := rangeShares(d.readings, req.Now, 14, defaults(unitMGDL), "de")
	bars := make(map[string]int)
	for _, tc := range []struct {
		name          string
		body          float64
		width, height int
		cols          int
	}{
		{"below at 100 %", 16, 235, 200, 1},
		{"above at 100 %", 16, 236, 200, 2},
		{"below at 200 %", 32, 471, 400, 1},
		{"above at 200 %", 32, 472, 400, 2},
	} {
		img := renderWidget(t, d, req, "ranges", nil, tc.width, tc.height, tc.body)
		runs := inkRowRuns(img)
		bar := barRun(runs)
		bars[tc.name] = bar[1] - bar[0] + 1
		// The runs below the bar are the legend rows. With five entries one
		// column gives five rows and two columns give three.
		rows := 0
		for _, r := range runs {
			if r[0] > bar[1] {
				rows++
			}
		}
		if rows == 0 {
			t.Errorf("%s: no legend rows below the bar", tc.name)
			continue
		}
		if got := (len(shares) + rows - 1) / rows; got != tc.cols {
			t.Errorf("%s: %d legend rows give %d columns, want %d", tc.name, rows, got, tc.cols)
		}
	}
	// The same side at both scales draws a bar of proportional height, so the
	// 14..44 px bracket at a body of 16 px does not flatten the 200 % bar.
	for _, pair := range [][2]string{
		{"below at 100 %", "below at 200 %"},
		{"above at 100 %", "above at 200 %"},
	} {
		ratio := float64(bars[pair[1]]) / float64(bars[pair[0]])
		if ratio < 1.7 || ratio > 2.3 {
			t.Errorf("%s: the bar grew by %.2f from %d to %d px, want about 2",
				pair[1], ratio, bars[pair[0]], bars[pair[1]])
		}
	}
}

// The bar of the ranges column keeps its shape at 200 %: the width and the
// gap follow the body text instead of a fixed 16, 56 and 8 px.
func TestRangesColumnShapeScales(t *testing.T) {
	d, req := rangesFrame(t)
	// Every range holds readings, so the top of the bar is a solid segment and
	// its width reads in one row.
	d.readings = rangeSeries(req.Now, map[float64]int{50: 50, 65: 50, 120: 300, 200: 50, 280: 50})
	widthAt := func(width, height int, body float64) (barW, gap int) {
		img := renderWidget(t, d, req, "ranges", nil, width, height, body)
		b := img.Rect.Inset(scaleLayout(width, height, body).PaddingPx)
		// A row near the top of the bar lies in the very high segment, so the
		// bar is solid there and its width reads in one run.
		y := b.Min.Y + b.Dy()/20
		x := b.Min.X
		for x < b.Max.X && img.ColorIndexAt(x, y) != uint8(len(img.Palette)-1) {
			x++
		}
		barW = x - b.Min.X
		// The first ink right of the bar below the title row is the first
		// legend swatch.
		legend := b.Max.X
		for px := x; px < b.Max.X; px++ {
			for py := b.Min.Y + bodyPx(body, 2); py < b.Max.Y; py++ {
				if img.ColorIndexAt(px, py) != uint8(len(img.Palette)-1) {
					legend = px
					break
				}
			}
			if legend < b.Max.X {
				break
			}
		}
		return barW, legend - x
	}
	smallW, smallGap := widthAt(400, 600, 16)
	largeW, largeGap := widthAt(800, 1200, 32)
	if smallW != 56 || largeW != 112 {
		t.Errorf("the column bar width = %d and %d px, want 56 and 112", smallW, largeW)
	}
	if smallGap != 8 || largeGap < 16 {
		t.Errorf("the column gap = %d and %d px, want 8 and at least 16", smallGap, largeGap)
	}
}
