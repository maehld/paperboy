package paperboy

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"time"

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
// opening the view never calls a plugin (ADR 0226). patchRects names the changed
// title strips for a selection move; each becomes a small registered patch so
// the device can update only those areas (ADR 0229).
func (s *Server) renderExpose(cfg *Config, d *Device, pages []string, selected string, patchRects []image.Rectangle) servedPage {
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
		preview := s.lastRenderedPreview(d.Profile, box.page, d.ID, d.StatusBar == statusBarFooter, p.Levels)
		s.drawExposeTile(img, box.rect, title, preview, box.page == selected, p)
	}
	if view.viewports > 1 {
		drawExposeIndicator(img, p, view.page, view.viewports)
	}
	sp := s.notice(d.Profile, img)
	sp.expose = true
	if !exposePatchesFit(p, patchRects) {
		patchRects = nil
	}
	for _, rect := range patchRects {
		rect = rect.Intersect(img.Bounds())
		if rect.Empty() {
			sp.patches = nil
			break
		}
		crop := exposeCrop(img, rect)
		ps := s.notice(d.Profile, crop)
		sp.patches = append(sp.patches, syncPatch{
			Path: ps.path, X: rect.Min.X, Y: rect.Min.Y, Width: rect.Dx(), Height: rect.Dy(),
		})
	}
	return sp
}

// maxSyncPatches bounds the patch list in one sync answer. The firmware's sync
// response buffer is 1 KiB and a patch entry needs about 90-110 bytes, so four
// entries leave room for the rest of the answer (ADR 0229). The firmware keeps
// room for eight metadata entries so a later higher server limit needs no
// firmware update.
const maxSyncPatches = 4

// exposePatchesFit reports whether a patch list stays within the sync answer
// and whether the dirty union box is at most a third of the panel. The driver
// updates one bounding box per call, so far scattered rectangles fall back to
// the full image (ADR 0229).
func exposePatchesFit(p Profile, rects []image.Rectangle) bool {
	if len(rects) == 0 || len(rects) > maxSyncPatches || p.Width < 1 || p.Height < 1 {
		return false
	}
	var union image.Rectangle
	for _, r := range rects {
		if r.Empty() {
			return false
		}
		if union.Empty() {
			union = r
		} else {
			union = union.Union(r)
		}
	}
	return int64(union.Dx())*int64(union.Dy())*3 <= int64(p.Width)*int64(p.Height)
}

// exposePatchRects returns the two title strips that change when the selection
// moves inside one expose window: the old strip loses its inversion and the new
// strip gains it. A window change or a missing tile returns nil, so the device
// gets the full overlay (ADR 0229).
func exposePatchRects(p Profile, pages []string, previous, selected string) []image.Rectangle {
	if previous == "" || selected == "" || previous == selected {
		return nil
	}
	oldView := exposeLayout(p, pages, previous)
	newView := exposeLayout(p, pages, selected)
	if oldView.offset != newView.offset {
		return nil
	}
	var oldRect, newRect image.Rectangle
	for _, box := range oldView.boxes {
		if box.page == previous {
			oldRect, _ = exposeTitleRect(p, box.rect)
		}
	}
	for _, box := range newView.boxes {
		if box.page == selected {
			newRect, _ = exposeTitleRect(p, box.rect)
		}
	}
	if oldRect.Empty() || newRect.Empty() || oldRect == newRect {
		return nil
	}
	return []image.Rectangle{oldRect, newRect}
}

// exposeCrop copies a rectangle of the overlay into a new palette image.
func exposeCrop(src *image.Paletted, r image.Rectangle) *image.Paletted {
	dst := render.NewCanvas(r.Dx(), r.Dy(), len(src.Palette)-1)
	sr := src.Bounds()
	for y := 0; y < r.Dy(); y++ {
		sy := r.Min.Y + y - sr.Min.Y
		sx := r.Min.X - sr.Min.X
		row := src.Pix[sy*src.Stride:]
		copy(dst.Pix[y*dst.Stride:y*dst.Stride+r.Dx()], row[sx:sx+r.Dx()])
	}
	return dst
}

// exposePreview is a cached page render with a stable identity for the
// thumbnail cache.
type exposePreview struct {
	img    image.Image
	source string
	used   uint64 // access order in the bounded saved-preview cache
}

// lastRenderedPage is lastRenderedPreview without the cache identity.
func (s *Server) lastRenderedPage(profile, name, device string, footer bool, levels int) image.Image {
	return s.lastRenderedPreview(profile, name, device, footer, levels).img
}

// lastRenderedPreview finds the newest cached render of one page for a device.
// It prefers this device's render over a shared render and ignores render
// caches of other devices. It takes no lock while drawing; the returned image
// reads the cached pixels.
func (s *Server) lastRenderedPreview(profile, name, device string, footer bool, levels int) exposePreview {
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
		return s.loadExposePreview(profile, name, levels)
	}
	palette := render.NewCanvas(1, 1, levels).Palette
	source := ""
	if best.key != "" || best.hash != "" {
		source = best.key + "\x00" + best.hash
	}
	return exposePreview{img: &image.Paletted{Pix: best.pix, Stride: best.rect.Dx(), Rect: best.rect, Palette: palette}, source: source}
}

// exposeThumbnail returns a scaled copy of one page preview for the thumbnail
// cache. The source preview is a large page image; scaling it once per render
// and size keeps moving through the expose view fast (ADR 0226).
type exposeThumbKey struct {
	source       string
	w, h, levels int
}
type exposeThumb struct {
	img  *image.Paletted
	used time.Time
}

const maxExposeThumbs = 128

func (s *Server) exposeThumbnail(source string, w, h, levels int, src *image.Paletted) *image.Paletted {
	if source == "" || w < 1 || h < 1 {
		return nil
	}
	key := exposeThumbKey{source: source, w: w, h: h, levels: levels}
	now := time.Now()
	if s.now != nil {
		now = s.now()
	}
	s.exposeThumbMu.Lock()
	if t, ok := s.exposeThumbs[key]; ok {
		t.used = now
		s.exposeThumbs[key] = t
		s.exposeThumbMu.Unlock()
		return t.img
	}
	s.exposeThumbMu.Unlock()
	thumb := render.NewCanvas(w, h, levels)
	if srcPal, ok := image.Image(src).(*image.Paletted); ok && len(srcPal.Palette) == len(thumb.Palette) {
		scalePaletted(thumb, thumb.Rect, srcPal)
	} else {
		xdraw.ApproxBiLinear.Scale(thumb, thumb.Rect, src, src.Bounds(), xdraw.Src, nil)
	}
	s.exposeThumbMu.Lock()
	if s.exposeThumbs == nil {
		s.exposeThumbs = map[exposeThumbKey]exposeThumb{}
	}
	if len(s.exposeThumbs) >= maxExposeThumbs {
		oldestKey, oldest := exposeThumbKey{}, time.Time{}
		for k, t := range s.exposeThumbs {
			if oldest.IsZero() || t.used.Before(oldest) {
				oldestKey, oldest = k, t.used
			}
		}
		delete(s.exposeThumbs, oldestKey)
	}
	s.exposeThumbs[key] = exposeThumb{img: thumb, used: now}
	s.exposeThumbMu.Unlock()
	return thumb
}

// exposeTitleRect returns the title strip of a tile and the gap above it.
func exposeTitleRect(p Profile, r image.Rectangle) (image.Rectangle, int) {
	titleH := exposeTitleHeight(p)
	titleGap := exposeTitleGap(p)
	if titleH+titleGap >= r.Dy() {
		titleH = max(r.Dy()/3, 1)
		titleGap = 0
	} else if titleH > r.Dy()/2 {
		titleH = max(r.Dy()/2, 1)
	}
	return image.Rect(r.Min.X, r.Max.Y-titleH, r.Max.X, r.Max.Y), titleGap
}

// drawExposeTile draws one tile: a framed preview and its title below. The
// selected title strip is inverted. There is no frame around the whole tile.
func (s *Server) drawExposeTile(dst *image.Paletted, r image.Rectangle, title string, preview exposePreview, selected bool, p Profile) {
	if r.Dx() < 2 || r.Dy() < 2 {
		return
	}
	titleRect, titleGap := exposeTitleRect(p, r)
	previewArea := image.Rect(r.Min.X, r.Min.Y, r.Max.X, max(titleRect.Min.Y-titleGap, r.Min.Y))
	if preview.img != nil && !previewArea.Empty() {
		pr := fitExposeRect(previewArea, preview.img.Bounds())
		if !pr.Empty() {
			draw := preview.img
			if pal, ok := preview.img.(*image.Paletted); ok {
				if thumb := s.exposeThumbnail(preview.source, pr.Dx(), pr.Dy(), p.Levels, pal); thumb != nil {
					blitPaletted(dst, pr, thumb)
					draw = nil
				}
			}
			if draw != nil {
				drawExposePreview(dst, pr, draw)
			}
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

// blitPaletted copies a thumbnail of the same palette and size into dst at pr.
func blitPaletted(dst *image.Paletted, pr image.Rectangle, src *image.Paletted) {
	db := dst.Bounds()
	for y := 0; y < pr.Dy(); y++ {
		dy := pr.Min.Y + y
		if dy < db.Min.Y || dy >= db.Max.Y {
			continue
		}
		drow := dst.Pix[(dy-db.Min.Y)*dst.Stride:]
		srow := src.Pix[y*src.Stride:]
		copy(drow[pr.Min.X-db.Min.X:pr.Min.X-db.Min.X+src.Stride], srow[:min(src.Stride, pr.Dx())])
	}
}

// drawExposePreview scales a preview into the target rectangle. Rendered
// pages are grayscale paletted images with the same palette as the overlay, so
// box-averaging their palette indexes is fast and keeps thin text readable.
// Other images fall back to the general scaler.
func drawExposePreview(dst *image.Paletted, pr image.Rectangle, preview image.Image) {
	if src, ok := preview.(*image.Paletted); ok && len(src.Palette) == len(dst.Palette) && len(src.Palette) > 1 {
		scalePaletted(dst, pr, src)
		return
	}
	xdraw.ApproxBiLinear.Scale(dst, pr, preview, preview.Bounds(), xdraw.Src, nil)
}

// scalePaletted box-averages the palette index of every destination pixel over
// its source area. One tile of an E1003 page reads 2.6 MP once; ApproxBiLinear
// with its color conversions cost about 60 ms per tile, while the byte loop
// stays near the memory bandwidth (ADR 0226).
func scalePaletted(dst *image.Paletted, dr image.Rectangle, src *image.Paletted) {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dw, dh := dr.Dx(), dr.Dy()
	if sw < 1 || sh < 1 || dw < 1 || dh < 1 || dr.Empty() {
		return
	}
	db := dst.Bounds()
	levels := len(dst.Palette) - 1
	for y := 0; y < dh; y++ {
		sy0 := sb.Min.Y + y*sh/dh
		sy1 := sb.Min.Y + (y+1)*sh/dh
		if sy1 <= sy0 {
			sy1 = min(sy0+1, sb.Max.Y)
		}
		dy := dr.Min.Y + y
		if dy < db.Min.Y || dy >= db.Max.Y {
			continue
		}
		drow := dst.Pix[(dy-db.Min.Y)*dst.Stride:]
		for x := 0; x < dw; x++ {
			dx := dr.Min.X + x
			if dx < db.Min.X || dx >= db.Max.X {
				continue
			}
			sx0 := sb.Min.X + x*sw/dw
			sx1 := sb.Min.X + (x+1)*sw/dw
			if sx1 <= sx0 {
				sx1 = min(sx0+1, sb.Max.X)
			}
			sum, count := 0, 0
			for sy := sy0; sy < sy1; sy++ {
				row := src.Pix[(sy-sb.Min.Y)*src.Stride:]
				for sx := sx0; sx < sx1; sx++ {
					sum += int(row[sx-sb.Min.X])
					count++
				}
			}
			idx := 0
			if count > 0 {
				idx = (sum + count/2) / count
			}
			if idx > levels {
				idx = levels
			}
			drow[dx-db.Min.X] = uint8(idx)
		}
	}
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
