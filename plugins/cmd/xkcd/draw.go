package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"

	xdraw "golang.org/x/image/draw"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// The comic's minimum cell and the title gap follow the body text (ADR 0208).
// The shares reproduce the former absolute pixels at a body of 16 px, so the
// 100 % output stays the same. Only the floors are fixed tokens: the cell
// never drops below one pixel and the gap keeps the two parts apart.
const (
	minInkPx      = 1
	cellMinShare  = 4.0 / 16.0 // 4 px at body 16
	titleGapShare = 0.12       // 2 px at body 16 with the floor
	minGapPx      = 2
)

// bodyPx returns a minimum length as a share of the body text, rounded and at
// least one pixel.
func bodyPx(body, share float64) int {
	return max(minInkPx, int(math.Round(body*share)))
}

func (x *xkcd) Render(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	if w.Widget != "comic" {
		return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
	}
	levels := render.Levels(img.Palette)
	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	base := req.TextPx(w)
	gap := max(bodyPx(base, titleGapShare), minGapPx)
	args := w.Arg()

	// Title above, alt text below; the comic gets the rest.
	if args.Bool("title", false) {
		size := base
		text := fmt.Sprintf("#%d  %s", x.cur.Num, x.cur.Title)
		render.Text(img, text, b.Min.X, b.Min.Y+int(size*0.9), render.Style{Size: size, Bold: true, Shrink: true}, b.Dx(), color.Black, render.Left)
		b.Min.Y += int(size*1.25) + gap
	}
	if args.Bool("alt", false) && !b.Empty() {
		// The alt text follows the body text; render.MinSize is its
		// readability floor.
		size := max(base*0.7, base*0.4, render.MinSize)
		step := int(size * 1.2)
		maxLines := min(max(b.Dy()/3/max(step, 1), 1), 8)
		lines := wrapFunc(x.cur.Alt, func(s string) bool { return render.Measure(s, size, false) <= b.Dx() }, 200)
		if len(lines) > maxLines {
			lines = lines[:maxLines]
			lines[maxLines-1] = render.Ellipsize(lines[maxLines-1]+"…", size, false, b.Dx())
		}
		top := b.Max.Y - len(lines)*step
		for i, l := range lines {
			render.Text(img, l, b.Min.X, top+i*step+int(size), render.Style{Size: size, Shrink: true}, b.Dx(), color.Black, render.Left)
		}
		b.Max.Y = top - gap
	}
	if minCell := bodyPx(base, cellMinShare); b.Dx() < minCell || b.Dy() < minCell {
		return plugin.TooSmall(w)
	}
	fit := fitImage(x.cur.img, b.Dx(), b.Dy())
	r := image.Rectangle{Max: fit.Bounds().Size()}.Add(image.Pt(b.Min.X+(b.Dx()-fit.Bounds().Dx())/2, b.Min.Y+(b.Dy()-fit.Bounds().Dy())/2))
	draw.Draw(img, r, render.Quantize(fit, levels), image.Point{}, draw.Src)
	return nil
}

// fitImage scales src to the largest size within w x h that keeps its aspect
// ratio. Transparent areas become white. The scaling is done on gray values
// with a Catmull-Rom kernel, which averages over the covered source pixels
// when shrinking, so thin lines turn into gray instead of vanishing.
func fitImage(src image.Image, w, h int) *image.Gray {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	flat := image.NewGray(image.Rect(0, 0, sw, sh))
	draw.Draw(flat, flat.Rect, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Rect, src, sb.Min, draw.Over)

	dw, dh := w, (sh*w+sw/2)/sw
	if dh > h {
		dw, dh = (sw*h+sh/2)/sh, h
	}
	dw, dh = min(max(dw, 1), w), min(max(dh, 1), h)
	dst := image.NewGray(image.Rect(0, 0, dw, dh))
	xdraw.CatmullRom.Scale(dst, dst.Rect, flat, flat.Rect, xdraw.Src, nil)
	return dst
}
