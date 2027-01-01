package main

import (
	_ "embed"
	"fmt"
	"image"
	"math"
	"os"
	"sync"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/render"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// DSEG7 Classic Bold draws seven-segment digits and the launch prefix. The
// font is licensed under the SIL Open Font License 1.1; the licence text is in
// fonts/DSEG-LICENSE.txt.
//
//go:embed fonts/DSEG7Classic-Bold.ttf
var sevenSegFontData []byte

// minDigitHeightShare is the smallest readable digit ink height as a share of
// the body text: 20 px at a body of 16 px and 40 px at 32 px.
const minDigitHeightShare = 1.25

var (
	sevenSegFontOnce sync.Once
	sevenSegFont     *opentype.Font
	sevenSegFontErr  error
)

// minDigitHeight follows the body text, so both scales take the same branch.
func minDigitHeight(s design.Scale) int {
	return bodyPx(s.Body, minDigitHeightShare)
}

func loadSevenSegFont() (*opentype.Font, error) {
	sevenSegFontOnce.Do(func() {
		sevenSegFont, sevenSegFontErr = opentype.Parse(sevenSegFontData)
		if sevenSegFontErr != nil {
			fmt.Fprintln(os.Stderr, "countdown: parse seven-segment font:", sevenSegFontErr)
		}
	})
	return sevenSegFont, sevenSegFontErr
}

func sevenSegFace(size float64) (font.Face, error) {
	f, err := loadSevenSegFont()
	if err != nil {
		return nil, err
	}
	return opentype.NewFace(f, &opentype.FaceOptions{
		Size: size, DPI: 72, Hinting: font.HintingFull,
	})
}

// sevenSegRune reports whether the widget uses the rune in the font. DSEG7 has
// no plus glyph, so the widget composes it from two hyphen segments.
func sevenSegRune(ch rune) bool {
	switch {
	case ch >= '0' && ch <= '9':
		return true
	case ch == ':' || ch == '-' || ch == '+' || ch == 'T':
		return true
	}
	return false
}

// sevenSegGlyph returns the ink bounds of one glyph relative to its origin
// and its advance. A plus has the hyphen advance and the hyphen rotated 90
// degrees around its own centre.
func sevenSegGlyph(face font.Face, ch rune) (fixed.Rectangle26_6, fixed.Int26_6) {
	if ch != '+' {
		return font.BoundString(face, string(ch))
	}
	b, adv := font.BoundString(face, "-")
	cx := (b.Min.X + b.Max.X) / 2
	cy := (b.Min.Y + b.Max.Y) / 2
	halfW := (b.Max.Y - b.Min.Y) / 2
	halfH := (b.Max.X - b.Min.X) / 2
	return fixed.Rectangle26_6{
		Min: fixed.Point26_6{X: cx - halfW, Y: cy - halfH},
		Max: fixed.Point26_6{X: cx + halfW, Y: cy + halfH},
	}, adv
}

// measureSevenSeg returns the ink bounds of the whole text relative to the
// start of its baseline.
func measureSevenSeg(face font.Face, text string) (fixed.Rectangle26_6, bool) {
	var bounds fixed.Rectangle26_6
	var x fixed.Int26_6
	first := true
	for _, ch := range text {
		b, adv := sevenSegGlyph(face, ch)
		if b.Min.X < b.Max.X || b.Min.Y < b.Max.Y {
			next := fixed.Rectangle26_6{
				Min: fixed.Point26_6{X: x + b.Min.X, Y: b.Min.Y},
				Max: fixed.Point26_6{X: x + b.Max.X, Y: b.Max.Y},
			}
			if first {
				bounds, first = next, false
			} else {
				bounds.Min.X = min(bounds.Min.X, next.Min.X)
				bounds.Min.Y = min(bounds.Min.Y, next.Min.Y)
				bounds.Max.X = max(bounds.Max.X, next.Max.X)
				bounds.Max.Y = max(bounds.Max.Y, next.Max.Y)
			}
		}
		x += adv
	}
	return bounds, !first
}

// drawSevenSeg draws a seven-segment text centered in r with the embedded
// DSEG7 font. The digits grow with the cell up to valueCap (ADR 0210). It
// returns false when the cell cannot hold readable digits or the font cannot
// be opened, so the caller can fall back to text.
func drawSevenSeg(img *image.Paletted, r image.Rectangle, text string, s design.Scale, valueCap float64) bool {
	if r.Empty() || text == "" {
		return false
	}
	for _, ch := range text {
		if !sevenSegRune(ch) {
			return false
		}
	}
	minH := minDigitHeight(s)
	maxH := min(r.Dy(), int(math.Round(max(s.Hero, valueCap))))
	if maxH < minH {
		return false
	}
	ref, err := sevenSegFace(100)
	if err != nil {
		return false
	}
	refBounds, ok := measureSevenSeg(ref, text)
	ref.Close()
	if !ok {
		return false
	}
	refW := float64((refBounds.Max.X - refBounds.Min.X).Ceil())
	refH := float64((refBounds.Max.Y - refBounds.Min.Y).Ceil())
	if refW <= 0 || refH <= 0 {
		return false
	}
	size := math.Floor(100 * min(float64(maxH)/refH, float64(r.Dx())/refW))
	for size >= float64(render.MinSize) {
		face, err := sevenSegFace(size)
		if err != nil {
			return false
		}
		bounds, ok := measureSevenSeg(face, text)
		if !ok {
			face.Close()
			return false
		}
		inkW := (bounds.Max.X - bounds.Min.X).Ceil()
		inkH := (bounds.Max.Y - bounds.Min.Y).Ceil()
		if inkW <= r.Dx() && inkH <= maxH {
			if inkH < minH {
				face.Close()
				return false
			}
			left := fixed.I(r.Min.X) + (fixed.I(r.Dx())-(bounds.Max.X-bounds.Min.X))/2
			top := fixed.I(r.Min.Y) + (fixed.I(r.Dy())-(bounds.Max.Y-bounds.Min.Y))/2
			dot := fixed.Point26_6{X: left - bounds.Min.X, Y: top - bounds.Min.Y}
			drawSevenSegText(img, face, text, dot)
			face.Close()
			return true
		}
		face.Close()
		size--
	}
	return false
}

// drawSevenSegText draws every rune at its own advance. A plus is the hyphen
// overlaid with the hyphen rotated clockwise.
func drawSevenSegText(img *image.Paletted, face font.Face, text string, dot fixed.Point26_6) {
	var x fixed.Int26_6
	for _, ch := range text {
		at := fixed.Point26_6{X: dot.X + x, Y: dot.Y}
		d := font.Drawer{Dst: img, Src: image.NewUniform(render.Black), Face: face, Dot: at}
		if ch == '+' {
			d.DrawString("-")
			drawSevenSegVerticalMinus(img, face, at)
		} else {
			d.DrawString(string(ch))
		}
		_, adv := sevenSegGlyph(face, ch)
		x += adv
	}
}

// drawSevenSegVerticalMinus stamps the hyphen glyph turned 90 degrees clockwise
// on top of itself, centred on the hyphen's ink. The result is the plus of the
// launch prefix in the same segment geometry as the font.
func drawSevenSegVerticalMinus(img *image.Paletted, face font.Face, dot fixed.Point26_6) {
	b, _ := font.BoundString(face, "-")
	x0, x1 := b.Min.X.Floor(), b.Max.X.Ceil()
	y0, y1 := b.Min.Y.Floor(), b.Max.Y.Ceil()
	w, h := x1-x0, y1-y0
	if w <= 0 || h <= 0 {
		return
	}
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	md := font.Drawer{Dst: mask, Src: image.White, Face: face,
		Dot: fixed.Point26_6{X: -fixed.I(x0), Y: -fixed.I(y0)}}
	md.DrawString("-")
	cx := (b.Min.X + b.Max.X).Round() / 2
	cy := (b.Min.Y + b.Max.Y).Round() / 2
	left := dot.X.Round() + cx - h/2
	top := dot.Y.Round() + cy - w/2
	black := uint8(img.Palette.Index(render.Black))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if mask.AlphaAt(x, y).A < 128 {
				continue
			}
			rx, ry := left+h-1-y, top+x
			if image.Pt(rx, ry).In(img.Rect) {
				img.SetColorIndex(rx, ry, black)
			}
		}
	}
}
