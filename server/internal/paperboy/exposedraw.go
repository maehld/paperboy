package paperboy

import (
	"image"
	"image/color"
	"math"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/maehld/paperboy/sdk/render"
)

// exposeBox is one tile of the expose view: its page and its hit rectangle in
// page pixels. The layout runs before the state lock for button and touch
// handling and again while drawing, so both always agree.
type exposeBox struct {
	page string
	rect image.Rectangle
}

// exposeBasePx returns the effective base text of a display type, like the
// page layout (ADR 0208): 16 logical pixels times the scale, capped at 0.12 of
// the height and floored at the smallest drawn text.
func exposeBasePx(p Profile) float64 {
	scale := p.TextScale
	if scale <= 0 {
		scale = 1
	}
	base := 16 * scale
	if cap := 0.12 * float64(p.Height); base > cap {
		base = cap
	}
	if base < 8 {
		base = 8
	}
	return base
}

// exposeTitlePx is the label size of a tile; it follows the display's title
// role.
func exposeTitlePx(p Profile) float64 { return exposeBasePx(p) * 1.25 }

// exposeTitleHeight is the height of the title strip of a tile.
func exposeTitleHeight(p Profile) int {
	h := int(math.Ceil(exposeTitlePx(p) * 1.5))
	if max := max(p.Height/4, 1); h > max {
		h = max
	}
	return max(h, 1)
}

// exposeTilePad is the inner margin of a tile, like the page padding.
func exposeTilePad(p Profile) int {
	return max(int(math.Round(0.28*exposeBasePx(p))), 2)
}

// exposeMargin and exposeGap keep the tiles off the panel edge and apart.
func exposeMargin(p Profile) int { return max(min(p.Width, p.Height)/48, 2) }
func exposeGap(p Profile) int    { return max(min(p.Width, p.Height)/72, 2) }

// exposeLayout places the tiles of all visible pages on a display, centered
// row by row. It chooses the grid with the largest preview area for the panel
// and page aspect. The hit rectangles agree with the drawn tiles.
func exposeLayout(p Profile, pages []string) []exposeBox {
	n := len(pages)
	if n == 0 || p.Width < 2 || p.Height < 2 {
		return nil
	}
	if p.Levels == 0 {
		p.Levels = 2
	}
	margin, gap := exposeMargin(p), exposeGap(p)
	pad := exposeTilePad(p)
	titleH := float64(exposeTitleHeight(p))
	aspect := float64(p.Width) / float64(p.Height)
	bestCols, bestRows, best := 1, n, -1.0
	for cols := 1; cols <= n; cols++ {
		rows := (n + cols - 1) / cols
		cellW := (float64(p.Width) - 2*float64(margin) - float64(cols-1)*float64(gap)) / float64(cols)
		cellH := (float64(p.Height) - 2*float64(margin) - float64(rows-1)*float64(gap)) / float64(rows)
		availW := cellW - 2*float64(pad)
		availH := cellH - 2*float64(pad) - titleH
		if availW <= 0 || availH <= 0 {
			continue
		}
		var pw, ph float64
		if availW/availH > aspect {
			ph = availH
			pw = ph * aspect
		} else {
			pw = availW
			ph = pw / aspect
		}
		if score := pw * ph; score > best {
			bestCols, bestRows, best = cols, rows, score
		}
	}
	if best < 0 {
		// A panel too small for a readable preview still gets one row of
		// tiles, so input keeps working.
		bestCols, bestRows = n, 1
	}
	cellW := (p.Width - 2*margin - (bestCols-1)*gap) / bestCols
	cellH := (p.Height - 2*margin - (bestRows-1)*gap) / bestRows
	if cellW < 1 || cellH < 1 {
		return nil
	}
	gridH := bestRows*cellH + (bestRows-1)*gap
	startY := (p.Height - gridH) / 2
	out := make([]exposeBox, 0, n)
	for row := 0; row < bestRows; row++ {
		first := row * bestCols
		count := min(bestCols, n-first)
		rowW := count*cellW + (count-1)*gap
		startX := (p.Width - rowW) / 2
		y := startY + row*(cellH+gap)
		for col := 0; col < count; col++ {
			x := startX + col*(cellW+gap)
			out = append(out, exposeBox{page: pages[first+col], rect: image.Rect(x, y, x+cellW, y+cellH)})
		}
	}
	return out
}

// renderExpose draws the overlay of the visible pages and registers it as a
// notice image, because it is not a page of the plan. Previews come from the
// last rendered page in memory; a page without one shows its title only, so
// opening the view never calls a plugin (ADR 0226).
func (s *Server) renderExpose(cfg *Config, d *Device, pages []string, selected string) servedPage {
	p, ok := cfg.Profiles[d.Profile]
	if !ok {
		sp := s.hint(cfg, d.Profile, cfg.texts().pageError(d.Plan), "unknown display type")
		sp.expose = true
		return sp
	}
	img := render.NewCanvas(p.Width, p.Height, p.Levels)
	for _, box := range exposeLayout(p, pages) {
		title := box.page
		if tmpl, err := s.pages.get(cfg.Pages, box.page, d.Profile); err == nil && tmpl.Title != "" {
			title = tmpl.Title
		}
		preview := s.lastRenderedPage(d.Profile, box.page, d.ID, p.Levels)
		drawExposeTile(img, box.rect, title, preview, box.page == selected, p)
	}
	sp := s.notice(d.Profile, img)
	sp.expose = true
	return sp
}

// lastRenderedPage finds the newest cached render of one page for a device.
// It takes no lock while drawing; the returned image reads the cached pixels.
func (s *Server) lastRenderedPage(profile, name, device string, levels int) image.Image {
	prefix := profile + "/" + name
	s.mu.Lock()
	var best *renderedPage
	bestRank := -1
	for key, rp := range s.rendered {
		if rp == nil || rp.rect.Empty() || len(rp.pix) == 0 {
			continue
		}
		if key != prefix && !strings.HasPrefix(key, prefix+"/") {
			continue
		}
		rank := 0
		switch rest := key[len(prefix):]; {
		case rest == "":
			rank = 1 // shared page
		case strings.Contains(rest, "/"+device):
			rank = 3 // this device's page, or its footer and message variant
		case rest == "/footer", strings.HasPrefix(rest, "/footer/message/"), strings.HasPrefix(rest, "/message/"):
			rank = 2 // shared page with a footer or a status message
		}
		if best == nil || rank > bestRank || (rank == bestRank && rp.at.After(best.at)) {
			best, bestRank = rp, rank
		}
	}
	s.mu.Unlock()
	if best == nil {
		return nil
	}
	palette := render.NewCanvas(1, 1, levels).Palette
	return &image.Paletted{Pix: best.pix, Stride: best.rect.Dx(), Rect: best.rect, Palette: palette}
}

// drawExposeTile draws one tile: a frame, a preview of the last render and a
// title strip. The selected tile has a thicker frame and an inverted title
// strip.
func drawExposeTile(dst *image.Paletted, r image.Rectangle, title string, preview image.Image, selected bool, p Profile) {
	if r.Dx() < 2 || r.Dy() < 2 {
		return
	}
	border := 1
	if selected {
		border = 2
	}
	if border*2 >= r.Dx() || border*2 >= r.Dy() {
		border = 1
	}
	drawExposeFrame(dst, r, border)
	pad := exposeTilePad(p)
	inner := r.Inset(border + pad)
	if inner.Dx() < 1 || inner.Dy() < 1 {
		inner = r.Inset(border)
	}
	if inner.Dx() < 1 || inner.Dy() < 1 {
		return
	}
	titleH := exposeTitleHeight(p)
	if titleH > inner.Dy()/3 {
		titleH = max(inner.Dy()/3, 1)
	}
	titleRect := image.Rect(inner.Min.X, inner.Max.Y-titleH, inner.Max.X, inner.Max.Y)
	previewArea := image.Rect(inner.Min.X, inner.Min.Y, inner.Max.X, max(titleRect.Min.Y-1, inner.Min.Y))
	if preview != nil && !previewArea.Empty() {
		pr := fitExposeRect(previewArea, preview.Bounds())
		if !pr.Empty() {
			xdraw.ApproxBiLinear.Scale(dst, pr, preview, preview.Bounds(), xdraw.Src, nil)
			drawExposeFrame(dst, pr, 1)
		}
	} else if !previewArea.Empty() {
		render.Fill(dst, previewArea, "shade")
	}
	var ink color.Color = color.Black
	if selected {
		render.FillSolid(dst, titleRect)
		ink = color.White
	} else if titleRect.Min.Y > inner.Min.Y {
		render.HLine(dst, inner.Min.X, titleRect.Min.Y-1, inner.Max.X, 1)
	}
	size := exposeTitlePx(p)
	baseline := titleRect.Min.Y + titleRect.Dy()/2 + int(math.Round(size*0.35))
	render.Text(dst, title, titleRect.Min.X+titleRect.Dx()/2, baseline,
		render.Style{Size: size, Bold: true, Shrink: true}, max(titleRect.Dx()-2, 1), ink, render.Center)
}

// drawExposeFrame draws a black border inside r.
func drawExposeFrame(dst *image.Paletted, r image.Rectangle, width int) {
	if width < 1 || r.Dx() <= 2 || r.Dy() <= 2 {
		return
	}
	if r.Dx() < 2*width || r.Dy() < 2*width {
		width = 1
	}
	render.FillSolid(dst, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+width))
	render.FillSolid(dst, image.Rect(r.Min.X, r.Max.Y-width, r.Max.X, r.Max.Y))
	render.FillSolid(dst, image.Rect(r.Min.X, r.Min.Y, r.Min.X+width, r.Max.Y))
	render.FillSolid(dst, image.Rect(r.Max.X-width, r.Min.Y, r.Max.X, r.Max.Y))
}

// fitExposeRect centers a source with the aspect of src inside area.
func fitExposeRect(area, src image.Rectangle) image.Rectangle {
	if area.Empty() || src.Empty() {
		return image.Rectangle{}
	}
	scale := min(float64(area.Dx())/float64(src.Dx()), float64(area.Dy())/float64(src.Dy()))
	w := max(int(math.Round(float64(src.Dx())*scale)), 1)
	h := max(int(math.Round(float64(src.Dy())*scale)), 1)
	w, h = min(w, area.Dx()), min(h, area.Dy())
	x := area.Min.X + (area.Dx()-w)/2
	y := area.Min.Y + (area.Dy()-h)/2
	return image.Rect(x, y, x+w, y+h)
}
