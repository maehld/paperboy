package builtin

import (
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// banner is a full-cell message: a large optional emoji above a title and an
// optional subtitle, all centered and fitted to the cell (ADR 0227).
func (Plugin) banner(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	a := w.Arg()
	emoji, _ := render.Clean(strings.TrimSpace(a.String("emoji", "")))
	titleLines := bannerLines(a.String("title", ""))
	subLines := bannerLines(a.String("subtitle", ""))
	if emoji == "" && len(titleLines) == 0 && len(subLines) == 0 {
		return plugin.TooSmall(w)
	}

	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}

	body := req.TextPx(w)
	scale := design.NewScale(body, b.Dy())
	titleSize := scale.Hero
	subSize := scale.Title
	if len(titleLines) > 0 {
		titleSize = fitBannerText(titleLines, titleSize, true, b.Dx())
	}
	subSize = min(subSize, titleSize)
	if len(subLines) > 0 {
		subSize = fitBannerText(subLines, subSize, false, b.Dx())
	}

	gap := max(int(math.Round(body*0.18)), 2)
	textExists := len(titleLines) > 0 || len(subLines) > 0
	textHeight := func() int {
		h := bannerLinesHeight(titleLines, titleSize) + bannerLinesHeight(subLines, subSize)
		if len(titleLines) > 0 && len(subLines) > 0 {
			h += gap
		}
		return h
	}
	maxText := b.Dy()
	if emoji != "" && textExists {
		// Keep room for the emoji and its gap above the text.
		minBox, ok := bannerInkBounds(emoji, render.MinSize)
		if !ok || fixedCeil(minBox.Max.X-minBox.Min.X) > b.Dx() {
			return plugin.TooSmall(w)
		}
		maxText -= gap + fixedCeil(minBox.Max.Y-minBox.Min.Y)
	}
	if maxText < 0 || !shrinkBannerText(&titleSize, &subSize, titleLines, subLines, gap, maxText) {
		return plugin.TooSmall(w)
	}
	textH := textHeight()

	emojiSize := 0
	var emojiBox fixed.Rectangle26_6
	emojiW, emojiH := 0, 0
	if emoji != "" {
		slotH := b.Dy() - textH
		if textH > 0 {
			slotH -= gap
		}
		var ok bool
		emojiSize, emojiBox, ok = fitBannerEmoji(emoji, b.Dx(), slotH)
		if !ok {
			return plugin.TooSmall(w)
		}
		emojiW = fixedCeil(emojiBox.Max.X - emojiBox.Min.X)
		emojiH = fixedCeil(emojiBox.Max.Y - emojiBox.Min.Y)
	}

	total := textH + emojiH
	if emoji != "" && textH > 0 {
		total += gap
	}
	y := b.Min.Y + (b.Dy()-total)/2

	ink := color.Color(render.Black)
	if a.Bool("invert", false) {
		render.FillColor(img, img.Rect, render.Black)
		ink = render.White
	}

	if emoji != "" {
		left := b.Min.X + (b.Dx()-emojiW)/2
		dot := fixed.Point26_6{
			X: fixed.Int26_6(left*64) - emojiBox.Min.X,
			Y: fixed.Int26_6(y*64) - emojiBox.Min.Y,
		}
		d := font.Drawer{
			Dst:  img,
			Src:  image.NewUniform(ink),
			Face: render.Face(float64(emojiSize), false),
			Dot:  dot,
		}
		d.DrawString(emoji)
		y += emojiH
		if textH > 0 {
			y += gap
		}
	}

	cx := b.Min.X + b.Dx()/2
	y = drawBannerLines(img, titleLines, titleSize, true, cx, y, b.Dx(), ink)
	if len(titleLines) > 0 && len(subLines) > 0 {
		y += gap
	}
	drawBannerLines(img, subLines, subSize, false, cx, y, b.Dx(), ink)
	return nil
}

// bannerLines splits text into visible lines and cleans every line, so an
// unsupported emoji vanishes instead of leaving a hole.
func bannerLines(s string) []string {
	var out []string
	for _, line := range textLines(s) {
		line, _ = render.Clean(line)
		if strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, line)
	}
	return out
}

// bannerLineHeight is the height of one line at size; it matches the design
// language line height.
func bannerLineHeight(size float64) int {
	return max(int(math.Round(size*1.18)), 1)
}

// bannerLinesHeight returns the height of a block of lines.
func bannerLinesHeight(lines []string, size float64) int {
	if len(lines) == 0 {
		return 0
	}
	return len(lines) * bannerLineHeight(size)
}

// fitBannerText shrinks size until all lines fit maxWidth. At MinSize the
// drawing step ellipsizes a line that still does not fit.
func fitBannerText(lines []string, size float64, bold bool, maxWidth int) float64 {
	for size > render.MinSize {
		w := 0
		for _, line := range lines {
			w = max(w, render.Measure(line, size, bold))
		}
		if w <= maxWidth {
			break
		}
		f := float64(maxWidth) / float64(w)
		next := max(render.MinSize, size*f)
		if next >= size {
			next = size - 1
		}
		size = max(render.MinSize, next)
	}
	return size
}

// shrinkBannerText lowers both text sizes until the text block fits maxHeight.
func shrinkBannerText(titleSize, subSize *float64, titleLines, subLines []string, gap, maxHeight int) bool {
	for {
		h := bannerLinesHeight(titleLines, *titleSize) + bannerLinesHeight(subLines, *subSize)
		if len(titleLines) > 0 && len(subLines) > 0 {
			h += gap
		}
		if h <= maxHeight {
			return true
		}
		if *titleSize <= render.MinSize && *subSize <= render.MinSize {
			return false
		}
		f := float64(maxHeight) / float64(h)
		if f >= 1 {
			f = 0.95
		}
		nextTitle := max(render.MinSize, *titleSize*f)
		nextSub := max(render.MinSize, *subSize*f)
		if nextTitle == *titleSize && nextSub == *subSize {
			return false
		}
		*titleSize, *subSize = nextTitle, nextSub
	}
}

// drawBannerLines draws centered lines from y and returns y after the block.
func drawBannerLines(img *image.Paletted, lines []string, size float64, bold bool, cx, y, maxWidth int, ink color.Color) int {
	lineH := bannerLineHeight(size)
	for _, line := range lines {
		line = render.Ellipsize(line, size, bold, maxWidth)
		if line != "" {
			base := y + int(math.Round(size*0.95))
			render.TextAt(img, line, cx, base, size, bold, ink, render.Center)
		}
		y += lineH
	}
	return y
}

// fitBannerEmoji returns the largest integer font size whose ink fits maxW by
// maxH, together with the ink bounds of that size. The bounds center the ink
// rather than the advance box.
func fitBannerEmoji(s string, maxW, maxH int) (int, fixed.Rectangle26_6, bool) {
	if s == "" || maxW < 1 || maxH < 1 {
		return 0, fixed.Rectangle26_6{}, false
	}
	const refSize = 100
	ref, ok := bannerInkBounds(s, refSize)
	if !ok {
		return 0, fixed.Rectangle26_6{}, false
	}
	refW := float64(ref.Max.X-ref.Min.X) / 64
	refH := float64(ref.Max.Y-ref.Min.Y) / 64
	if refW <= 0 || refH <= 0 {
		return 0, fixed.Rectangle26_6{}, false
	}
	size := int(math.Floor(min(float64(maxW)*refSize/refW, float64(maxH)*refSize/refH)))
	size = max(size, render.MinSize)
	for size >= render.MinSize {
		box, ok := bannerInkBounds(s, float64(size))
		if !ok {
			return 0, fixed.Rectangle26_6{}, false
		}
		if fixedCeil(box.Max.X-box.Min.X) <= maxW && fixedCeil(box.Max.Y-box.Min.Y) <= maxH {
			return size, box, true
		}
		size--
	}
	return 0, fixed.Rectangle26_6{}, false
}

// bannerInkBounds unions the glyph bounds of s, advancing the pen like the
// drawer does. The result is relative to the baseline origin.
func bannerInkBounds(s string, size float64) (fixed.Rectangle26_6, bool) {
	face := render.Face(size, false)
	pen := fixed.Int26_6(0)
	var box fixed.Rectangle26_6
	first := true
	for _, r := range s {
		b, adv, ok := face.GlyphBounds(r)
		if ok {
			b.Min.X += pen
			b.Max.X += pen
			if first {
				box = b
				first = false
			} else {
				box.Min.X = min(box.Min.X, b.Min.X)
				box.Min.Y = min(box.Min.Y, b.Min.Y)
				box.Max.X = max(box.Max.X, b.Max.X)
				box.Max.Y = max(box.Max.Y, b.Max.Y)
			}
		}
		pen += adv
	}
	return box, !first
}

// fixedCeil rounds a 26.6 length up to whole pixels.
func fixedCeil(v fixed.Int26_6) int {
	return int((v + 63) >> 6)
}
