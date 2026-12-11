package render

import (
	"image"
	"image/color"
	"testing"
)

// TestDitherSpreadsMidGray checks that error diffusion produces light and dark
// pixels for a flat mid gray and keeps the average tone.
func TestDitherSpreadsMidGray(t *testing.T) {
	src := image.NewGray(image.Rect(0, 0, 16, 16))
	for i := range src.Pix {
		src.Pix[i] = 128
	}
	out := Dither(src, 2)
	light := 0
	for _, p := range out.Pix {
		if p != 0 {
			light++
		}
	}
	share := float64(light) / float64(len(out.Pix))
	if share < 0.4 || share > 0.6 {
		t.Fatalf("%.0f%% light pixels, want about half", share*100)
	}
}

// TestDitherKeepsPureTones checks that pure black and white stay exact.
func TestDitherKeepsPureTones(t *testing.T) {
	src := image.NewGray(image.Rect(0, 0, 80, 1))
	for x := 40; x < 80; x++ {
		src.SetGray(x, 0, color.Gray{255})
	}
	out := Dither(src, 4)
	for x := 0; x < 80; x++ {
		want := uint8(0)
		if x >= 40 {
			want = 3
		}
		if got := out.Pix[x]; got != want {
			t.Fatalf("pixel %d: index %d, want %d", x, got, want)
		}
	}
}

// TestDitherTransparentIsWhite checks that a transparent pixel turns white.
func TestDitherTransparentIsWhite(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1, 1))
	out := Dither(src, 16)
	if got := int(out.Pix[0]); got != 15 {
		t.Fatalf("transparent pixel became index %d, want white", got)
	}
}

// TestDitherUsesTheRequestedLevels checks the palette size and the bounds of
// the returned image.
func TestDitherUsesTheRequestedLevels(t *testing.T) {
	for _, levels := range []int{2, 4, 16} {
		out := Dither(image.NewGray(image.Rect(0, 0, 3, 2)), levels)
		if len(out.Palette) != levels {
			t.Errorf("%d levels: palette holds %d colors", levels, len(out.Palette))
		}
		if got := out.Bounds().Size(); got != (image.Point{X: 3, Y: 2}) {
			t.Errorf("%d levels: bounds %v, want 3x2", levels, got)
		}
	}
}
