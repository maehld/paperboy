package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// sunDayMinutes is the length of the local day that the sun curve maps onto the
// width of the cell.
const sunDayMinutes = 24 * 60

// sun draws the altitude of the sun for the whole local day. The x axis runs
// from 00:00 to 24:00, the horizon sits below the middle. The day area between
// the curve and the horizon is filled, the night area below it. A header
// carries the local times with their glyphs, the day length and a marker for
// now.
func (w *weather) sun(wr plugin.WidgetRequest, img *image.Paletted) error {
	b := img.Rect.Inset(wr.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(wr)
	}
	body := w.req.TextPx(wr)
	scale := design.NewScale(body, b.Dy())
	rise, set, ok := w.sunTimes()
	if !ok || !set.After(rise) {
		// A polar day or night has no window to draw.
		note := w.t("Polarnacht", "Polar night")
		if w.cur.Current.IsDay {
			note = w.t("Polartag", "Midnight sun")
		}
		return w.centredLine(img, b, note, scale)
	}

	riseMin, setMin := sunMinute(rise), sunMinute(set)
	label := w.daylightText(set.Sub(rise))
	now := w.req.Now.In(w.loc)
	inDay := !now.Before(rise) && !now.After(set)
	if !inDay {
		label = w.t("Nacht", "Night")
	}

	// The header follows the type scale, but a short cell shrinks it to the
	// readability floor. It drops when even that size cannot hold the two
	// times, the two glyphs and the centre label; the chart then uses the
	// whole height.
	header := sunHeaderLayout(b, body, scale, rise, set, label)

	// The apex needs room for the now sun. The header raises the outer plot.
	sunH, plotTop := sunChartTop(b, body, header)
	if sunH < sunGlyphPx {
		return plugin.TooSmall(wr)
	}
	lineW := max(1, wr.Layout.RulePx)
	gap := markerGap(sunH)
	curveTop := plotTop + sunH + gap
	curveBottom := b.Max.Y - 1 - sunH - gap
	if !sunChartFits(b.Dx(), curveBottom-curveTop, body) {
		return plugin.TooSmall(wr)
	}
	horizon := curveTop + int(math.Round(float64(curveBottom-curveTop)*sunHorizonShare))

	sunFill(img, b, riseMin, setMin, curveTop, horizon, curveBottom)
	render.HLine(img, b.Min.X, horizon, b.Max.X, lineW)
	sunCurve(img, b, riseMin, setMin, curveTop, horizon, curveBottom, lineW)

	// A dot marks each crossing of the curve with the horizon.
	dotR := max(1, bodyPx(body, inkShare))
	fillDot(img, sunX(b, riseMin), horizon, dotR)
	fillDot(img, sunX(b, setMin), horizon, dotR)

	if header.ok {
		header.draw(img, b, rise, set)
	}
	sunNow(img, b, sunMinute(now), riseMin, setMin, curveTop, horizon, curveBottom, sunH, inDay)

	if header.ok {
		render.Text(img, label, b.Min.X+b.Dx()/2, header.baseline, render.Style{
			Size: float64(header.size), Bold: true, Shrink: true,
		}, header.column, color.Black, render.Center)
	}
	return nil
}

// sunHeader is the measured header of the sun widget.
type sunHeader struct {
	ok       bool
	size     int
	glyphH   int
	gap      int
	baseline int
	iconTop  int
	column   int // the width that the centre label shares
}

// sunHeaderLayout takes the largest size from Detail down to the readability
// floor at which the two times, the two glyphs and the centre label fit in the
// padded cell. It returns ok false when even render.MinSize cannot hold them.
func sunHeaderLayout(b image.Rectangle, body float64, scale design.Scale, rise, set time.Time, label string) sunHeader {
	size := int(math.Round(max(min(scale.Detail, float64(b.Dy())*sunHeaderShare), render.MinSize)))
	riseText, setText := rise.Format("15:04"), set.Format("15:04")
	for ; size >= render.MinSize; size-- {
		glyphH := max(sunGlyphPx, int(math.Round(float64(size)*sunGlyphBoxShare)))
		gap := gapPx(body, float64(size))
		timeW := max(render.Measure(riseText, float64(size), false), render.Measure(setText, float64(size), false))
		column := b.Dx() - 2*(glyphH+gap+timeW)
		if column <= 0 || render.Measure(label, float64(size), true) > column {
			continue
		}
		baseline := b.Min.Y + size
		centre := baseline - int(math.Round(float64(size)*sunBaselineShare))
		return sunHeader{
			ok:       true,
			size:     size,
			glyphH:   glyphH,
			gap:      gap,
			baseline: baseline,
			iconTop:  centre - glyphH/2,
			column:   column,
		}
	}
	return sunHeader{}
}

// markerGap returns the space between a marker and the curve. It grows with the
// marker height and stays at least one pixel.
func markerGap(h int) int {
	return max(1, h/8)
}

// sunChartTop returns the marker height and the outer plot top. The available
// height below the header sets the largest marker that still leaves the curve
// its minimum. A header raises the plot below itself; without one the plot
// starts at the cell top.
func sunChartTop(b image.Rectangle, body float64, header sunHeader) (sunH, plotTop int) {
	desired := max(sunGlyphPx, bodyPx(body, 0.6))
	if header.ok {
		desired = header.glyphH
	}
	plotTop = b.Min.Y
	if header.ok {
		gap := gapPx(body, float64(desired))
		plotTop = max(header.iconTop+header.glyphH,
			header.baseline+int(math.Round(float64(header.size)*0.25))+gap)
	}
	available := b.Max.Y - plotTop
	budget := available - 1 - bodyPx(body, sunChartHeightShare)
	for sunH = desired; sunH >= sunGlyphPx; sunH-- {
		if 2*(sunH+markerGap(sunH)) <= budget {
			return sunH, plotTop
		}
	}
	return 0, plotTop
}

// draw writes the sunrise glyph and time at the left edge, the sunset time and
// glyph at the right edge. The caller writes the centre label. The glyph box
// follows glyphH; its ink takes the height of the digits, so both cover the
// same rows.
func (h sunHeader) draw(img *image.Paletted, b image.Rectangle, rise, set time.Time) {
	size := float64(h.size)
	inkH := max(sunGlyphPx, int(math.Round(size*sunGlyphInkShare)))
	icon("sunrise").Draw(img, image.Rect(b.Min.X, h.iconTop, b.Min.X+h.glyphH, h.iconTop+h.glyphH),
		inkH, render.Center)
	render.Text(img, rise.Format("15:04"), b.Min.X+h.glyphH+h.gap, h.baseline,
		render.Style{Size: size}, b.Dx(), color.Black, render.Left)
	setText := set.Format("15:04")
	timeX := b.Max.X - h.glyphH - h.gap - render.Measure(setText, size, false)
	render.Text(img, setText, timeX, h.baseline, render.Style{Size: size}, b.Dx(), color.Black, render.Left)
	icon("sunset").Draw(img, image.Rect(b.Max.X-h.glyphH, h.iconTop, b.Max.X, h.iconTop+h.glyphH),
		inkH, render.Center)
}

// sunChartFits reports whether the chart still draws: it needs two body widths
// across and a curve of at least three quarters of a body height.
func sunChartFits(width, curveSpan int, body float64) bool {
	return width >= bodyPx(body, sunChartWidthShare) && curveSpan >= bodyPx(body, sunChartHeightShare)
}

// sunMinute returns the local time as minutes after midnight.
func sunMinute(t time.Time) float64 {
	return float64(t.Hour()*60+t.Minute()) + float64(t.Second())/60
}

// sunAltitude returns the altitude of the sun from -1 to 1. The day is a
// positive sine from sunrise to sunset, the night a negative sine from sunset
// to the next sunrise. A time before sunrise uses the evening of the previous
// day.
func sunAltitude(t, rise, set float64) float64 {
	if t >= rise && t <= set {
		return math.Sin(math.Pi * (t - rise) / (set - rise))
	}
	if t < rise {
		t += sunDayMinutes
	}
	return -math.Sin(math.Pi * (t - set) / (sunDayMinutes - (set - rise)))
}

// sunX maps a local time onto the padded cell. 00:00 sits at the left edge and
// 24:00 at the right edge.
func sunX(b image.Rectangle, minutes float64) int {
	span := b.Max.X - 1 - b.Min.X
	return b.Min.X + int(math.Round(float64(span)*minutes/sunDayMinutes))
}

// sunY maps an altitude onto the chart. The apex touches the plot top, the
// deepest night the bottom.
func sunY(altitude float64, top, horizon, bottom int) int {
	if altitude >= 0 {
		return horizon - int(math.Round(altitude*float64(horizon-top)))
	}
	return horizon + int(math.Round(-altitude*float64(bottom-horizon)))
}

// sunFill fills the day area above the horizon and the night area below it.
// Four or more gray levels take the two shared grays; one bit takes a row
// pattern, one black row every four pixels for the day and every two for the
// night.
func sunFill(img *image.Paletted, b image.Rectangle, rise, set float64, top, horizon, bottom int) {
	x1 := b.Max.X - 1
	span := max(x1-b.Min.X, 1)
	gray := len(img.Palette) >= 4
	for x := b.Min.X; x <= x1; x++ {
		t := float64(x-b.Min.X) * sunDayMinutes / float64(span)
		y := sunY(sunAltitude(t, rise, set), top, horizon, bottom)
		if t >= rise && t <= set {
			r := image.Rect(x, min(y, horizon), x+1, horizon)
			if gray {
				render.FillColor(img, r, render.LightGray)
			} else {
				sunRows(img, x, r, top, sunDayStep)
			}
			continue
		}
		r := image.Rect(x, horizon+1, x+1, max(y, horizon)+1)
		if gray {
			render.FillColor(img, r, render.DarkGray)
		} else {
			sunRows(img, x, r, horizon+1, sunNightStep)
		}
	}
}

// sunRows inks one column of a fill on a one-bit panel. The rows keep their
// distance from anchor, so the pattern runs straight across the chart.
func sunRows(img *image.Paletted, x int, r image.Rectangle, anchor, step int) {
	r = r.Intersect(img.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		if (y-anchor)%step == 0 {
			img.SetColorIndex(x, y, 0)
		}
	}
}

// sunCurve draws the altitude curve as one connected line.
func sunCurve(img *image.Paletted, b image.Rectangle, rise, set float64, top, horizon, bottom, width int) {
	x1 := b.Max.X - 1
	span := max(x1-b.Min.X, 1)
	yAt := func(x int) int {
		t := float64(x-b.Min.X) * sunDayMinutes / float64(span)
		return sunY(sunAltitude(t, rise, set), top, horizon, bottom)
	}
	prevX, prevY := b.Min.X, yAt(b.Min.X)
	for x := b.Min.X + 1; x <= x1; x++ {
		y := yAt(x)
		render.Segment(img, prevX, prevY, x, y, width, false)
		prevX, prevY = x, y
	}
}

// sunNow marks the current position on the curve. The symbol sits in the white
// area outside the fill: the sun just above the day curve, the moon just below
// the night curve.
func sunNow(img *image.Paletted, b image.Rectangle, now, rise, set float64, top, horizon, bottom, sunH int, inDay bool) {
	gap := markerGap(sunH)
	x := min(max(sunX(b, now), b.Min.X+sunH/2), b.Max.X-1-sunH/2)
	y := min(max(sunY(sunAltitude(now, rise, set), top, horizon, bottom), top), bottom)
	name, iconTop := "day-sunny", y-gap-sunH
	if !inDay {
		name, iconTop = "night-clear", y+gap
	}
	iconTop = min(max(iconTop, b.Min.Y), b.Max.Y-sunH)
	icon(name).Draw(img, image.Rect(x-sunH/2, iconTop, x-sunH/2+sunH, iconTop+sunH), sunH, render.Center)
}

// fillDisc fills a circle of radius r with c.
func fillDisc(img *image.Paletted, x, y, r int, c color.Color) {
	for dy := -r; dy <= r; dy++ {
		dx := int(math.Sqrt(float64(r*r - dy*dy)))
		render.FillColor(img, image.Rect(x-dx, y+dy, x+dx+1, y+dy+1), c)
	}
}

// centredLine draws one localised line in the middle of the cell, for a polar
// day or night that has no sunrise and sunset to show.
func (w *weather) centredLine(img *image.Paletted, b image.Rectangle, text string, scale design.Scale) error {
	size := max(scale.Title, render.MinSize)
	render.Text(img, text, b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2+int(size*0.35), render.Style{
		Size: size, Bold: true, Shrink: true,
	}, b.Dx(), color.Black, render.Center)
	return nil
}

// sunTimes returns today's sunrise and sunset in the request location.
func (w *weather) sunTimes() (time.Time, time.Time, bool) {
	rise, errR := time.Parse(time.RFC3339, w.cur.Today.Sunrise)
	set, errE := time.Parse(time.RFC3339, w.cur.Today.Sunset)
	if errR != nil || errE != nil {
		return time.Time{}, time.Time{}, false
	}
	return rise.In(w.loc), set.In(w.loc), true
}

// daylight returns the length of today's daylight. A polar day counts as 24
// hours and a polar night as none.
func (w *weather) daylight() time.Duration {
	rise, set, ok := w.sunTimes()
	if ok && set.After(rise) {
		return set.Sub(rise)
	}
	if w.cur.Current.IsDay {
		return 24 * time.Hour
	}
	return 0
}

// daylightText writes a duration as "10 Std. 30 Min." or "10 h 30 min".
func (w *weather) daylightText(d time.Duration) string {
	mins := max(int(math.Round(d.Minutes())), 0)
	h, m := mins/60, mins%60
	switch {
	case h == 0:
		return fmt.Sprintf("%d %s", m, w.t("Min.", "min"))
	case m == 0:
		return fmt.Sprintf("%d %s", h, w.t("Std.", "h"))
	}
	return fmt.Sprintf("%d %s %d %s", h, w.t("Std.", "h"), m, w.t("Min.", "min"))
}

// fillDot draws a filled black circle of radius r around x, y.
func fillDot(img *image.Paletted, x, y, r int) {
	fillDisc(img, x, y, r, color.Black)
}
