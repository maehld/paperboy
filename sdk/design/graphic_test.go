package design

import (
	"image"
	"math"
	"testing"
)

func TestNewGraphic(t *testing.T) {
	canvas := Canvas{Width: 800, Height: 240}
	for _, tc := range []struct {
		name string
		cell image.Rectangle
		want float64
	}{
		{"design cell", image.Rect(0, 0, 800, 240), 1},
		{"full e1001", image.Rect(0, 0, 800, 480), 1},
		{"full e1003", image.Rect(0, 0, 1872, 1404), 2.34},
		{"small cell", image.Rect(0, 0, 400, 120), 0.5},
	} {
		if got := NewGraphic(tc.cell, canvas).K; math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s: K = %v, want %v", tc.name, got, tc.want)
		}
	}
	if g := NewGraphic(image.Rect(0, 0, 100, 100), Canvas{}); g.K != 0 {
		t.Errorf("an empty canvas scaled with %v", g.K)
	}
	if g := NewGraphic(image.Rect(0, 0, 100, 100), Canvas{Width: -1, Height: 10}); g.K != 0 {
		t.Errorf("a negative canvas scaled with %v", g.K)
	}
}

func TestGraphicPx(t *testing.T) {
	g := NewGraphic(image.Rect(0, 0, 1600, 480), Canvas{Width: 800, Height: 240})
	if got := g.Px(300); got != 600 {
		t.Errorf("Px(300) = %v, want 600", got)
	}
	if got := g.Px(7.5); got != 15 {
		t.Errorf("Px(7.5) = %v, want 15", got)
	}
}

func TestGraphicBorder(t *testing.T) {
	for _, tc := range []struct {
		name string
		cell image.Rectangle
		want int
	}{
		{"small cell", image.Rect(0, 0, 240, 180), 1},
		{"design cell", image.Rect(0, 0, 800, 240), 2},
		{"full e1001", image.Rect(0, 0, 800, 480), 2},
		{"full e1003", image.Rect(0, 0, 1872, 1404), 4},
	} {
		g := NewGraphic(tc.cell, Canvas{Width: 800, Height: 240})
		if got := g.Border(1.5); got != tc.want {
			t.Errorf("%s: Border(1.5) = %d, want %d", tc.name, got, tc.want)
		}
	}
	if got := (Graphic{}).Border(5); got != 1 {
		t.Errorf("a zero graphic drew a %d px border", got)
	}
}
