package design

import (
	"image"
	"math"
	"testing"

	"github.com/maehld/paperboy/sdk/render"
)

func valueFacts(n int) []Fact {
	facts := make([]Fact, n)
	for i := range facts {
		facts[i] = Fact{Label: "label", Value: "12,4 °C"}
	}
	return facts
}

func TestValuesTilesInAWideCell(t *testing.T) {
	s := NewScale(20, 200)
	four := valueFacts(4)
	p, ok := fitValues(image.Rect(0, 0, 600, 160), four, s, ValuesOptions{})
	if !ok {
		t.Fatal("four facts did not fit")
	}
	if !p.layout.tiles || p.layout.cols != 2 || p.layout.rows != 2 {
		t.Fatalf("four facts: %+v", p.layout)
	}
	if p.valueSize != s.Title || p.textSize != s.Detail {
		t.Fatalf("roles: value %v text %v", p.valueSize, p.textSize)
	}
	six := valueFacts(6)
	p, ok = fitValues(image.Rect(0, 0, 600, 160), six, s, ValuesOptions{})
	if !ok {
		t.Fatal("six facts did not fit")
	}
	if !p.layout.tiles || p.layout.cols != 3 || p.layout.rows != 2 {
		t.Fatalf("six facts: %+v", p.layout)
	}
	eight := valueFacts(8)
	p, ok = fitValues(image.Rect(0, 0, 800, 160), eight, s, ValuesOptions{})
	if !ok {
		t.Fatal("eight facts did not fit")
	}
	if !p.layout.tiles || p.layout.cols != 4 || p.layout.rows != 2 {
		t.Fatalf("eight facts: %+v", p.layout)
	}
}

func TestValuesListsInANarrowOrTallCell(t *testing.T) {
	s := NewScale(20, 200)
	p, ok := fitValues(image.Rect(0, 0, 300, 400), valueFacts(6), s, ValuesOptions{})
	if !ok {
		t.Fatal("six facts did not fit a tall cell")
	}
	if p.layout.tiles {
		t.Fatalf("a tall cell used tiles: %+v", p.layout)
	}
	p, ok = fitValues(image.Rect(0, 0, 600, 400), valueFacts(9), s, ValuesOptions{})
	if !ok {
		t.Fatal("nine facts did not fit")
	}
	if p.layout.tiles {
		t.Fatalf("nine facts used tiles: %+v", p.layout)
	}
}

// A tile grid that cannot keep its minimum width falls back to a list.
func TestValuesFallsBackToAList(t *testing.T) {
	s := NewScale(80, 300)
	p, ok := fitValues(image.Rect(0, 0, 600, 300), valueFacts(6), s, ValuesOptions{})
	if !ok {
		t.Fatal("six facts did not fit")
	}
	if p.layout.tiles || p.layout.cols != 1 {
		t.Fatalf("tiles below the minimum width did not fall back: %+v", p.layout)
	}
}

func TestValuesDropsFromTheBottom(t *testing.T) {
	s := NewScale(20, 200)
	facts := valueFacts(6)
	p, ok := fitValues(image.Rect(0, 0, 200, 60), facts, s, ValuesOptions{})
	if !ok {
		t.Fatal("no fact fitted")
	}
	if len(p.facts) != 4 {
		t.Fatalf("%d facts drawn, want 4", len(p.facts))
	}
	for i, f := range p.facts {
		if f != facts[i] {
			t.Fatalf("fact %d is %+v, want %+v", i, f, facts[i])
		}
	}
}

func TestValuesTitle(t *testing.T) {
	s := NewScale(20, 200)
	r := image.Rect(0, 0, 300, 200)
	p, ok := fitValues(r, valueFacts(2), s, ValuesOptions{Title: "Wetter"})
	if !ok || !p.title || p.headerH == 0 {
		t.Fatalf("title: %+v ok=%v", p, ok)
	}
	p, ok = fitValues(r, valueFacts(2), s, ValuesOptions{})
	if !ok || p.title || p.headerH != 0 {
		t.Fatalf("empty title: %+v ok=%v", p, ok)
	}
}

func TestValuesTitleDropsFromTheBottom(t *testing.T) {
	s := NewScale(20, 200)
	facts := valueFacts(6)
	p, ok := fitValues(image.Rect(0, 0, 200, 80), facts, s, ValuesOptions{Title: "Wetter"})
	if !ok {
		t.Fatal("no fact fitted under the title")
	}
	if !p.title || p.headerH == 0 {
		t.Fatalf("title: %+v", p)
	}
	if len(p.facts) >= len(facts) {
		t.Fatalf("%d facts fit under the title, want fewer", len(p.facts))
	}
	for i, f := range p.facts {
		if f != facts[i] {
			t.Fatalf("fact %d is %+v, want %+v", i, f, facts[i])
		}
	}
}

func TestValuesTextFactUsesTheDetailRole(t *testing.T) {
	s := NewScale(20, 200)
	facts := []Fact{
		{Label: "Temperatur", Value: "12,4 °C"},
		{Label: "Wetterlage", Value: "Bedeckt", Text: true},
	}
	p, ok := fitValues(image.Rect(0, 0, 300, 200), facts, s, ValuesOptions{})
	if !ok {
		t.Fatal("a text value did not fit")
	}
	if p.valueSize != s.Title || p.textSize != s.Detail {
		t.Fatalf("roles: value %v text %v", p.valueSize, p.textSize)
	}
	img := render.NewCanvas(300, 200, 4)
	if !Values(img, img.Rect, facts, s, ValuesOptions{}) || ink(img) == 0 {
		t.Fatal("a text value did not draw")
	}
}

func TestValuesRule(t *testing.T) {
	s := NewScale(20, 200)
	img := render.NewCanvas(600, 160, 2)
	if !Values(img, img.Rect, valueFacts(2), s, ValuesOptions{Rule: 3}) {
		t.Fatal("values did not draw")
	}
	white := len(img.Palette) - 1
	for y := 0; y < img.Rect.Dy(); y++ {
		if int(img.ColorIndexAt(302, y)) == white {
			t.Fatalf("the three-pixel rule has a gap at y=%d", y)
		}
	}
	if int(img.ColorIndexAt(303, img.Rect.Dy()/2)) != white {
		t.Fatal("the rule is wider than three pixels")
	}
}

func TestValuesFitThePilotDisplays(t *testing.T) {
	displays := []struct {
		name string
		base float64
		cell image.Rectangle
	}{
		{"Sticky", 52, image.Rect(0, 0, 800, 151)},
		{"e1001", 39, image.Rect(0, 0, 800, 164)},
		{"e1003", 80, image.Rect(0, 0, 1872, 498)},
	}
	columns := map[int]int{4: 2, 6: 3, 8: 4}
	for _, d := range displays {
		s := NewScale(d.base, d.cell.Dy())
		for _, n := range []int{4, 6, 8} {
			p, ok := fitValues(d.cell, valueFacts(n), s, ValuesOptions{})
			if !ok {
				t.Fatalf("%s: %d facts did not fit", d.name, n)
			}
			if len(p.facts) != n {
				t.Fatalf("%s: %d of %d facts fit", d.name, len(p.facts), n)
			}
			if !p.layout.tiles || p.layout.cols != columns[n] || p.layout.rows != 2 {
				t.Fatalf("%s: %d facts use %+v", d.name, n, p.layout)
			}
			cw, ch := d.cell.Dx()/p.layout.cols, d.cell.Dy()/p.layout.rows
			insetX := max(gap(p.labelSize), 2)
			insetY := max(gap(p.valueSize)/3, 1)
			needH := lineHeight(p.labelSize) + gap(p.labelSize) + int(math.Round(p.valueSize*1.05))
			if ch-2*insetY < needH {
				t.Fatalf("%s: %d facts overlap vertically: %d < %d", d.name, n, ch-2*insetY, needH)
			}
			for _, f := range p.facts {
				size := p.valueSize
				if f.Text {
					size = p.textSize
				}
				if render.Measure(f.Value, size, true) > cw-2*insetX {
					t.Fatalf("%s: %d facts overlap horizontally: %q", d.name, n, f.Value)
				}
			}
		}
	}
}

func TestValuesDraw(t *testing.T) {
	s := NewScale(20, 200)
	img := render.NewCanvas(600, 160, 4)
	if !Values(img, img.Rect, valueFacts(4), s, ValuesOptions{Title: "Wetter", Rule: 1}) {
		t.Fatal("values did not draw")
	}
	if ink(img) == 0 {
		t.Fatal("values left the canvas empty")
	}
	if Values(img, img.Rect, nil, s, ValuesOptions{}) {
		t.Fatal("an empty list drew")
	}
	if Values(img, image.Rect(0, 0, 4, 4), valueFacts(2), s, ValuesOptions{}) {
		t.Fatal("values drew into a cell without room")
	}
}
