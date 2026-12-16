package page

import (
	"image"
	"image/color"
)

// drawQuantized writes src into the rectangle of dst with the gray levels of
// dst, compositing transparency onto white. dst must carry the evenly spaced
// gray palette of render.NewCanvas. It produces the same pixels as
// render.Quantize followed by draw.Draw, without the intermediate paletted
// image and without the per-pixel palette search of image/draw.drawPaletted.
// On an E1003 page that palette search dominated the composition time
// (issue #720).
func drawQuantized(dst *image.Paletted, area image.Rectangle, src image.Image) {
	if area.Empty() || src == nil {
		return
	}
	levels := len(dst.Palette)
	if levels < 2 {
		levels = 2
	}
	area = area.Intersect(dst.Rect)
	if area.Empty() {
		return
	}
	sb := src.Bounds()
	h := min(area.Dy(), sb.Dy())
	w := min(area.Dx(), sb.Dx())
	if w <= 0 || h <= 0 {
		return
	}
	dstX, dstY := area.Min.X-dst.Rect.Min.X, area.Min.Y-dst.Rect.Min.Y

	switch s := src.(type) {
	case *image.Paletted:
		lut := make([]uint8, len(s.Palette))
		for i, c := range s.Palette {
			lut[i] = grayIndex(c, levels)
		}
		dstOff := dst.PixOffset(dst.Rect.Min.X+dstX, dst.Rect.Min.Y+dstY)
		for y := 0; y < h; y++ {
			srcOff := s.PixOffset(sb.Min.X, sb.Min.Y+y)
			srcRow := s.Pix[srcOff : srcOff+w]
			dstRow := dst.Pix[dstOff : dstOff+w]
			for x, v := range srcRow {
				dstRow[x] = lut[v]
			}
			dstOff += dst.Stride
		}
	case *image.Gray:
		var lut [256]uint8
		for i := range lut {
			lut[i] = uint8(scaleLevel(uint32(i)*0x101, levels))
		}
		srcOff := s.PixOffset(sb.Min.X, sb.Min.Y)
		dstOff := dst.PixOffset(dst.Rect.Min.X+dstX, dst.Rect.Min.Y+dstY)
		for y := 0; y < h; y++ {
			srcRow := s.Pix[srcOff : srcOff+w]
			dstRow := dst.Pix[dstOff : dstOff+w]
			for x, v := range srcRow {
				dstRow[x] = lut[v]
			}
			srcOff += s.Stride
			dstOff += dst.Stride
		}
	default:
		dstOff := dst.PixOffset(dst.Rect.Min.X+dstX, dst.Rect.Min.Y+dstY)
		for y := 0; y < h; y++ {
			dstRow := dst.Pix[dstOff : dstOff+w]
			for x := 0; x < w; x++ {
				dstRow[x] = grayIndex(src.At(sb.Min.X+x, sb.Min.Y+y), levels)
			}
			dstOff += dst.Stride
		}
	}
}

// grayIndex maps one colour to a gray level of the destination palette. It
// keeps the arithmetic of render.Quantize exact.
func grayIndex(c color.Color, levels int) uint8 {
	r, g, b, a := c.RGBA()
	r += 0xffff - a
	g += 0xffff - a
	b += 0xffff - a
	lum := (299*r + 587*g + 114*b) / 1000
	return uint8(scaleLevel(lum, levels))
}

func scaleLevel(lum uint32, levels int) int {
	idx := int((lum*uint32(levels-1) + 0x7fff) / 0xffff)
	if idx >= levels {
		return levels - 1
	}
	return idx
}
