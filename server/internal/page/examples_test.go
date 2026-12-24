package page

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestExamplePagesParse keeps the shipped examples as standalone page files.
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
		if _, err := Parse(strings.NewReader(string(data))); err != nil {
			t.Errorf("%s does not read as a page: %v", file, err)
		}
	}
}

// TestStickyOverviewRenders renders the Sticky overview page at the Sticky
// size and checks the agenda cell and its arguments (ADR 0207).
func TestStickyOverviewRenders(t *testing.T) {
	variantFile := filepath.Join("..", "..", "..", "examples", "pages", "uebersicht-sticky.yaml")
	data, err := os.ReadFile(variantFile)
	if err != nil {
		t.Fatal(err)
	}
	variant, err := Parse(strings.NewReader(string(data)))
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
		if w.Layout.Cell.Width != 400 || w.Layout.Cell.Height != 260 {
			t.Errorf("agenda cell = %dx%d, want 400x260", w.Layout.Cell.Width, w.Layout.Cell.Height)
		}
	}
	if !found {
		t.Fatal("the variant lost its agenda")
	}
}
