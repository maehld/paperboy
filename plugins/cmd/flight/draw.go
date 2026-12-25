package main

import (
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/format"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// radarMinShare is the smallest radar diameter in body text: 4 × Body, 64 px
// at a body of 16 px.
const radarMinShare = 4.0

// radarRingShares returns the inner range rings as shares of the radius. The
// outer ring at 1 is drawn separately, so rings is the total ring count.
func radarRingShares(rings int) []float64 {
	if rings < 2 {
		return nil
	}
	out := make([]float64, 0, rings-1)
	for i := 1; i < rings; i++ {
		out = append(out, float64(i)/float64(rings))
	}
	return out
}

type point struct {
	x, y float64
}

// radarPlane is one aircraft resolved to radar pixels.
type radarPlane struct {
	a       aircraft
	px, py  float64
	length  float64
	bold    bool
	ink     color.Color
	index   uint8
	iconBox image.Rectangle
}

// lineSegment is a leader line in radar pixels.
type lineSegment struct {
	a, b point
}

// radarLabel is a placed aircraft label with its leader line.
type radarLabel struct {
	text     string
	box      image.Rectangle
	size     float64
	bold     bool
	ink      color.Color
	index    uint8
	from, to point
}

// drawOverhead lists the nearest aircraft with callsign or registration,
// type, altitude, distance, bearing, speed and climb or descent arrow.
func (f *flight) drawOverhead(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	if err := w.Arg().Check(overheadArgs); err != nil {
		return err
	}
	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	f.mu.Lock()
	cur := append([]aircraft(nil), f.cur...)
	f.mu.Unlock()
	s := design.NewScale(req.TextPx(w), b.Dy())
	if len(cur) == 0 {
		if !design.Notice(img, b, req.T("Keine Flugzeuge in der Nähe", "No aircraft nearby"), s) {
			return plugin.TooSmall(w)
		}
		return nil
	}
	n := w.Arg().Int("count", defaultOverhead)
	n = min(max(n, 1), maxOverhead)
	n = min(n, len(cur))
	lang := req.Lang()
	rows := make([]design.Row, 0, n)
	for _, a := range cur[:n] {
		meta := []string{
			format.Number(a.DistKm, 1, lang) + " km",
			format.Number(math.Mod(math.Round(a.BearingDeg), 360), 0, lang) + "°",
		}
		if a.HasSpeed {
			meta = append(meta, format.Number(a.SpeedKmh, 0, lang)+" km/h")
		}
		row := design.Row{
			Title:     a.label(),
			Detail:    a.typeLabel(),
			Meta:      strings.Join(meta, " · "),
			TitleBold: true,
		}
		if a.HasAltitude {
			row.Right = format.Number(math.Round(a.AltM), 0, lang) + " m"
		}
		if a.HasVertical {
			switch {
			case a.VerticalMps > 0.5:
				row.RightDetail = "↑"
			case a.VerticalMps < -0.5:
				row.RightDetail = "↓"
			default:
				row.RightDetail = "→"
			}
		}
		rows = append(rows, row)
	}
	if design.Rows(img, b, rows, s, design.RowOptions{
		Role:  req.RowPx(w),
		Rule:  w.Layout.RulePx,
		Limit: n,
		Mode:  design.RuleBetween,
		Fixed: true,
	}) == 0 {
		return plugin.TooSmall(w)
	}
	return nil
}

// radarLabelSize is the text size of the compass, ring and aircraft labels.
func radarLabelSize(s design.Scale) float64 { return max(s.Tiny, render.MinSize) }

// radarMargin reserves room around the outer ring for the compass labels.
func radarMargin(s design.Scale) float64 { return math.Ceil(radarLabelSize(s)) + 3 }

// radarTextAscent and radarTextDescent bound one line of label text around
// its baseline for placement and collision checks.
func radarTextAscent(size float64) int  { return int(math.Ceil(size * 0.78)) }
func radarTextDescent(size float64) int { return int(math.Ceil(size * 0.24)) }

func alignedTextBox(x, baseline, width int, size float64, align render.Align) image.Rectangle {
	switch align {
	case render.Center:
		x -= width / 2
	case render.Right:
		x -= width
	}
	return image.Rect(x, baseline-radarTextAscent(size), x+width, baseline+radarTextDescent(size))
}

// radarRangeValue formats a ring radius without its unit.
func radarRangeValue(km float64, lang string) string {
	decimals := 1
	if math.Abs(km-math.Round(km)) < 0.05 {
		decimals = 0
	}
	return format.Number(km, decimals, lang)
}

// radarRangeText formats a ring radius for the inline radar label.
func radarRangeText(km float64, lang string) string {
	return radarRangeValue(km, lang) + " km"
}

// radarScaleValues returns the ring distances from zero to the radius.
func radarScaleValues(radius float64, rings int) []float64 {
	if rings < 1 {
		return nil
	}
	out := make([]float64, 0, rings+1)
	for k := 0; k <= rings; k++ {
		out = append(out, radius*float64(k)/float64(rings))
	}
	return out
}

const radarLabelPad = 2

// drawRadar draws a north-up top view of the configured radius. The outer
// ring is the radius; equally spaced inner rings follow the ring count, and
// crosshair lines mark the cardinal directions. Every ring carries its range
// label. Aircraft family icons point along the track. Labels sit around each
// symbol with a leader line when space allows; labels that would overlap
// another label, symbol or ring label are left out. The nearest aircraft is
// black and bold.
func (f *flight) drawRadar(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	if err := w.Arg().Check(radarArgs); err != nil {
		return err
	}
	scaleMode := w.Arg().String("scale", "inline")
	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	s := design.NewScale(req.TextPx(w), b.Dy())
	side := min(b.Dx(), b.Dy())
	if float64(side) < s.Body*radarMinShare {
		return plugin.TooSmall(w)
	}
	f.mu.Lock()
	cur := append([]aircraft(nil), f.cur...)
	f.mu.Unlock()
	if len(cur) == 0 {
		if !design.Notice(img, b, req.T("Keine Flugzeuge in der Nähe", "No aircraft nearby"), s) {
			return plugin.TooSmall(w)
		}
		return nil
	}
	labelSize := radarLabelSize(s)
	scaleCol := 0
	if scaleMode == "left" || scaleMode == "right" {
		scaleCol = radarScaleColumnWidth(f.radius, f.rings, labelSize, req.Lang()) + 4
	}
	availW := b.Dx() - scaleCol
	side = min(availW, b.Dy())
	if float64(side) < s.Body*radarMinShare {
		return plugin.TooSmall(w)
	}
	left := b.Min.X
	if scaleMode == "left" {
		left += scaleCol
	}
	areaX := left + (availW-side)/2
	areaY := b.Min.Y + (b.Dy()-side)/2
	area := image.Rect(areaX, areaY, areaX+side, areaY+side)
	cx := float64(area.Min.X) + float64(side)/2
	cy := float64(area.Min.Y) + float64(side)/2
	pen := design.NewPen(w.Layout.RulePx)
	outer := float64(side)/2 - radarMargin(s) - float64(pen.Rule)/2
	if outer <= 0 {
		return plugin.TooSmall(w)
	}
	black := inkIndex(img, color.Black)
	muted := inkIndex(img, design.Muted(img))
	g := design.NewGraphic(area, design.Canvas{Width: 400, Height: 400})
	lineW, outerW := radarLineWidths(g, pen)
	drawLine(img, int(math.Round(cx)), int(math.Round(cy-outer)), int(math.Round(cx)), int(math.Round(cy+outer)), lineW, muted)
	drawLine(img, int(math.Round(cx-outer)), int(math.Round(cy)), int(math.Round(cx+outer)), int(math.Round(cy)), lineW, muted)
	for _, share := range radarRingShares(f.rings) {
		drawRing(img, cx, cy, outer*share, lineW, muted)
	}
	drawRing(img, cx, cy, outer, outerW, black)
	otherLen := max(g.Px(20), 6.0)
	nearestLen := max(g.Px(28), 8.0)
	occupied := make([]image.Rectangle, 0, len(cur)*2+8)
	planes := make([]radarPlane, len(cur))
	for i, a := range cur {
		frac := a.DistKm / f.radius
		if f.radius <= 0 {
			frac = 0
		}
		px, py := radarPoint(cx, cy, outer, a.BearingDeg, frac)
		length := otherLen
		bold, ink, idx := false, design.Muted(img), muted
		if i == 0 {
			length, bold, ink, idx = nearestLen, true, color.Black, black
		}
		radius := length*0.55 + 1
		iconBox := image.Rect(
			int(math.Round(px-radius)), int(math.Round(py-radius)),
			int(math.Round(px+radius)), int(math.Round(py+radius)),
		)
		planes[i] = radarPlane{a: a, px: px, py: py, length: length, bold: bold, ink: ink, index: idx, iconBox: iconBox}
		occupied = append(occupied, iconBox)
	}
	occupied = append(occupied, drawCompassLabels(img, cx, cy, outer, labelSize)...)
	if scaleMode == "inline" {
		occupied = append(occupied, drawRingLabels(img, b, cx, cy, outer, f.radius, f.rings, labelSize, req.Lang(), design.Muted(img), occupied)...)
	} else {
		for _, box := range drawEdgeScale(img, b, cx, cy, outer, f.radius, f.rings, labelSize, req.Lang(), scaleMode, design.Muted(img)) {
			occupied = append(occupied, box.Inset(-radarLabelPad))
		}
	}
	dotRadius := max(g.Px(6)/2, 1.8)
	occupied = append(occupied, drawLocations(img, area, b, cx, cy, outer, f.radius, f.locations, labelSize, dotRadius, design.Muted(img), muted, occupied)...)
	for _, p := range planes {
		track := 0.0
		if p.a.HasTrack {
			track = p.a.TrackDeg
		}
		if contours := flightIcons[iconKey(p.a.Type, p.a.Category)]; len(contours) > 0 {
			drawFlightIcon(img, area, p.px, p.py, track, p.length, contours, p.index)
		} else {
			fillAircraft(img, area, p.px, p.py, track, p.length, p.index)
		}
	}
	for _, l := range placeAircraftLabels(b, cx, cy, outer, planes, labelSize, occupied) {
		drawAircraftLabel(img, l, lineW)
	}
	return nil
}

// radarLineWidths scales the radar strokes with the graphic cell, so they
// stay visible on large panels such as the E1003. The outer ring is thicker.
func radarLineWidths(g design.Graphic, pen design.Pen) (line, outer int) {
	return max(pen.Rule, g.Border(1)), max(pen.Rule, g.Border(1.5))
}

// radarPoint maps a bearing and a distance share onto the circle. North is
// up and east is right; values outside the range stay on the outer ring.
func radarPoint(cx, cy, radius, bearingDeg, distanceShare float64) (float64, float64) {
	frac := min(max(distanceShare, 0), 1)
	rad := bearingDeg * math.Pi / 180
	return cx + math.Sin(rad)*radius*frac, cy - math.Cos(rad)*radius*frac
}

// radarRingLabelAngles tries diagonals first so the range labels stay clear
// of the crosshair lines.
var radarRingLabelAngles = []float64{45, 135, 225, 315, 30, 60, 120, 150, 210, 240, 300, 330}

// ringLabelPlacement is one range label with its chosen box.
type ringLabelPlacement struct {
	text string
	box  image.Rectangle
}

// placeRingLabelsAtAngle tries all rings along one radial angle. It returns
// false when a label leaves the cell or overlaps an occupied area.
func placeRingLabelsAtAngle(b image.Rectangle, cx, cy, outer, radius float64, rings int, angle, size float64, lang string, occupied []image.Rectangle) ([]ringLabelPlacement, bool) {
	inner := b.Inset(1)
	if inner.Empty() {
		return nil, false
	}
	height := radarTextAscent(size) + radarTextDescent(size)
	occ := append([]image.Rectangle(nil), occupied...)
	placements := make([]ringLabelPlacement, 0, rings)
	for i := rings; i >= 1; i-- {
		share := float64(i) / float64(rings)
		text := radarRangeText(radius*share, lang)
		width := render.Measure(text, size, false)
		if width <= 0 {
			return nil, false
		}
		px, py := radarPoint(cx, cy, outer*share, angle, 1)
		x0 := int(math.Round(px - float64(width)/2))
		y0 := int(math.Round(py - float64(height)/2))
		box := image.Rect(x0, y0, x0+width, y0+height)
		if !box.In(inner) {
			return nil, false
		}
		padded := box.Inset(-2)
		if overlapsAny(padded, occ) {
			return nil, false
		}
		occ = append(occ, padded)
		placements = append(placements, ringLabelPlacement{text: text, box: box})
	}
	return placements, true
}

// drawRingLabels labels all rings from the outer ring inward. It first tries
// one shared radial angle, then falls back to an angle per ring.
func drawRingLabels(img *image.Paletted, b image.Rectangle, cx, cy, outer, radius float64, rings int, size float64, lang string, ink color.Color, occupied []image.Rectangle) []image.Rectangle {
	if rings < 1 || radius <= 0 {
		return nil
	}
	ascent := radarTextAscent(size)
	height := ascent + radarTextDescent(size)
	for _, angle := range radarRingLabelAngles {
		placements, ok := placeRingLabelsAtAngle(b, cx, cy, outer, radius, rings, angle, size, lang, occupied)
		if !ok {
			continue
		}
		drawn := make([]image.Rectangle, 0, len(placements))
		for _, p := range placements {
			clearRect(img, p.box.Inset(-radarLabelPad))
			render.TextAt(img, p.text, p.box.Min.X, p.box.Min.Y+ascent, size, false, ink, render.Left)
			drawn = append(drawn, p.box)
		}
		return drawn
	}
	inner := b.Inset(1)
	if inner.Empty() {
		return nil
	}
	occ := append([]image.Rectangle(nil), occupied...)
	var drawn []image.Rectangle
	for i := rings; i >= 1; i-- {
		share := float64(i) / float64(rings)
		text := radarRangeText(radius*share, lang)
		width := render.Measure(text, size, false)
		if width <= 0 {
			continue
		}
		for _, angle := range radarRingLabelAngles {
			px, py := radarPoint(cx, cy, outer*share, angle, 1)
			x0 := int(math.Round(px - float64(width)/2))
			y0 := int(math.Round(py - float64(height)/2))
			box := image.Rect(x0, y0, x0+width, y0+height)
			if !box.In(inner) {
				continue
			}
			padded := box.Inset(-2)
			if overlapsAny(padded, occ) {
				continue
			}
			clearRect(img, box.Inset(-radarLabelPad))
			render.TextAt(img, text, box.Min.X, box.Min.Y+ascent, size, false, ink, render.Left)
			drawn = append(drawn, box)
			occ = append(occ, padded)
			break
		}
	}
	return drawn
}

// radarScaleColumnWidth returns the widest edge scale label.
func radarScaleColumnWidth(radius float64, rings int, size float64, lang string) int {
	width := 0
	for _, km := range radarScaleValues(radius, rings) {
		width = max(width, render.Measure(radarRangeValue(km, lang), size, false))
	}
	return width
}

// drawEdgeScale draws a vertical range scale along the left or right edge of
// the cell. It shows the ring distances from the top value down through zero
// to the bottom value again.
func drawEdgeScale(img *image.Paletted, b image.Rectangle, cx, cy, outer, radius float64, rings int, size float64, lang, side string, ink color.Color) []image.Rectangle {
	if rings < 1 || radius <= 0 || (side != "left" && side != "right") {
		return nil
	}
	ascent := radarTextAscent(size)
	height := ascent + radarTextDescent(size)
	type mark struct{ y, km float64 }
	marks := make([]mark, 0, rings*2+1)
	marks = append(marks, mark{cy, 0})
	for k := rings; k >= 1; k-- {
		share := float64(k) / float64(rings)
		km := radius * share
		marks = append(marks, mark{cy - outer*share, km}, mark{cy + outer*share, km})
	}
	var placed, boxes []image.Rectangle
	for _, m := range marks {
		text := radarRangeValue(m.km, lang)
		width := render.Measure(text, size, false)
		if width <= 0 {
			continue
		}
		x0 := b.Min.X
		if side == "right" {
			x0 = b.Max.X - width
		}
		y0 := int(math.Round(m.y - float64(height)/2))
		box := image.Rect(x0, y0, x0+width, y0+height)
		if !box.In(b) {
			continue
		}
		padded := box.Inset(-1)
		if overlapsAny(padded, placed) {
			continue
		}
		render.TextAt(img, text, box.Min.X, box.Min.Y+ascent, size, false, ink, render.Left)
		placed = append(placed, padded)
		boxes = append(boxes, box)
	}
	return boxes
}

// fillDisk fills a circle inside clip with palette tone idx.
func fillDisk(img *image.Paletted, clip image.Rectangle, cx, cy, radius float64, idx uint8) {
	if radius <= 0 {
		return
	}
	clip = clip.Intersect(img.Rect)
	if clip.Empty() {
		return
	}
	x0 := max(int(math.Floor(cx-radius)), clip.Min.X)
	x1 := min(int(math.Ceil(cx+radius)), clip.Max.X-1)
	y0 := max(int(math.Floor(cy-radius)), clip.Min.Y)
	y1 := min(int(math.Ceil(cy+radius)), clip.Max.Y-1)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			dx := float64(x) + 0.5 - cx
			dy := float64(y) + 0.5 - cy
			if dx*dx+dy*dy <= radius*radius {
				img.SetColorIndex(x, y, idx)
			}
		}
	}
}

// drawLocations marks configured places inside the radius with a dot and a
// label. It returns the obstacle boxes it added for the aircraft labels.
func drawLocations(img *image.Paletted, clip, b image.Rectangle, cx, cy, outer, radius float64, places []place, size, dotR float64, ink color.Color, inkIdx uint8, occupied []image.Rectangle) []image.Rectangle {
	if len(places) == 0 || radius <= 0 {
		return nil
	}
	type item struct {
		p      place
		px, py float64
	}
	occ := append([]image.Rectangle(nil), occupied...)
	var added []image.Rectangle
	items := make([]item, 0, len(places))
	for _, p := range places {
		frac := p.DistKm / radius
		px, py := radarPoint(cx, cy, outer, p.BearingDeg, frac)
		dotBox := image.Rect(
			int(math.Floor(px-dotR-1)), int(math.Floor(py-dotR-1)),
			int(math.Ceil(px+dotR+1)), int(math.Ceil(py+dotR+1)),
		)
		occ = append(occ, dotBox)
		added = append(added, dotBox)
		fillDisk(img, clip, px, py, dotR, inkIdx)
		items = append(items, item{p: p, px: px, py: py})
	}
	ascent := radarTextAscent(size)
	height := ascent + radarTextDescent(size)
	inner := b.Inset(1)
	available := b.Dx() - 12
	if inner.Empty() || available < 1 {
		return added
	}
	for _, it := range items {
		frame := inner.Intersect(planeSectorRect(b, it.px, it.py, cx, cy, 1))
		if frame.Empty() {
			continue
		}
		text := render.Ellipsize(it.p.Label, size, false, available)
		width := render.Measure(text, size, false)
		if width <= 0 {
			continue
		}
		placed := false
		for k := 0; k < 16 && !placed; k++ {
			rad := float64(k) * 22.5 * math.Pi / 180
			dx, dy := math.Cos(rad), math.Sin(rad)
			extent := math.Abs(dx)*float64(width)/2 + math.Abs(dy)*float64(height)/2
			dist := dotR + radarLabelPad + 2 + extent
			boxX := it.px + dx*dist
			boxY := it.py + dy*dist
			x0 := int(math.Round(boxX - float64(width)/2))
			y0 := int(math.Round(boxY - float64(height)/2))
			box := image.Rect(x0, y0, x0+width, y0+height)
			padded := box.Inset(-radarLabelPad)
			if !box.In(frame) || overlapsAny(padded, occ) {
				continue
			}
			clearRect(img, padded)
			render.TextAt(img, text, box.Min.X, box.Min.Y+ascent, size, false, ink, render.Left)
			occ = append(occ, padded)
			added = append(added, padded)
			placed = true
		}
	}
	return added
}

// placeAircraftLabels finds a free spot around each aircraft, farthest first,
// and returns the labels with their leader lines. Labels that find no free
// spot are skipped.
func placeAircraftLabels(b image.Rectangle, cx, cy, outer float64, planes []radarPlane, size float64, occupied []image.Rectangle) []radarLabel {
	inner := b.Inset(1)
	available := b.Dx() - 12
	if inner.Empty() || available < 1 {
		return nil
	}
	ascent := radarTextAscent(size)
	height := ascent + radarTextDescent(size)
	gaps := []float64{2.5 * size, 1.5 * size, 0.5 * size}
	occ := append([]image.Rectangle(nil), occupied...)
	var segments []lineSegment
	labels := make([]radarLabel, 0, len(planes))
	for _, p := range planes {
		frame := inner.Intersect(planeSectorRect(b, p.px, p.py, cx, cy, 1))
		if frame.Empty() {
			continue
		}
		text := render.Ellipsize(p.a.label(), size, p.bold, available)
		width := render.Measure(text, size, p.bold)
		if width <= 0 {
			continue
		}
		planeR := p.length * 0.55
		placed := false
		// Prefer a slot outside the radar circle, where the square cell has
		// room in its corners, then fall back to slots beside the symbol.
		for _, outsideOnly := range []bool{true, false} {
			for _, gap := range gaps {
				if placed {
					break
				}
				for k := 0; k < 16; k++ {
					rad := float64(k) * 22.5 * math.Pi / 180
					dx, dy := math.Cos(rad), math.Sin(rad)
					extent := math.Abs(dx)*float64(width)/2 + math.Abs(dy)*float64(height)/2
					dist := planeR + gap + extent
					boxX := p.px + dx*dist
					boxY := p.py + dy*dist
					x0 := int(math.Round(boxX - float64(width)/2))
					y0 := int(math.Round(boxY - float64(height)/2))
					box := image.Rect(x0, y0, x0+width, y0+height)
					if !box.In(frame) || overlapsAny(box.Inset(-2), occ) || boxCrossesLines(box.Inset(-2), segments) {
						continue
					}
					if outsideOnly && !rectOutsideCircle(box, cx, cy, outer) {
						continue
					}
					end := point{
						x: clampFloat(p.px, float64(box.Min.X), float64(box.Max.X)),
						y: clampFloat(p.py, float64(box.Min.Y), float64(box.Max.Y)),
					}
					vx, vy := end.x-p.px, end.y-p.py
					distToBox := math.Hypot(vx, vy)
					if distToBox <= planeR {
						continue
					}
					from := point{p.px + vx*planeR/distToBox, p.py + vy*planeR/distToBox}
					if segmentsCross(from, end, segments) || segmentHitsRects(from, end, occ, p.iconBox) {
						continue
					}
					labels = append(labels, radarLabel{
						text: text, box: box, size: size, bold: p.bold, ink: p.ink, index: p.index,
						from: from, to: end,
					})
					occ = append(occ, box.Inset(-2))
					segments = append(segments, lineSegment{a: from, b: end})
					placed = true
					break
				}
			}
		}
	}
	return labels
}

// drawAircraftLabel draws the leader line, clears the label area and writes
// the text. The nearest label is bold black, the others use the muted ink.
func drawAircraftLabel(img *image.Paletted, l radarLabel, lineW int) {
	drawLine(img, int(math.Round(l.from.x)), int(math.Round(l.from.y)), int(math.Round(l.to.x)), int(math.Round(l.to.y)), lineW, l.index)
	clearRect(img, l.box)
	render.TextAt(img, l.text, l.box.Min.X, l.box.Min.Y+radarTextAscent(l.size), l.size, l.bold, l.ink, render.Left)
}

// drawCompassLabels places N, E, S and W outside the outer ring and returns
// their boxes.
func drawCompassLabels(img *image.Paletted, cx, cy, outer, size float64) []image.Rectangle {
	cxInt, cyInt := int(math.Round(cx)), int(math.Round(cy))
	top := int(math.Floor(cy-outer)) - 3
	bottom := int(math.Ceil(cy+outer)) + 2 + int(math.Round(size*0.72))
	middle := cyInt + int(math.Round(size*0.35))
	left := int(math.Floor(cx-outer)) - 3
	right := int(math.Ceil(cx+outer)) + 3
	labels := []struct {
		text     string
		x        int
		baseline int
		align    render.Align
	}{
		{"N", cxInt, top, render.Center},
		{"S", cxInt, bottom, render.Center},
		{"W", left, middle, render.Right},
		{"E", right, middle, render.Left},
	}
	rects := make([]image.Rectangle, 0, len(labels))
	for _, l := range labels {
		render.TextAt(img, l.text, l.x, l.baseline, size, false, color.Black, l.align)
		w := render.Measure(l.text, size, false)
		rects = append(rects, alignedTextBox(l.x, l.baseline, w, size, l.align))
	}
	return rects
}

// planeSectorRect returns the quadrant around the radar centre that belongs
// to an aircraft. A coordinate on the axis stays free.
func planeSectorRect(base image.Rectangle, px, py, cx, cy float64, gap int) image.Rectangle {
	r := base
	const tol = 0.5
	if px >= cx+tol {
		r.Min.X = max(r.Min.X, int(math.Ceil(cx))+gap)
	} else if px <= cx-tol {
		r.Max.X = min(r.Max.X, int(math.Floor(cx))-gap)
	}
	if py >= cy+tol {
		r.Min.Y = max(r.Min.Y, int(math.Ceil(cy))+gap)
	} else if py <= cy-tol {
		r.Max.Y = min(r.Max.Y, int(math.Floor(cy))-gap)
	}
	return r
}

func segmentsCross(a, b point, lines []lineSegment) bool {
	for _, l := range lines {
		if segmentsIntersect(a, b, l.a, l.b) {
			return true
		}
	}
	return false
}

func segmentHitsRects(a, b point, rects []image.Rectangle, skip image.Rectangle) bool {
	for _, r := range rects {
		if r == skip {
			continue
		}
		if segmentIntersectsRect(a, b, r) {
			return true
		}
	}
	return false
}

const segmentEps = 1e-9

func cross(a, b, c point) float64 {
	return (b.x-a.x)*(c.y-a.y) - (b.y-a.y)*(c.x-a.x)
}

func between(a, b, p point) bool {
	return p.x >= min(a.x, b.x)-segmentEps && p.x <= max(a.x, b.x)+segmentEps &&
		p.y >= min(a.y, b.y)-segmentEps && p.y <= max(a.y, b.y)+segmentEps
}

func segmentsIntersect(a, b, c, d point) bool {
	d1, d2 := cross(a, b, c), cross(a, b, d)
	d3, d4 := cross(c, d, a), cross(c, d, b)
	if ((d1 > segmentEps && d2 < -segmentEps) || (d1 < -segmentEps && d2 > segmentEps)) &&
		((d3 > segmentEps && d4 < -segmentEps) || (d3 < -segmentEps && d4 > segmentEps)) {
		return true
	}
	return (math.Abs(d1) <= segmentEps && between(a, b, c)) ||
		(math.Abs(d2) <= segmentEps && between(a, b, d)) ||
		(math.Abs(d3) <= segmentEps && between(c, d, a)) ||
		(math.Abs(d4) <= segmentEps && between(c, d, b))
}

func pointInRect(p point, r image.Rectangle) bool {
	return p.x >= float64(r.Min.X) && p.x <= float64(r.Max.X) &&
		p.y >= float64(r.Min.Y) && p.y <= float64(r.Max.Y)
}

func segmentIntersectsRect(a, b point, r image.Rectangle) bool {
	if pointInRect(a, r) || pointInRect(b, r) {
		return true
	}
	x0, y0 := float64(r.Min.X), float64(r.Min.Y)
	x1, y1 := float64(r.Max.X), float64(r.Max.Y)
	corners := [4]point{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
	for i := 0; i < 4; i++ {
		if segmentsIntersect(a, b, corners[i], corners[(i+1)%4]) {
			return true
		}
	}
	return false
}

// rectOutsideCircle reports whether a rectangle lies completely outside the
// radar circle.
func rectOutsideCircle(r image.Rectangle, cx, cy, outer float64) bool {
	x := clampFloat(cx, float64(r.Min.X), float64(r.Max.X))
	y := clampFloat(cy, float64(r.Min.Y), float64(r.Max.Y))
	return math.Hypot(x-cx, y-cy) >= outer+1
}

func boxCrossesLines(r image.Rectangle, lines []lineSegment) bool {
	for _, l := range lines {
		if segmentIntersectsRect(l.a, l.b, r) {
			return true
		}
	}
	return false
}

func overlapsAny(r image.Rectangle, rects []image.Rectangle) bool {
	for _, o := range rects {
		if r.Overlaps(o) {
			return true
		}
	}
	return false
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// clearRect fills a rectangle with the canvas background before text is
// drawn over the radar lines.
func clearRect(img *image.Paletted, r image.Rectangle) {
	r = r.Intersect(img.Rect)
	bg := inkIndex(img, color.White)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetColorIndex(x, y, bg)
		}
	}
}

// drawLine draws a segment in the palette's tone.
func drawLine(img *image.Paletted, x0, y0, x1, y1, thickness int, idx uint8) {
	drawLineIn(img, img.Rect, x0, y0, x1, y1, thickness, idx)
}

// drawLineIn draws a segment clipped to clip.
func drawLineIn(img *image.Paletted, clip image.Rectangle, x0, y0, x1, y1, thickness int, idx uint8) {
	if thickness < 1 {
		thickness = 1
	}
	clip = clip.Intersect(img.Rect)
	if clip.Empty() {
		return
	}
	steps := max(absInt(x1-x0), absInt(y1-y0), 1)
	for i := 0; i <= steps; i++ {
		x := x0 + (x1-x0)*i/steps
		y := y0 + (y1-y0)*i/steps
		for dy := 0; dy < thickness; dy++ {
			for dx := 0; dx < thickness; dx++ {
				px, py := x+dx, y+dy
				if image.Pt(px, py).In(clip) {
					img.SetColorIndex(px, py, idx)
				}
			}
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// drawRing draws a non-antialiased circle in the palette's tone.
func drawRing(img *image.Paletted, cx, cy, radius float64, thickness int, idx uint8) {
	if radius <= 0 || thickness < 1 {
		return
	}
	half := float64(thickness) / 2
	if thickness == 1 {
		half = 0.7
	}
	x0 := max(int(math.Floor(cx-radius-half)), img.Rect.Min.X)
	x1 := min(int(math.Ceil(cx+radius+half)), img.Rect.Max.X-1)
	y0 := max(int(math.Floor(cy-radius-half)), img.Rect.Min.Y)
	y1 := min(int(math.Ceil(cy+radius+half)), img.Rect.Max.Y-1)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			dx := float64(x) + 0.5 - cx
			dy := float64(y) + 0.5 - cy
			if math.Abs(math.Hypot(dx, dy)-radius) <= half {
				img.SetColorIndex(x, y, idx)
			}
		}
	}
}

// drawFlightIcon draws a family icon at x, y that points along trackDeg. The
// contours are flat int16 pairs in thousandths of half the icon's largest
// dimension, so length is the icon's largest extent in pixels.
func drawFlightIcon(img *image.Paletted, clip image.Rectangle, x, y, trackDeg, length float64, contours []iconContour, idx uint8) {
	rad := trackDeg * math.Pi / 180
	fx, fy := math.Sin(rad), -math.Cos(rad)
	rx, ry := -fy, fx
	scale := length / 2000
	var minX, minY, maxX, maxY float64
	set := false
	polys := make([][]point, 0, len(contours))
	for _, c := range contours {
		if len(c) < 6 {
			continue
		}
		pts := make([]point, 0, len(c)/2)
		for i := 0; i+1 < len(c); i += 2 {
			u := float64(c[i]) * scale
			v := float64(c[i+1]) * scale
			px := x + fx*u + rx*v
			py := y + fy*u + ry*v
			pts = append(pts, point{px, py})
			if !set {
				minX, maxX, minY, maxY, set = px, px, py, py, true
			} else {
				minX, maxX = min(minX, px), max(maxX, px)
				minY, maxY = min(minY, py), max(maxY, py)
			}
		}
		if len(pts) >= 3 {
			polys = append(polys, pts)
		}
	}
	if !set || len(polys) == 0 {
		return
	}
	clip = clip.Intersect(img.Rect)
	if clip.Empty() {
		return
	}
	x0 := max(int(math.Floor(minX)), clip.Min.X)
	x1 := min(int(math.Ceil(maxX)), clip.Max.X-1)
	y0 := max(int(math.Floor(minY)), clip.Min.Y)
	y1 := min(int(math.Ceil(maxY)), clip.Max.Y-1)
	for py := y0; py <= y1; py++ {
		for px := x0; px <= x1; px++ {
			if pointInContours(float64(px)+0.5, float64(py)+0.5, polys) {
				img.SetColorIndex(px, py, idx)
			}
		}
	}
}

func pointInContours(x, y float64, polys [][]point) bool {
	inside := false
	for _, pts := range polys {
		if pointInPolygon(x, y, pts) {
			inside = !inside
		}
	}
	return inside
}

// fillAircraft draws a top-view airplane silhouette at x, y that points along
// trackDeg, clipped to the radar square so it never enters the padding.
func fillAircraft(img *image.Paletted, clip image.Rectangle, x, y, trackDeg, length float64, idx uint8) {
	rad := trackDeg * math.Pi / 180
	fx, fy := math.Sin(rad), -math.Cos(rad)
	rx, ry := -fy, fx
	at := func(u, v float64) point {
		return point{x + (fx*u+rx*v)*length, y + (fy*u+ry*v)*length}
	}
	// Fuselage from nose to tail.
	fillPolygon(img, clip, []point{
		at(0.5, 0), at(0.32, 0.06), at(-0.32, 0.045),
		at(-0.5, 0), at(-0.32, -0.045), at(0.32, -0.06),
	}, idx)
	for _, side := range []float64{1, -1} {
		// Swept main wings.
		fillPolygon(img, clip, []point{
			at(0.08, side*0.04), at(-0.10, side*0.55),
			at(-0.22, side*0.55), at(-0.18, side*0.04),
		}, idx)
		// Tailplane.
		fillPolygon(img, clip, []point{
			at(-0.28, side*0.03), at(-0.38, side*0.22),
			at(-0.46, side*0.22), at(-0.46, side*0.03),
		}, idx)
	}
}

// fillPolygon fills a simple polygon with the even-odd rule.
func fillPolygon(img *image.Paletted, clip image.Rectangle, pts []point, idx uint8) {
	if len(pts) < 3 {
		return
	}
	clip = clip.Intersect(img.Rect)
	if clip.Empty() {
		return
	}
	minX, maxX := pts[0].x, pts[0].x
	minY, maxY := pts[0].y, pts[0].y
	for _, p := range pts[1:] {
		minX, maxX = min(minX, p.x), max(maxX, p.x)
		minY, maxY = min(minY, p.y), max(maxY, p.y)
	}
	x0 := max(int(math.Floor(minX)), clip.Min.X)
	x1 := min(int(math.Ceil(maxX)), clip.Max.X-1)
	y0 := max(int(math.Floor(minY)), clip.Min.Y)
	y1 := min(int(math.Ceil(maxY)), clip.Max.Y-1)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if pointInPolygon(float64(x)+0.5, float64(y)+0.5, pts) {
				img.SetColorIndex(x, y, idx)
			}
		}
	}
}

func pointInPolygon(x, y float64, pts []point) bool {
	inside := false
	for i, j := 0, len(pts)-1; i < len(pts); j, i = i, i+1 {
		xi, yi := pts[i].x, pts[i].y
		xj, yj := pts[j].x, pts[j].y
		if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi)+xi {
			inside = !inside
		}
	}
	return inside
}

func inkIndex(img *image.Paletted, c color.Color) uint8 {
	idx := img.Palette.Index(c)
	if idx < 0 || idx >= len(img.Palette) {
		idx = 0
	}
	return uint8(idx)
}
