package page

import (
	"image"
	"image/color"
	"math"
	"reflect"
	"strings"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func TestStyleScalesWithPPI(t *testing.T) {
	e1001 := Display{Width: 800, Height: 480, PPI: 125}
	sticky := Display{Width: 800, Height: 480, PPI: 236}
	a, b := DefaultStyle(e1001), DefaultStyle(sticky)
	// 16 pt, 4.5 pt and 0.6 pt at 125 PPI: about the look before ADR 0050.
	if !near(a.TextPx, 16*125.0/72) || a.Padding != 8 || a.Rule != 1 {
		t.Fatalf("e1001: %+v", a)
	}
	if !near(b.TextPx, 16*236.0/72) || b.Padding != 15 || b.Rule != 2 {
		t.Fatalf("sticky: %+v", b)
	}
	// Physically equal: the denser panel gets proportionally more pixels.
	if !near(b.TextPx/a.TextPx, 236.0/125) {
		t.Fatalf("text does not scale with the PPI: %v %v", a.TextPx, b.TextPx)
	}
}

// TestStickyScaleOneRendersAsBefore keeps the acceptance criterion of ADR
// 0202: the derived defaults at text_scale 1 render exactly like the old
// explicit point style at 236 ppi, including the status bar and the divider.
func TestStickyScaleOneRendersAsBefore(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
title: Sticky
kind: image
grid: [2, 1]
style: { divider: true }
cells:
  - { widget: a/b }
  - { at: [1, 0], widget: a/b }
`))
	if err != nil {
		t.Fatal(err)
	}
	d := Display{Width: 800, Height: 480, Levels: 4, PPI: 236, TextScale: 1,
		StatusBar: &StatusBar{Height: 24, Temperature: true, Clock: "time", Battery: true}}
	src := func(b Batch) []Result {
		out := make([]Result, len(b.Widgets))
		for i, w := range b.Widgets {
			img := image.NewPaletted(image.Rect(0, 0, w.Width, w.Height), color.Palette{color.White, color.Black})
			for x := 0; x < w.Width; x++ {
				img.SetColorIndex(x, (x+i*3)%w.Height, 1)
			}
			out[i] = Result{Image: img}
		}
		return out
	}
	derived, err := tmpl.RenderImage(d, Context{Widgets: src})
	if err != nil {
		t.Fatal(err)
	}
	pad := 4.5
	old := *tmpl
	old.Style = Style{Padding: &pad, Rule: 0.6, TextSize: 16, Divider: Divider{Pt: 0.6}}
	explicit, err := old.RenderImage(d, Context{Widgets: src})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(derived, explicit) {
		t.Fatal("text_scale 1 at 236 ppi does not render like the old point defaults")
	}
}

func TestTextScaleDerivesTheStyle(t *testing.T) {
	// Sticky at 1.0 keeps the old 16 pt look: same text, padding and rule.
	sticky := Display{Width: 800, Height: 480, PPI: 236, TextScale: 1}
	if s := DefaultStyle(sticky); !near(s.TextPx, 16*236.0/72) || s.Padding != 15 || s.Rule != 2 {
		t.Fatalf("sticky at 1.0: %+v", s)
	}

	// e1001 at 1.5 m: 15 × 1.5 / 16 = 1.40625 gives 22.5 pt, 39 px.
	e1001 := Display{Width: 800, Height: 480, PPI: 125, TextScale: 15 * 1.5 / 16}
	s := DefaultStyle(e1001)
	if !near(s.TextPx*72/125, 22.5) || math.Round(s.TextPx) != 39 {
		t.Fatalf("e1001 at 1.5 m: %+v", s)
	}
	// Padding 0.28 × 39 px and rule 0.04 × 39 px, rounded.
	if s.Padding != 11 || s.Rule != 2 {
		t.Fatalf("e1001 at 1.5 m: padding %d rule %d", s.Padding, s.Rule)
	}

	// e1003 at 1.7 m: 15 × 1.7 / 16 = 1.59375 gives 25.5 pt, 80 px.
	e1003 := Display{Width: 1872, Height: 1404, PPI: 227, TextScale: 15 * 1.7 / 16}
	s = DefaultStyle(e1003)
	if !near(s.TextPx*72/227, 25.5) || math.Round(s.TextPx) != 80 {
		t.Fatalf("e1003 at 1.7 m: %+v", s)
	}
	if s.Padding != 23 || s.Rule != 3 {
		t.Fatalf("e1003 at 1.7 m: padding %d rule %d", s.Padding, s.Rule)
	}
}

func TestTextScaleCapsTheBaseText(t *testing.T) {
	// 5 × 16 pt would be 333 px at 300 PPI, more than 0.12 of 200 px.
	d := Display{Width: 400, Height: 200, PPI: 300, TextScale: 5}
	s := DefaultStyle(d)
	if !near(s.TextPx, 24) {
		t.Fatalf("text_px %v, want the cap 24", s.TextPx)
	}
	if s.Padding != 7 || s.Rule != 1 {
		t.Fatalf("the cap does not reach padding and rule: %+v", s)
	}
}

func TestExplicitStyleWinsOverTextScale(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: image
grid: [1, 1]
style: { padding: 2, rule: 0.5, text_size: 12 }
cells:
  - { widget: a/b }
`))
	if err != nil {
		t.Fatal(err)
	}
	d := Display{Width: 800, Height: 960, PPI: 144, TextScale: 2} // 2 px per pt
	s := tmpl.pluginStyle(tmpl.Cells[0], d)
	if s.Padding != 4 || s.Rule != 1 || !near(s.TextPx, 24) {
		t.Fatalf("explicit page style: %+v", s)
	}

	// Each omitted field follows the text scale on its own: a text_size
	// override also moves the derived padding and rule.
	tmpl, err = Parse(strings.NewReader(`
kind: image
grid: [1, 1]
style: { text_size: 20 }
cells:
  - { widget: a/b }
`))
	if err != nil {
		t.Fatal(err)
	}
	s = tmpl.pluginStyle(tmpl.Cells[0], d)
	if !near(s.TextPx, 40) || s.Padding != 11 || s.Rule != 2 {
		t.Fatalf("derived padding and rule from text_size: %+v", s)
	}
}

func TestStatusBarKeepsPointChrome(t *testing.T) {
	// The bar has its own height in points, so text_scale does not shrink it.
	tmpl := &Template{}
	d := Display{Width: 800, Height: 480, PPI: 125, TextScale: 15 * 1.5 / 16}
	s := tmpl.chromeStyle(d)
	if s.Padding != 8 || s.Rule != 1 || !near(s.TextPx, 16*125.0/72) {
		t.Fatalf("status bar chrome: %+v", s)
	}
}

func TestDividerTrueDerivesWidth(t *testing.T) {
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
	d := Display{Width: 800, Height: 480, PPI: 125, TextScale: 15 * 1.5 / 16}
	if w := tmpl.dividerPx(d); w != 2 {
		t.Fatalf("derived divider %d px, want 2", w)
	}

	// A number keeps the old width in points.
	numeric, err := Parse(strings.NewReader("kind: image\ngrid: [1, 1]\nstyle: { divider: 1.5 }\ncells: [{ widget: a/b }]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if numeric.Style.Divider.On || numeric.Style.Divider.Pt != 1.5 {
		t.Fatalf("numeric divider: %+v", numeric.Style.Divider)
	}
	if w := numeric.dividerPx(Display{Width: 800, Height: 480, PPI: 144}); w != 3 {
		t.Fatalf("numeric divider %d px, want 3", w)
	}
}

func TestStyleCapsTextOnTinyDisplays(t *testing.T) {
	// 16 pt at 300 PPI would be 66.7 px, more than 0.12 of 200 px.
	s := DefaultStyle(Display{Width: 300, Height: 200, PPI: 300})
	if !near(s.TextPx, 24) {
		t.Fatalf("text_px %v, want the cap 24", s.TextPx)
	}
}

func TestStyleRuleAtLeastOnePixel(t *testing.T) {
	if s := DefaultStyle(Display{Width: 100, Height: 100, PPI: 40}); s.Rule != 1 {
		t.Fatalf("rule %d at 40 PPI", s.Rule)
	}
}

func TestStyleInPointsFromPage(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: image
grid: [1, 2]
style: { padding: 9, rule: 1.5, text_size: 12 }
cells:
  - { widget: a/b }
  - { at: [0, 1], widget: a/c, style: { text_size: 24, padding: 0 } }
`))
	if err != nil {
		t.Fatal(err)
	}
	d := Display{Width: 800, Height: 960, PPI: 144} // 2 px per pt
	s0, s1 := tmpl.pluginStyle(tmpl.Cells[0], d), tmpl.pluginStyle(tmpl.Cells[1], d)
	if s0.Padding != 18 || s0.Rule != 3 || !near(s0.TextPx, 24) {
		t.Fatalf("page style: %+v", s0)
	}
	if s1.Padding != 0 || s1.Rule != 3 || !near(s1.TextPx, 48) {
		t.Fatalf("cell override: %+v", s1)
	}
}

func TestParseRejectsFractionalTextSize(t *testing.T) {
	for _, style := range []string{"{ text_size: 0.06 }", "{ text_size: 200 }", "{ padding: -1 }"} {
		_, err := Parse(strings.NewReader("kind: image\ngrid: [1, 1]\nstyle: " + style + "\ncells: [{widget: a/b}]\n"))
		if err == nil {
			t.Errorf("%s accepted", style)
		}
	}
	_, err := Parse(strings.NewReader("kind: image\ngrid: [1, 1]\ncells: [{widget: a/b, style: { text_size: 0.06 }}]\n"))
	if err == nil || !strings.Contains(err.Error(), "points") {
		t.Fatalf("fraction in a cell: %v", err)
	}
}
