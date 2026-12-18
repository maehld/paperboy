package paperboy

import (
	"errors"
	"image"
	"image/color"
)

// encodeGray4 packs img as a raw 2 bpp gray4 page frame for a four-level
// panel. This is the spike-only frame experiment of issue #754, next to QOI
// (ADR 0072). Four pixels share one byte, MSB first, and a row is padded to
// ceil(width/4) bytes. The values are 0=black, 1=dark gray, 2=light gray and
// 3=white.
//
// The bytes are in page/composed orientation. The device applies its mounting
// and server rotation before it writes the panel buffer.
func encodeGray4(img image.Image) ([]byte, error) {
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return nil, errors.New("gray4: empty image")
	}
	stride := (width + 3) / 4
	out := make([]byte, stride*height)
	set := func(x, y int, level uint8) {
		out[y*stride+x/4] |= level << (6 - (x&3)*2)
	}

	if p, ok := img.(*image.Paletted); ok {
		levels := make([]uint8, len(p.Palette))
		for i, c := range p.Palette {
			levels[i] = gray4Level(qoiColor(c))
		}
		for y := 0; y < height; y++ {
			row := p.Pix[(bounds.Min.Y+y-p.Bounds().Min.Y)*p.Stride:]
			for x := 0; x < width; x++ {
				level := levels[int(row[bounds.Min.X+x-p.Bounds().Min.X])]
				if level != 0 {
					set(x, y, level)
				}
			}
		}
		return out, nil
	}

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			level := gray4Level(qoiColor(img.At(bounds.Min.X+x, bounds.Min.Y+y)))
			if level != 0 {
				set(x, y, level)
			}
		}
	}
	return out, nil
}

// gray4Level uses the same luma formula and thresholds as the firmware's
// pb_level and pb_qoi_level.
func gray4Level(c color.RGBA) uint8 {
	luma := uint8((int(c.R)*77 + int(c.G)*150 + int(c.B)*29) >> 8)
	switch {
	case luma < 43:
		return 0
	case luma < 128:
		return 1
	case luma < 213:
		return 2
	default:
		return 3
	}
}
