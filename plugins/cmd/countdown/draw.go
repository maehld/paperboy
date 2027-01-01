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

// The lengths and thresholds that decide a row follow the body text (ADR
// 0208), so the same logical cell keeps its rows at 100 % and 200 %. The
// shares give the former pixels at a body of 16 px. Two fixed tokens stay
// deliberate: the one-pixel ink floor and render.MinSize, the smallest text
// that the renderer draws.
const (
	minInkPx = 1

	barShare        = 0.35        // 6 px at a body of 16 px
	labelRoomShare  = 6.0 / 16.0  // 6 px at a body of 16 px
	minTextShare    = 6.0 / 16.0  // 6 px at a body of 16 px
	markHeightShare = 14.0 / 16.0 // 14 px at a body of 16 px

	// heroCellShare caps a grown value by the widget cell height (ADR 0210).
	heroCellShare = 0.42
)

// bodyPx returns a minimum length as a share of the body text, rounded and at
// least one pixel.
func bodyPx(body, share float64) int {
	return max(minInkPx, int(math.Round(body*share)))
}

// minText returns the smallest text size that ends the layout: the renderer's
// readability floor, raised with the body text. It is 6 px at a body of 16 px
// and 12 px at 32 px, so a short cell takes the same branch at both scales.
func minText(s design.Scale) float64 {
	return max(float64(render.MinSize), float64(bodyPx(s.Body, minTextShare)))
}

// barHeight is the height of the meter: 0.35 times the body text, at least
// twice the rule and one ink pixel.
func barHeight(body float64, rule int) int {
	return max(bodyPx(body, barShare), rule*2)
}

// heroCap returns the largest size of a grown value: 0.42 times the widget
// cell height. A missing cell height falls back to the inner height.
func heroCap(cellHeight, innerHeight int) float64 {
	if cellHeight <= 0 {
		cellHeight = innerHeight
	}
	return float64(cellHeight) * heroCellShare
}

// draw paints one countdown into the widget's cell: the label and the
// percentage on top, the value, the tally marks, the ring or the passed tick in
// the middle, the bar and the target date below. Rows are dropped in that order
// when the cell is too small; the value stays.
func draw(a *args, req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	st := a.evaluate()
	inner := img.Rect.Inset(w.Layout.PaddingPx)
	if inner.Empty() {
		return plugin.TooSmall(w)
	}
	s := design.NewScale(req.TextPx(w), inner.Dy())
	valueCap := heroCap(w.Layout.Cell.Height, inner.Dy())
	base := s.Body
	rule := max(w.Layout.RulePx, 1)
	gap := max(int(math.Round(base*0.25)), 2)

	value := a.value(req, st)
	date := a.dateText(req)
	ring := a.style == styleRing
	percent := ""
	if st.bar {
		percent = fmt.Sprintf("%d", int(math.Round(st.fraction*100)))
		if req.Lang() == "de" {
			percent += " %"
		} else {
			percent += "%"
		}
	}

	headerH := 0
	if a.label != "" || percent != "" {
		headerH = int(math.Round(s.Detail * 1.15))
	}
	barH := 0
	if st.bar && !ring {
		barH = barHeight(base, rule)
	}
	dateH := 0
	if date != "" {
		dateH = int(math.Round(s.Detail * 0.95))
	}

	dateOn, headerOn, barOn := date != "", headerH > 0, st.bar && !ring
	mainH := func() int {
		h := inner.Dy()
		if headerOn {
			h -= headerH + gap/2
		}
		if barOn {
			h -= barH + gap/2
		}
		if dateOn {
			h -= dateH + gap/2
		}
		return h
	}
	minMain := int(math.Round(base * 1.05))
	if ring {
		// A ring needs a bigger main area than the number. Drop the target
		// date and the header before the ring shrinks below its minimum.
		minMain = max(minMain, design.MinRingDiameter(s))
	}
	droppedHeader := false
	for mainH() < minMain {
		switch {
		case dateOn:
			dateOn = false
		case headerOn:
			headerOn = false
			droppedHeader = true
		case barOn:
			barOn = false
		default:
			// A cell too small for anything but a shrunk value.
		}
		if !dateOn && !headerOn && !barOn {
			break
		}
	}
	mainSpace := mainH()

	// A one-row cell has no room for a row of its own, but the label and the
	// value fit side by side. A ring keeps the main area, because a dropped
	// header can be the room that the ring needs.
	if a.style != styleRing && droppedHeader && !barOn && !dateOn && a.label != "" {
		drawInline(img, inner, a.label, value, s, gap)
		return nil
	}

	dateTop := inner.Max.Y
	if dateOn {
		dateTop -= dateH
	}
	barTop := inner.Max.Y
	if dateOn {
		barTop = dateTop - gap/2
	}
	barTop -= barH
	mainBottom := inner.Max.Y
	if barOn {
		mainBottom = barTop - gap/2
	} else if dateOn {
		mainBottom = dateTop - gap/2
	}

	y := inner.Min.Y
	if headerOn {
		drawHeader(img, inner, a.label, percent, s.Detail, gap)
		y += headerH + gap/2
	}
	if y > mainBottom {
		y = mainBottom
	}
	if mainSpace > 0 {
		drawMain(img, image.Rect(inner.Min.X, y, inner.Max.X, mainBottom), a, req, st, value, s, rule, gap, valueCap)
	}
	if barOn {
		design.DrawMeter(img, image.Rect(inner.Min.X, barTop, inner.Max.X, barTop+barH),
			design.Meter{Fraction: st.fraction}, rule)
	}
	if dateOn {
		size := math.Min(s.Detail, float64(dateH)*0.9)
		baseline := dateTop + int(math.Round(size))
		render.Text(img, date, inner.Max.X, baseline,
			render.Style{Size: size, Shrink: true}, inner.Dx(), color.Black, render.Right)
	}
	return nil
}

// drawInline puts the label on the left and the value on the right of a cell
// with a single row.
func drawInline(img *image.Paletted, r image.Rectangle, label, value string, s design.Scale, gap int) {
	if r.Empty() {
		return
	}
	size := math.Min(s.Title, float64(r.Dy())*0.9)
	if size < render.MinSize {
		size = render.MinSize
	}
	baseline := r.Min.Y + (r.Dy()+int(math.Round(size*0.72)))/2
	vw := render.Measure(value, size, true)
	render.Text(img, value, r.Max.X, baseline, render.Style{Size: size, Bold: true, Shrink: true}, r.Dx(), color.Black, render.Right)
	if room := r.Dx() - vw - gap; room > bodyPx(s.Body, labelRoomShare) {
		render.Text(img, label, r.Min.X, baseline, render.Style{Size: s.Detail, Shrink: true}, room, color.Black, render.Left)
	}
}

// drawMain paints the middle row: the ring, the tally marks or the value. A
// ring or a tally that does not fit falls back to the value, so the count
// never disappears. The value grows with the cell up to valueCap, while the
// ring, its label and the surrounding rows keep their role sizes (ADR 0210).
func drawMain(img *image.Paletted, r image.Rectangle, a *args, req *plugin.Request, st state, value string, s design.Scale, rule, gap int, valueCap float64) {
	switch a.style {
	case styleRing:
		ringValue, ringUnit := a.ringValue(req, st)
		ringScale := s
		ringScale.Hero = max(s.Hero, valueCap)
		if design.DrawProgressRing(img, r, design.ProgressRing{
			Fraction: st.fraction,
			Value:    ringValue,
			Unit:     ringUnit,
		}, ringScale) {
			return
		}
	case styleMarks:
		if marks := a.tallyMarks(st); marks > 0 && drawTally(img, r, marks, rule, s) {
			return
		}
	case styleDigital, styleLaunch:
		if text, ok := a.sevenSeg(st); ok && drawSevenSeg(img, r, text, s, valueCap) {
			return
		}
	}
	drawValue(img, r, value, s, rule, gap, st.passed, valueCap)
}

// sevenSeg returns the seven-segment text of a style. The digital style shows
// at least two day digits and falls back to the passed text after the target.
// The launch style pads days to four digits and keeps counting after the
// target with T+.
func (a *args) sevenSeg(st state) (string, bool) {
	switch a.style {
	case styleDigital:
		switch {
		case st.passed:
			return "", false
		case st.today:
			return "00", true
		case st.timed:
			return minuteClock(max(st.remain, time.Minute)), true
		}
		return fmt.Sprintf("%02d", max(st.days, 0)), true
	case styleLaunch:
		if st.passed {
			elapsed := a.now.Sub(a.target)
			if a.timed {
				if elapsed < 24*time.Hour {
					return "T+" + minuteClock(elapsed), true
				}
				return fmt.Sprintf("T+%04d", max(int(elapsed/(24*time.Hour)), 1)), true
			}
			return fmt.Sprintf("T+%04d", max(daysBetween(a.target, a.now), 1)), true
		}
		switch {
		case st.today:
			return "T-0000", true
		case st.timed:
			return "T-" + minuteClock(max(st.remain, time.Minute)), true
		}
		return fmt.Sprintf("T-%04d", max(st.days, 0)), true
	}
	return "", false
}

// minuteClock formats a duration as HH:MM of whole minutes.
func minuteClock(d time.Duration) string {
	total := max(int(d/time.Minute), 0)
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

// drawValue centers the main text in r and puts a tick in front of it after the
// target when there is room.
func drawValue(img *image.Paletted, r image.Rectangle, text string, s design.Scale, rule, gap int, passed bool, valueCap float64) {
	size := valueSize(text, r, s, valueCap, passed, gap)
	if passed {
		drawPassed(img, r, text, size, s, rule, gap)
		return
	}
	baseline := (r.Min.Y+r.Max.Y)/2 + int(math.Round(size*0.36))
	render.Text(img, text, r.Min.X+r.Dx()/2, baseline,
		render.Style{Size: size, Bold: true, Shrink: true}, r.Dx(), color.Black, render.Center)
}

// valueSize starts the main text at the hero role and grows it into r until
// it touches the width or valueCap. A passed text keeps room for its tick.
func valueSize(text string, r image.Rectangle, s design.Scale, valueCap float64, passed bool, gap int) float64 {
	size := math.Min(float64(r.Dy())*0.95, s.Hero)
	limit := math.Floor(math.Min(float64(r.Dy())*0.95, max(valueCap, s.Hero)))
	fits := func(candidate float64) bool {
		tw := render.Measure(text, candidate, true)
		if tw > r.Dx() {
			return false
		}
		if passed && tw+int(candidate*0.9)+gap > r.Dx() {
			return false
		}
		return true
	}
	if size >= limit || !fits(size) {
		return size
	}
	for next := math.Floor(size) + 1; next <= limit; next++ {
		if !fits(next) {
			break
		}
		size = next
	}
	return size
}

// ringValue splits the main text into the value and unit inside the ring. A
// day count separates; today, passed and the last day with a time of day keep
// the whole text.
func (a *args) ringValue(req *plugin.Request, st state) (string, string) {
	switch {
	case st.passed:
		return req.T("vorbei", "passed"), ""
	case st.today:
		return req.T("heute", "today"), ""
	case st.timed:
		return a.value(req, st), ""
	case st.days == 1:
		return "1", req.T("Tag", "day")
	}
	return fmt.Sprintf("%d", st.days), req.T("Tage", "days")
}

// maxMarkDays is the largest count that the widget draws as strokes. More
// days would not read as a countable set.
const maxMarkDays = 30

// minMarkHeight is the smallest stroke height that still reads as a mark. It
// follows the body text: 14 px at a body of 16 px.
func minMarkHeight(s design.Scale) int {
	return bodyPx(s.Body, markHeightShare)
}

// tallyMarks is the number of strokes for the state, or 0 when the widget
// keeps the number: the style is not marks, the day has come, the last day of
// a target with a time of day, or a count above maxMarkDays.
func (a *args) tallyMarks(st state) int {
	if a.style != styleMarks || st.passed || st.today || st.timed || st.days < 1 || st.days > maxMarkDays {
		return 0
	}
	return st.days
}

// tallyPlan is the geometry of a set of groups: the upright stroke height,
// their distance, the line thickness and the gaps between groups and rows.
type tallyPlan struct {
	height   int
	step     int
	stroke   int
	groupGap int
	rowGap   int
	rows     int
	cols     int
}

// tallyLayout finds the tallest strokes that fit groups into r. A group holds
// five marks: four uprights and a fifth across them.
func tallyLayout(groups int, r image.Rectangle, rule int, s design.Scale) (tallyPlan, bool) {
	if groups < 1 || r.Empty() {
		return tallyPlan{}, false
	}
	for height := r.Dy(); height >= minMarkHeight(s); height-- {
		p := tallyPlan{height: height}
		p.stroke = max(rule, int(math.Round(float64(height)*0.10)))
		p.step = max(int(math.Round(float64(height)*0.26)), p.stroke+2)
		p.groupGap = max(int(math.Round(float64(height)*0.60)), p.stroke*2)
		p.rowGap = max(int(math.Round(float64(height)*0.40)), p.stroke*2)
		groupW := 3*p.step + p.stroke
		over := markOverhang(p)
		for rows := 1; rows <= groups; rows++ {
			cols := (groups + rows - 1) / rows
			if (rows-1)*cols >= groups {
				// The last row would stay empty; a shorter plan fits too.
				continue
			}
			if rows*height+(rows-1)*p.rowGap > r.Dy() {
				continue
			}
			if cols*groupW+(cols-1)*p.groupGap+2*over > r.Dx() {
				continue
			}
			p.rows, p.cols = rows, cols
			return p, true
		}
	}
	return tallyPlan{}, false
}

// drawTally paints marks as groups of five in r and reports whether they fit.
// A cell too small keeps the number, so the count never disappears.
func drawTally(img *image.Paletted, r image.Rectangle, marks, rule int, s design.Scale) bool {
	if marks < 1 {
		return false
	}
	groups := (marks + 4) / 5
	p, ok := tallyLayout(groups, r, rule, s)
	if !ok {
		return false
	}
	groupW := 3*p.step + p.stroke
	over := markOverhang(p)
	totalH := p.rows*p.height + (p.rows-1)*p.rowGap
	y := r.Min.Y + (r.Dy()-totalH)/2
	for row := 0; row < p.rows; row++ {
		n := min(p.cols, groups-row*p.cols)
		rowW := n*groupW + (n-1)*p.groupGap + 2*over
		x := r.Min.X + (r.Dx()-rowW)/2 + over
		for g := 0; g < n; g++ {
			drawMarkGroup(img, x, y, p, min(5, marks-(row*p.cols+g)*5))
			x += groupW + p.groupGap
		}
		y += p.height + p.rowGap
	}
	return true
}

// markOverhang is how far the across stroke runs past the uprights at each
// side, so the stroke does not merge with the uprights in the corners.
func markOverhang(p tallyPlan) int {
	return max(p.stroke*2, p.step)
}

// drawMarkGroup paints one group: count upright strokes and, for five marks,
// the stroke across them. The across stroke runs past the uprights on both
// sides, so a group reads as one mark and not as five loose lines.
func drawMarkGroup(img *image.Paletted, x, y int, p tallyPlan, count int) {
	for i := 0; i < min(count, 4); i++ {
		render.Segment(img, x+i*p.step, y, x+i*p.step, y+p.height, p.stroke, false)
	}
	if count == 5 {
		over := markOverhang(p)
		render.Segment(img, x-over, y+p.height, x+3*p.step+over, y, p.stroke, false)
	}
}

// drawHeader puts the label on the left and the passed percentage on the
// right of the first line.
func drawHeader(img *image.Paletted, inner image.Rectangle, label, percent string, size float64, gap int) {
	baseline := inner.Min.Y + int(math.Round(size*0.95))
	rightW := 0
	if percent != "" {
		rightW = render.Measure(percent, size, false)
		render.Text(img, percent, inner.Max.X, baseline, render.Style{Size: size}, rightW+1, color.Black, render.Right)
	}
	if label == "" {
		return
	}
	room := inner.Dx() - rightW
	if rightW > 0 {
		room -= gap
	}
	render.Text(img, label, inner.Min.X, baseline, render.Style{Size: size, Shrink: true}, room, color.Black, render.Left)
}

// drawPassed centers the passed text in r and puts a tick in front of it when
// there is room.
func drawPassed(img *image.Paletted, r image.Rectangle, text string, size float64, s design.Scale, rule, gap int) {
	if r.Empty() || size < minText(s) {
		return
	}
	baseline := (r.Min.Y+r.Max.Y)/2 + int(math.Round(size*0.36))
	tw := render.Measure(text, size, true)
	if tw+int(size*0.9)+gap > r.Dx() {
		render.Text(img, text, r.Min.X+r.Dx()/2, baseline,
			render.Style{Size: size, Bold: true, Shrink: true}, r.Dx(), color.Black, render.Center)
		return
	}
	x := r.Min.X + (r.Dx()-tw)/2
	render.Text(img, text, x, baseline, render.Style{Size: size, Bold: true}, tw+1, color.Black, render.Left)
	ch := int(math.Round(size * 0.9))
	top := baseline - ch + ch/5
	checkmark(img, image.Rect(x-ch-gap, top, x-gap, top+ch), max(rule, int(math.Round(size*0.12))))
}

// checkmark draws a tick in r with the given stroke thickness.
func checkmark(img *image.Paletted, r image.Rectangle, thickness int) {
	if r.Empty() {
		return
	}
	w, h := r.Dx(), r.Dy()
	th := max(thickness, 2)
	x1, y1 := r.Min.X+w*15/100, r.Min.Y+h*55/100
	x2, y2 := r.Min.X+w*42/100, r.Min.Y+h*92/100
	x3, y3 := r.Max.X, r.Min.Y+h*8/100
	render.Segment(img, x1, y1, x2, y2, th, false)
	render.Segment(img, x2, y2, x3, y3, th, false)
}

// value is the main text: the days with their unit, hours and minutes on the
// last day, or heute/vorbei.
func (a *args) value(req *plugin.Request, st state) string {
	switch {
	case st.passed:
		return req.T("vorbei", "passed")
	case st.today:
		return req.T("heute", "today")
	case st.timed:
		h, m := int(st.remain.Hours()), int(st.remain.Minutes())%60
		switch {
		case h > 0 && m > 0:
			return fmt.Sprintf("%d %s %d %s", h, req.T("Std", "h"), m, req.T("Min", "min"))
		case h > 0:
			return fmt.Sprintf("%d %s", h, req.T("Std", "h"))
		default:
			return fmt.Sprintf("%d %s", max(m, 1), req.T("Min", "min"))
		}
	case st.days == 1:
		return fmt.Sprintf("1 %s", req.T("Tag", "day"))
	}
	return fmt.Sprintf("%d %s", st.days, req.T("Tage", "days"))
}
