package shopicons

import (
	"image"
	"image/color"
	"testing"

	"github.com/maehld/paperboy/sdk/render"
)

func TestBatteryLevel(t *testing.T) {
	steps := []struct {
		fraction float64
		want     string
	}{
		{0, Empty},
		{0.124, Empty},
		{0.125, Quarter},
		{0.374, Quarter},
		{0.375, Half},
		{0.624, Half},
		{0.625, ThreeQuarters},
		{0.874, ThreeQuarters},
		{0.875, Full},
		{1, Full},
		{-1, Empty},
		{2, Full},
	}
	for _, step := range steps {
		if got := BatteryLevel(step.fraction); got != step.want {
			t.Errorf("%.3f: %q, want %q", step.fraction, got, step.want)
		}
	}
}

// TestDrawIcons checks every pictogram at the sizes of the cards, the balance
// and the status bar, on a 1-bit and on a gray panel.
func TestDrawIcons(t *testing.T) {
	for name := range iconPaths {
		for _, size := range []int{12, 20, 24, 40} {
			for _, levels := range []int{2, 4} {
				img := render.NewCanvas(size, size, levels)
				Draw(img, name, img.Rect, color.Black)
				if !hasInk(img) {
					t.Errorf("%s at %d px on %d levels: nothing drawn", name, size, levels)
				}
			}
		}
	}
}

// TestDrawRotatedLiesWide checks that the rotation turns the vertical battery
// into a wide glyph.
func TestDrawRotatedLiesWide(t *testing.T) {
	img := render.NewCanvas(80, 40, 4)
	DrawRotated(img, Half, img.Rect, color.Black)
	b, ok := inkBounds(img)
	if !ok {
		t.Fatal("nothing drawn")
	}
	if b.Dx() <= b.Dy() {
		t.Errorf("rotated battery is %dx%d, want wider than high", b.Dx(), b.Dy())
	}
}

// TestDrawLiesTall keeps the unrotated battery vertical.
func TestDrawLiesTall(t *testing.T) {
	img := render.NewCanvas(40, 80, 4)
	Draw(img, Half, img.Rect, color.Black)
	b, ok := inkBounds(img)
	if !ok {
		t.Fatal("nothing drawn")
	}
	if b.Dy() <= b.Dx() {
		t.Errorf("upright battery is %dx%d, want higher than wide", b.Dx(), b.Dy())
	}
}

// TestDrawPartialCoverageUsesGray checks that a gray panel uses partial
// coverage as gray tones, so the edges of an icon are smooth.
func TestDrawPartialCoverageUsesGray(t *testing.T) {
	img := render.NewCanvas(40, 40, 4)
	Draw(img, Home, img.Rect, color.Black)
	if countIndex(img, 1)+countIndex(img, 2) == 0 {
		t.Error("the icon has no gray edge on a four-level panel")
	}
}

// TestDrawIdleGray uses the darkest tone of the ink, so an idle icon dims.
func TestDrawIdleGray(t *testing.T) {
	img := render.NewCanvas(40, 40, 4)
	Draw(img, Home, img.Rect, render.DarkGray)
	if countIndex(img, 0) > 0 {
		t.Error("the idle icon has black pixels")
	}
	if countIndex(img, 1) == 0 {
		t.Error("the idle icon has no dark gray pixel")
	}
}

func hasInk(img *image.Paletted) bool {
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) != 0 {
				return true
			}
		}
	}
	return false
}

func inkBounds(img *image.Paletted) (image.Rectangle, bool) {
	r := image.Rectangle{}
	found := false
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) == 0 {
				continue
			}
			if !found {
				r = image.Rect(x, y, x+1, y+1)
				found = true
				continue
			}
			r = r.Union(image.Rect(x, y, x+1, y+1))
		}
	}
	return r, found
}

func countIndex(img *image.Paletted, index uint8) int {
	n := 0
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) == index {
				n++
			}
		}
	}
	return n
}
