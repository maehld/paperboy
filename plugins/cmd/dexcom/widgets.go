// The widgets of the dexcom plugin.

package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/format"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// signShare makes the smiley as high as the digits: the face fills 94 % of its
// square and the capitals 72 % of the font size.
const signShare = 0.72 / 0.94

var (
	ink   = color.Gray{0}
	mid   = color.Gray{85}
	light = color.Gray{170}
)

func (d *dexcom) Render(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	switch w.Widget {
	case "glucose":
		return d.glucoseWidget(req, w, img)
	case "graph":
		return d.graphWidget(req, w, img)
	case "agp":
		return d.agpWidget(req, w, img)
	case "ranges":
		return d.rangesWidget(req, w, img)
	case "values":
		return d.valuesWidget(req, w, img)
	}
	return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
}

// ---- glucose ----

// glucoseWidget draws the reading, the trend, how it moved, its age and a bar
// with the target band.
func (d *dexcom) glucoseWidget(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	l, err := d.limits()
	if err != nil {
		return err
	}
	rs, loadErr, _ := d.snapshot()
	if loadErr != nil {
		return loadErr
	}
	b := img.Rect.Inset(w.Layout.PaddingPx)
	body := req.TextPx(w)
	if b.Dx() < bodyPx(body, minGlucoseWidthShare) || b.Dy() < bodyPx(body, minGlucoseHeightShare) {
		return plugin.TooSmall(w)
	}
	signStyle := w.Arg().String("sign", "none")
	switch signStyle {
	case "none", "outline", "solid":
	default:
		return fmt.Errorf("sign: unknown %q", signStyle)
	}
	solid := signStyle == "solid"
	last, ok := current(rs, req.Now)
	age := time.Duration(0)
	stale := true
	lvl := ""
	if ok {
		age = req.Now.Sub(last.at)
		stale = age > staleAfter
		lvl = level(last.value, l)
	}
	state := signState(lvl, ok, stale)
	// A stale reading is no current value: it loses the alarm box and the
	// urgent word, and the value stays gray (the age names the data).
	if stale {
		lvl = ""
	}
	signColor := color.Color(ink)
	if stale {
		signColor = mid
	}

	// The hero rule is the starting size of the reading, not its cap. The
	// reading grows into the cell while the arrow, the age, the change and the
	// band stay complete at their role sizes (ADR 0208).
	fit := d.glucoseFitFor(req, w, b, l, rs, last, lvl)
	if !ok {
		heroFrame := fit.heroFrame()
		if heroFrame.showSign {
			y := b.Min.Y + (b.Dy()-heroFrame.signH)/2
			drawSign(img, image.Rect(b.Min.X, y, b.Min.X+heroFrame.signW, y+heroFrame.signH), state, solid, signColor, body)
		}
		textFit(img, req.T("keine Daten", "no data"), heroFrame.content.Min.X+heroFrame.content.Dx()/2, b.Min.Y+b.Dy()/2,
			body, false, mid, render.Center, heroFrame.content.Dx())
		return nil
	}

	size := fit.valueSize()
	frame := fit.valueFrame(size)
	signH, signW := frame.signH, frame.signW
	content := frame.content
	tw, total := frame.tw, frame.total
	x, signX := frame.x, frame.signX
	baseline := frame.baseline
	if signH > 0 {
		// Centre the face on the capitals of the number.
		cy := baseline - int(math.Round(size*0.36))
		drawSign(img, image.Rect(signX, cy-signH/2, signX+signW, cy+signH/2), state, solid, signColor, body)
	}

	fg := ink
	if stale {
		fg = mid
	}
	if lvl != "" {
		fg = color.Gray{255}
		box := image.Rect(x-b.Dy()/28, baseline-int(size*0.80), x+total+b.Dy()/28, baseline+int(size*0.18))
		if lvl == "urgent" {
			// The ring of the app's urgent style.
			fill(img, box.Inset(-b.Dy()/28), ink)
			fill(img, box.Inset(-3), color.Gray{255})
		}
		fill(img, box, ink)
	}
	render.TextAt(img, fit.value, x, baseline, size, true, fg, render.Left)
	if angle, count, ok := trendAngle(last.trend); ok && !stale {
		drawTrend(img, x+tw+b.Dy()/16+frame.arrowSize/2, baseline-int(size*0.34), frame.arrowSize, angle, count, fg)
	}

	render.TextAt(img, ageLabel(req, age), b.Max.X, b.Min.Y+int(fit.small), fit.small, false, mid, render.Right)

	switch {
	case lvl == "urgent":
		textFit(img, fit.subText, content.Min.X+content.Dx()/2, fit.subBaseline, fit.subSize, true, ink, render.Center, content.Dx())
	case fit.subText != "":
		textFit(img, fit.subText, x, fit.subBaseline, fit.subSize, false, mid, render.Left, b.Dx()-(x-b.Min.X))
	}

	// The band bar: the target range, the urgent threshold and the value.
	barH, barY := fit.barH, fit.barY
	span := l.max - l.min
	at := func(v float64) int { return b.Min.X + int((v-l.min)/span*float64(b.Dx()-1)) }
	hline(img, b.Min.X, b.Max.X, barY, 1, light)
	fill(img, image.Rect(at(l.low), barY-barH/2, at(l.high), barY+barH/2+1), mid)
	if l.urgent != 0 {
		fill(img, image.Rect(at(l.urgent), barY-barH/2-1, at(l.urgent)+1, barY+barH/2+2), mid)
	}
	barInk := color.Color(ink)
	marker := image.Rect(at(last.value)-1, barY-barH/2-3, at(last.value)+2, barY+barH/2+4)
	if stale {
		// A gray marker would vanish in the gray band, so it gets a white halo.
		barInk = mid
		fill(img, marker.Inset(-2), color.Gray{255})
	}
	fill(img, marker, barInk)
	if fit.showLabels {
		render.TextAt(img, d.value(req, l, l.low), b.Min.X, barY-int(fit.labels)-2, fit.labels, false, mid, render.Left)
		render.TextAt(img, d.value(req, l, l.high), b.Max.X, barY-int(fit.labels)-2, fit.labels, false, mid, render.Right)
	}
	return nil
}

// glucoseFit carries the sizes that decide how large the reading may grow. The
// hero is the starting size; the cap is the hero's share of the widget cell.
type glucoseFit struct {
	b           image.Rectangle
	value       string
	hero, cap   float64
	sign        bool
	body        float64
	pad         int
	ring        int
	lvl         string
	baseline    int
	small       float64
	subBaseline int
	subText     string
	subSize     float64
	subBold     bool
	barH, barY  int
	labels      float64
	showLabels  bool
	bandTop     int
}

// glucoseFrame is the resolved place of one reading at a size.
type glucoseFrame struct {
	size         float64
	showSign     bool
	signH, signW int
	signGap      int
	arrowSize    int
	tw, total    int
	x, signX     int
	content      image.Rectangle
	baseline     int
}

// glucoseFitFor collects the sizes that do not change while the reading grows.
func (d *dexcom) glucoseFitFor(req *plugin.Request, w plugin.WidgetRequest, b image.Rectangle, l limits, rs []reading, last reading, lvl string) glucoseFit {
	body := req.TextPx(w)
	scale := design.NewScale(body, b.Dy())
	hero := min(scale.Hero, float64(b.Dy())*0.46)
	small := min(scale.Tiny, float64(b.Dy())*0.1)
	baseline := b.Min.Y + int(float64(b.Dy())*0.56)
	if lvl == "urgent" {
		baseline = b.Min.Y + int(float64(b.Dy())*0.50)
	}
	// The box of a high, low or urgent value starts left of the number. The
	// urgent style adds a ring outside that box, so the sign gap grows by the
	// ring to keep the visible gap the same.
	ring := 0
	if lvl == "urgent" {
		ring = b.Dy() / 28
	}
	pad := 0
	if lvl != "" {
		pad = b.Dy() / 28
		if lvl == "urgent" {
			pad *= 2
		}
	}
	barH := max(3, b.Dy()/55)
	barY := b.Max.Y - barH/2 - 1
	labels := float64(b.Dy()) * 0.06
	showLabels := b.Dy() >= bodyPx(body, glucoseBandLabelHeightShare)
	bandTop := barY - barH/2 - 4
	if showLabels {
		bandTop = barY - int(labels) - 2 - int(math.Round(labels*0.72))
	}
	cellH := w.Layout.Cell.Height
	if cellH <= 0 {
		cellH = b.Dy()
	}
	subText, subSize, subBold := d.glucoseSubText(req, l, rs, last, lvl, small)
	return glucoseFit{
		b: b, value: d.value(req, l, last.value), hero: hero,
		cap:  glucoseHeroCellShare * float64(cellH),
		sign: w.Arg().String("sign", "none") != "none",
		body: body, pad: pad, ring: ring, lvl: lvl,
		baseline: baseline, small: small,
		subBaseline: baseline + int(float64(b.Dy())*0.22),
		subText:     subText, subSize: subSize, subBold: subBold,
		barH: barH, barY: barY, labels: labels, showLabels: showLabels,
		bandTop: bandTop,
	}
}

// glucoseSubText is the line below the reading, at its role size.
func (d *dexcom) glucoseSubText(req *plugin.Request, l limits, rs []reading, last reading, lvl string, small float64) (string, float64, bool) {
	switch lvl {
	case "urgent":
		return req.T("Dringend!", "Urgent!"), small * 1.2, true
	case "":
		if prev, ok := earlier(rs, 15); ok {
			return fmt.Sprintf("%s %s", d.signed(req, l, last.value-prev.value), l.unit), small, false
		}
	default:
		return l.unit, small, false
	}
	return "", small, false
}

// arrow returns the trend arrow size at a reading size.
func (f glucoseFit) arrow(size float64) float64 {
	return float64(int(size * 0.6))
}

// heroFrame is the unchanged hero layout, used when the reading has no data.
func (f glucoseFit) heroFrame() glucoseFrame {
	return f.frameAt(f.hero, f.hero, f.arrow(f.hero))
}

// valueFrame is the layout of the final reading. A grown reading grows its
// smiley and arrow with it, so the face stays as high as the number. A smaller
// reading keeps the smiley at the hero role and shrinks only the arrow.
func (f glucoseFit) valueFrame(size float64) glucoseFrame {
	signSize := f.hero
	if size > f.hero {
		signSize = size
	}
	return f.frameAt(size, signSize, f.arrow(size))
}

// frameAt places one reading at a size. signSize sets the smiley, arrow the
// trend arrow width.
func (f glucoseFit) frameAt(valueSize, signSize, arrow float64) glucoseFrame {
	fr := glucoseFrame{size: valueSize, baseline: f.baseline}
	if f.sign {
		signH := int(math.Round(signSize * signShare))
		if signH >= minSign(f.body) && f.b.Dx() >= signH*2 {
			fr.showSign = true
			fr.signH, fr.signW = signH, signH
			fr.signGap = max(4, signH/6)
		}
	}
	fr.content = f.b
	if fr.showSign {
		fr.content.Min.X += fr.signW + fr.signGap
	}
	fr.arrowSize = int(arrow)
	fr.tw = render.Measure(f.value, valueSize, true)
	fr.total = fr.tw + fr.arrowSize + f.b.Dy()/16
	fr.x = fr.content.Min.X + (fr.content.Dx()-fr.total)/2
	fr.signX = f.b.Min.X
	if fr.showSign {
		// Keep the sign next to the value and centre the pair including the
		// box, so a wide cell does not leave a gap between them.
		group := fr.signW + fr.signGap + fr.total + 2*f.pad
		fr.signX = f.b.Min.X + (f.b.Dx()-group)/2
		fr.x = fr.signX + fr.signW + fr.signGap + f.pad
	}
	return fr
}

// valueSize starts at the hero and grows the reading while every other element
// stays complete. If the chrome does not fit the hero, the old shrink keeps the
// hero and only makes room at the width.
func (f glucoseFit) valueSize() float64 {
	heroSize := float64(max(int(math.Round(f.hero)), render.MinSize))
	heroArrow := f.arrow(f.hero)
	if !f.fits(f.frameAt(heroSize, f.hero, heroArrow)) {
		size := heroSize
		maxW := f.maxWidth(heroArrow)
		for size > render.MinSize && float64(render.Measure(f.value, size, true)) > maxW {
			size *= 0.94
		}
		return size
	}
	limit := math.Floor(f.cap)
	if limit < heroSize {
		limit = heroSize
	}
	size := heroSize
	for s := int(heroSize); float64(s) < limit; s++ {
		next := float64(s + 1)
		if !f.fits(f.frameAt(next, next, f.arrow(next))) {
			break
		}
		size = next
	}
	return size
}

// maxWidth is the room of the reading at the hero smiley and arrow, as the old
// width shrink measured it.
func (f glucoseFit) maxWidth(arrow float64) float64 {
	fr := f.frameAt(f.hero, f.hero, arrow)
	slot := 0
	if fr.showSign {
		slot = fr.signW + fr.signGap
	}
	return float64(f.b.Dx() - slot - int(arrow) - f.b.Dy()/8 - 2*f.pad)
}

// fits reports whether the reading at fr leaves every other element complete.
func (f glucoseFit) fits(fr glucoseFrame) bool {
	if f.sign && !fr.showSign {
		return false
	}
	slot := 0
	if fr.showSign {
		slot = fr.signW + fr.signGap
	}
	maxW := float64(f.b.Dx() - slot - fr.arrowSize - f.b.Dy()/8 - 2*f.pad)
	if maxW <= 0 || float64(fr.tw) > maxW {
		return false
	}
	gap := max(2, int(math.Round(f.small*0.2)))
	ageBottom := f.b.Min.Y + int(math.Round(f.small*1.22))
	ring := 0
	if f.lvl == "urgent" {
		ring = f.ring
	}
	if fr.baseline-int(math.Round(fr.size*0.80))-ring < ageBottom+gap {
		return false
	}
	valueBottom := fr.baseline + int(math.Round(fr.size*0.18)) + ring
	if f.subText != "" {
		subTop := f.subBaseline - int(math.Round(f.subSize*0.72))
		if valueBottom+gap > subTop {
			return false
		}
		if f.subBold {
			if render.Measure(f.subText, f.subSize, true) > fr.content.Dx() {
				return false
			}
		} else if render.Measure(f.subText, f.subSize, false) > f.b.Dx()-(fr.x-f.b.Min.X) {
			return false
		}
	}
	if valueBottom+gap > f.bandTop {
		return false
	}
	return true
}

// signed formats a change with its sign.
func (d *dexcom) signed(req *plugin.Request, l limits, v float64) string {
	s := format.Number(v, l.decimals, req.Lang())
	if v > 0 {
		return "+" + s
	}
	return s
}

// ---- graph ----

// graphWindow is the span a graph period covers. The default rolls with the
// clock, so the chart still has data just after midnight (ADR 0169).
func graphWindow(req *plugin.Request, rs []reading, period string) (start, end time.Time, title string) {
	end = req.Now.In(req.Location())
	start = end.Add(-24 * time.Hour)
	title = req.T("24 Stunden", "24 hours")
	if period == "hour" {
		if last, ok := current(rs, req.Now); ok {
			end = last.at.In(req.Location())
		}
		start = end.Add(-time.Hour)
		title = req.T("Letzte Stunde", "Last hour")
	}
	return start, end, title
}

// firstHour is the first full hour at or after t in loc.
func firstHour(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	hour := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, loc)
	if hour.Before(t) {
		hour = hour.Add(time.Hour)
	}
	return hour
}

// graphWidget draws the readings of the last 24 hours or of the last hour. The
// area the curve spends outside the band is filled, so the chart shows how far
// and how long a reading was off, not just where the limits are.
func (d *dexcom) graphWidget(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	l, err := d.limits()
	if err != nil {
		return err
	}
	rs, loadErr, _ := d.snapshot()
	if loadErr != nil {
		return loadErr
	}
	b := img.Rect.Inset(w.Layout.PaddingPx)
	body := req.TextPx(w)
	// The chart is a graphic: its minimum is fixed, not a share of the body
	// text (ADR 0206).
	if b.Dx() < minGraphWidthPx || b.Dy() < minGraphHeightPx {
		return plugin.TooSmall(w)
	}
	period := w.Arg().String("period", "day")
	header := w.Arg().Bool("header", true)
	start, end, title := graphWindow(req, rs, period)
	span := end.Sub(start)
	if span <= 0 {
		return nil
	}

	// Plot area: room for the title, the scale labels and the hour marks. The
	// plot is the graphic and keeps its fixed minimum (ADR 0206): the title and
	// the labels shrink to render.MinSize before the chart gives up. Both texts
	// follow the base text of the page, but never take more room than the cell
	// has (a Sticky cell of 6x3 is 800x180 px while the base text is 52 px).
	scale := design.NewScale(body, b.Dy())
	titleSize := max(min(scale.Detail, float64(b.Dy())*0.16), render.MinSize)
	labelSize := max(min(scale.Micro, titleSize*0.7), render.MinSize)
	plotArea := func(titleSize, labelSize float64) image.Rectangle {
		left := render.Measure(fmt.Sprintf("%.0f", l.max), labelSize, false) + 6
		top := b.Min.Y
		if header {
			top += int(titleSize * 1.6)
		}
		return image.Rect(b.Min.X+left, top, b.Max.X, b.Max.Y-int(labelSize*1.9))
	}
	plot := plotArea(titleSize, labelSize)
	for (plot.Dx() < minGraphPlotPx || plot.Dy() < minGraphPlotPx) &&
		(titleSize > render.MinSize || labelSize > render.MinSize) {
		titleSize = max(titleSize-1, render.MinSize)
		labelSize = max(labelSize-1, render.MinSize)
		plot = plotArea(titleSize, labelSize)
	}
	if plot.Dx() < minGraphPlotPx || plot.Dy() < minGraphPlotPx {
		return plugin.TooSmall(w)
	}
	xAt := func(t time.Time) int {
		f := float64(t.Sub(start)) / float64(span)
		return plot.Min.X + int(f*float64(plot.Dx()-1))
	}
	yAt := func(v float64) int {
		f := (v - l.min) / (l.max - l.min)
		if f < 0 {
			f = 0
		}
		if f > 1 {
			f = 1
		}
		return plot.Max.Y - 1 - int(f*float64(plot.Dy()-1))
	}

	// reading per pixel, for the fill
	var window []reading
	for _, r := range rs {
		if !r.at.Before(start) && !r.at.After(end) {
			window = append(window, r)
		}
	}
	if len(window) >= 2 {
		for x := plot.Min.X; x < plot.Max.X; x++ {
			v := valueAt(window, start, span, x, plot.Min.X, plot.Max.X-1)
			var top, bottom int
			switch {
			case v > l.high:
				top, bottom = yAt(v), yAt(l.high)
			case v < l.low:
				top, bottom = yAt(l.low), yAt(v)
			default:
				continue
			}
			if bottom > top {
				fill(img, image.Rect(x, top, x+1, bottom), mid)
			}
		}
	}

	// the band as two lines with their values
	hline(img, plot.Min.X, plot.Max.X, yAt(l.low), 1, mid)
	hline(img, plot.Min.X, plot.Max.X, yAt(l.high), 1, mid)
	render.TextAt(img, d.value(req, l, l.low), plot.Min.X-6, yAt(l.low)+int(labelSize*0.4), labelSize, false, mid, render.Right)
	render.TextAt(img, d.value(req, l, l.high), plot.Min.X-6, yAt(l.high)+int(labelSize*0.4), labelSize, false, mid, render.Right)
	hline(img, plot.Min.X, plot.Max.X, plot.Max.Y, 1, ink)

	// the curve
	for i := 1; i < len(window); i++ {
		line(img, xAt(window[i-1].at), yAt(window[i-1].value), xAt(window[i].at), yAt(window[i].value), max(2, plot.Dy()/160), ink)
	}
	if len(window) > 0 {
		last := window[len(window)-1]
		dot(img, xAt(last.at), yAt(last.value), max(4, plot.Dy()/45), ink)
	}
	// The extrema of the shown window sit on the curve.
	points := make([]design.Point, len(window))
	for i, r := range window {
		points[i] = design.Point{At: r.at, Value: r.value}
	}
	for _, m := range design.ExtremaMarks(w.Arg().String("mark", "none"), points,
		func(v float64) string { return d.value(req, l, v) }) {
		design.DrawMark(img, plot, image.Pt(xAt(m.At), yAt(m.Value)), m.Label, labelSize)
	}

	// hour marks
	if period == "day" {
		// The window rolls with the clock, so the marks sit on the clock and
		// not at offsets from midnight.
		for t := firstHour(start, req.Location()); t.Before(end); t = t.Add(time.Hour) {
			if t.Hour()%6 != 0 {
				continue
			}
			x := xAt(t)
			fill(img, image.Rect(x, plot.Max.Y+2, x+1, plot.Max.Y+6), mid)
			label := t.Format("15")
			half := render.Measure(label, labelSize, false) / 2
			labelX := min(max(x, plot.Min.X+half), plot.Max.X-half)
			render.TextAt(img, label, labelX, plot.Max.Y+int(labelSize)+4, labelSize, false, mid, render.Center)
		}
	} else {
		// the five-minute points, so the resolution of the sensor shows
		for _, r := range window {
			dot(img, xAt(r.at), yAt(r.value), max(3, plot.Dy()/60), ink)
		}
		for i := 0; i <= 4; i++ {
			t := start.Add(time.Duration(i) * 15 * time.Minute)
			label := t.Format("15:04")
			half := render.Measure(label, labelSize, false) / 2
			x := min(max(xAt(t), plot.Min.X+half), plot.Max.X-half)
			render.TextAt(img, label, x, plot.Max.Y+int(labelSize)+4, labelSize, false, mid, render.Center)
		}
	}

	if header {
		render.TextAt(img, title, b.Min.X, b.Min.Y+int(titleSize), titleSize, true, ink, render.Left)
		render.TextAt(img, l.unit, b.Max.X, b.Min.Y+int(titleSize), titleSize*0.8, false, mid, render.Right)
	}
	if len(window) == 0 {
		textFit(img, req.T("keine Daten", "no data"), plot.Min.X+plot.Dx()/2, plot.Min.Y+plot.Dy()/2,
			min(scale.Body, float64(plot.Dy())*0.5), false, mid, render.Center, plot.Dx())
	}
	return nil
}

// valueAt interpolates the series at the time of pixel x.
func valueAt(rs []reading, start time.Time, span time.Duration, x, x0, x1 int) float64 {
	f := float64(x-x0) / float64(max(x1-x0, 1))
	want := start.Add(time.Duration(f * float64(span)))
	i := sort.Search(len(rs), func(i int) bool { return !rs[i].at.Before(want) })
	switch {
	case i == 0:
		return rs[0].value
	case i >= len(rs):
		return rs[len(rs)-1].value
	}
	if rs[i].at.Equal(want) {
		return rs[i].value
	}
	prev := rs[i-1]
	f = float64(want.Sub(prev.at)) / float64(rs[i].at.Sub(prev.at))
	return prev.value + f*(rs[i].value-prev.value)
}

// ---- values ----

type valueEntry struct{ key, de, en string }

var valueEntries = []valueEntry{
	{"now", "Aktuell", "Current"},
	{"avg", "Ø 24h", "Avg 24h"},
	{"in-band", "Im Band", "In band"},
	{"tight", "Im engen Band", "In tight range"},
	{"cv", "CV", "CV"},
	{"gmi", "GMI", "GMI"},
	{"min", "Tief 24h", "Low 24h"},
	{"max", "Hoch 24h", "High 24h"},
	{"delta", "Änderung", "Change"},
	{"trend", "Trend", "Trend"},
	{"age", "Alter", "Age"},
	{"count", "Messungen", "Readings"},
	{"band", "Zielband", "Target"},
}

func valueKeys() []any {
	out := make([]any, len(valueEntries))
	for i, v := range valueEntries {
		out[i] = v.key
	}
	return out
}

var valueByKey = func() map[string]valueEntry {
	m := make(map[string]valueEntry, len(valueEntries))
	for _, v := range valueEntries {
		m[v.key] = v
	}
	return m
}()

// entryLabels names the keys for the editor in the request's language.
func entryLabels(lang string) map[string]string {
	out := make(map[string]string, len(valueEntries))
	for _, v := range valueEntries {
		if lang == "de" {
			out[v.key] = v.de
		} else {
			out[v.key] = v.en
		}
	}
	return out
}

func (d *dexcom) entryLabel(req *plugin.Request, v valueEntry) string {
	if req.Lang() == "de" {
		return v.de
	}
	return v.en
}

// entryText formats one entry.
func (d *dexcom) entryText(req *plugin.Request, l limits, rs []reading, key string) string {
	s := summarize(rs, l)
	last, ok := current(rs, req.Now)
	switch key {
	case "now":
		if ok {
			return d.value(req, l, last.value) + " " + l.unit
		}
	case "avg":
		if s.count > 0 {
			return d.value(req, l, s.avg) + " " + l.unit
		}
	case "in-band":
		if s.count > 0 {
			return fmt.Sprintf("%.0f %%", s.inBand)
		}
	case "tight":
		if s.count > 0 {
			return fmt.Sprintf("%.0f %%", s.tight)
		}
	case "cv":
		if s.count > 1 {
			return fmt.Sprintf("%.0f %%", s.cv)
		}
	case "gmi":
		if s.count > 0 {
			return fmt.Sprintf("%.1f %%", s.gmi)
		}
	case "min":
		if s.count > 0 {
			return d.value(req, l, s.min) + " " + l.unit
		}
	case "max":
		if s.count > 0 {
			return d.value(req, l, s.max) + " " + l.unit
		}
	case "delta":
		if prev, ok := earlier(rs, 15); ok && len(rs) > 0 {
			return d.signed(req, l, rs[len(rs)-1].value-prev.value)
		}
	case "trend":
		if ok {
			return trendArrow(last.trend)
		}
	case "age":
		if ok {
			return ageLabel(req, req.Now.Sub(last.at))
		}
	case "count":
		return fmt.Sprintf("%d", s.count)
	case "band":
		return fmt.Sprintf("%s–%s %s", d.value(req, l, l.low), d.value(req, l, l.high), l.unit)
	}
	return "–"
}

// textValueKeys are the values that name text rather than a number, so the
// shared values widget draws them in the detail role.
var textValueKeys = map[string]bool{"trend": true, "age": true, "band": true}

func (d *dexcom) valueKeysFor(w plugin.WidgetRequest) []string {
	keys := w.Arg().Strings("values")
	if len(keys) == 0 {
		for _, v := range valueEntries {
			keys = append(keys, v.key)
		}
	}
	return keys
}

// valuesWidget draws the selected values with the shared values component.
// The order of the list is the priority; a wide cell shows tiles and a narrow
// cell a list. The component drops the last values when the cell runs out of
// room.
func (d *dexcom) valuesWidget(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	l, err := d.limits()
	if err != nil {
		return err
	}
	rs, loadErr, _ := d.snapshot()
	if loadErr != nil {
		return loadErr
	}
	keys := d.valueKeysFor(w)
	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	if len(keys) == 0 {
		return nil
	}
	day := dayReadings(rs, req.Now)
	facts := make([]design.Fact, 0, len(keys))
	for _, key := range keys {
		v, ok := valueByKey[key]
		if !ok {
			return fmt.Errorf("unknown value %q", key)
		}
		facts = append(facts, design.Fact{
			Label: d.entryLabel(req, v), Value: d.entryText(req, l, day, key),
			Text: textValueKeys[key],
		})
	}
	scale := design.NewScale(req.TextPx(w), b.Dy())
	if !design.Values(img, b, facts, scale, design.ValuesOptions{
		Title: w.Arg().String("title", ""),
		Rule:  max(w.Layout.RulePx, 1),
	}) {
		return plugin.TooSmall(w)
	}
	return nil
}

// ---- values ----

// trendDirection maps a Dexcom trend to a direction: 1 up, 0 flat, -1 down,
// doubled for the double arrows (ADR 0111).
func trendDirection(trend string) (int, bool) {
	switch trend {
	case "DoubleUp":
		return 2, true
	case "SingleUp", "FortyFiveUp":
		return 1, true
	case "Flat":
		return 0, true
	case "FortyFiveDown", "SingleDown":
		return -1, true
	case "DoubleDown":
		return -2, true
	}
	return 0, false
}

// Values answers the declared values of a text page from the readings of the
// last 24 hours (ADR 0111). A value without data becomes a dash.
func (d *dexcom) Values(req *plugin.Request) (map[string]plugin.Value, error) {
	l, err := d.limits()
	if err != nil {
		return nil, err
	}
	rs, loadErr, _ := d.snapshot()
	if loadErr != nil {
		return nil, loadErr
	}
	last, has := current(rs, req.Now)
	prev, hasPrev := earlier(rs, 15)
	s := summarize(dayReadings(rs, req.Now), l)
	dash := plugin.TextValue("–")
	out := make(map[string]plugin.Value, len(req.Values))
	for _, name := range req.Values {
		switch name {
		case "state":
			// No key while the newest reading is missing or stale, so a plan
			// condition does not match and a page can show a question mark
			// (ADR 0127).
			if !has || req.Now.Sub(last.at) > staleAfter {
				out[name] = plugin.Value{}
				continue
			}
			switch level(last.value, l) {
			case "urgent":
				out[name] = plugin.EnumValue("urgent")
			case "low":
				out[name] = plugin.EnumValue("low")
			case "high":
				out[name] = plugin.EnumValue("high")
			default:
				out[name] = plugin.EnumValue("normal")
			}
		case "glucose":
			if !has {
				out[name] = dash
				continue
			}
			out[name] = plugin.NumberValue(last.value)
		case "trend":
			if dir, ok := trendDirection(last.trend); has && ok {
				out[name] = plugin.DirectionValue(dir)
				continue
			}
			out[name] = dash
		case "delta":
			if !has || !hasPrev {
				out[name] = dash
				continue
			}
			out[name] = plugin.NumberValue(last.value - prev.value)
		case "age":
			if !has {
				out[name] = dash
				continue
			}
			out[name] = plugin.DurationValue(max(req.Now.Sub(last.at), 0))
		case "avg":
			if s.count == 0 {
				out[name] = dash
				continue
			}
			out[name] = plugin.NumberValue(s.avg)
		case "min":
			if s.count == 0 {
				out[name] = dash
				continue
			}
			out[name] = plugin.NumberValue(s.min)
		case "max":
			if s.count == 0 {
				out[name] = dash
				continue
			}
			out[name] = plugin.NumberValue(s.max)
		case "in-band":
			if s.count == 0 {
				out[name] = dash
				continue
			}
			out[name] = plugin.NumberValue(s.inBand)
		case "tight":
			if s.count == 0 {
				out[name] = dash
				continue
			}
			out[name] = plugin.NumberValue(s.tight)
		case "cv":
			if s.count < 2 {
				out[name] = dash
				continue
			}
			out[name] = plugin.NumberValue(s.cv)
		case "gmi":
			if s.count == 0 {
				out[name] = dash
				continue
			}
			out[name] = plugin.NumberValue(s.gmi)
		case "count":
			out[name] = plugin.NumberValue(float64(s.count))
		case "band":
			out[name] = plugin.TextValue(fmt.Sprintf("%s–%s %s", format.Number(l.low, l.decimals, req.Lang()), format.Number(l.high, l.decimals, req.Lang()), l.unit))
		default:
			return nil, fmt.Errorf("%w %q", plugin.ErrUnknownValue, name)
		}
	}
	return out, nil
}

// ---- small helpers ----

func fill(img *image.Paletted, r image.Rectangle, c color.Color) {
	render.FillColor(img, r, c)
}

func hline(img *image.Paletted, x0, x1, y, thickness int, c color.Color) {
	render.FillColor(img, image.Rect(x0, y, x1, y+thickness), c)
}

func line(img *image.Paletted, x0, y0, x1, y1, thickness int, c color.Color) {
	steps := max(absInt(x1-x0), absInt(y1-y0), 1)
	for i := 0; i <= steps; i++ {
		x := x0 + (x1-x0)*i/steps
		y := y0 + (y1-y0)*i/steps
		render.FillColor(img, image.Rect(x, y, x+thickness, y+thickness), c)
	}
}

func dot(img *image.Paletted, x, y, size int, c color.Color) {
	render.FillColor(img, image.Rect(x-size/2, y-size/2, x-size/2+size, y-size/2+size), c)
}

// drawTrend draws a trend arrow at the given angle, once or twice.
func drawTrend(img *image.Paletted, cx, cy, size int, angle float64, count int, c color.Color) {
	if count >= 2 {
		drawTrend(img, cx-size/3, cy, size*2/3, angle, 1, c)
		drawTrend(img, cx+size/3, cy, size*2/3, angle, 1, c)
		return
	}
	rad := angle * math.Pi / 180
	dx, dy := math.Cos(rad), math.Sin(rad)
	half := float64(size) / 2
	thickness := max(2, size/10)
	x0 := int(float64(cx) - dx*half)
	y0 := int(float64(cy) - dy*half)
	x1 := int(float64(cx) + dx*half)
	y1 := int(float64(cy) + dy*half)
	line(img, x0, y0, x1, y1, thickness, c)
	head := float64(size) * 0.38
	for _, a := range []float64{angle - 145, angle + 145} {
		r := a * math.Pi / 180
		line(img, x1, y1, x1+int(math.Cos(r)*head), y1+int(math.Sin(r)*head), thickness, c)
	}
}

// textFit draws s, shrinking it until it fits maxWidth, and returns the size.
func textFit(img *image.Paletted, s string, x, baseline int, size float64, bold bool, c color.Color, align render.Align, maxWidth int) float64 {
	if maxWidth <= 0 {
		return 0
	}
	for size > render.MinSize && render.Measure(s, size, bold) > maxWidth {
		size *= 0.94
	}
	render.TextAt(img, s, x, baseline, size, bold, c, align)
	return size
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
