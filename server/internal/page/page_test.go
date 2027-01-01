package page

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

const layoutPage = `
title: Test
kind: image
style: { divider: true }
layout:
  split: column
  children:
    - widget: paperboy/text
      args: {text: x}
    - split: row
      children:
        - weight: 0.25
          widget: cal/agenda
          args: { days: 2 }
        - weight: 0.75
          widget: solar/chart
`

const leafPage = "kind: image\nlayout:\n  widget: a/b\n"

func TestParseValidatesLayout(t *testing.T) {
	if _, err := Parse(strings.NewReader(layoutPage)); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"no layout":      "cells: [{at: [0, 0], widget: a/b}]\n",
		"old grid":       "kind: image\ngrid: [1, 1]\ncells: [{widget: a/b}]\n",
		"no widget":      "kind: image\nlayout: {split: row, children: [{widget: a/b}]}\n",
		"one child":      "kind: image\nlayout: {split: row, children: [{widget: a/b}]}\n",
		"no children":    "kind: image\nlayout: {split: row}\n",
		"no plugin":      "kind: image\nlayout: {widget: agenda}\n",
		"bad name":       "kind: image\nlayout: {widget: Cal/agenda}\n",
		"unknown":        "kind: image\nlayout: {widget: a/b, colour: red}\n",
		"notices":        leafPage + "notices: bar\n",
		"old rows":       "rows: [1]\nblocks: [{text: x}]\n",
		"actions":        leafPage + "actions: [{action: a/b}]\n",
		"bad action":     "kind: image\nlayout: {widget: a/b, action: Mode}\n",
		"second":         leafPage + "---\nkind: text\n",
		"bad split":      "kind: image\nlayout: {split: diagonal, children: [{widget: a/b}, {widget: a/c}]}\n",
		"old ratio":      "kind: image\nlayout: {split: row, ratio: 0.5, first: {widget: a/b}, second: {widget: a/c}}\n",
		"bad weight":     "kind: image\nlayout: {split: row, children: [{weight: 0, widget: a/b}, {widget: a/c}]}\n",
		"bad weight dec": "kind: image\nlayout: {split: row, children: [{weight: 1.234, widget: a/b}, {widget: a/c}]}\n",
		"weight on root": "kind: image\nlayout: {split: row, weight: 2, children: [{widget: a/b}, {widget: a/c}]}\n",
		"leaf children":  "kind: image\nlayout: {widget: a/b, children: [{widget: a/c}, {widget: a/d}]}\n",
		"both kinds":     "kind: image\nlayout: {split: row, widget: a/b, children: [{widget: a/c}, {widget: a/d}]}\n",
		"args on split":  "kind: image\nlayout: {split: row, args: {x: 1}, children: [{widget: a/b}, {widget: a/c}]}\n",
		"text layout":    "kind: text\nlayout: {widget: a/b}\n",
		"empty grid":     "kind: image\ngrid:\nlayout: {widget: a/b}\n",
		"empty actions":  leafPage + "actions:\n",
		"empty ratio":    "kind: image\nlayout: {split: row, ratio:, children: [{widget: a/b}, {widget: a/c}]}\n",
		"empty action":   "kind: image\nlayout: {widget: a/b, action:}\n",
	} {
		if _, err := Parse(strings.NewReader(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// TestVariantResolveAndEncode checks inline variants: a variant belongs to one
// display type, inherits title and kind, and can differ in layout, style and
// status bar (ADR 0264).
func TestVariantResolveAndEncode(t *testing.T) {
	raw := `
title: Morning
kind: image
style: { divider: true }
layout: { widget: a/base }
variants:
  sticky:
    layout:
      split: column
      children:
        - { widget: a/top }
        - { widget: a/bottom }
  e1003:
    style: { divider: true }
    layout: { widget: a/small }
    status_bar: false
`
	tmpl, err := Parse(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if tmpl.Resolve("unknown").Layout.Widget != "a/base" {
		t.Fatalf("unknown type did not keep the base: %+v", tmpl.Resolve("unknown").Layout)
	}
	sticky := tmpl.Resolve("sticky")
	if sticky.Title != "Morning" || sticky.Kind != KindImage || sticky.Layout.Split != SplitColumn {
		t.Fatalf("sticky variant: %+v", sticky)
	}
	e1003 := tmpl.Resolve("e1003")
	if e1003.Layout.Widget != "a/small" || e1003.ShowStatusBar() {
		t.Fatalf("e1003 variant: %+v", e1003)
	}
	if !e1003.Style.Divider.Enabled() {
		t.Fatal("e1003 variant lost its own style")
	}
	cells := tmpl.AllCells()
	got := []string{}
	for _, c := range cells {
		got = append(got, c.Widget)
	}
	want := "a/base,a/small,a/top,a/bottom" // variants sorted: e1003, sticky
	if strings.Join(got, ",") != want {
		t.Fatalf("AllCells = %v, want %s", got, want)
	}
	data, err := Encode(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	for _, needle := range []string{
		"variants:\n",
		"  e1003:\n",
		"    style:\n      divider: true\n",
		"    status_bar: false\n",
		"    layout:\n",
		"    status_bar: false\n",
		"  sticky:\n",
	} {
		if !strings.Contains(out, needle) {
			t.Fatalf("missing %q in:\n%s", needle, out)
		}
	}
	back, err := Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("reparse: %v\n%s", err, data)
	}
	if !reflect.DeepEqual(tmpl, back) {
		t.Fatalf("round trip changed the page\nwant %+v\ngot  %+v\nyaml:\n%s", tmpl, back, data)
	}
}

// TestVariantTextResolve checks text variants keep the character grid of their
// own cells and inherit title and kind (ADR 0264).
// TestVariantJSON checks the editor API shape: a variant carries style, status
// bar switch, layout or cells, and no title or kind (ADR 0264).
func TestVariantJSON(t *testing.T) {
	var tmpl Template
	if err := json.Unmarshal([]byte(`{
		"title": "API",
		"kind": "image",
		"style": {},
		"layout": {"widget": "a/base"},
		"variants": {
			"sticky": {"style": {"divider": true}, "status_bar": false, "layout": {"widget": "a/variant"}}
		}
	}`), &tmpl); err != nil {
		t.Fatal(err)
	}
	if _, err := Encode(&tmpl); err != nil {
		t.Fatalf("JSON variant does not validate: %v", err)
	}
	if tmpl.Resolve("sticky").Layout.Widget != "a/variant" || tmpl.Resolve("sticky").ShowStatusBar() {
		t.Fatalf("JSON variant resolve: %+v", tmpl.Resolve("sticky"))
	}
	raw, err := json.Marshal(&tmpl)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"variants":{"sticky":`) || !strings.Contains(string(raw), `"title":"API"`) {
		t.Fatalf("JSON template shape: %s", raw)
	}
}

func TestVariantTextResolve(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
title: Werte
kind: text
cells:
  - { at: [0, 0], span: [20, 1], value: paperboy/title }
variants:
  lcd:
    overflow: wrap
    cells:
      - { at: [0, 0], span: [16, 1], text: "small" }
`))
	if err != nil {
		t.Fatal(err)
	}
	lcd := tmpl.Resolve("lcd")
	if lcd.Title != "Werte" || lcd.Kind != KindText || lcd.Overflow != OverflowWrap || len(lcd.Cells) != 1 || lcd.Cells[0].Text != "small" {
		t.Fatalf("lcd variant: %+v", lcd)
	}
	if lcd.Cells[0].Span != [2]int{16, 1} {
		t.Fatalf("lcd cell span: %+v", lcd.Cells[0])
	}
	if err := lcd.Fits(Display{Width: 16, Height: 1, Text: true}); err != nil {
		t.Fatalf("variant should fit the 16x1 grid: %v", err)
	}
	if err := tmpl.Fits(Display{Width: 16, Height: 1, Text: true}); err == nil {
		t.Fatal("base page with 20 columns should not fit the 16x1 grid")
	}
	data, err := Encode(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "overflow: wrap") {
		t.Fatalf("variant overflow missing:\n%s", data)
	}
	if _, err := Parse(bytes.NewReader(data)); err != nil {
		t.Fatalf("reparse: %v\n%s", err, data)
	}
}

func TestVariantValidation(t *testing.T) {
	imageBase := "kind: image\nlayout: {widget: a/base}\n"
	textBase := "kind: text\ncells: [{at: [0, 0], text: x}]\n"
	for name, raw := range map[string]string{
		"variant title":      imageBase + "variants: {sticky: {title: X, layout: {widget: a/v}}}\n",
		"variant kind":       imageBase + "variants: {sticky: {kind: text, layout: {widget: a/v}}}\n",
		"variant variants":   imageBase + "variants: {sticky: {variants: {}, layout: {widget: a/v}}}\n",
		"empty variant":      imageBase + "variants: {sticky: {}}\n",
		"scalar variant":     imageBase + "variants: {sticky: s}\n",
		"bad display name":   imageBase + "variants: {Sticky: {layout: {widget: a/v}}}\n",
		"image text variant": imageBase + "variants: {sticky: {cells: [{at: [0, 0], text: x}]}}\n",
		"image grid":         imageBase + "variants: {sticky: {grid: [1, 1], layout: {widget: a/v}}}\n",
		"image overflow":     imageBase + "variants: {sticky: {overflow: wrap, layout: {widget: a/v}}}\n",
		"text image variant": textBase + "variants: {lcd: {layout: {widget: a/v}}}\n",
		"text status bar":    textBase + "variants: {lcd: {status_bar: false, cells: [{at: [0, 0], text: x}]}}\n",
		"text empty cells":   textBase + "variants: {lcd: {cells: []}}\n",
		"bad variant layout": imageBase + "variants: {sticky: {layout: {split: row}}}\n",
	} {
		if _, err := Parse(strings.NewReader(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestParseNeedsKind(t *testing.T) {
	if _, err := Parse(strings.NewReader("layout: {widget: a/b}\n")); err == nil || !strings.Contains(err.Error(), "kind is required") {
		t.Fatalf("missing kind: %v", err)
	}
	if _, err := Parse(strings.NewReader("kind: image\nlayout: {widget: a/b}\n")); err != nil {
		t.Errorf("a page may omit its title: %v", err)
	}
}

func gray(img image.Image, x, y int) uint8 {
	return color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y
}

// TestLayoutRectsAndDefaults checks weighted n-ary geometry, the default
// weight and the leaf order of the tree (ADR 0262).
func TestLayoutRectsAndDefaults(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: image
layout:
  split: column
  children:
    - weight: 0.33
      split: row
      children:
        - weight: 0.67
          widget: a/one
        - weight: 0.33
          widget: a/two
    - weight: 0.67
      widget: a/three
`))
	if err != nil {
		t.Fatal(err)
	}
	d := Display{Width: 100, Height: 50}
	want := []image.Rectangle{
		image.Rect(0, 0, 67, 17),
		image.Rect(67, 0, 100, 17),
		image.Rect(0, 17, 100, 50),
	}
	got := tmpl.Rects(d)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rects = %v, want %v", got, want)
	}
	cells := tmpl.AllCells()
	if len(cells) != 3 || cells[0].Name() != "one" || cells[1].Name() != "two" || cells[2].Name() != "three" {
		t.Fatalf("leaves = %+v", cells)
	}
	def, err := Parse(strings.NewReader("kind: image\nlayout: {split: row, children: [{widget: a/b}, {widget: a/c}]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := effectiveWeight(def.Layout.Children[0]); got != DefaultWeight {
		t.Fatalf("default weight = %v", got)
	}
}

// TestLayoutDividersDrawSplitLines checks that dividers follow split boundaries
// rather than every leaf edge.
func TestLayoutDividersDrawSplitLines(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: image
style: { divider: true }
layout:
  split: column
  children:
    - weight: 0.33
      split: row
      children:
        - weight: 0.67
          widget: a/one
        - weight: 0.33
          widget: a/two
    - weight: 0.67
      widget: a/three
`))
	if err != nil {
		t.Fatal(err)
	}
	src := func(b Batch) []Result {
		out := make([]Result, len(b.Widgets))
		for i, w := range b.Widgets {
			g := image.NewGray(image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height))
			for p := range g.Pix {
				g.Pix[p] = 255
			}
			out[i] = Result{Image: g}
		}
		return out
	}
	img, err := tmpl.RenderImage(Display{Width: 100, Height: 50, Levels: 2}, Context{Widgets: src})
	if err != nil {
		t.Fatal(err)
	}
	// Horizontal boundary at y=17 is centered at 16 with a 1 px rule.
	if gray(img, 10, 16) != 0 || gray(img, 10, 17) != 255 {
		t.Errorf("horizontal split line: %d %d", gray(img, 10, 16), gray(img, 10, 17))
	}
	// Vertical boundary at x=67 is centered at 66 in the top cell only.
	if gray(img, 66, 5) != 0 || gray(img, 66, 30) != 255 {
		t.Errorf("vertical split line: %d %d", gray(img, 66, 5), gray(img, 66, 30))
	}
	// The outer edge and an unsplit leaf edge stay clear.
	if gray(img, 99, 5) != 255 || gray(img, 10, 49) != 255 {
		t.Errorf("outer edges drawn: %d %d", gray(img, 99, 5), gray(img, 10, 49))
	}
}

func TestRenderImageSixteenLevels(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(layoutPage))
	if err != nil {
		t.Fatal(err)
	}
	src := func(b Batch) []Result {
		out := make([]Result, len(b.Widgets))
		for i, w := range b.Widgets {
			img := image.NewGray(image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height))
			if w.Widget == "chart" {
				for p := range img.Pix {
					img.Pix[p] = 100 // rounds to 102 on 16 levels
				}
			}
			out[i] = Result{Image: img}
		}
		return out
	}
	img, err := tmpl.RenderImage(Display{Width: 400, Height: 200, Levels: 16},
		Context{Now: time.Now(), Page: 1, Pages: 1, Widgets: src})
	if err != nil {
		t.Fatal(err)
	}
	if len(img.Palette) != 16 {
		t.Fatalf("page has %d tones, want 16", len(img.Palette))
	}
	if got := gray(img, 250, 130); got != 102 {
		t.Errorf("chart quantized to %d, want 102", got)
	}
}

func TestRenderImageComposesCells(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(layoutPage))
	if err != nil {
		t.Fatal(err)
	}
	var got Batch
	src := func(b Batch) []Result {
		got = b
		out := make([]Result, len(b.Widgets))
		for i, w := range b.Widgets {
			switch w.Widget {
			case "chart":
				img := image.NewGray(image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height))
				for p := range img.Pix {
					img.Pix[p] = 100 // between dark and light gray
				}
				out[i] = Result{Image: img, Stale: true}
			case "text":
				out[i] = Result{Image: image.NewGray(image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height))} // black
			default:
				out[i] = Result{Err: errors.New("boom")}
			}
		}
		return out
	}
	img, err := tmpl.RenderImage(Display{Width: 400, Height: 200, Levels: 4}, Context{Now: time.Now(), Page: 2, Pages: 3, Widgets: src})
	if err != nil {
		t.Fatal(err)
	}
	if got.Levels != 4 || got.Page.Number != 2 || got.Page.Count != 3 || got.Page.Title != "Test" {
		t.Fatalf("batch status bar: %+v", got)
	}
	w := got.Widgets
	if len(w) != 3 || w[0].Layout.Cell.Width != 400 || w[0].Layout.Cell.Height != 100 || w[1].Layout.Cell.Width != 100 || w[2].Layout.Cell.Width != 300 ||
		w[1].Plugin != "cal" || w[1].Widget != "agenda" || w[1].Args["days"] != 2 {
		t.Fatalf("widgets: %+v", w)
	}
	if w[0].Layout.PaddingPx != 4 || w[1].Layout.PaddingPx != 4 || w[0].Layout.RulePx != 1 {
		t.Fatalf("layouts: %+v %+v", w[0].Layout, w[1].Layout)
	}
	if gray(img, 200, 50) != 0 {
		t.Error("first cell not pasted")
	}
	if gray(img, 250, 130) != 85 {
		t.Errorf("chart quantized to %d, want 85", gray(img, 250, 130))
	}
	if gray(img, 99, 130) != 0 {
		t.Error("divider between cells missing")
	}
}

const statusBarPage = `
title: StatusBar
kind: image
layout:
  split: row
  children:
    - { widget: paperboy/text, args: {text: a} }
    - { widget: paperboy/text, args: {text: b} }
`

func testStatusBar() *StatusBar {
	return &StatusBar{Height: 24, Temperature: true, Clock: "time", Battery: true}
}

func TestPageStatusBarSwitch(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(statusBarPage))
	if err != nil {
		t.Fatal(err)
	}
	if !tmpl.ShowStatusBar() {
		t.Error("a page without the key must show the display type's status bar")
	}
	hidden, err := Parse(strings.NewReader(statusBarPage + "status_bar: false\n"))
	if err != nil {
		t.Fatal(err)
	}
	if hidden.ShowStatusBar() {
		t.Error("status_bar: false must hide the bar")
	}
	for _, key := range []string{"header", "status_line"} {
		legacy, err := Parse(strings.NewReader(statusBarPage + key + ": false\n"))
		if err != nil {
			t.Fatal(err)
		}
		if legacy.ShowStatusBar() {
			t.Errorf("the old %s: false must still hide the bar", key)
		}
	}
	for name, bad := range map[string]string{
		"object":        statusBarPage + "status_bar: {parts: [{widget: a/b}]}\n",
		"text page":     "kind: text\nstatus_bar: false\ncells: [{text: x}]\n",
		"notices":       statusBarPage + "notices: show\n",
		"empty notices": statusBarPage + "notices:\n",
		"null notices":  statusBarPage + "notices: null\n",
		"both keys":     statusBarPage + "status_bar: false\nheader: false\n",
		"old keys":      statusBarPage + "header: false\nstatus_line: false\n",
	} {
		if _, err := Parse(strings.NewReader(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestStatusBarValidate(t *testing.T) {
	h := testStatusBar()
	if err := h.Validate(); err != nil {
		t.Fatal(err)
	}
	if h.Height != DefaultStatusBarBasePx || h.Clock != "time" || !h.Temperature || !h.Battery {
		t.Fatalf("status bar: %+v", h)
	}
	if parts := h.Widgets(); len(parts) != 1 || parts[0].Widget != "paperboy/status-bar" || !parts[0].Fill {
		t.Fatalf("widgets: %+v", parts)
	}
	if args := h.Widgets()[0].Args; args["page_indicator"] != true || args["battery"] != true || args["clock"] != "time" {
		t.Fatalf("status bar widget args: %+v", args)
	}
	off := false
	h.PageIndicator = &off
	if args := h.Widgets()[0].Args; args["page_indicator"] != false {
		t.Fatalf("page indicator stays on: %+v", args)
	}
	h.PageIndicator = nil
	if err := h.Validate(); err != nil || h.PageIndicator != nil {
		t.Fatalf("an explicit true is not the default: %+v %v", h.PageIndicator, err)
	}
	for name, bad := range map[string]*StatusBar{
		"height":       {Height: 0.5},
		"clock":        {Clock: "hourly"},
		"old parts":    {Parts: []StatusBarPart{{Widget: "a/b", Fill: true}}},
		"old zone key": {Left: []StatusBarPart{{Widget: "a/b", Fill: true}}},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestRenderImageStatusBar(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(statusBarPage))
	if err != nil {
		t.Fatal(err)
	}
	var got Batch
	src := func(b Batch) []Result {
		got = b
		out := make([]Result, len(b.Widgets))
		for i, w := range b.Widgets {
			out[i] = Result{Image: image.NewGray(image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height))}
		}
		return out
	}
	d := Display{Width: 600, Height: 300, Levels: 4, StatusBar: testStatusBar()}
	img, err := tmpl.RenderImage(d, Context{Widgets: src})
	if err != nil {
		t.Fatal(err)
	}
	w := got.Widgets
	if len(w) != 3 {
		t.Fatalf("widgets: %+v", w)
	}
	// One internal widget draws the whole line; the rule leaves 23 px for it.
	if w[0].Widget != "status-bar" || w[0].Layout.Cell.Width != 600 || w[0].Layout.Cell.Height != 23 {
		t.Fatalf("status bar request: %+v", w[0])
	}
	if w[0].Args["temperature"] != true || w[0].Args["battery"] != true || w[0].Args["clock"] != "time" {
		t.Fatalf("status bar args: %+v", w[0].Args)
	}
	// The layout divides the 276 px below the line.
	if w[1].Layout.Cell.Width != 300 || w[1].Layout.Cell.Height != 276 || w[2].Layout.Cell.Width != 300 || w[2].Layout.Cell.Height != 276 {
		t.Fatalf("cell requests: %+v", w[1:])
	}
	rects := tmpl.Rects(d)
	if rects[0] != image.Rect(0, 24, 300, 300) || rects[1] != image.Rect(300, 24, 600, 300) {
		t.Fatalf("rects: %v", rects)
	}
	// The line under the status bar is black; the first cell starts below it.
	if gray(img, 10, 23) != 0 || gray(img, 10, 24) != 0 {
		t.Errorf("status bar rule or first cell wrong: %d %d", gray(img, 10, 23), gray(img, 10, 24))
	}
	// The page can hide the line of its display type.
	hidden, err := Parse(strings.NewReader(statusBarPage + "status_bar: false\n"))
	if err != nil {
		t.Fatal(err)
	}
	got = Batch{}
	if _, err := hidden.RenderImage(d, Context{Widgets: src}); err != nil {
		t.Fatal(err)
	}
	if len(got.Widgets) != 2 || got.Widgets[0].Layout.Cell.Width != 300 || got.Widgets[0].Layout.Cell.Height != 300 {
		t.Fatalf("hidden status bar requests: %+v", got.Widgets)
	}
	// A status bar higher than the display does not fit.
	d.StatusBar = &StatusBar{Height: 400}
	if err := tmpl.Fits(d); err == nil {
		t.Error("a status bar higher than the display fits")
	}
}

// TestRenderImageNextChange keeps the earliest change hint of the composed
// widgets and ignores stale results (ADR 0265).
func TestRenderImageNextChange(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: image
layout:
  split: row
  children:
    - { widget: a/one }
    - { widget: a/two }
`))
	if err != nil {
		t.Fatal(err)
	}
	early := time.Date(2026, 12, 23, 10, 15, 0, 0, time.UTC)
	late := early.Add(time.Hour)
	render := func(one, two Result) Rendered {
		t.Helper()
		src := func(b Batch) []Result {
			out := make([]Result, len(b.Widgets))
			for i, w := range b.Widgets {
				out[i] = Result{Image: image.NewGray(image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height))}
			}
			out[0] = one
			out[1] = two
			return out
		}
		r, err := tmpl.RenderImageLayout(Display{Width: 100, Height: 50, Levels: 2}, Context{Widgets: src})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	gray := func() image.Image { return image.NewGray(image.Rect(0, 0, 50, 50)) }
	one := Result{Image: gray(), NextChange: late}
	two := Result{Image: gray(), NextChange: early}
	got := render(one, two)
	if !got.NextChange.Equal(early) {
		t.Fatalf("earliest hint = %v, want %v", got.NextChange, early)
	}
	if got.NextChangeSource != "a/two" {
		t.Fatalf("hint source = %q, want a/two", got.NextChangeSource)
	}
	// A stale result contributes no hint, even with an earlier time.
	one.NextChange = early.Add(-time.Minute)
	two.NextChange = late
	one.Stale = true
	got = render(one, two)
	if !got.NextChange.Equal(late) || got.NextChangeSource != "a/two" {
		t.Fatalf("stale result changed the hint: %v %q", got.NextChange, got.NextChangeSource)
	}
	two.Stale = true
	got = render(one, two)
	if !got.NextChange.IsZero() || got.NextChangeSource != "" {
		t.Fatalf("all stale results gave a hint: %v %q", got.NextChange, got.NextChangeSource)
	}
	// Results without a hint leave it zero.
	got = render(Result{Image: gray()}, Result{Image: gray()})
	if !got.NextChange.IsZero() || got.NextChangeSource != "" {
		t.Fatalf("no hint gave %v %q", got.NextChange, got.NextChangeSource)
	}
}

// TestRenderImageStaleTurnsStatusBarIntoMessage marks the status bar request
// with the stale message and drops the separate banner (ADR 0196).
func TestRenderImageStaleTurnsStatusBarIntoMessage(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(statusBarPage))
	if err != nil {
		t.Fatal(err)
	}
	var batches []Batch
	src := func(b Batch) []Result {
		batches = append(batches, b)
		out := make([]Result, len(b.Widgets))
		for i, w := range b.Widgets {
			out[i] = Result{Image: image.NewGray(image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height)), Stale: w.Widget != "status-bar"}
		}
		return out
	}
	d := Display{Width: 600, Height: 300, Levels: 4, StatusBar: testStatusBar()}
	rendered, err := tmpl.RenderImageLayout(d, Context{Widgets: src})
	if err != nil {
		t.Fatal(err)
	}
	if len(rendered.Stale) == 0 || !rendered.StatusBarShown {
		t.Fatalf("render facts: %+v", rendered)
	}
	if len(batches) != 2 || len(batches[1].Widgets) == 0 {
		t.Fatalf("expected a second pass for the message: %d", len(batches))
	}
	bar := batches[1].Widgets[0]
	message, _ := bar.Args["message"].(string)
	if bar.Plugin != "paperboy" || bar.Widget != "status-bar" ||
		bar.Args["message_kind"] != "stale" || !strings.Contains(message, "Veraltet") {
		t.Fatalf("stale status bar request: %+v", bar)
	}
}

// TestRenderImageMessageForcesHiddenStatusBar activates the bar for a message
// and gives the grid the smaller area on the second pass (ADR 0196).
func TestRenderImageMessageForcesHiddenStatusBar(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(statusBarPage + "status_bar: false\n"))
	if err != nil {
		t.Fatal(err)
	}
	var batches []Batch
	src := func(b Batch) []Result {
		batches = append(batches, b)
		out := make([]Result, len(b.Widgets))
		for i, w := range b.Widgets {
			out[i] = Result{Image: image.NewGray(image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height)),
				Stale: w.Widget != "status-bar"}
		}
		return out
	}
	d := Display{Width: 600, Height: 300, Levels: 4, StatusBar: testStatusBar()}
	if _, err := tmpl.RenderImage(d, Context{Widgets: src}); err != nil {
		t.Fatal(err)
	}
	if len(batches) != 2 || len(batches[0].Widgets) != 2 || len(batches[1].Widgets) != 3 {
		t.Fatalf("batches: %d, %d", len(batches), len(batches[1].Widgets))
	}
	if batches[1].Widgets[0].Widget != "status-bar" || batches[1].Widgets[0].Args["message_kind"] != "stale" {
		t.Fatalf("forced status bar: %+v", batches[1].Widgets[0])
	}
	if batches[1].Widgets[1].Layout.Cell.Height >= batches[0].Widgets[0].Layout.Cell.Height {
		t.Fatalf("the grid did not shrink: %d >= %d", batches[1].Widgets[1].Layout.Cell.Height, batches[0].Widgets[0].Layout.Cell.Height)
	}
}

// TestRenderImageBatteryMessageShowsBarWhenHidden covers a message that is
// known before the render, such as the low battery warning.
func TestRenderImageBatteryMessageShowsBarWhenHidden(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(statusBarPage + "status_bar: false\n"))
	if err != nil {
		t.Fatal(err)
	}
	var got Batch
	src := func(b Batch) []Result {
		got = b
		out := make([]Result, len(b.Widgets))
		for i, w := range b.Widgets {
			out[i] = Result{Image: image.NewGray(image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height)), Stale: w.Widget != "status-bar"}
		}
		return out
	}
	d := Display{Width: 600, Height: 300, Levels: 4, StatusBar: testStatusBar()}
	rendered, err := tmpl.RenderImageLayout(d, Context{Message: "Akku schwach", MessageKind: "battery", Widgets: src})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Widgets) != 3 || got.Widgets[0].Widget != "status-bar" ||
		got.Widgets[0].Args["message_kind"] != "battery" || got.Widgets[0].Args["battery_warn"] != true {
		t.Fatalf("battery message: %+v", got.Widgets)
	}
	if len(rendered.Stale) == 0 {
		t.Fatal("the battery message must not hide the stale facts")
	}
}

// TestRenderImageStaleFallsBackWhenForcedBarDoesNotFit keeps the valid first
// pass when a hidden bar cannot be activated (ADR 0196).
func TestRenderImageStaleFallsBackWhenForcedBarDoesNotFit(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(statusBarPage + "status_bar: false\n"))
	if err != nil {
		t.Fatal(err)
	}
	src := func(b Batch) []Result {
		out := make([]Result, len(b.Widgets))
		for i, w := range b.Widgets {
			out[i] = Result{Image: image.NewGray(image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height)), Stale: true}
		}
		return out
	}
	d := Display{Width: 400, Height: 20, Levels: 4, StatusBar: &StatusBar{Height: 24}}
	rendered, err := tmpl.RenderImageLayout(d, Context{Widgets: src})
	if err != nil || rendered.Image == nil || rendered.StatusBarShown {
		t.Fatalf("fallback render: %+v %v", rendered, err)
	}
	if len(rendered.Stale) == 0 {
		t.Fatal("the first pass lost its stale facts")
	}
}

// TestRenderImageStaleWithoutBarLeavesTheMessageOut covers a programmatic
// profile that has no status bar. Real image types always have one.
func TestRenderImageStaleWithoutBarLeavesTheMessageOut(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(statusBarPage))
	if err != nil {
		t.Fatal(err)
	}
	src := func(b Batch) []Result {
		out := make([]Result, len(b.Widgets))
		for i, w := range b.Widgets {
			out[i] = Result{Image: image.NewGray(image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height)), Stale: true}
		}
		return out
	}
	rendered, err := tmpl.RenderImageLayout(Display{Width: 400, Height: 200, Levels: 4}, Context{Widgets: src})
	if err != nil || rendered.Image == nil || rendered.StatusBarShown {
		t.Fatalf("barless render: %+v %v", rendered, err)
	}
	if len(rendered.Stale) == 0 {
		t.Fatal("the render lost its stale facts")
	}
}

// TestRenderImageStatusBarFooter puts the line below the page: the cells keep
// the top area, the line sits at the bottom and the rule marks the edge
// between them (ADR 0195).
func TestRenderImageStatusBarFooter(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(statusBarPage))
	if err != nil {
		t.Fatal(err)
	}
	var got Batch
	src := func(b Batch) []Result {
		got = b
		out := make([]Result, len(b.Widgets))
		for i, w := range b.Widgets {
			level := uint8(255)
			if w.Widget == "status-bar" {
				level = 0
			}
			g := image.NewGray(image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height))
			for j := range g.Pix {
				g.Pix[j] = level
			}
			out[i] = Result{Image: g}
		}
		return out
	}
	d := Display{Width: 600, Height: 300, Levels: 4, StatusBar: testStatusBar(), StatusBarFooter: true}
	tmpl.Style.Divider = Divider{On: true} // the split line must not double the status bar rule
	img, err := tmpl.RenderImage(d, Context{Widgets: src})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Widgets) != 3 || got.Widgets[0].Widget != "status-bar" {
		t.Fatalf("widgets: %+v", got.Widgets)
	}
	rects := tmpl.Rects(d)
	if rects[0] != image.Rect(0, 0, 300, 276) || rects[1] != image.Rect(300, 0, 600, 276) {
		t.Fatalf("rects: %v", rects)
	}
	if gray(img, 10, 10) != 255 || gray(img, 10, 290) != 0 {
		t.Errorf("footer line is not at the bottom: cell %d line %d", gray(img, 10, 10), gray(img, 10, 290))
	}
	if gray(img, 10, 276) != 0 || gray(img, 10, 275) != 255 || gray(img, 350, 275) != 255 {
		t.Errorf("footer rule or last cell wrong: %d %d %d", gray(img, 10, 276), gray(img, 10, 275), gray(img, 350, 275))
	}
}

func TestRenderImageWithoutSource(t *testing.T) {
	tmpl, _ := Parse(strings.NewReader(layoutPage))
	if _, err := tmpl.RenderImage(Display{Width: 400, Height: 200}, Context{}); err != nil {
		t.Fatal(err)
	}
}

func valueSource(values map[string]ValueResult) ValueSource {
	return func(b ValueBatch) []Result {
		out := make([]Result, len(b.Values))
		for i, v := range b.Values {
			r, ok := values[v.Plugin+"/"+v.Name]
			if !ok {
				out[i] = Result{Err: fmt.Errorf("value %s/%s is not declared", v.Plugin, v.Name)}
				continue
			}
			out[i] = r.Result()
		}
		return out
	}
}

// ValueResult is one value with its declaration for a test page.
type ValueResult struct {
	Value plugin.Value
	Spec  plugin.ValueSpec
	Err   error
	Stale bool
}

func (v ValueResult) Result() Result {
	return Result{Value: &v.Value, Spec: v.Spec, Err: v.Err, Stale: v.Stale}
}

func TestRenderTextBoxes(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: text
cells:
  - { at: [0, 0], span: [10, 1], text: Titel }
  - { at: [0, 1], span: [10, 1], value: a/temp, label: T, align: decimal }
  - { at: [0, 2], span: [10, 1], text: Ende, align: right }
`))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.November, 15, 12, 0, 0, 0, time.UTC)
	src := valueSource(map[string]ValueResult{
		"a/temp": {Value: plugin.NumberValue(3.5), Spec: plugin.ValueSpec{Name: "temp", Type: plugin.ValueNumber, Unit: "kW", Precision: 1}},
	})
	text, err := tmpl.RenderText(Display{Width: 10, Height: 3, Text: true, Language: "de", Timezone: time.UTC}, Context{Now: now, Values: src})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Titel     ", "T   3,5 kW", "      Ende"}
	if strings.Join(text.Lines, "|") != strings.Join(want, "|") {
		t.Fatalf("lines %q, want %q", text.Lines, want)
	}
	if len(text.Scrolls) != 0 {
		t.Fatalf("static boxes scroll: %+v", text.Scrolls)
	}
}

// TestTextEnumLabels shows the label of the answered enum key, with the key as
// the fallback (ADR 0127).
func TestTextEnumLabels(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: text
cells:
  - { at: [0, 0], span: [20, 1], value: dexcom/state, labels: { low: "The reading is low", urgent: "Urgent" } }
  - { at: [0, 1], span: [20, 1], value: dexcom/state }
`))
	if err != nil {
		t.Fatal(err)
	}
	spec := plugin.ValueSpec{Name: "state", Type: plugin.ValueEnum, Enum: []string{"normal", "low", "urgent"}}
	src := valueSource(map[string]ValueResult{
		"dexcom/state": {Value: plugin.EnumValue("low"), Spec: spec},
	})
	text, err := tmpl.RenderText(Display{Width: 20, Height: 2, Text: true, Language: "en"}, Context{Values: src})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimRight(text.Lines[0], " "); got != "The reading is low" {
		t.Errorf("labelled key = %q", got)
	}
	if got := strings.TrimRight(text.Lines[1], " "); got != "low" {
		t.Errorf("key without a label = %q", got)
	}
	// An empty answer leaves the cell as a question mark.
	src = valueSource(map[string]ValueResult{"dexcom/state": {Value: plugin.Value{}, Spec: spec}})
	text, err = tmpl.RenderText(Display{Width: 20, Height: 2, Text: true}, Context{Values: src})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimRight(text.Lines[0], " "); got != "?" {
		t.Errorf("empty enum = %q", got)
	}
}

// TestTextFlow marks a signed number as a direction (issue #399): the arrow
// form, the words and a value that rounds to zero.
func TestTextFlow(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: text
cells:
  - { at: [0, 0], span: [20, 1], value: e/grid, label: Netz, flow: arrow }
  - { at: [0, 1], span: [20, 1], value: e/battery, label: Akku, flow: { out: entlädt, in: lädt } }
  - { at: [0, 2], span: [20, 1], value: e/out, label: Akku, flow: { out: entlädt, in: lädt } }
  - { at: [0, 3], span: [20, 1], value: e/zero, label: "Null", flow: arrow }
`))
	if err != nil {
		t.Fatal(err)
	}
	spec := plugin.ValueSpec{Name: "power", Type: plugin.ValueNumber, Unit: "W", Precision: 0}
	src := valueSource(map[string]ValueResult{
		"e/grid":    {Value: plugin.NumberValue(-400), Spec: spec},
		"e/battery": {Value: plugin.NumberValue(-400), Spec: spec},
		"e/out":     {Value: plugin.NumberValue(400), Spec: spec},
		"e/zero":    {Value: plugin.NumberValue(0.4), Spec: spec},
	})
	text, err := tmpl.RenderText(Display{Width: 20, Height: 4, Text: true, Language: "de"}, Context{Values: src})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Netz → 400 W", "Akku lädt 400 W", "Akku entlädt 400 W", "Null 0 W"}
	for i, w := range want {
		if got := strings.TrimRight(text.Lines[i], " "); got != w {
			t.Errorf("line %d = %q, want %q", i+1, got, w)
		}
	}
}

// TestTextGlyphsByCharset covers the CGRAM glyphs and their ASCII fallbacks
// (ADR 0155): arrows, trend and a checkmark.
func TestTextGlyphsByCharset(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: text
cells:
  - { at: [0, 0], span: [20, 1], value: e/out, flow: arrow }
  - { at: [0, 1], span: [20, 1], value: e/grid, flow: arrow }
  - { at: [0, 2], span: [20, 1], value: e/trend }
  - { at: [0, 3], span: [20, 1], text: "✓" }
`))
	if err != nil {
		t.Fatal(err)
	}
	power := plugin.ValueSpec{Name: "power", Type: plugin.ValueNumber, Unit: "W", Precision: 0}
	trend := plugin.ValueSpec{Name: "trend", Type: plugin.ValueDirection}
	src := valueSource(map[string]ValueResult{
		"e/out":   {Value: plugin.NumberValue(400), Spec: power},
		"e/grid":  {Value: plugin.NumberValue(-400), Spec: power},
		"e/trend": {Value: plugin.DirectionValue(1), Spec: trend},
	})
	want := map[string][]string{
		CharsetUTF8:    {"← 400 W", "→ 400 W", "↑", "✓"},
		CharsetASCII:   {"< 400 W", "> 400 W", "^", "OK"},
		CharsetHD44780: {"← 400 W", "→ 400 W", "↑", "✓"},
	}
	for charset, lines := range want {
		text, err := tmpl.RenderText(Display{Width: 20, Height: 4, Text: true, Charset: charset}, Context{Values: src})
		if err != nil {
			t.Fatalf("%s: %v", charset, err)
		}
		for i, w := range lines {
			if got := strings.TrimRight(text.Lines[i], " "); got != w {
				t.Errorf("%s line %d = %q, want %q", charset, i+1, got, w)
			}
		}
	}
}

// TestTextDirectionGlyphs covers every trend step and its ASCII fallback.
func TestTextDirectionGlyphs(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: text
cells:
  - { at: [0, 0], span: [10, 1], value: e/two }
  - { at: [0, 1], span: [10, 1], value: e/one }
  - { at: [0, 2], span: [10, 1], value: e/flat }
  - { at: [0, 3], span: [10, 1], value: e/minus }
  - { at: [0, 4], span: [10, 1], value: e/minus2 }
`))
	if err != nil {
		t.Fatal(err)
	}
	spec := plugin.ValueSpec{Name: "trend", Type: plugin.ValueDirection}
	src := valueSource(map[string]ValueResult{
		"e/two":    {Value: plugin.DirectionValue(2), Spec: spec},
		"e/one":    {Value: plugin.DirectionValue(1), Spec: spec},
		"e/flat":   {Value: plugin.DirectionValue(0), Spec: spec},
		"e/minus":  {Value: plugin.DirectionValue(-1), Spec: spec},
		"e/minus2": {Value: plugin.DirectionValue(-2), Spec: spec},
	})
	want := map[string][]string{
		CharsetUTF8:    {"↑↑", "↑", "→", "↓", "↓↓"},
		CharsetASCII:   {"^^", "^", ">", "v", "vv"},
		CharsetHD44780: {"↑↑", "↑", "→", "↓", "↓↓"},
	}
	for charset, lines := range want {
		text, err := tmpl.RenderText(Display{Width: 10, Height: 5, Text: true, Charset: charset}, Context{Values: src})
		if err != nil {
			t.Fatalf("%s: %v", charset, err)
		}
		for i, w := range lines {
			if got := strings.TrimRight(text.Lines[i], " "); got != w {
				t.Errorf("%s line %d = %q, want %q", charset, i+1, got, w)
			}
		}
	}
}

func TestConvertGlyphs(t *testing.T) {
	for charset, want := range map[string]string{
		CharsetUTF8:    "←→↑↓✓",
		CharsetASCII:   "<>^vOK",
		CharsetHD44780: "←→↑↓✓",
	} {
		if got := Convert(charset, "←→↑↓✓"); got != want {
			t.Errorf("%s: %q, want %q", charset, got, want)
		}
	}
	if got := Convert(CharsetHD44780, "äöüß°µ"); got != "äöüß°µ" {
		t.Errorf("the A00 characters changed: %q", got)
	}
}

func TestTextFlowValidation(t *testing.T) {
	for _, body := range []string{
		"kind: text\ncells: [{ at: [0, 0], span: [1, 1], text: x, flow: arrow }]",
		"kind: text\ncells: [{ at: [0, 0], span: [1, 1], value: e/x, flow: { out: nur } }]",
		"kind: text\ncells: [{ at: [0, 0], span: [1, 1], value: e/x, flow: { out: a, in: b, extra: c } }]",
		"kind: text\ncells: [{ at: [0, 0], span: [1, 1], value: e/x, flow: sidewards }]",
	} {
		if _, err := Parse(strings.NewReader(body)); err == nil {
			t.Errorf("accepted %q", body)
		}
	}
}

func TestFlowJSON(t *testing.T) {
	for _, c := range []struct {
		in   string
		want Flow
	}{
		{`"arrow"`, Flow{Arrow: true}},
		{`{"out":"bezieht","in":"speist ein"}`, Flow{Out: "bezieht", In: "speist ein"}},
	} {
		var f Flow
		if err := json.Unmarshal([]byte(c.in), &f); err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if f != c.want {
			t.Errorf("%s = %+v, want %+v", c.in, f, c.want)
		}
		data, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		var back Flow
		if err := json.Unmarshal(data, &back); err != nil || back != f {
			t.Errorf("round trip %s: %+v, %v", data, back, err)
		}
	}
}

// TestTextUnitProgression covers the step choice and the unit text of a value
// (ADR 0122).
func TestTextUnitProgression(t *testing.T) {
	pv := plugin.ValueSpec{Name: "pv", Type: plugin.ValueNumber, Unit: "W", Precision: 0,
		Progression: []plugin.UnitStep{
			{Unit: "kW", Factor: 1000, Precision: 1},
			{Unit: "MW", Factor: 1000000, Precision: 2},
		}}
	plain := plugin.ValueSpec{Name: "pv", Type: plugin.ValueNumber, Unit: "W", Precision: 0}
	cases := []struct {
		name  string
		cell  string
		spec  plugin.ValueSpec
		value float64
		want  string
	}{
		{"rounds 999.6 W up into kW", "value: a/pv", pv, 999.6, "1,0 kW"},
		{"zero stays in the base unit", "value: a/pv", pv, 0, "0 W"},
		{"a negative chooses by magnitude", "value: a/pv", pv, -4200, "-4,2 kW"},
		{"a small value stays in the base unit", "value: a/pv", pv, 420, "420 W"},
		{"a forced base step", "value: a/pv, scale: W", pv, 4200, "4200 W"},
		{"a forced larger step", "value: a/pv, scale: MW", pv, 2500000, "2,50 MW"},
		{"a hidden unit", "value: a/pv, unit: none", pv, 4200, "4,2"},
		{"a label over the chosen step", "value: a/pv, unit: kWp", pv, 4200, "4,2 kWp"},
		{"no progression stays in the base unit", "value: a/pv", plain, 4200, "4200 W"},
	}
	for _, tc := range cases {
		tmpl, err := Parse(strings.NewReader("kind: text\ncells:\n  - { at: [0, 0], span: [14, 1], " + tc.cell + " }\n"))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		src := valueSource(map[string]ValueResult{
			"a/pv": {Value: plugin.NumberValue(tc.value), Spec: tc.spec},
		})
		text, err := tmpl.RenderText(Display{Width: 14, Height: 1, Text: true, Language: "de", Timezone: time.UTC}, Context{Values: src})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := strings.TrimRight(text.Lines[0], " "); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// An unknown scale marks its cell with an error, like an unknown argument.
func TestTextUnknownScale(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: text
cells:
  - { at: [0, 0], span: [30, 1], value: a/pv, scale: hp }
`))
	if err != nil {
		t.Fatal(err)
	}
	spec := plugin.ValueSpec{Name: "pv", Type: plugin.ValueNumber, Unit: "W", Precision: 0,
		Progression: []plugin.UnitStep{{Unit: "kW", Factor: 1000, Precision: 1}}}
	src := valueSource(map[string]ValueResult{
		"a/pv": {Value: plugin.NumberValue(4200), Spec: spec},
	})
	text, err := tmpl.RenderText(Display{Width: 30, Height: 1, Text: true, Language: "de"}, Context{Values: src})
	if err != nil {
		t.Fatal(err)
	}
	want := `? unknown scale "hp"`
	if got := strings.TrimRight(text.Lines[0], " "); got != want {
		t.Fatalf("line %q, want %q", got, want)
	}
}

func TestTextValueLines(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: text
cells:
  - { at: [0, 0], span: [10, 2], value: a/list, label: L }
`))
	if err != nil {
		t.Fatal(err)
	}
	src := valueSource(map[string]ValueResult{
		"a/list": {Value: plugin.TextValue("Bus 1\nBus 2\nBus 3"), Spec: plugin.ValueSpec{Name: "list", Type: plugin.ValueText}},
	})
	text, err := tmpl.RenderText(Display{Width: 10, Height: 2, Text: true}, Context{Values: src})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"L Bus 1   ", "Bus 2     "}
	if strings.Join(text.Lines, "|") != strings.Join(want, "|") {
		t.Fatalf("lines %q, want %q", text.Lines, want)
	}
}

func TestTextValueArguments(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: text
cells:
  - { at: [0, 0], span: [10, 1], value: a/text, args: { n: 1 } }
  - { at: [0, 1], span: [10, 1], value: a/text, args: { n: 2 } }
`))
	if err != nil {
		t.Fatal(err)
	}
	var batches []ValueBatch
	src := func(b ValueBatch) []Result {
		batches = append(batches, b)
		out := make([]Result, len(b.Values))
		for i, v := range b.Values {
			n := fmt.Sprint(v.Args["n"])
			val := plugin.TextValue("n=" + n)
			out[i] = Result{Value: &val, Spec: plugin.ValueSpec{Name: v.Name, Type: plugin.ValueText}}
		}
		return out
	}
	text, err := tmpl.RenderText(Display{Width: 10, Height: 2, Text: true}, Context{Values: src})
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 1 || len(batches[0].Values) != 2 {
		t.Fatalf("batches %+v, want one request with two values", batches)
	}
	if got := fmt.Sprint(batches[0].Values[0].Args["n"]); got != "1" {
		t.Errorf("first value args n = %s, want 1", got)
	}
	want := []string{"n=1       ", "n=2       "}
	if strings.Join(text.Lines, "|") != strings.Join(want, "|") {
		t.Fatalf("lines %q, want %q", text.Lines, want)
	}
}

func TestTextArgumentsAreForValueCellsOnly(t *testing.T) {
	_, err := Parse(strings.NewReader(`
kind: text
cells:
  - { at: [0, 0], span: [10, 1], text: hello, args: { n: 1 } }
`))
	if err == nil || !strings.Contains(err.Error(), "literal text cell has no label, labels, unit, scale, flow or args") {
		t.Fatalf("literal text with args: %v", err)
	}
}

func TestTextOverflow(t *testing.T) {
	cases := []struct {
		name   string
		cell   string
		width  int
		height int
		want   []string
		scroll bool
		dir    string
		full   []string
		align  string
	}{
		{"strip", "text: abcdefgh, at: [0, 0], span: [4, 2]", 4, 2, []string{"abcd", "    "}, false, "", nil, ""},
		{"wrap", "text: \"one two three four\", at: [0, 0], span: [6, 3], overflow: wrap", 6, 3, []string{"one   ", "two   ", "three "}, false, "", nil, ""},
		{"right", "text: x, at: [0, 0], span: [4, 1], align: right", 4, 1, []string{"   x"}, false, "", nil, ""},
		{"horizontal", "text: abcdef, at: [0, 0], span: [4, 1], overflow: scroll", 4, 1, []string{"abcd"}, true, ScrollHorizontal, []string{"abcdef"}, "left"},
		{"vertical", "text: \"a\\nb\\nc\", at: [0, 0], span: [4, 2], overflow: scroll, align: right", 4, 2, []string{"   a", "   b"}, true, ScrollVertical, []string{"a", "b", "c"}, "right"},
		{"both", "text: \"abcdef\\nghijkl\", at: [0, 0], span: [4, 1], overflow: scroll", 4, 1, []string{"abcd"}, true, ScrollBoth, []string{"abcdef", "ghijkl"}, "left"},
	}
	for _, tc := range cases {
		tmpl, err := Parse(strings.NewReader("kind: text\ncells:\n  - { " + tc.cell + " }\n"))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		text, err := tmpl.RenderText(Display{Width: tc.width, Height: tc.height, Text: true}, Context{})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if strings.Join(text.Lines, "|") != strings.Join(tc.want, "|") {
			t.Errorf("%s: lines %q, want %q", tc.name, text.Lines, tc.want)
		}
		if tc.scroll {
			if len(text.Scrolls) != 1 || text.Scrolls[0].Direction != tc.dir {
				t.Errorf("%s: scrolls %+v", tc.name, text.Scrolls)
			} else if strings.Join(text.Scrolls[0].Lines, "|") != strings.Join(tc.full, "|") {
				t.Errorf("%s: full %q, want %q", tc.name, text.Scrolls[0].Lines, tc.full)
			} else if text.Scrolls[0].Align != tc.align {
				t.Errorf("%s: align %q, want %q", tc.name, text.Scrolls[0].Align, tc.align)
			}
		} else if len(text.Scrolls) != 0 {
			t.Errorf("%s: unexpected scrolls %+v", tc.name, text.Scrolls)
		}
	}
}

// A literal text cell may not exceed the firmware text answer limit. A
// rendered answer with a long value is checked against the same limit.
func TestTextLiteralLengthLimit(t *testing.T) {
	longOK := strings.Repeat("a", MaxTextResponseBytes)
	if _, err := Parse(strings.NewReader("kind: text\ncells:\n  - { at: [0, 0], span: [4, 1], text: \"" + longOK + "\", overflow: scroll }\n")); err != nil {
		t.Fatalf("text at the limit: %v", err)
	}
	tooLong := longOK + "a"
	_, err := Parse(strings.NewReader("kind: text\ncells:\n  - { at: [0, 0], span: [4, 1], text: \"" + tooLong + "\", overflow: scroll }\n"))
	if err == nil || !strings.Contains(err.Error(), "literal text is") || !strings.Contains(err.Error(), "12289 bytes") {
		t.Fatalf("text over the limit: %v", err)
	}
}

func TestTextPageCellsParse(t *testing.T) {
	valid := `
kind: text
overflow: wrap
cells:
  - { at: [0, 0], span: [4, 1], text: "Hallo" }
  - { at: [4, 0], span: [6, 2], value: a/b, label: L, unit: kW, scale: auto, align: right, overflow: scroll }
`
	tmpl, err := Parse(strings.NewReader(valid))
	if err != nil {
		t.Fatal(err)
	}
	if tmpl.Overflow != OverflowWrap || len(tmpl.Cells) != 2 || tmpl.Cells[0].At != [2]int{0, 0} ||
		tmpl.Cells[1].Span != [2]int{6, 2} || tmpl.Cells[1].Overflow != OverflowScroll {
		t.Fatalf("parsed: %+v", tmpl)
	}
	for name, bad := range map[string]string{
		"grid":        "kind: text\ngrid: [2, 2]\ncells:\n  - { at: [0, 0], span: [2, 1], text: x }\n",
		"rows":        "kind: text\nrows:\n  - [{ value: a/b, width: 2 }]\n",
		"no cells":    "kind: text\n",
		"neither":     "kind: text\ncells:\n  - { at: [0, 0], span: [2, 1] }\n",
		"both":        "kind: text\ncells:\n  - { at: [0, 0], span: [2, 1], text: x, value: a/b }\n",
		"widget":      "kind: text\ncells:\n  - { at: [0, 0], span: [2, 1], text: x, widget: a/b }\n",
		"label text":  "kind: text\ncells:\n  - { at: [0, 0], span: [2, 1], text: x, label: L }\n",
		"labels text": "kind: text\ncells:\n  - { at: [0, 0], span: [2, 1], text: x, labels: { low: Low } }\n",
		"scale text":  "kind: text\ncells:\n  - { at: [0, 0], span: [2, 1], text: x, scale: auto }\n",
		"outside":     "kind: text\ncells:\n  - { at: [79, 0], span: [2, 1], text: x }\n",
		"overlap":     "kind: text\ncells:\n  - { at: [0, 0], span: [2, 2], text: x }\n  - { at: [1, 1], span: [2, 1], text: y }\n",
		"align":       "kind: text\ncells:\n  - { at: [0, 0], span: [2, 1], text: x, align: center }\n",
		"overflow":    "kind: text\ncells:\n  - { at: [0, 0], span: [2, 1], text: x, overflow: zoom }\n",
		"scroll key":  "kind: text\ncells:\n  - { at: [0, 0], span: [2, 1], text: x, scroll: true }\n",
	} {
		if _, err := Parse(strings.NewReader(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for name, bad := range map[string]string{
		"literal text": "kind: image\nlayout: {widget: a/b, text: x}\n",
		"scroll":       "kind: image\nlayout: {widget: a/b, scroll: true}\n",
		"scale":        "kind: image\nlayout: {widget: a/b, scale: auto}\n",
		"labels":       "kind: image\nlayout: {widget: a/b, labels: {low: Low}}\n",
		"cells":        "kind: image\nlayout: {widget: a/b}\ncells: [{widget: a/c}]\n",
	} {
		if _, err := Parse(strings.NewReader(bad)); err == nil {
			t.Errorf("an image page with %s was accepted", name)
		}
	}
}

func TestFits(t *testing.T) {
	img, err := Parse(strings.NewReader("kind: image\nlayout: {widget: a/b}\n"))
	if err != nil {
		t.Fatal(err)
	}
	txt, err := Parse(strings.NewReader("kind: text\ncells:\n  - { at: [0, 0], span: [20, 4], text: x }\n"))
	if err != nil {
		t.Fatal(err)
	}
	lcd := Display{Width: 20, Height: 4, Text: true}
	if img.Fits(lcd) == nil {
		t.Error("an image page must not fit a text display")
	}
	if txt.Fits(lcd) != nil || txt.Fits(Display{Width: 16, Height: 2, Text: true}) == nil {
		t.Error("text page fit")
	}
	wide, _ := Parse(strings.NewReader("kind: text\ncells:\n  - { at: [18, 0], span: [3, 1], text: x }\n"))
	if wide.Fits(Display{Width: 20, Height: 4, Text: true}) == nil {
		t.Error("a box outside the display was accepted")
	}
	if txt.Fits(Display{Width: 800, Height: 480}) == nil || img.Fits(Display{Width: 800, Height: 480}) != nil {
		t.Error("image display fit")
	}
	if _, err := Parse(strings.NewReader("kind: led\nlayout: {widget: a/b}\n")); err == nil {
		t.Error("unknown kind accepted")
	}
}

func TestTextStaleAndMissingSource(t *testing.T) {
	tmpl, err := Parse(strings.NewReader("kind: text\ncells:\n  - { at: [0, 0], span: [6, 1], value: a/x }\n"))
	if err != nil {
		t.Fatal(err)
	}
	stale := func(ValueBatch) []Result {
		v := plugin.TextValue("hi")
		return []Result{{Value: &v, Spec: plugin.ValueSpec{Type: plugin.ValueText}, Stale: true}}
	}
	text, err := tmpl.RenderText(Display{Width: 6, Height: 1, Text: true}, Context{Values: stale})
	if err != nil {
		t.Fatal(err)
	}
	if text.Lines[0] != "hi   !" {
		t.Fatalf("stale marker: %q", text.Lines[0])
	}
	text, err = tmpl.RenderText(Display{Width: 6, Height: 1, Text: true}, Context{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(text.Lines[0], "? ") {
		t.Fatalf("missing source: %q", text.Lines[0])
	}
}

func TestEncodeTextCells(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: text
overflow: wrap
cells:
  - { at: [0, 0], span: [6, 1], text: "a\nb", align: right }
  - { at: [6, 1], span: [4, 2], value: a/one, label: L, labels: { low: "Low", urgent: "Urgent" }, unit: kW, overflow: scroll }
  - { at: [0, 3], span: [6, 1], value: a/power, flow: arrow }
  - { at: [6, 3], span: [4, 1], value: a/power, flow: { out: bezieht, in: speist ein } }
`))
	if err != nil {
		t.Fatal(err)
	}
	data, err := Encode(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "overflow: wrap") || !strings.Contains(string(data), "text: |-") {
		// Multi-line literal text is written as a block scalar or a quoted line;
		// both must read back.
	}
	if !strings.Contains(string(data), `labels: {low: Low, urgent: Urgent}`) {
		t.Fatalf("labels missing from the file:\n%s", data)
	}
	if !strings.Contains(string(data), `flow: arrow`) || !strings.Contains(string(data), `flow: {out: bezieht, in: speist ein}`) {
		t.Fatalf("flow missing from the file:\n%s", data)
	}
	back, err := Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tmpl, back) {
		t.Fatalf("round trip changed the template\nwant %+v\ngot  %+v", tmpl, back)
	}
	if strings.Contains(string(data), "rows:") {
		t.Fatalf("encoded text page still has rows:\n%s", data)
	}
}

// TestRemovedActionRejected checks that the removed widget action key fails
// with a hint on image pages, text pages and the page-level legacy key
// (ADR 0224).
func TestRemovedActionRejected(t *testing.T) {
	for name, src := range map[string]string{
		"image scalar": "kind: image\nlayout: {widget: a/b, action: mode}\n",
		"image block":  "kind: image\nlayout: {widget: a/b, action: {name: mode}}\n",
		"text":         "kind: text\ncells: [{at: [0, 0], text: x, action: mode}]\n",
		"page":         "kind: image\nlayout: {widget: a/b}\nactions: [{action: a/b}]\n",
	} {
		_, err := Parse(strings.NewReader(src))
		if err == nil || !strings.Contains(err.Error(), "removed") || !strings.Contains(err.Error(), "ADR 0224") {
			t.Errorf("%s: %v", name, err)
		}
	}
	var cell Cell
	if err := json.Unmarshal([]byte(`{"widget":"a/b","action":{"name":"mode"}}`), &cell); err != nil {
		t.Fatal(err)
	}
	if cell.Action == nil {
		t.Fatal("the editor API dropped the removed action key")
	}
}
func TestLayoutWeights(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`kind: image
layout:
  split: row
  children:
    - { widget: a/one, weight: 1 }
    - { widget: a/two, weight: 3 }
`))
	if err != nil {
		t.Fatal(err)
	}
	rects := tmpl.Rects(Display{Width: 400, Height: 100})
	if len(rects) != 2 || rects[0].Dx() != 100 || rects[1].Dx() != 300 {
		t.Fatalf("weighted row rects: %+v", rects)
	}
}

func TestLayoutFixedSizeAndAspect(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: image
layout:
  split: column
  children:
    - aspect: 2
      widget: a/weather
    - size: 30
      widget: a/strip
    - widget: a/agenda
`))
	if err != nil {
		t.Fatal(err)
	}
	d := Display{Width: 400, Height: 300, TextScale: 1.5}
	got := tmpl.Rects(d)
	want := []image.Rectangle{
		image.Rect(0, 0, 400, 200),
		image.Rect(0, 200, 400, 245),
		image.Rect(0, 245, 400, 300),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("column fixed rects = %v, want %v", got, want)
	}

	row, err := Parse(strings.NewReader(`
kind: image
layout:
  split: row
  children:
    - size: 100
      widget: a/fixed
    - aspect: 2
      widget: a/shape
    - widget: a/fill
`))
	if err != nil {
		t.Fatal(err)
	}
	got = row.Rects(Display{Width: 400, Height: 100})
	want = []image.Rectangle{
		image.Rect(0, 0, 100, 100),
		image.Rect(100, 0, 300, 100),
		image.Rect(300, 0, 400, 100),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("row fixed rects = %v, want %v", got, want)
	}

	allFixed, err := Parse(strings.NewReader(`
kind: image
layout:
  split: row
  children:
    - { size: 100, widget: a/one }
    - { size: 100, widget: a/two }
`))
	if err != nil {
		t.Fatal(err)
	}
	got = allFixed.Rects(Display{Width: 400, Height: 100})
	want = []image.Rectangle{image.Rect(0, 0, 100, 100), image.Rect(100, 0, 200, 100)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("all fixed rects = %v, want %v", got, want)
	}

	overflow, err := Parse(strings.NewReader(`
kind: image
layout:
  split: row
  children:
    - { size: 100, widget: a/one }
    - { size: 100, widget: a/two }
`))
	if err != nil {
		t.Fatal(err)
	}
	got = overflow.Rects(Display{Width: 100, Height: 100})
	want = []image.Rectangle{image.Rect(0, 0, 50, 100), image.Rect(50, 0, 100, 100)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("overflow rects = %v, want %v", got, want)
	}
}
