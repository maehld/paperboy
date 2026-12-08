package main

import (
	"errors"
	"image"
	"testing"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// cellWidth and cellHeight are one cell of the reference grid on the e1001
// display (800x480 at 125 ppi).
const (
	cellWidth  = 800 / 6
	cellHeight = 480 / 8
	textPx     = 16.0 * 125.0 / 72.0
)

// drawWidget draws one widget into a canvas of the cell size.
func drawWidget(t *testing.T, v *vicare, name string, w, h int, args map[string]any) (*image.Paletted, error) {
	t.Helper()
	return drawWidgetLayout(t, v, name, w, h, 8, 1, textPx, args)
}

// drawWidgetLayout draws one widget with an explicit layout, such as a cell at
// 200 %.
func drawWidgetLayout(t *testing.T, v *vicare, name string, w, h, pad, rule int, body float64, args map[string]any) (*image.Paletted, error) {
	t.Helper()
	img := render.NewCanvas(w, h, 4)
	req := plugin.WidgetRequest{Widget: name, Layout: plugin.Layout{
		Cell: plugin.CellSize{Width: w, Height: h}, PaddingPx: pad, RulePx: rule, BodyPx: body,
	}, Args: args}
	return img, v.Render(v.req, req, img)
}

// ink counts the pixels that are not white.
func ink(img *image.Paletted) int {
	white := uint8(len(img.Palette) - 1)
	n := 0
	for _, p := range img.Pix {
		if p != white {
			n++
		}
	}
	return n
}

// inkBoxIn returns the bounding box of the pixels that are not white inside r.
func inkBoxIn(img *image.Paletted, r image.Rectangle) image.Rectangle {
	white := uint8(len(img.Palette) - 1)
	box := image.Rectangle{}
	for y := max(r.Min.Y, img.Rect.Min.Y); y < min(r.Max.Y, img.Rect.Max.Y); y++ {
		for x := max(r.Min.X, img.Rect.Min.X); x < min(r.Max.X, img.Rect.Max.X); x++ {
			if img.ColorIndexAt(x, y) != white {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return box
}

func TestRenderEveryWidgetAtEverySize(t *testing.T) {
	for _, lang := range []string{"de", "en"} {
		v := testPlugin(t, lang)
		for _, wi := range v.Describe().Widgets {
			for _, span := range wi.Sizes {
				w, h := span.Columns*cellWidth, span.Rows*cellHeight
				img, err := drawWidget(t, v, wi.Widget, w, h, nil)
				if err != nil {
					t.Fatalf("%s %dx%d (%s): %v", wi.Widget, w, h, lang, err)
				}
				if n := ink(img); n < 30 {
					t.Errorf("%s %dx%d (%s): only %d ink pixels", wi.Widget, w, h, lang, n)
				}
			}
		}
	}
}

func TestRenderTextAndImageWidgetsOnOneBit(t *testing.T) {
	v := testPlugin(t, "de")
	img := render.NewCanvas(400, 120, 2)
	err := v.Render(v.req, plugin.WidgetRequest{Widget: "curve", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 120},
		PaddingPx: 8, RulePx: 1, BodyPx: textPx}}, img)
	if err != nil {
		t.Fatal(err)
	}
	if ink(img) < 100 {
		t.Fatalf("only %d ink pixels", ink(img))
	}
}

func TestRenderTooSmall(t *testing.T) {
	v := testPlugin(t, "de")
	if _, err := drawWidget(t, v, "heating", 50, 30, nil); !errors.Is(err, plugin.ErrTooSmall) {
		t.Fatalf("err = %v", err)
	}
	if _, err := drawWidget(t, v, "curve", 80, 40, nil); !errors.Is(err, plugin.ErrTooSmall) {
		t.Fatalf("curve err = %v", err)
	}
}

// TestMinCellFollowsTheBody pins the former 40 × 24 px minimum as 2.5 × 1.5
// body texts: the same logical cell needs 80 × 48 px at 200 % (ADR 0208).
func TestMinCellFollowsTheBody(t *testing.T) {
	for _, tc := range []struct {
		name         string
		body         float64
		wantW, wantH int
	}{
		{"100 %", 16, 40, 24},
		{"200 %", 32, 80, 48},
		{"e1001", textPx, 70, 42},
	} {
		if w, h := minCell(tc.body); w != tc.wantW || h != tc.wantH {
			t.Errorf("%s: minCell(%v) = %d × %d, want %d × %d", tc.name, tc.body, w, h, tc.wantW, tc.wantH)
		}
	}
}

// TestRenderScalesWithTheBody draws the values widget in a full-width cell of
// the 800 × 480 page at 100 % and in the same cell of the 1600 × 960 page at
// 200 %. The minimum cell and the type follow the body text, so both show the
// same four values in 2 × 2 tiles (ADR 0208).
func TestRenderScalesWithTheBody(t *testing.T) {
	args := map[string]any{"values": []any{"outside", "room", "dhw", "boiler"}}
	var boxes [][4]image.Rectangle
	for _, tc := range []struct {
		name          string
		width, height int
		body          float64
		pad           int
	}{
		{"100 % on 800 × 480", 800, 120, 16, 4},
		{"200 % on 1600 × 960", 1600, 240, 32, 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := testPlugin(t, "de")
			img, err := drawWidgetLayout(t, v, "values", tc.width, tc.height, tc.pad, 1, tc.body, args)
			if err != nil {
				t.Fatal(err)
			}
			b := image.Rect(tc.pad, tc.pad, tc.width-tc.pad, tc.height-tc.pad)
			var got [4]image.Rectangle
			i := 0
			for row := 0; row < 2; row++ {
				for col := 0; col < 2; col++ {
					tile := image.Rect(
						b.Min.X+col*b.Dx()/2, b.Min.Y+row*b.Dy()/2,
						b.Min.X+(col+1)*b.Dx()/2, b.Min.Y+(row+1)*b.Dy()/2).Inset(3)
					if got[i] = inkBoxIn(img, tile); got[i].Empty() {
						t.Errorf("tile %d/%d is empty: %v", col, row, tile)
					}
					i++
				}
			}
			boxes = append(boxes, got)
		})
	}
	if len(boxes) < 2 {
		return
	}
	// Every tile keeps its label and value: its ink box doubles with the cell.
	assertBoxesDouble(t, boxes[0][:], boxes[1][:])
}

// TestHeatingStaysNarrowAtBothScales renders a 2 × 2 cell of the 800 × 480 page
// at 100 % and the same cell of the 1600 × 960 page at 200 %. The two-column
// gates follow the body text, so both keep the stacked hero with its facts
// below it (ADR 0208).
func TestHeatingStaysNarrowAtBothScales(t *testing.T) {
	var small, large []image.Rectangle
	for _, tc := range []struct {
		name          string
		width, height int
		body          float64
		pad           int
	}{
		{"100 % on 800 × 480", 266, 114, 16, 4},
		{"200 % on 1600 × 960", 532, 228, 32, 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := testPlugin(t, "de")
			b := image.Rect(tc.pad, tc.pad, tc.width-tc.pad, tc.height-tc.pad)
			if wide(b, design.NewScale(tc.body, b.Dy())) {
				t.Errorf("the 2 × 2 cell took the two-column branch: %v", b)
			}
			img, err := drawWidgetLayout(t, v, "heating", tc.width, tc.height, tc.pad, 1, tc.body, nil)
			if err != nil {
				t.Fatal(err)
			}
			// The stacked layout shows the hero above its facts.
			mid := b.Min.Y + b.Dy()/2
			boxes := []image.Rectangle{
				inkBoxIn(img, image.Rect(b.Min.X, b.Min.Y, b.Max.X, mid)),
				inkBoxIn(img, image.Rect(b.Min.X, mid, b.Max.X, b.Max.Y)),
			}
			for i, box := range boxes {
				if box.Empty() {
					t.Errorf("section %d is empty: %v", i, box)
				}
			}
			if small == nil {
				small = boxes
				return
			}
			large = boxes
		})
	}
	assertBoxesDouble(t, small, large)
}

// TestFactsColumnsFollowTheBody pins the two-column facts gate at 560 px and
// 1120 px. A wide cell at 200 % between the two values keeps one column; it
// must not fall back to the fixed 560 px threshold. A one-column layout keeps
// the fourth row, a two-column layout draws two rows of two facts (ADR 0208).
func TestFactsColumnsFollowTheBody(t *testing.T) {
	facts := []fact{{"A", "1"}, {"B", "2"}, {"C", "3"}, {"D", "4"}}
	for _, tc := range []struct {
		name  string
		body  float64
		width int
		cols  int
	}{
		{"559 px at 100 %", 16, 559, 1},
		{"560 px at 100 %", 16, 560, 2},
		{"1050 px at 200 %", 32, 1050, 1},
		{"1119 px at 200 %", 32, 1119, 1},
		{"1120 px at 200 %", 32, 1120, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := testPlugin(t, "de")
			s := design.NewScale(tc.body, 160)
			b := image.Rect(0, 0, tc.width, 160)
			img := render.NewCanvas(tc.width, 160, 4)
			v.factsSize(img, b, facts, s, s.Detail)
			lineH := int(s.Detail * 1.3)
			last := image.Rect(0, 3*lineH, tc.width, 4*lineH)
			if ink := !inkBoxIn(img, last).Empty(); ink != (tc.cols == 1) {
				t.Errorf("%d columns: the fourth row has ink = %v", tc.cols, ink)
			}
			if inkBoxIn(img, image.Rect(0, 0, tc.width, lineH)).Empty() {
				t.Error("the first row is empty")
			}
		})
	}
}

// TestRenderRejectsTheProportionalCellMinimum pins the relative minimum at the
// boundary. A 39 × 23 px cell at 100 % and a 78 × 46 px cell at 200 % are both
// below 2.5 × 1.5 body texts. The former fixed 40 × 24 px accepted the 200 %
// cell, and the widget draws once the guard is passed (ADR 0208).
func TestRenderRejectsTheProportionalCellMinimum(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
		body          float64
		pad           int
	}{
		{"100 %", 47, 31, 16, 4},
		{"200 %", 94, 62, 32, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := testPlugin(t, "de")
			w := plugin.WidgetRequest{Widget: "values", Layout: plugin.Layout{
				Cell: plugin.CellSize{Width: tc.width, Height: tc.height}, PaddingPx: tc.pad, RulePx: 1, BodyPx: tc.body,
			}, Args: map[string]any{"values": []any{"outside"}}}
			img := render.NewCanvas(tc.width, tc.height, 4)
			if err := v.Render(v.req, w, img); !errors.Is(err, plugin.ErrTooSmall) {
				t.Fatalf("err = %v, want %v", err, plugin.ErrTooSmall)
			}
			if tc.body != 32 {
				return
			}
			// The old fixed minimum let this cell through, and the widget
			// itself draws in it.
			img = render.NewCanvas(tc.width, tc.height, 4)
			b := img.Rect.Inset(tc.pad)
			if b.Dx() < 40 || b.Dy() < 24 {
				t.Fatalf("the old minimum rejected %v too", b)
			}
			if err := v.drawValues(w, img, b, design.NewScale(tc.body, b.Dy())); err != nil || ink(img) == 0 {
				t.Fatalf("the widget did not draw in %v: %v, %d ink pixels", b, err, ink(img))
			}
		})
	}
}

// assertBoxesDouble checks that every 100 % ink box repeats at twice the size
// in the 200 % image.
func assertBoxesDouble(t *testing.T, small, large []image.Rectangle) {
	t.Helper()
	for i := range small {
		if i >= len(large) || small[i].Empty() || large[i].Empty() {
			continue
		}
		for _, d := range []struct {
			name string
			a, b int
		}{
			{"width", small[i].Dx(), large[i].Dx()},
			{"height", small[i].Dy(), large[i].Dy()},
		} {
			if ratio := float64(d.b) / float64(d.a); ratio < 1.8 || ratio > 2.2 {
				t.Errorf("section %d %s: %d px at 100 %%, %d px at 200 %%", i, d.name, d.a, d.b)
			}
		}
	}
}

func TestRenderUnknownWidget(t *testing.T) {
	v := testPlugin(t, "de")
	if _, err := drawWidget(t, v, "nope", 400, 120, nil); !errors.Is(err, plugin.ErrUnknownWidget) {
		t.Fatalf("err = %v", err)
	}
}

func TestValuesWidgetRejectsAnUnknownKey(t *testing.T) {
	v := testPlugin(t, "de")
	if _, err := drawWidget(t, v, "values", 400, 160, map[string]any{"values": []any{"nope"}}); err == nil {
		t.Fatal("an unknown value must fail")
	}
}

func TestValuesWidgetLeavesMissingValuesOut(t *testing.T) {
	v := testPlugin(t, "de")
	v.cur.Circuits[0].RoomTarget = nil
	if _, err := drawWidget(t, v, "values", 400, 160, map[string]any{"values": []any{"room_target"}}); err != nil {
		t.Fatalf("a missing value must show a notice: %v", err)
	}
}

func TestHeatingFallsBackToTheRoomSetpoint(t *testing.T) {
	v := testPlugin(t, "de")
	v.cur.Circuits[0].Target = nil
	v.cur.Circuits[0].Supply = nil
	img, err := drawWidget(t, v, "heating", 400, 240, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ink(img) < 30 {
		t.Fatalf("only %d ink pixels", ink(img))
	}
}

func TestCurveInsideUsesTheRoomSetpoint(t *testing.T) {
	if got := curveInside(&circuit{RoomTarget: f(22)}); got != 22 {
		t.Fatalf("inside = %v", got)
	}
	if got := curveInside(&circuit{}); got != 20 {
		t.Fatalf("fallback = %v", got)
	}
}

func TestClampSupplyStaysInTheTemperatureLevels(t *testing.T) {
	c := &circuit{TempMin: f(20), TempMax: f(55)}
	if got := clampSupply(10, c); got != 20 {
		t.Fatalf("low = %v", got)
	}
	if got := clampSupply(60, c); got != 55 {
		t.Fatalf("high = %v", got)
	}
	if got := clampSupply(40, c); got != 40 {
		t.Fatalf("inside = %v", got)
	}
	if got := clampSupply(80, &circuit{}); got != 80 {
		t.Fatalf("without levels = %v", got)
	}
}

func TestFlowTargetFallsBackToTheCurve(t *testing.T) {
	v := testPlugin(t, "de")
	c := &v.cur.Circuits[0]
	c.Target = nil
	got := v.autoFlowTarget(c)
	if got == nil {
		t.Fatal("no computed flow target")
	}
	want := clampSupply(curveTarget(c.Curve.Slope, c.Curve.Shift, curveInside(c), *v.cur.Outside, 1), c)
	if *got != want {
		t.Fatalf("flow target = %v, want %v", *got, want)
	}
}

func TestRenderWithoutAHeatingCurve(t *testing.T) {
	v := testPlugin(t, "de")
	v.cur.Circuits[0].Curve = nil
	if _, err := drawWidget(t, v, "curve", 400, 120, nil); err != nil {
		t.Fatalf("a device without a curve must show a notice: %v", err)
	}
}

func TestRenderWithoutDWHOrHeatGenerator(t *testing.T) {
	v := testPlugin(t, "de")
	v.cur.DHW = nil
	v.cur.Compressor = nil
	for _, name := range []string{"dhw", "burner"} {
		if _, err := drawWidget(t, v, name, 400, 120, nil); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestCurveTargetMatchesTheFirmwareShapes(t *testing.T) {
	// Values from PyViCare's formula tests: 0.6 / 4 K at 21 °C inside.
	if got := curveTarget(0.6, 4, 21, 4.2, 1); got < 36.5 || got > 36.8 {
		t.Fatalf("target = %v", got)
	}
	if got, want := curveTarget(0.6, 4, 21, 4.2, 2), curveTarget(0.6, 4, 21, 4.2, 1)+5; got != want {
		t.Fatalf("variant 2 = %v, want %v", got, want)
	}
	if got := curveTarget(1.2, 4, 21, -20, 1); got < 73 || got > 75 {
		t.Fatalf("cold target = %v", got)
	}
}

func TestCurveVariantFollowsTheRoles(t *testing.T) {
	roles := []string{"type:heatpump"}
	cases := []struct {
		want     string
		roles    []string
		circuits int
		wantV    int
	}{
		{"auto", roles, 1, 2},
		{"auto", roles, 2, 1},
		{"auto", nil, 1, 1},
		{"boiler", roles, 1, 1},
		{"heatpump", nil, 2, 2},
	}
	for _, c := range cases {
		if got := curveVariant(c.want, c.roles, c.circuits); got != c.wantV {
			t.Errorf("curveVariant(%q, %v, %d) = %d, want %d", c.want, c.roles, c.circuits, got, c.wantV)
		}
	}
}
