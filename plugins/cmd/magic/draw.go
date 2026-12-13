package main

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// shown is the card in the request language.
type shown struct {
	name, mana, typ, text, flavor string
	power, toughness              string
	set, rarity                   string
}

// shown resolves the printed fields of the front face in the request language.
func (c *card) shown(lang string) shown {
	pick := func(printed, plain string) string {
		if printed != "" {
			return printed
		}
		return plain
	}
	name, mana := pick(c.PrintedName, c.Name), c.Mana
	typ, text := pick(c.PrintedType, c.Type), pick(c.PrintedText, c.Text)
	power, toughness := c.Power, c.Toughness
	if len(c.Faces) > 0 && mana == "" {
		f := c.Faces[0]
		name, mana = pick(f.PrintedName, f.Name), f.Mana
		typ, text = pick(f.PrintedType, f.Type), pick(f.PrintedText, f.Text)
		power, toughness = f.Power, f.Toughness
	}
	return shown{name: name, mana: mana, typ: typ, text: text, flavor: c.Flavor,
		power: power, toughness: toughness, set: c.Set, rarity: c.Rarity}
}

func (m *magic) Render(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	if w.Widget != "card" && w.Widget != "panel" {
		return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
	}
	c, err := m.currentCard(w, req.Lang())
	if err != nil {
		return err
	}
	if w.Widget == "card" {
		return drawScan(img, c)
	}
	return drawPanel(req, w, img, c)
}

// drawScan fits the complete printed card into the cell and dithers it, so
// the frame and the art keep their tones on a four-level panel.
func drawScan(img *image.Paletted, c *card) error {
	if c.scan == nil || c.scan.img == nil {
		return errors.New("the card picture is missing")
	}
	src := c.scan.img
	sb := src.Bounds()
	if sb.Empty() {
		return errors.New("the card picture is empty")
	}
	r := img.Bounds()
	scale := math.Min(float64(r.Dx())/float64(sb.Dx()), float64(r.Dy())/float64(sb.Dy()))
	w := max(int(math.Round(float64(sb.Dx())*scale)), 1)
	h := max(int(math.Round(float64(sb.Dy())*scale)), 1)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	interpolator(scale).Scale(dst, dst.Rect, src, sb, xdraw.Src, nil)
	at := image.Rect(0, 0, w, h).Add(image.Pt(r.Min.X+(r.Dx()-w)/2, r.Min.Y+(r.Dy()-h)/2))
	draw.Draw(img, at, render.Dither(dst, render.Levels(img.Palette)), image.Point{}, draw.Src)
	return nil
}

// fit returns the size that scales src into the box with the source ratio. It
// never enlarges the source, because a larger copy than the download adds no
// pixel.
func fit(src, box image.Point) image.Point {
	if src.X <= 0 || src.Y <= 0 || box.X <= 0 || box.Y <= 0 {
		return image.Pt(1, 1)
	}
	scale := math.Min(math.Min(float64(box.X)/float64(src.X), float64(box.Y)/float64(src.Y)), 1)
	return image.Pt(
		max(int(math.Round(float64(src.X)*scale)), 1),
		max(int(math.Round(float64(src.Y)*scale)), 1))
}

// shrink cuts a downloaded picture down to the box once, so the plugin keeps
// only the small copy. The source ratio stays, and the source size is the
// upper bound.
func shrink(src image.Image, box image.Point) image.Image {
	sb := src.Bounds()
	to := fit(image.Pt(sb.Dx(), sb.Dy()), box)
	if to == image.Pt(sb.Dx(), sb.Dy()) {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, to.X, to.Y))
	xdraw.ApproxBiLinear.Scale(dst, dst.Rect, src, sb, xdraw.Src, nil)
	return dst
}

// interpolator picks the scaler by direction. A pure downscale takes
// ApproxBiLinear, because the kernel scalers allocate a temporary buffer of
// the destination width and the source height (32 bytes per pixel). An
// upscale takes CatmullRom for its sharper edges. It is a variable so a test
// can pin which drawing paths ask it.
var interpolator = func(scale float64) xdraw.Scaler {
	if scale > 1 {
		return xdraw.CatmullRom
	}
	return xdraw.ApproxBiLinear
}

func drawPanel(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted, c *card) error {
	r := img.Bounds()
	pad := w.Layout.PaddingPx
	if pad <= 0 {
		pad = int(math.Round(req.TextPx(w) * 0.6))
	}
	inner := r.Inset(pad)
	if inner.Dx() < 140 || inner.Dy() < 140 {
		return plugin.TooSmall(w)
	}
	s := design.NewScale(req.TextPx(w), inner.Dy())
	card := c.shown(req.Lang())
	if !w.Arg().Bool("flavor", true) {
		card.flavor = ""
	}
	var art image.Image
	if w.Arg().Bool("art", true) && c.art != nil {
		art = c.art.img
	}
	rule := max(w.Layout.RulePx, 1)
	if inner.Dx() > inner.Dy()*7/5 && art != nil {
		drawSplitPanel(img, inner, s, rule, card, art)
		return nil
	}
	drawStackedPanel(img, inner, s, rule, card, art)
	return nil
}

// drawSplitPanel puts the art on the left and the text in a column on the
// right. A wide cell reads best this way.
func drawSplitPanel(img *image.Paletted, inner image.Rectangle, s design.Scale, rule int, c shown, art image.Image) {
	artW := int(float64(inner.Dx()) * 0.42)
	drawCover(img, image.Rect(inner.Min.X, inner.Min.Y, inner.Min.X+artW, inner.Max.Y), art, len(img.Palette))
	col := image.Rect(inner.Min.X+artW+max(rule*2, 2), inner.Min.Y, inner.Max.X, inner.Max.Y)
	if col.Dx() < 60 {
		return
	}
	y := col.Min.Y
	manaW := manaWidth(c.mana, s.Body)
	nameW := col.Dx()
	if manaW > 0 && manaW < col.Dx()/2 {
		nameW -= manaW + gap(s.Body)
	}
	render.Text(img, c.name, col.Min.X, textTop(y, s.Title), render.Style{Size: s.Title, Bold: true, Shrink: true}, nameW, render.Black, render.Left)
	if manaW > 0 {
		if manaW < col.Dx()/2 {
			drawMana(img, col.Max.X, y+int(s.Body*0.1), int(s.Body), c.mana)
		} else {
			y += lineH(s.Title)
			drawMana(img, col.Max.X, y, int(s.Body), c.mana)
		}
	}
	y += lineH(s.Title)
	render.Text(img, c.typ, col.Min.X, textTop(y, s.Detail), render.Style{Size: s.Detail, Shrink: true}, col.Dx(), muted(img), render.Left)
	y += lineH(s.Detail)
	render.HLine(img, col.Min.X, y, col.Max.X, rule)
	y += rule + gap(s.Body)

	foot := lineH(s.Body) + gap(s.Body)
	textR := image.Rect(col.Min.X, y, col.Max.X, col.Max.Y-foot)
	y = drawWrapped(img, c.text, textR, y, s.Body, render.Black, textR.Max.Y)
	if c.flavor != "" && y+lineH(s.Detail)*2 < textR.Max.Y {
		y += gap(s.Body)
		drawWrapped(img, c.flavor, textR, y, s.Detail, muted(img), textR.Max.Y)
	}
	drawFooter(img, col, s, rule, c)
}

// drawStackedPanel puts the art above the text. A square or tall cell uses
// this shape.
func drawStackedPanel(img *image.Paletted, inner image.Rectangle, s design.Scale, rule int, c shown, art image.Image) {
	col := inner
	y := col.Min.Y
	manaW := manaWidth(c.mana, s.Body)
	nameW := col.Dx()
	if manaW > 0 && manaW < col.Dx()/2 {
		nameW -= manaW + gap(s.Body)
	}
	render.Text(img, c.name, col.Min.X, textTop(y, s.Title), render.Style{Size: s.Title, Bold: true, Shrink: true}, nameW, render.Black, render.Left)
	if manaW > 0 {
		if manaW < col.Dx()/2 {
			drawMana(img, col.Max.X, y+int(s.Body*0.1), int(s.Body), c.mana)
		} else {
			y += lineH(s.Title)
			drawMana(img, col.Max.X, y, int(s.Body), c.mana)
		}
	}
	y += lineH(s.Title)
	render.Text(img, c.typ, col.Min.X, textTop(y, s.Detail), render.Style{Size: s.Detail, Shrink: true}, col.Dx(), muted(img), render.Left)
	y += lineH(s.Detail)

	header := y + rule*2
	foot := lineH(s.Body) + gap(s.Body)
	bodyH := lineH(s.Body) * 2
	artH := 0
	if art != nil {
		artH = min(int(float64(col.Dy())*0.48), col.Max.Y-header-foot-bodyH-gap(s.Body))
		if artH < int(s.Body*2) {
			artH = 0
		}
	}
	render.HLine(img, col.Min.X, y, col.Max.X, rule)
	y += rule + gap(s.Body)
	if artH > 0 {
		top := y
		drawCover(img, image.Rect(col.Min.X, top, col.Max.X, top+artH), art, len(img.Palette))
		frameRect(img, image.Rect(col.Min.X, top, col.Max.X, top+artH), 1, render.Black)
		y = top + artH + gap(s.Body)
	}

	textR := image.Rect(col.Min.X, y, col.Max.X, col.Max.Y-foot)
	y = drawWrapped(img, c.text, textR, y, s.Body, render.Black, textR.Max.Y)
	if c.flavor != "" && y+lineH(s.Detail)*2 < textR.Max.Y {
		y += gap(s.Body)
		drawWrapped(img, c.flavor, textR, y, s.Detail, muted(img), textR.Max.Y)
	}
	drawFooter(img, col, s, rule, c)
}

// drawFooter draws the set code and the power/toughness box on the bottom
// line.
func drawFooter(img *image.Paletted, col image.Rectangle, s design.Scale, rule int, c shown) {
	bottom := col.Max.Y
	ptH := lineH(s.Body) + gap(s.Body)/2
	ptW := int(s.Body*3.4) + int(s.Tiny)
	if c.power != "" && c.toughness != "" {
		box := image.Rect(col.Max.X-ptW, bottom-ptH, col.Max.X, bottom)
		frameRect(img, box, rule, render.Black)
		render.TextAt(img, c.power+"/"+c.toughness, box.Min.X+box.Dx()/2, box.Min.Y+box.Dy()/2+int(s.Body*0.36), s.Body, true, render.Black, render.Center)
	}
	label := strings.ToUpper(c.set)
	if c.rarity != "" {
		label += " · " + strings.ToUpper(c.rarity[:1]) + c.rarity[1:]
	}
	if label != "" {
		render.Text(img, label, col.Min.X, bottom-lineH(s.Tiny)/2, render.Style{Size: s.Tiny}, col.Dx()-ptW-8, muted(img), render.Left)
	}
}

// drawMana draws the mana cost right-aligned at right and returns its width.
func drawMana(img *image.Paletted, right, top, size int, cost string) int {
	parts := manaParts(cost)
	if len(parts) == 0 {
		return 0
	}
	gap := max(size/6, 2)
	w := len(parts)*size + (len(parts)-1)*gap
	x := right - w
	letter := color.Gray{255}
	for _, p := range parts {
		cy := top + size/2
		fillCircle(img, x+size/2, cy, size/2, render.Black)
		letterSize := float64(size) * 0.58
		if len(p) > 1 {
			letterSize = float64(size) * 0.42
		}
		render.TextAt(img, p, x+size/2, cy+int(math.Round(letterSize*0.36)), letterSize, true, letter, render.Center)
		x += size + gap
	}
	return w
}

func manaWidth(cost string, size float64) int {
	parts := manaParts(cost)
	if len(parts) == 0 {
		return 0
	}
	s := int(size)
	return len(parts)*s + (len(parts)-1)*max(s/6, 2)
}

func manaParts(cost string) []string {
	cost = strings.Trim(cost, "{}")
	if cost == "" {
		return nil
	}
	return strings.Split(cost, "}{")
}

// drawCover scales the visible part of src to fill r and dithers it. The
// center crop happens in the source space first, so the temporary picture is
// no larger than r and the crop loses no resolution.
func drawCover(img *image.Paletted, r image.Rectangle, src image.Image, levels int) {
	if r.Empty() || src == nil {
		return
	}
	sb := src.Bounds()
	scale := math.Max(float64(r.Dx())/float64(sb.Dx()), float64(r.Dy())/float64(sb.Dy()))
	cw := max(min(int(math.Round(float64(r.Dx())/scale)), sb.Dx()), 1)
	ch := max(min(int(math.Round(float64(r.Dy())/scale)), sb.Dy()), 1)
	visible := image.Rect(0, 0, cw, ch).Add(image.Pt(
		sb.Min.X+(sb.Dx()-cw)/2,
		sb.Min.Y+(sb.Dy()-ch)/2))
	dst := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	interpolator(scale).Scale(dst, dst.Rect, src, visible, xdraw.Src, nil)
	draw.Draw(img, r, render.Dither(dst, levels), image.Point{}, draw.Src)
}

func frameRect(img *image.Paletted, r image.Rectangle, t int, c color.Color) {
	t = max(t, 1)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if x < r.Min.X+t || x >= r.Max.X-t || y < r.Min.Y+t || y >= r.Max.Y-t {
				img.Set(x, y, c)
			}
		}
	}
}

func fillCircle(img *image.Paletted, cx, cy, radius int, c color.Color) {
	for y := -radius; y <= radius; y++ {
		for x := -radius; x <= radius; x++ {
			if x*x+y*y <= radius*radius {
				img.Set(cx+x, cy+y, c)
			}
		}
	}
}

// drawWrapped draws text from top to limit and returns the next top. A line
// that no longer fits ends with an ellipsis.
func drawWrapped(img *image.Paletted, s string, r image.Rectangle, top int, size float64, c color.Color, limit int) int {
	lines := wrapText(s, size, r.Dx())
	for i, line := range lines {
		if top+lineH(size) > limit {
			if i > 0 {
				prevTop := top - lineH(size)
				draw.Draw(img, image.Rect(r.Min.X, prevTop, r.Max.X, prevTop+lineH(size)), image.NewUniform(color.Gray{255}), image.Point{}, draw.Src)
				cut := render.Ellipsize(lines[i-1]+" …", size, false, r.Dx())
				render.TextAt(img, cut, r.Min.X, textTop(prevTop, size), size, false, c, render.Left)
			}
			return top
		}
		render.TextAt(img, line, r.Min.X, textTop(top, size), size, false, c, render.Left)
		top += lineH(size)
	}
	return top
}

func wrapText(s string, size float64, width int) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		if para == "" {
			out = append(out, "")
			continue
		}
		line := ""
		for _, word := range strings.Fields(para) {
			try := word
			if line != "" {
				try = line + " " + word
			}
			if render.Measure(try, size, false) <= width || line == "" {
				line = try
				continue
			}
			out = append(out, line)
			line = word
		}
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func lineH(size float64) int { return int(math.Round(size * 1.18)) }

func textTop(top int, size float64) int { return top + int(math.Round(size*0.95)) }

func gap(size float64) int { return max(int(math.Round(size*0.25)), 2) }

func muted(img *image.Paletted) color.Color {
	if len(img.Palette) > 2 {
		return render.DarkGray
	}
	return render.Black
}
