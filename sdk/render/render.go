// Package render holds the drawing primitives of Paperboy's page renderer:
// palettes, fonts, text, lines and fills. Paperboy's own blocks and external
// plugins that render image fragments use the same code, so a fragment has
// the same typeface, hinting and gray levels as the page around it. A rune
// without a glyph in the Go face is drawn with the embedded Noto Emoji face.
//
// The font faces are cached and safe for concurrent use.
package render

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Palettes of the supported panels. Index 0 is always black and the last
// index white.
var (
	MonoPalette = color.Palette{color.Gray{0}, color.Gray{255}}
	GrayPalette = color.Palette{color.Gray{0}, color.Gray{85}, color.Gray{170}, color.Gray{255}}
	// Gray16Palette holds 16 evenly spaced tones from black to white. 85 and
	// 170 are part of it, so a four-level page keeps its exact grays on a
	// 16-level panel (issue #192).
	Gray16Palette = grayPalette(16)
)

// grayPalette builds n evenly spaced gray tones from 0 to 255.
func grayPalette(n int) color.Palette {
	p := make(color.Palette, n)
	for i := range p {
		p[i] = color.Gray{uint8(i * 255 / (n - 1))}
	}
	return p
}

// Gray tones of the four-level palette.
var (
	Black     = color.Gray{0}
	DarkGray  = color.Gray{85}
	LightGray = color.Gray{170}
	White     = color.Gray{255}
)

// Align is the horizontal anchor of a text.
type Align int

const (
	Left Align = iota
	Center
	Right
)

// Style is a resolved typography style. Size is the font size in pixels.
type Style struct {
	Size   float64
	Bold   bool
	Shrink bool // reduce the size until the text fits maxWidth
}

// MinSize is the smallest font size that is drawn.
const MinSize = 6

var (
	fontOnce sync.Once
	fonts    struct {
		regular *opentype.Font
		bold    *opentype.Font
		mono    *opentype.Font
		emoji   *opentype.Font
	}

	faceMu    sync.Mutex
	faceCache = map[faceKey]font.Face{}
)

type faceKey struct {
	bold bool
	mono bool
	size int
}

// lockedFace serializes the methods of a cached face. An opentype.Face keeps
// mutable buffers (sfnt.Buffer, the rasterizer and the mask), so two callers
// must not use the same face at the same time. The lock is per face, so
// different sizes still draw in parallel.
type lockedFace struct {
	mu sync.Mutex
	f  font.Face
}

func (l *lockedFace) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f.Close()
}

func (l *lockedFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	dr, mask, maskp, advance, ok := l.f.Glyph(dot, r)
	if mask != nil {
		// The face reuses one mask buffer for every glyph; the drawer reads
		// the mask after this method returns. Hand out a copy so the next
		// Glyph call cannot change the pixels under the drawer.
		b := mask.Bounds()
		c := image.NewAlpha(b)
		draw.Draw(c, b, mask, b.Min, draw.Src)
		mask = c
	}
	return dr, mask, maskp, advance, ok
}

func (l *lockedFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f.GlyphBounds(r)
}

func (l *lockedFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f.GlyphAdvance(r)
}

func (l *lockedFace) Kern(r0, r1 rune) fixed.Int26_6 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f.Kern(r0, r1)
}

func (l *lockedFace) Metrics() font.Metrics {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f.Metrics()
}

// Face returns the cached proportional face for a pixel size, rounded to whole
// pixels with full hinting. It draws with Go Regular or Go Bold and falls back
// to Noto Emoji for a rune the Go face lacks. The face is safe for concurrent
// use; callers must not close it.
func Face(size float64, bold bool) font.Face {
	return face(size, bold, false)
}

// MonoFace returns Go Mono Bold for a pixel size: the face of Paperboy's
// wordmark in docs/logo, for text that has to match the logo. It is not a page
// typeface. The face is safe for concurrent use; callers must not close it.
func MonoFace(size float64) font.Face {
	return face(size, true, true)
}

func loadFonts() {
	fontOnce.Do(func() {
		var err error
		if fonts.regular, err = opentype.Parse(goregular.TTF); err != nil {
			panic(err)
		}
		if fonts.bold, err = opentype.Parse(gobold.TTF); err != nil {
			panic(err)
		}
		if fonts.mono, err = opentype.Parse(gomonobold.TTF); err != nil {
			panic(err)
		}
		if fonts.emoji, err = opentype.Parse(notoEmojiTTF); err != nil {
			panic(err)
		}
	})
}

func face(size float64, bold, mono bool) font.Face {
	loadFonts()
	n := max(int(math.Round(size)), MinSize)
	key := faceKey{bold: bold, mono: mono, size: n}
	faceMu.Lock()
	defer faceMu.Unlock()
	if f, ok := faceCache[key]; ok {
		return f
	}
	src := fonts.regular
	switch {
	case mono:
		src = fonts.mono
	case bold:
		src = fonts.bold
	}
	f, err := opentype.NewFace(src, &opentype.FaceOptions{Size: float64(n), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	locked := &lockedFace{f: f}
	if mono {
		faceCache[key] = locked
		return locked
	}
	// The proportional faces fall back to Noto Emoji for a rune they lack.
	ef, err := opentype.NewFace(fonts.emoji, &opentype.FaceOptions{Size: float64(n), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	fallback := &fallbackFace{primary: locked, emoji: &lockedFace{f: ef}}
	faceCache[key] = fallback
	return fallback
}

// Measure returns the advance width of s in pixels after Clean.
func Measure(s string, size float64, bold bool) int {
	s, _ = Clean(s)
	return font.MeasureString(Face(size, bold), s).Ceil()
}

// Text draws s with the given style. Shrinking reduces the font size until
// the text fits maxWidth; without shrinking it may be clipped.
func Text(dst draw.Image, s string, x, baseline int, st Style, maxWidth int, c color.Color, align Align) {
	if s == "" || maxWidth <= 0 {
		return
	}
	s, _ = Clean(s)
	if s == "" {
		return
	}
	size := max(st.Size, MinSize)
	if st.Shrink {
		for size > MinSize && Measure(s, size, st.Bold) > maxWidth {
			size--
		}
	}
	TextAt(dst, s, x, baseline, size, st.Bold, c, align)
}

// TextAt draws s at a fixed size after Clean.
func TextAt(dst draw.Image, s string, x, baseline int, size float64, bold bool, c color.Color, align Align) {
	s, _ = Clean(s)
	if s == "" {
		return
	}
	f := Face(size, bold)
	w := font.MeasureString(f, s).Ceil()
	switch align {
	case Center:
		x -= w / 2
	case Right:
		x -= w
	}
	d := font.Drawer{Dst: dst, Src: image.NewUniform(c), Face: f, Dot: fixed.P(x, baseline)}
	d.DrawString(s)
}

// MonoText draws s in Go Mono Bold at a fixed size, anchored like TextAt.
func MonoText(dst draw.Image, s string, x, baseline int, size float64, c color.Color, align Align) {
	if s == "" {
		return
	}
	f := MonoFace(size)
	w := font.MeasureString(f, s).Ceil()
	switch align {
	case Center:
		x -= w / 2
	case Right:
		x -= w
	}
	d := font.Drawer{Dst: dst, Src: image.NewUniform(c), Face: f, Dot: fixed.P(x, baseline)}
	d.DrawString(s)
}

// MeasureMono returns the advance width of s in Go Mono Bold.
func MeasureMono(s string, size float64) int {
	return font.MeasureString(MonoFace(size), s).Ceil()
}

// Ellipsize shortens s with "…" until it fits maxWidth after Clean.
func Ellipsize(s string, size float64, bold bool, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	s, _ = Clean(s)
	if Measure(s, size, bold) <= maxWidth {
		return s
	}
	runes := []rune(s)
	for n := len(runes) - 1; n > 0; n-- {
		cut := strings.TrimRight(string(runes[:n]), " ,;·-") + "…"
		if Measure(cut, size, bold) <= maxWidth {
			return cut
		}
	}
	return "…"
}

// Levels returns the number of gray tones of a palette: 2, 4 or 16.
func Levels(p color.Palette) int {
	return len(p)
}

// NewCanvas returns a white paletted image with 2 (black and white), 4 or 16
// gray levels. Other values fall back to the next supported count.
func NewCanvas(w, h, levels int) *image.Paletted {
	p := MonoPalette
	switch {
	case levels > 4:
		p = Gray16Palette
	case levels > 2:
		p = GrayPalette
	}
	img := image.NewPaletted(image.Rect(0, 0, w, h), p)
	draw.Draw(img, img.Rect, image.NewUniform(color.White), image.Point{}, draw.Src)
	return img
}

// HLine draws a horizontal black line.
func HLine(img *image.Paletted, x0, y, x1, thickness int) {
	if thickness < 1 {
		return
	}
	FillSolid(img, image.Rect(x0, y, x1, y+thickness))
}

// VLine draws a vertical black line.
func VLine(img *image.Paletted, x, y0, y1, thickness int) {
	if thickness < 1 {
		return
	}
	FillSolid(img, image.Rect(x, y0, x+thickness, y1))
}

// FillSolid fills r with black.
func FillSolid(img *image.Paletted, r image.Rectangle) {
	FillColor(img, r, color.Black)
}

// FillColor fills r with one color of the palette.
func FillColor(img *image.Paletted, r image.Rectangle, c color.Color) {
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return
	}
	draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
}

// Segment draws a black segment with the given thickness, optionally dashed.
func Segment(img *image.Paletted, x0, y0, x1, y1, thickness int, dashed bool) {
	if thickness < 1 {
		return
	}
	steps := max(abs(x1-x0), abs(y1-y0), 1)
	for i := 0; i <= steps; i++ {
		if dashed && (i/4)%2 == 1 {
			continue
		}
		x := x0 + (x1-x0)*i/steps
		y := y0 + (y1-y0)*i/steps
		FillSolid(img, image.Rect(x, y, x+thickness, y+thickness))
	}
}

// Fill fills a rectangle with one of the shared fill styles: "solid",
// "hatch", "shade" (the default; light gray, or every other row on 1-bit
// panels) or "none".
//
// Both patterns are rows on purpose: a page travels to the device as QOI
// (ADR 0072), and a diagonal dot grid or a checkerboard costs almost a byte
// per pixel there, while a whole row of one colour becomes a run (ADR 0088).
// The ink coverage is the same as before: a quarter of the pixels for "hatch",
// half of them for "shade".
func Fill(img *image.Paletted, r image.Rectangle, style string) {
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return
	}
	switch style {
	case "none":
		return
	case "solid":
		FillSolid(img, r)
	case "hatch":
		for y := r.Min.Y; y < r.Max.Y; y += 4 {
			FillSolid(img, image.Rect(r.Min.X, y, r.Max.X, y+1))
		}
	case "", "shade":
		if len(img.Palette) >= 4 {
			draw.Draw(img, r, image.NewUniform(LightGray), image.Point{}, draw.Src)
			return
		}
		for y := r.Min.Y; y < r.Max.Y; y += 2 {
			FillSolid(img, image.Rect(r.Min.X, y, r.Max.X, y+1))
		}
	}
}

// Quantize maps any image onto the palette with 2, 4 or 16 gray levels: every
// pixel takes the nearest gray by luminance, without dithering, so text and
// lines stay crisp. Transparent pixels count as white.
func Quantize(src image.Image, levels int) *image.Paletted {
	b := src.Bounds()
	out := NewCanvas(b.Dx(), b.Dy(), levels)
	n := len(out.Palette)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := src.At(x, y).RGBA()
			// Composite onto white, then take the luminance (0..65535).
			r = r + (0xffff - a)
			g = g + (0xffff - a)
			bl = bl + (0xffff - a)
			lum := (299*r + 587*g + 114*bl) / 1000
			idx := int((lum*uint32(n-1) + 0x7fff) / 0xffff)
			out.SetColorIndex(x-b.Min.X, y-b.Min.Y, uint8(min(idx, n-1)))
		}
	}
	return out
}

// Dither maps any image onto the palette with 2, 4 or 16 gray levels with
// Floyd–Steinberg error diffusion. Photographs use it, because a smooth
// picture would otherwise collapse into flat areas; text and line art keep
// Quantize, so their edges stay crisp. Transparent pixels count as white.
func Dither(src image.Image, levels int) *image.Paletted {
	b := src.Bounds()
	out := NewCanvas(b.Dx(), b.Dy(), levels)
	n := len(out.Palette)
	step := 255.0 / float64(n-1)
	lum := make([]float64, b.Dx()*b.Dy())
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			r, g, bl, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			// Composite onto white, then take the luminance (0..255).
			r += 0xffff - a
			g += 0xffff - a
			bl += 0xffff - a
			lum[y*b.Dx()+x] = 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(bl>>8)
		}
	}
	w, h := b.Dx(), b.Dy()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			old := lum[i]
			idx := int(min(max(old/step+0.5, 0), float64(n-1)))
			out.SetColorIndex(x, y, uint8(idx))
			e := old - float64(idx)*step
			spread := func(dx, dy int, f float64) {
				if x+dx >= 0 && x+dx < w && y+dy < h {
					lum[(y+dy)*w+x+dx] += e * f
				}
			}
			spread(1, 0, 7.0/16)
			spread(-1, 1, 3.0/16)
			spread(0, 1, 5.0/16)
			spread(1, 1, 1.0/16)
		}
	}
	return out
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
