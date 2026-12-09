package page

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestExamplePagesParse keeps the shipped examples in the model of ADR 0110:
// a page file parses as a page, a variant file as a variant, and every entry of
// a page's variants map names a file that exists.
func TestExamplePagesParse(t *testing.T) {
	files, err := filepath.Glob("../../../examples/pages/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no example pages found")
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(filepath.Base(file), ".yaml")
		if strings.Contains(name, ".") {
			if _, err := ParseVariant(strings.NewReader(string(data))); err != nil {
				t.Errorf("%s does not read as a variant: %v", file, err)
			}
			continue
		}
		tmpl, err := Parse(strings.NewReader(string(data)))
		if err != nil {
			t.Errorf("%s does not read as a page: %v", file, err)
			continue
		}
		for display, label := range tmpl.Variants {
			variant := filepath.Join(filepath.Dir(file), name+"."+label+".yaml")
			if _, err := os.Stat(variant); err != nil {
				t.Errorf("%s sends %s to %s: %v", file, display, label, err)
			}
		}
	}
}

// TestStickyOverviewVariantRenders loads the Sticky variant through the page
// that names it and renders it at the Sticky size. The variant pins the seven
// agenda rows of its compact cell (ADR 0207).
func TestStickyOverviewVariantRenders(t *testing.T) {
	file := filepath.Join("..", "..", "..", "examples", "pages", "uebersicht.yaml")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	page, err := Parse(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	label, ok := page.Variants["sticky"]
	if !ok || label != "sticky" {
		t.Fatalf("sticky variant = %q, %v", label, ok)
	}
	variantFile := filepath.Join(filepath.Dir(file), "uebersicht."+label+".yaml")
	data, err = os.ReadFile(variantFile)
	if err != nil {
		t.Fatal(err)
	}
	variant, err := ParseVariant(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}

	var batch Batch
	src := func(b Batch) []Result {
		batch = b
		out := make([]Result, len(b.Widgets))
		for i, w := range b.Widgets {
			out[i] = Result{Image: image.NewGray(image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height))}
		}
		return out
	}
	display := Display{Width: 800, Height: 480, Levels: 4, TextScale: 1,
		StatusBar: &StatusBar{Height: 24}}
	if _, err := variant.RenderImage(display, Context{Now: time.Now(), Widgets: src}); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range batch.Widgets {
		if w.Plugin != "calendar" || w.Widget != "agenda" {
			continue
		}
		found = true
		if _, ok := w.Args["lines"]; ok {
			t.Errorf("agenda still forces lines: %v", w.Args)
		}
		if w.Layout.Cell.Width != 400 || w.Layout.Cell.Height != 261 {
			t.Errorf("agenda cell = %dx%d, want 400x261", w.Layout.Cell.Width, w.Layout.Cell.Height)
		}
	}
	if !found {
		t.Fatal("the variant lost its agenda")
	}
}
