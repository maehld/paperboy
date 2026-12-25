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

// radarLabelSize is the text size of the compass labels and the nearest
// aircraft label.
func radarLabelSize(s design.Scale) float64 { return max(s.Tiny, render.MinSize) }

// radarMargin reserves room around the outer ring for the compass labels.
func radarMargin(s design.Scale) float64 { return math.Ceil(radarLabelSize(s)) + 3 }

// drawRadar draws a north-up top view of the configured radius. The outer
// ring is the radius; equally spaced inner rings follow the ring count, and
// crosshair lines mark the cardinal directions. Aircraft family icons point
// along the track, and every aircraft carries its callsign or registration
// label. The nearest aircraft is black and bold.
func (f *flight) drawRadar(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	if err := w.Arg().Check(map[string]plugin.Arg{}); err != nil {
		return err
	}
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
	area := image.Rect(
		b.Min.X+(b.Dx()-side)/2,
		b.Min.Y+(b.Dy()-side)/2,
		b.Min.X+(b.Dx()-side)/2+side,
		b.Min.Y+(b.Dy()-side)/2+side,
	)
	cx := float64(area.Min.X) + float64(side)/2
	cy := float64(area.Min.Y) + float64(side)/2
	pen := design.NewPen(w.Layout.RulePx)
	outer := float64(side)/2 - radarMargin(s) - float64(pen.Rule)/2
	if outer <= 0 {
		return plugin.TooSmall(w)
	}
	muted := inkIndex(img, design.Muted(img))
	drawLine(img, int(math.Round(cx)), int(math.Round(cy-outer)), int(math.Round(cx)), int(math.Round(cy+outer)), pen.Hairline, muted)
	drawLine(img, int(math.Round(cx-outer)), int(math.Round(cy)), int(math.Round(cx+outer)), int(math.Round(cy)), pen.Hairline, muted)
	for _, share := range radarRingShares(f.rings) {
		drawRing(img, cx, cy, outer*share, pen.Hairline, muted)
	}
	drawRing(img, cx, cy, outer, pen.Rule, inkIndex(img, color.Black))
	drawCompassLabels(img, cx, cy, outer, radarLabelSize(s))

	g := design.NewGraphic(area, design.Canvas{Width: 400, Height: 400})
	otherLen := max(g.Px(20), 6.0)
	nearestLen := max(g.Px(28), 8.0)
	for i, a := range cur {
		frac := a.DistKm / f.radius
		if f.radius <= 0 {
			frac = 0
		}
		px, py := radarPoint(cx, cy, outer, a.BearingDeg, frac)
		track := 0.0
		if a.HasTrack {
			track = a.TrackDeg
		}
		length := otherLen
		idx := muted
		if i == 0 {
			length = nearestLen
			idx = inkIndex(img, color.Black)
		}
		if contours := flightIcons[iconKey(a.Type, a.Category)]; len(contours) > 0 {
			drawFlightIcon(img, area, px, py, track, length, contours, idx)
		} else {
			fillAircraft(img, area, px, py, track, length, idx)
		}
	}
	drawAircraftLabels(img, b, cur, cx, cy, outer, f.radius, otherLen, nearestLen, s)
	return nil
}

// radarPoint maps a bearing and a distance share onto the circle. North is
// up and east is right; values outside the range stay on the outer ring.
func radarPoint(cx, cy, radius, bearingDeg, distanceShare float64) (float64, float64) {
	frac := min(max(distanceShare, 0), 1)
	rad := bearingDeg * math.Pi / 180
	return cx + math.Sin(rad)*radius*frac, cy - math.Cos(rad)*radius*frac
}

// drawAircraftLabels places the label of every aircraft next to its symbol
// and keeps it inside the cell. The nearest aircraft is bold black, the
// others use the muted ink.
func drawAircraftLabels(img *image.Paletted, b image.Rectangle, planes []aircraft, cx, cy, outer, radius, otherLen, nearestLen float64, s design.Scale) {
	if radius <= 0 {
		return
	}
	size := max(s.Tiny, render.MinSize)
	available := b.Dx() - 12
	if available < 1 {
		return
	}
	for i, a := range planes {
		length := otherLen
		bold, ink := false, design.Muted(img)
		if i == 0 {
			length, bold, ink = nearestLen, true, color.Black
		}
		frac := a.DistKm / radius
		px, py := radarPoint(cx, cy, outer, a.BearingDeg, frac)
		offset := max(int(math.Round(length*0.55))+3, 6)
		text := render.Ellipsize(a.label(), size, bold, available)
		width := render.Measure(text, size, bold)
		x := int(math.Round(px)) + offset
		if x+width > b.Max.X-2 {
			x = int(math.Round(px)) - offset - width
		}
		x = max(x, b.Min.X+2)
		if x+width > b.Max.X-2 {
			x = max(b.Max.X-2-width, b.Min.X+2)
		}
		baseline := int(math.Round(py)) - 5
		if baseline < b.Min.Y+int(math.Ceil(size)) {
			baseline = int(math.Round(py)) + int(math.Ceil(size)) + 4
		}
		baseline = min(baseline, b.Max.Y-2)
		render.TextAt(img, text, x, baseline, size, bold, ink, render.Left)
	}
}

// drawCompassLabels places N, E, S and W outside the outer ring.
func drawCompassLabels(img *image.Paletted, cx, cy, outer, size float64) {
	cxInt, cyInt := int(math.Round(cx)), int(math.Round(cy))
	top := int(math.Floor(cy-outer)) - 3
	bottom := int(math.Ceil(cy+outer)) + 2 + int(math.Round(size*0.72))
	middle := cyInt + int(math.Round(size*0.35))
	left := int(math.Floor(cx-outer)) - 3
	right := int(math.Ceil(cx+outer)) + 3
	render.TextAt(img, "N", cxInt, top, size, false, color.Black, render.Center)
	render.TextAt(img, "S", cxInt, bottom, size, false, color.Black, render.Center)
	render.TextAt(img, "W", left, middle, size, false, color.Black, render.Right)
	render.TextAt(img, "E", right, middle, size, false, color.Black, render.Left)
}

// drawLine draws a segment in the palette's tone.
func drawLine(img *image.Paletted, x0, y0, x1, y1, thickness int, idx uint8) {
	if thickness < 1 {
		thickness = 1
	}
	steps := max(absInt(x1-x0), absInt(y1-y0), 1)
	for i := 0; i <= steps; i++ {
		x := x0 + (x1-x0)*i/steps
		y := y0 + (y1-y0)*i/steps
		for dy := 0; dy < thickness; dy++ {
			for dx := 0; dx < thickness; dx++ {
				px, py := x+dx, y+dy
				if image.Pt(px, py).In(img.Rect) {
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
