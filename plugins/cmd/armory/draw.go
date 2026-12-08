package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/format"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
	xdraw "golang.org/x/image/draw"
)

// The widget minimums and content gates follow the body text (ADR 0208). Each
// share reproduces the former absolute pixel value at a body of 16 px, so the
// 100 % output stays the same. A doubled cell at twice the body text picks the
// same branch and shows the same details. The one-pixel floor below and the
// one-pixel rule minimum stay deliberate fixed tokens: neither a threshold nor
// a line ever vanishes.
const (
	minPx = 1

	cardMinWidthShare    = 160.0 / 16.0 // 160 px at body 16
	cardMinHeightShare   = 120.0 / 16.0 // 120 px at body 16
	cardTextMinShare     = 60.0 / 16.0  // 60 px at body 16
	cardSideMinShare     = 24.0 / 16.0  // 24 px at body 16
	portraitMinShare     = 80.0 / 16.0  // 80 px at body 16
	statsMinWidthShare   = 160.0 / 16.0 // 160 px at body 16
	statsMinHeightShare  = 80.0 / 16.0  // 80 px at body 16
	heroMinWidthShare    = 110.0 / 16.0 // 110 px at body 16
	heroMinHeightShare   = 80.0 / 16.0  // 80 px at body 16
	gearMinWidthShare    = 160.0 / 16.0 // 160 px at body 16
	gearMinHeightShare   = 90.0 / 16.0  // 90 px at body 16
	achievementsMinShare = 200.0 / 16.0 // 200 px at body 16
	lastSeenMinShare     = 240.0 / 16.0 // 240 px at body 16
	gearColumnsMinShare  = 400.0 / 16.0 // 400 px at body 16
)

// bodyPx returns a minimum length as a share of the body text, rounded and at
// least one pixel.
func bodyPx(body, share float64) int {
	return max(minPx, int(math.Round(body*share)))
}

// fitsCell reports whether r reaches the minimum extents of a layout.
func fitsCell(r image.Rectangle, body, widthShare, heightShare float64) bool {
	return r.Dx() >= bodyPx(body, widthShare) && r.Dy() >= bodyPx(body, heightShare)
}

// drawCharacter draws the character card: the render above or beside the
// profile, with the name, level, class and spec and the item level as the hero
// value. A tall cell stacks the render above the text; a landscape cell puts it
// on the left.
func drawCharacter(img *image.Paletted, r image.Rectangle, req *plugin.Request, w plugin.WidgetRequest, c *character) bool {
	body := req.TextPx(w)
	if !fitsCell(r, body, cardMinWidthShare, cardMinHeightShare) {
		return false
	}
	drawn, col := characterColumns(img, r, w.Layout.PaddingPx, bodyPx(body, cardSideMinShare), c.portrait)
	if col.Dx() < bodyPx(body, cardTextMinShare) {
		// Only the render fits; the card stays a picture.
		return !drawn.Empty()
	}
	s := design.NewScale(body, col.Dy())
	return drawCharacterText(img, col, req, w, c, s) || !drawn.Empty()
}

// characterColumns draws the render into r and returns its rectangle and the
// rectangle left for the text. A tall cell stacks the render above the text, so
// the text keeps the full width. A landscape cell puts the render on the left
// and the text starts after the drawn picture.
func characterColumns(img *image.Paletted, r image.Rectangle, padding, minSide int, art image.Image) (drawn, col image.Rectangle) {
	if art == nil {
		return image.Rectangle{}, r
	}
	if r.Dy() > r.Dx() {
		area := image.Rect(r.Min.X, r.Min.Y, r.Max.X,
			r.Min.Y+max(int(float64(r.Dy())*portraitStack), 1))
		if drawn = drawArt(img, area, art); drawn.Empty() {
			return image.Rectangle{}, r
		}
		return drawn, image.Rect(r.Min.X, drawn.Max.Y+padding, r.Max.X, r.Max.Y)
	}
	side := min(int(float64(r.Dy())*portraitShare), r.Dx()*55/100)
	if side < minSide {
		return image.Rectangle{}, r
	}
	area := image.Rect(r.Min.X, r.Min.Y, r.Min.X+side, r.Max.Y)
	if drawn = drawArt(img, area, art); drawn.Empty() {
		return image.Rectangle{}, r
	}
	return drawn, image.Rect(drawn.Max.X+padding, r.Min.Y, r.Max.X, r.Max.Y)
}

// drawCharacterText draws the name, level, class, spec, guild, the rule and the
// item level hero into r with the given design scale.
func drawCharacterText(img *image.Paletted, r image.Rectangle, req *plugin.Request, w plugin.WidgetRequest, c *character, s design.Scale) bool {
	muted := design.Muted(img)
	baseline := r.Min.Y + int(math.Round(s.Title*0.9))
	drawLine(img, c.display(), r, baseline, s.Title, true, render.Black)
	y := baseline + int(math.Round(s.Tiny*0.55))

	var meta []string
	if c.level > 0 && c.class != "" {
		meta = append(meta, fmt.Sprintf("%s %d · %s", req.T("Stufe", "Level"), c.level, c.class))
	}
	var sub []string
	if c.spec != "" {
		sub = append(sub, c.spec)
	}
	if c.guild != "" {
		sub = append(sub, c.guild)
	}
	for _, line := range [][]string{meta, sub} {
		if len(line) == 0 {
			continue
		}
		y += int(math.Round(s.Tiny * 1.15))
		drawLine(img, strings.Join(line, " · "), r, y, s.Tiny, false, muted)
	}
	y += int(math.Round(s.Tiny * 0.4))

	// The hero value takes what the header left.
	if y+int(s.Hero*0.6) > r.Max.Y {
		return true
	}
	details := characterDetails(c, req, r.Dx(), req.TextPx(w))

	label := req.T("Gegenstandsstufe", "Item level")
	value := "—"
	if c.itemLevel > 0 {
		value = format.Number(c.itemLevel, 0, req.Lang())
		label = req.T("Itemlevel", "Item level")
	}
	rule := w.Layout.RulePx
	if rule < 1 {
		rule = 1
	}
	render.HLine(img, r.Min.X, y, r.Max.X, rule)
	hero := image.Rect(r.Min.X, y+rule+w.Layout.PaddingPx/2, r.Max.X, r.Max.Y)
	design.DrawHero(img, hero, design.Hero{Label: label, Value: value, Details: details, Rule: rule}, s)
	return true
}

// characterDetails lists the hero details that fit the width. The minimums
// follow the body text, so a doubled cell keeps the same details.
func characterDetails(c *character, req *plugin.Request, width int, body float64) []string {
	var details []string
	if c.achievements > 0 && width >= bodyPx(body, achievementsMinShare) {
		details = append(details, fmt.Sprintf("%s %s", req.T("Erfolge", "Achievements"),
			format.Number(float64(c.achievements), 0, req.Lang())))
	}
	if d := dateText(c.lastLogin, req); d != "" && width >= bodyPx(body, lastSeenMinShare) {
		details = append(details, req.T("Zuletzt ", "Last seen ")+d)
	}
	return details
}

// portraitShare is the share of the cell height the render may take.
const portraitShare = 0.8

// portraitStack is the share of a tall cell the render may take; the text
// follows below it.
const portraitStack = 0.55

// drawPortrait draws only the character render, scaled into the cell. Without a
// render it draws a notice instead of an empty cell.
func drawPortrait(img *image.Paletted, r image.Rectangle, req *plugin.Request, w plugin.WidgetRequest, c *character) bool {
	body := req.TextPx(w)
	if !fitsCell(r, body, portraitMinShare, portraitMinShare) {
		return false
	}
	if c.portrait == nil {
		s := design.NewScale(body, r.Dy())
		return design.Notice(img, r, req.T("Kein Bild", "No render"), s)
	}
	return !drawArt(img, r, c.portrait).Empty()
}

// drawStats draws only the text block of the character card.
func drawStats(img *image.Paletted, r image.Rectangle, req *plugin.Request, w plugin.WidgetRequest, c *character) bool {
	body := req.TextPx(w)
	if !fitsCell(r, body, statsMinWidthShare, statsMinHeightShare) {
		return false
	}
	s := design.NewScale(body, r.Dy())
	return drawCharacterText(img, r, req, w, c, s)
}

// drawMythic draws the Mythic+ score as the hero value with the best run.
func drawMythic(img *image.Paletted, r image.Rectangle, req *plugin.Request, w plugin.WidgetRequest, c *character) bool {
	body := req.TextPx(w)
	if !fitsCell(r, body, heroMinWidthShare, heroMinHeightShare) {
		return false
	}
	s := design.NewScale(body, r.Dy())
	hero := design.Hero{Label: "Mythic+", Value: "—", Rule: max(w.Layout.RulePx, 1)}
	if c.score > 0 {
		hero.Value = format.Number(c.score, 0, req.Lang())
		hero.Caption = c.bestRun
	} else {
		hero.Caption = req.T("Keine Wertung", "No score")
	}
	return design.DrawHero(img, r, hero, s)
}

// drawRaid lists every running raid with the highest difficulty that has
// progress.
func drawRaid(img *image.Paletted, r image.Rectangle, req *plugin.Request, w plugin.WidgetRequest, c *character) bool {
	body := req.TextPx(w)
	if !fitsCell(r, body, heroMinWidthShare, heroMinHeightShare) {
		return false
	}
	s := design.NewScale(body, r.Dy())
	if len(c.raids) == 0 {
		return design.Notice(img, r, req.T("Kein Raid-Fortschritt", "No raid progress"), s)
	}

	y := r.Min.Y + int(math.Round(s.Micro*0.9))
	render.Text(img, req.T("Raid", "Raid"), r.Min.X, y, render.Style{Size: s.Micro}, r.Dx(), design.Muted(img), render.Left)
	top := y + int(math.Round(s.Micro*0.5))

	minRow := max(int(math.Round(s.Tiny*1.35)), 1)
	rows := min(len(c.raids), max((r.Max.Y-top)/minRow, 1))
	rowH := (r.Max.Y - top) / rows
	rule := max(w.Layout.RulePx, 1)
	muted := design.Muted(img)
	for i := 0; i < rows; i++ {
		rp := c.raids[i]
		row := image.Rect(r.Min.X, top+i*rowH, r.Max.X, top+(i+1)*rowH)
		if i > 0 {
			render.HLine(img, row.Min.X, row.Min.Y, row.Max.X, rule)
		}
		d := topDifficulty(rp.tiers)
		value := fmt.Sprintf("%d/%d %s", d.killed, d.total, difficultyLetter(d.key))
		valueW := render.Measure(value, s.Detail, true) + w.Layout.PaddingPx
		baseline := row.Min.Y + rowH/2 + int(math.Round(s.Detail*0.35))
		drawLine(img, rp.name, image.Rect(row.Min.X, row.Min.Y, row.Max.X-valueW, row.Max.Y),
			baseline, s.Tiny, true, muted)
		render.Text(img, value, row.Max.X, baseline, render.Style{Size: s.Detail, Bold: true}, row.Dx(), render.Black, render.Right)
	}
	return true
}

// drawGear lists the equipped items: the slot, rarity and origin above, the
// item's name and item level below.
func drawGear(img *image.Paletted, r image.Rectangle, req *plugin.Request, w plugin.WidgetRequest, c *character) bool {
	body := req.TextPx(w)
	if !fitsCell(r, body, gearMinWidthShare, gearMinHeightShare) {
		return false
	}
	s := design.NewScale(body, r.Dy())
	if len(c.gear) == 0 {
		return design.Notice(img, r, req.T("Ohne Blizzard-Zugang keine Ausrüstung", "No gear without Blizzard credentials"), s)
	}

	cols := gearColumns(r.Dx(), body)
	rowH := int(math.Round(s.Tiny*1.15)) + int(math.Round(s.Detail*1.15)) + w.Layout.PaddingPx
	rows := r.Dy() / max(rowH, 1)
	if rows < 1 {
		return false
	}
	n := min(w.Arg().Int("count", 10), len(c.gear), rows*cols)
	if n < 1 {
		return false
	}
	rows = (n + cols - 1) / cols
	cw := r.Dx() / cols
	rh := min(r.Dy()/rows, int(float64(rowH)*1.8))
	rule := max(w.Layout.RulePx, 1)
	muted := design.Muted(img)

	for i := 0; i < n; i++ {
		it := c.gear[i]
		x := r.Min.X + (i/rows)*cw
		y := r.Min.Y + (i%rows)*rh
		cell := image.Rect(x, y, x+cw-w.Layout.PaddingPx*2, y+rh)

		meta := it.name
		for _, part := range []string{it.quality, it.origin} {
			if part != "" {
				meta += " · " + part
			}
		}
		drawLine(img, meta, cell, cell.Min.Y+int(math.Round(s.Tiny*0.85)), s.Tiny, false, muted)

		level := ""
		if it.level > 0 {
			level = format.Number(float64(it.level), 0, req.Lang())
		}
		levelW := 0
		if level != "" {
			levelW = render.Measure(level, s.Title, true) + w.Layout.PaddingPx
		}
		top := cell.Min.Y + int(math.Round(s.Tiny*1.15))
		drawLine(img, it.item, image.Rect(cell.Min.X, cell.Min.Y, cell.Max.X-levelW, cell.Max.Y),
			top+int(math.Round(s.Detail*0.9)), s.Detail, false, render.Black)
		if level != "" {
			render.Text(img, level, cell.Max.X, cell.Min.Y+rh/2+int(math.Round(s.Title*0.35)),
				render.Style{Size: s.Title, Bold: true}, cell.Dx(), render.Black, render.Right)
		}
		if i%rows > 0 {
			render.HLine(img, cell.Min.X, y, cell.Max.X+w.Layout.PaddingPx, rule)
		}
	}
	return true
}

// gearColumns returns the number of gear columns for a cell. A wide cell takes
// two columns; the minimum width follows the body text.
func gearColumns(width int, body float64) int {
	if width >= bodyPx(body, gearColumnsMinShare) {
		return 2
	}
	return 1
}

// drawLine draws one ellipsized line of text, top-aligned at baseline.
func drawLine(img *image.Paletted, text string, r image.Rectangle, baseline int, size float64, bold bool, c color.Color) {
	render.Text(img, render.Ellipsize(text, size, bold, r.Dx()), r.Min.X, baseline,
		render.Style{Size: size, Bold: bold}, r.Dx(), c, render.Left)
}

// dateText formats a day in the request language.
func dateText(t time.Time, req *plugin.Request) string {
	if t.IsZero() {
		return ""
	}
	t = t.In(req.Location())
	if req.Lang() == "de" {
		return t.Format("02.01.2006")
	}
	return t.Format("02 Jan 2006")
}

// drawArt scales the render into r and reduces it to the gray levels of img
// with error diffusion; flat areas would otherwise lose the character. It
// returns the rectangle the picture used inside r.
func drawArt(img *image.Paletted, r image.Rectangle, art image.Image) image.Rectangle {
	sb := art.Bounds()
	if sb.Empty() || r.Empty() {
		return image.Rectangle{}
	}
	w, h := r.Dx(), r.Dy()
	if sb.Dx()*h > sb.Dy()*w {
		h = max(sb.Dy()*w/sb.Dx(), 1)
	} else {
		w = max(sb.Dx()*h/sb.Dy(), 1)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Rect, image.NewUniform(color.White), image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Rect, art, sb, xdraw.Over, nil)
	drawn := image.Rect(0, 0, w, h).Add(image.Pt(r.Min.X+(r.Dx()-w)/2, r.Min.Y+(r.Dy()-h)/2))
	dither(img, drawn, dst)
	return drawn
}

// dither writes src into img at r with Floyd–Steinberg error diffusion onto
// the palette's gray levels.
func dither(img *image.Paletted, r image.Rectangle, src *image.RGBA) {
	levels := render.Levels(img.Palette)
	w, h := r.Dx(), r.Dy()
	lum := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.RGBAAt(x, y)
			lum[y*w+x] = 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
		}
	}
	step := 255.0 / float64(levels-1)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			old := lum[y*w+x]
			idx := int(min(max(old/step+0.5, 0), float64(levels-1)))
			img.SetColorIndex(r.Min.X+x, r.Min.Y+y, uint8(idx))
			e := old - float64(idx)*step
			spread := func(dx, dy int, f float64) {
				if x+dx >= 0 && x+dx < w && y+dy >= 0 && y+dy < h {
					lum[(y+dy)*w+x+dx] += e * f
				}
			}
			spread(1, 0, 7.0/16)
			spread(-1, 1, 3.0/16)
			spread(0, 1, 5.0/16)
			spread(1, 1, 1.0/16)
		}
	}
}
