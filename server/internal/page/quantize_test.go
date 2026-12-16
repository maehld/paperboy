package page

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/maehld/paperboy/sdk/render"
)

// TestDrawQuantizedMatchesRenderQuantize checks that the direct draw keeps the
// exact pixels of render.Quantize followed by draw.Draw for every source kind
// used by widgets and tests (issue #720).
func TestDrawQuantizedMatchesRenderQuantize(t *testing.T) {
	pal := color.Palette{
		color.RGBA{0, 0, 0, 255},
		color.RGBA{90, 90, 90, 255},
		color.RGBA{170, 170, 170, 255},
		color.RGBA{255, 255, 255, 255},
		color.NRGBA{40, 120, 200, 128},
		color.RGBA{200, 40, 40, 0},
	}
	same := image.NewPaletted(image.Rect(3, 5, 13, 12), render.Gray16Palette)
	for y := 5; y < 12; y++ {
		for x := 3; x < 13; x++ {
			same.SetColorIndex(x, y, uint8((x*3+y*5)%16))
		}
	}
	diff := image.NewPaletted(image.Rect(0, 0, 8, 7), pal)
	for y := 0; y < 7; y++ {
		for x := 0; x < 8; x++ {
			diff.SetColorIndex(x, y, uint8((x+y)%len(pal)))
		}
	}
	gray := image.NewGray(image.Rect(1, 2, 9, 9))
	rgba := image.NewRGBA(image.Rect(0, 0, 8, 7))
	nrgba := image.NewNRGBA(image.Rect(0, 0, 8, 7))
	for y := 0; y < 8; y++ {
		for x := 0; x < 9; x++ {
			if x < 8 && y < 9 && y >= 2 && x >= 1 {
				gray.SetGray(x, y, color.Gray{uint8((x*29 + y*17) % 256)})
			}
			if x < 8 && y < 7 {
				rgba.SetRGBA(x, y, color.RGBA{uint8((x * 31) % 256), uint8((y * 41) % 256), uint8((x + y) * 19), uint8(128 + x*9)})
				nrgba.SetNRGBA(x, y, color.NRGBA{uint8((x * 23) % 256), uint8((y * 37) % 256), uint8((x*7 + y*11) % 256), uint8(x * 30)})
			}
		}
	}
	sources := map[string]image.Image{"same": same, "diff": diff, "gray": gray, "rgba": rgba, "nrgba": nrgba}
	for _, levels := range []int{2, 4, 16} {
		for name, src := range sources {
			b := src.Bounds()
			area := image.Rect(2, 1, 2+b.Dx(), 1+b.Dy())
			want := render.NewCanvas(area.Max.X+2, area.Max.Y+2, levels)
			draw.Draw(want, area, render.Quantize(src, levels), image.Point{}, draw.Src)
			got := render.NewCanvas(area.Max.X+2, area.Max.Y+2, levels)
			drawQuantized(got, area, src)
			if len(want.Pix) != len(got.Pix) {
				t.Fatalf("%s/%d: size differs", name, levels)
			}
			for i := range want.Pix {
				if want.Pix[i] != got.Pix[i] {
					t.Fatalf("%s/%d: pixel %d = %d, want %d", name, levels, i, got.Pix[i], want.Pix[i])
				}
			}
		}
	}
}
