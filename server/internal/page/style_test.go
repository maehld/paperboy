package page

import (
	"math"
	"strings"
	"testing"

	"github.com/maehld/paperboy/sdk/design"
)

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

// TestTextScaleDerivesLayout checks the logical layout of ADR 0208: a 16 px
// base text, padding and rule from the scale, and no ppi.
func TestTextScaleDerivesLayout(t *testing.T) {
	for _, tc := range []struct {
		scale               float64
		text, padding, rule int
		columns, rows       int
	}{
		{1, 16, 4, 1, 24, 14},  // 380 / 16, 460 / 16
		{2.5, 40, 11, 2, 9, 5}, // 378 / 40, 218 / 40
		{5, 80, 22, 3, 4, 2},   // 356 / 80, 196 / 80
	} {
		height := 480
		if tc.scale == 5 {
			height = 1404
		}
		d := Display{Width: 800, Height: height, TextScale: tc.scale}
		if got := d.textPx(); got != float64(tc.text) {
			t.Errorf("scale %g: text %v, want %d", tc.scale, got, tc.text)
		}
		if got := d.paddingPx(); got != tc.padding {
			t.Errorf("scale %g: padding %d, want %d", tc.scale, got, tc.padding)
		}
		if got := d.rulePx(); got != tc.rule {
			t.Errorf("scale %g: rule %d, want %d", tc.scale, got, tc.rule)
		}
		layout := LayoutFor(d, 400, 240)
		if layout.Units.Columns != tc.columns || layout.Units.Rows != tc.rows {
			t.Errorf("scale %g: units %dx%d, want %dx%d", tc.scale,
				layout.Units.Columns, layout.Units.Rows, tc.columns, tc.rows)
		}
	}
}

// TestLayoutUnitsMatchTheSpike uses the example of the display-scale spike:
// a 400 × 240 cell at body 20 and padding 6 has 19 × 11 base-text cells.
func TestLayoutUnitsMatchTheSpike(t *testing.T) {
	layout := LayoutFor(Display{Height: 480, TextScale: 1.25}, 400, 240)
	if !near(layout.BodyPx, 20) || layout.PaddingPx != 6 || layout.RulePx != 1 {
		t.Fatalf("layout = %+v", layout)
	}
	if layout.Units.Columns != 19 || layout.Units.Rows != 11 {
		t.Fatalf("units = %+v, want 19 × 11", layout.Units)
	}
}

func TestTextScaleCapsTheBaseText(t *testing.T) {
	// 16 × 5 = 80 px, more than 0.12 of 200 px.
	d := Display{Width: 400, Height: 200, TextScale: 5}
	if got := d.textPx(); got != 24 {
		t.Fatalf("text %v, want the cap 24", got)
	}
	if got := d.paddingPx(); got != 7 {
		t.Fatalf("padding %d, want 7", got)
	}
	if got := d.rulePx(); got != 1 {
		t.Fatalf("rule %d, want 1", got)
	}
}

func TestMinimumTextAndRule(t *testing.T) {
	d := Display{Width: 100, Height: 30, TextScale: 0.5}
	if got := d.textPx(); got != 8 {
		t.Fatalf("text %v, want the minimum 8", got)
	}
	if got := d.paddingPx(); got != 2 {
		t.Fatalf("padding %d, want the minimum 2", got)
	}
	if got := d.rulePx(); got != 1 {
		t.Fatalf("rule %d, want the minimum 1", got)
	}
}

func TestStatusBarFollowsTheScale(t *testing.T) {
	tmpl := &Template{}
	d := Display{Width: 800, Height: 480, TextScale: 2,
		StatusBar: &StatusBar{Height: 24}}
	if got := tmpl.statusBarHeight(d); got != 48 {
		t.Fatalf("status bar %d px, want 48", got)
	}
	layout := tmpl.chromeLayout(d, 800, 48)
	if !near(layout.BodyPx, 32) || layout.PaddingPx != 9 || layout.RulePx != 1 {
		t.Fatalf("chrome layout = %+v", layout)
	}
}

func TestDividerTrueUsesTheRule(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: image
grid: [1, 1]
style: { divider: true }
cells: [{ widget: a/b }]
`))
	if err != nil {
		t.Fatal(err)
	}
	if !tmpl.Style.Divider.On {
		t.Fatalf("divider: %+v", tmpl.Style.Divider)
	}
	if got := tmpl.dividerPx(Display{Width: 800, Height: 480, TextScale: 2.5}); got != 2 {
		t.Fatalf("divider %d px, want 2", got)
	}
}

func TestNumericDividerNeedsFormat5(t *testing.T) {
	_, err := Parse(strings.NewReader("kind: image\ngrid: [1, 1]\nstyle: { divider: 1.5 }\ncells: [{ widget: a/b }]\n"))
	if err == nil || !strings.Contains(err.Error(), "format 5") {
		t.Fatalf("numeric divider: %v", err)
	}
}

// TestRowDensityResolvesTheRowRole checks the row size of ADR 0218: the
// display type's row and column densities pick the largest role of Body, Micro
// and Tiny that fits both the pitch and the width.
func TestRowDensityResolvesTheRowRole(t *testing.T) {
	sticky := Display{Width: 800, Height: 480, TextScale: 3}
	scale := design.NewScale(sticky.textPx(), 0)
	for _, tc := range []struct {
		name          string
		rows, columns float64
		want          float64
	}{
		{"defaults 4 and 6", 0, 0, scale.Body},
		{"4 rows, 6 columns", 4, 6, scale.Body},
		{"6 rows, 8 columns", 6, 8, scale.Micro},
		{"7 rows, 8 columns", 7, 8, scale.Tiny},
		{"8 rows, 8 columns", 8, 8, scale.Tiny},
	} {
		d := sticky
		d.RowDensity, d.ColumnDensity = tc.rows, tc.columns
		if got := d.rowPx(); got != tc.want {
			t.Errorf("%s: row %v, want %v", tc.name, got, tc.want)
		}
	}
	// The e1001 and the e1003 keep Body at the default density.
	for _, tc := range []struct {
		name   string
		height int
		scale  float64
	}{
		{"e1001", 480, 125.0 / 72},
		{"e1003", 1404, 227.0 / 72},
	} {
		d := Display{Width: 800, Height: tc.height, TextScale: tc.scale}
		want := design.NewScale(d.textPx(), 0).Body
		if got := d.rowPx(); got != want {
			t.Errorf("%s at default density: row %v, want the body role %v", tc.name, got, want)
		}
	}
}

// TestLayoutCarriesTheRowPx checks that every cell of a page gets the same
// resolved row size (ADR 0218).
func TestLayoutCarriesTheRowPx(t *testing.T) {
	d := Display{Width: 800, Height: 480, TextScale: 3}
	body := design.NewScale(d.textPx(), 0).Body
	for _, cell := range [][2]int{{266, 240}, {800, 480}, {133, 60}} {
		layout := LayoutFor(d, cell[0], cell[1])
		if layout.RowPx != body {
			t.Errorf("cell %dx%d: row %v, want %v", cell[0], cell[1], layout.RowPx, body)
		}
	}
	// A denser display type gives a smaller row size in every cell.
	d.RowDensity, d.ColumnDensity = 8, 8
	if got := LayoutFor(d, 266, 240).RowPx; got >= body {
		t.Errorf("dense row %v, want below the body role %v", got, body)
	}
}

func TestPointStyleFieldsNeedFormat5(t *testing.T) {
	for _, style := range []string{"{ padding: 4.5 }", "{ rule: 0.6 }", "{ text_size: 16 }"} {
		_, err := Parse(strings.NewReader("kind: image\ngrid: [1, 1]\nstyle: " + style + "\ncells: [{widget: a/b}]\n"))
		if err == nil {
			t.Errorf("%s accepted", style)
		}
	}
	_, err := Parse(strings.NewReader("kind: image\ngrid: [1, 1]\ncells: [{widget: a/b, style: { text_size: 12 }}]\n"))
	if err == nil {
		t.Fatal("a cell style was accepted in format 5")
	}
}
