package paperboy

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/maehld/paperboy/sdk/render"
)

// exposeBox is one tile of the expose view: its page and its hit rectangle in
// page pixels. The layout runs before the state lock for input handling and
// again while drawing, so both always agree.
type exposeBox struct {
	page string
	rect image.Rectangle
}

// exposeView is the visible window of the expose view over the visible plan
// pages. When the pages do not fit on the display, the view pages through
// windows of capacity tiles.
type exposeView struct {
	boxes     []exposeBox
	pages     int // all visible pages
	offset    int // first page index in this window
	capacity  int // tiles per window
	page      int // 1-based window
	viewports int
	cols      int
	rows      int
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

// exposeTitlePx is the label size of a tile. The caption is chrome for the
// touch display, not page content: it uses the Tiny role.
func exposeTitlePx(p Profile) float64 { return exposeBasePx(p) * 0.55 }

// exposeTitleHeight is the height of the title strip of a tile.
func exposeTitleHeight(p Profile) int {
	h := int(math.Ceil(exposeTitlePx(p) * 1.5))
	if max := max(p.Height/4, 1); h > max {
		h = max
	}
	return max(h, 1)
}

// exposeIndicatorHeight is the band of the window indicator at the bottom.
func exposeIndicatorHeight(p Profile) int {
	return max(int(math.Round(exposeBasePx(p)*1.2)), 8)
}

// exposeTitleGap is the space between the framed preview and its title.
func exposeTitleGap(p Profile) int { return max(int(math.Round(exposeBasePx(p)*0.25)), 2) }

// exposeMargin and exposeGap keep the tiles off the panel edge and apart.
func exposeMargin(p Profile) int { return max(min(p.Width, p.Height)/48, 2) }
func exposeGap(p Profile) int    { return max(min(p.Width, p.Height)/72, 2) }

// exposeMinTileWidth is the smallest tile width that still shows a readable
// preview: six caption widths or about 0.8 inch at the panel density.
func exposeMinTileWidth(p Profile) float64 {
	minW := exposeTitlePx(p) * 6
	if p.PPI > 0 {
		if physical := p.PPI * 0.8; physical > minW {
			minW = physical
		}
	}
	return minW
}

// exposeGridCapacity returns how many columns and rows of minimum tiles fit
// on the display. reserveIndicator keeps the bottom indicator band clear.
func exposeGridCapacity(p Profile, reserveIndicator bool) (cols, rows int) {
	if p.Width < 2 || p.Height < 2 {
		return 1, 1
	}
	margin, gap := exposeMargin(p), exposeGap(p)
	titleH := exposeTitleHeight(p)
	areaW := p.Width - 2*margin
	areaH := p.Height - 2*margin
	if reserveIndicator {
		areaH -= exposeIndicatorHeight(p)
	}
	if areaW < 1 || areaH < 1 {
		return 1, 1
	}
	minW := exposeMinTileWidth(p)
	cols = int(math.Floor((float64(areaW) + float64(gap)) / (minW + float64(gap))))
	if cols < 1 {
		cols = 1
	}
	minH := minW*float64(p.Height)/float64(p.Width) + float64(exposeTitleGap(p)+titleH)
	rows = int(math.Floor((float64(areaH) + float64(gap)) / (minH + float64(gap))))
	if rows < 1 {
		rows = 1
	}
	return cols, rows
}

// exposeLayout places the window of the expose view that contains selected on
// the display. Pages that fit share one balanced grid. More pages are windows
// of capacity tiles; next and previous move the selection and with it the
// window. The hit rectangles agree with the drawn tiles.
func exposeLayout(p Profile, pages []string, selected string) exposeView {
	n := len(pages)
	if n == 0 || p.Width < 2 || p.Height < 2 {
		return exposeView{}
	}
	maxCols, maxRows := exposeGridCapacity(p, false)
	capacity := maxCols * maxRows
	reserveIndicator := n > capacity
	if reserveIndicator {
		maxCols, maxRows = exposeGridCapacity(p, true)
		capacity = maxCols * maxRows
	}
	selIdx := slices.Index(pages, selected)
	offset := 0
	if selIdx >= 0 {
		offset = (selIdx / capacity) * capacity
	}
	if offset >= n {
		offset = 0
	}
	viewports := (n + capacity - 1) / capacity
	cols, rows := maxCols, maxRows
	shown := pages[offset:min(offset+capacity, n)]
	if n <= capacity {
		rows = (n + maxCols - 1) / maxCols
		cols = (n + rows - 1) / rows
		shown = pages
	}
	gridCols, gridRows := cols, rows
	usedRows := (len(shown) + gridCols - 1) / gridCols
	margin, gap := exposeMargin(p), exposeGap(p)
	areaH := p.Height
	if reserveIndicator {
		areaH -= exposeIndicatorHeight(p)
	}
	if areaH < 1 {
		areaH = p.Height
	}
	cellW := (p.Width - 2*margin - (gridCols-1)*gap) / gridCols
	cellH := (areaH - 2*margin - (gridRows-1)*gap) / gridRows
	if cellW < 1 || cellH < 1 {
		return exposeView{pages: n, offset: offset, capacity: capacity, page: offset/capacity + 1, viewports: viewports, cols: gridCols, rows: gridRows}
	}
	titleH, titleGap := exposeTitleHeight(p), exposeTitleGap(p)
	verticalExtra := titleGap + titleH
	maxPreviewH := cellH - verticalExtra
	scale := 1.0
	if maxPreviewH > 0 {
		scale = min(float64(cellW)/float64(p.Width), float64(maxPreviewH)/float64(p.Height))
	}
	previewW := max(int(math.Round(float64(p.Width)*scale)), 1)
	previewH := max(int(math.Round(float64(p.Height)*scale)), 1)
	tileW := min(cellW, previewW)
	tileH := min(cellH, previewH+verticalExtra)
	if tileW < 2 || tileH < 2 {
		tileW, tileH = cellW, cellH
	}
	gridH := usedRows*cellH + max(usedRows-1, 0)*gap
	startY := (areaH - gridH) / 2
	out := make([]exposeBox, 0, len(shown))
	for row := 0; row < usedRows; row++ {
		first := row * gridCols
		if first >= len(shown) {
			break
		}
		count := min(gridCols, len(shown)-first)
		rowW := count*cellW + (count-1)*gap
		startX := (p.Width - rowW) / 2
		y := startY + row*(cellH+gap) + (cellH-tileH)/2
		for col := 0; col < count; col++ {
			cellX := startX + col*(cellW+gap)
			x := cellX + (cellW-tileW)/2
			out = append(out, exposeBox{page: shown[first+col], rect: image.Rect(x, y, x+tileW, y+tileH)})
		}
	}
	return exposeView{boxes: out, pages: n, offset: offset, capacity: capacity,
		page: offset/capacity + 1, viewports: viewports, cols: gridCols, rows: gridRows}
}

// exposeHit returns the tile under a page point.
func exposeHit(boxes []exposeBox, x, y int) (exposeBox, bool) {
	for _, box := range boxes {
		if image.Pt(x, y).In(box.rect) {
			return box, true
		}
	}
	return exposeBox{}, false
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
	view := exposeLayout(p, pages, selected)
	img := render.NewCanvas(p.Width, p.Height, p.Levels)
	for _, box := range view.boxes {
		title := box.page
		if tmpl, err := s.pages.get(cfg.Pages, box.page, d.Profile); err == nil && tmpl.Title != "" {
			title = tmpl.Title
		}
		preview := s.lastRenderedPage(d.Profile, box.page, d.ID, d.StatusBar == statusBarFooter, p.Levels)
		drawExposeTile(img, box.rect, title, preview, box.page == selected, p)
	}
	if view.viewports > 1 {
		drawExposeIndicator(img, p, view.page, view.viewports)
	}
	sp := s.notice(d.Profile, img)
	sp.expose = true
	return sp
}

// lastRenderedPage finds the newest cached render of one page for a device.
// It prefers this device's render over a shared render and ignores render
// caches of other devices. It takes no lock while drawing; the returned image
// reads the cached pixels.
func (s *Server) lastRenderedPage(profile, name, device string, footer bool, levels int) image.Image {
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
		rest := strings.TrimPrefix(key, prefix)
		var tokens []string
		if rest != "" {
			tokens = strings.Split(strings.TrimPrefix(rest, "/"), "/")
		}
		message := false
		if len(tokens) >= 2 && tokens[len(tokens)-2] == "message" {
			message = true
			tokens = tokens[:len(tokens)-2]
		}
		hasFooter := false
		if len(tokens) > 0 && tokens[0] == "footer" {
			hasFooter = true
			tokens = tokens[1:]
		}
		if len(tokens) > 1 {
			continue
		}
		rank := 0
		switch {
		case len(tokens) == 0:
			rank = 10 // shared render
		case tokens[0] == device:
			rank = 20 // this device's render
		default:
			continue // another device's render
		}
		if hasFooter == footer {
			rank += 8
		} else {
			rank -= 8
		}
		if !message {
			rank += 1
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

// drawExposeTile draws one tile: a framed preview and its title below. The
// selected title strip is inverted. There is no frame around the whole tile.
func drawExposeTile(dst *image.Paletted, r image.Rectangle, title string, preview image.Image, selected bool, p Profile) {
	if r.Dx() < 2 || r.Dy() < 2 {
		return
	}
	titleH := exposeTitleHeight(p)
	titleGap := exposeTitleGap(p)
	if titleH+titleGap >= r.Dy() {
		titleH = max(r.Dy()/3, 1)
		titleGap = 0
	} else if titleH > r.Dy()/2 {
		titleH = max(r.Dy()/2, 1)
	}
	titleRect := image.Rect(r.Min.X, r.Max.Y-titleH, r.Max.X, r.Max.Y)
	previewArea := image.Rect(r.Min.X, r.Min.Y, r.Max.X, max(titleRect.Min.Y-titleGap, r.Min.Y))
	if preview != nil && !previewArea.Empty() {
		pr := fitExposeRect(previewArea, preview.Bounds())
		if !pr.Empty() {
			xdraw.ApproxBiLinear.Scale(dst, pr, preview, preview.Bounds(), xdraw.Src, nil)
			drawExposeFrame(dst, pr, 1)
		}
	} else if !previewArea.Empty() {
		render.Fill(dst, previewArea, "shade")
		drawExposeFrame(dst, previewArea, 1)
	}
	var ink color.Color = color.Black
	if selected {
		render.FillSolid(dst, titleRect)
		ink = color.White
	}
	size := exposeTitlePx(p)
	baseline := titleRect.Min.Y + titleRect.Dy()/2 + int(math.Round(size*0.35))
	render.Text(dst, title, titleRect.Min.X+titleRect.Dx()/2, baseline,
		render.Style{Size: size, Bold: true, Shrink: true}, max(titleRect.Dx()-2, 1), ink, render.Center)
}

// drawExposeIndicator draws one square per window at the bottom; the current
// window is filled.
func drawExposeIndicator(dst *image.Paletted, p Profile, page, total int) {
	if total < 2 || page < 1 || page > total {
		return
	}
	bandH := exposeIndicatorHeight(p)
	base := exposeBasePx(p)
	size := max(int(math.Round(base*0.42)), 3)
	gap := max(int(math.Round(base*0.35)), 2)
	for total > 1 && total*(size+gap)-gap > p.Width-4 {
		size--
		gap = max(gap-1, 1)
		if size < 2 {
			break
		}
	}
	width := total*(size+gap) - gap
	x := (p.Width - width) / 2
	y := p.Height - bandH + (bandH-size)/2
	for i := 0; i < total; i++ {
		r := image.Rect(x+i*(size+gap), y, x+i*(size+gap)+size, y+size)
		if i+1 == page {
			render.FillSolid(dst, r)
		} else {
			drawExposeFrame(dst, r, 1)
		}
	}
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
