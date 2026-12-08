package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// run is a subject over one or more consecutive periods. Two periods with the
// same subject and no break become one run, so the week grid draws one cell and
// a value one line.
type run struct {
	first, last int
	subject     string
}

// runs returns the subjects of a day, Monday = 0, with adjacent equal subjects
// merged when no break separates them.
func (c *child) runs(day int) []run {
	if day < 0 || day >= len(c.week) {
		return nil
	}
	subs := c.week[day]
	var out []run
	for i := 0; i < len(subs); i++ {
		subject := strings.TrimSpace(subs[i])
		if free(subject) {
			continue
		}
		j := i
		for j+1 < len(subs) && strings.EqualFold(strings.TrimSpace(subs[j+1]), subject) && !c.hasBreak(j) {
			j++
		}
		out = append(out, run{first: i, last: j, subject: subject})
		i = j
	}
	return out
}

// hasBreak reports whether a break separates period i from period i+1.
func (c *child) hasBreak(i int) bool {
	return c.breakMinutes(i) > 0
}

// breakMinutes is the length of the break between period i and period i+1.
func (c *child) breakMinutes(i int) int {
	if i < 0 || i+1 >= len(c.minutes) {
		return 0
	}
	return max(c.minutes[i+1]-(c.minutes[i]+c.duration), 0)
}

// endTime is the end of the last lesson of a day, or "–" for a free day.
func (c *child) endTime(runs []run) string {
	if len(runs) == 0 {
		return "–"
	}
	return clock(c.minutes[runs[len(runs)-1].last] + c.duration)
}

// clock formats minutes since midnight as HH:MM.
func clock(minutes int) string {
	return fmt.Sprintf("%02d:%02d", minutes/60%24, minutes%60)
}

// breakHeight maps a break to pixels on the time axis, at least two pixels.
func breakHeight(gap, duration, row int) int {
	if gap <= 0 || duration <= 0 || row <= 0 {
		return 0
	}
	return max(minBarPx, int(math.Round(float64(gap)/float64(duration)*float64(row))))
}

// free reports whether a slot means no lesson.
func free(s string) bool {
	switch strings.TrimSpace(s) {
	case "", "-", "–", "—":
		return true
	}
	return false
}

// currentPeriod is the index of the period that contains t, or -1. The caller
// checks that t is on the day it draws.
func (c *child) currentPeriod(t time.Time) int {
	m := t.Hour()*60 + t.Minute()
	for i, start := range c.minutes {
		if m >= start && m < start+c.duration {
			return i
		}
	}
	return -1
}

// startTime is the start of the run. The values show it with the number of
// periods, because a merged run ends at the last period.
func (c *child) startTime(r run) string {
	return c.periods[r.first]
}

// subjectText is the subject with its period count when a run covers more than
// one period: "2× Mathe". A line break becomes a space, because the values
// carry one line per lesson.
func (c *child) subjectText(r run) string {
	subject := strings.ReplaceAll(r.subject, "\n", " ")
	if n := r.last - r.first + 1; n > 1 {
		return fmt.Sprintf("%d× %s", n, subject)
	}
	return subject
}

// dayLines is the text variant of a day: one line per lesson, with the start
// time and the subject.
func (p *timetable) dayLines(c *child, offset int, now time.Time) []string {
	day := midnight(now).AddDate(0, 0, offset)
	runs := c.runs(weekdayIndex(day))
	if len(runs) == 0 {
		return []string{p.noSchool(day)}
	}
	out := make([]string, len(runs))
	for i, r := range runs {
		out[i] = c.startTime(r) + " " + c.subjectText(r)
	}
	return out
}

// The week grid takes its thresholds from the body text, so the same page
// chooses the same branch at 100 % and 200 % (ADR 0208). Each share
// reproduces the former absolute value at a body of 16 px, so the 100 %
// output is unchanged.
const (
	minGridWidthShare  = 5.0   // 80 px at body 16
	minGridHeightShare = 2.5   // 40 px at body 16
	textFloorShare     = 0.4   // the smallest text that still reads in a cell
	padShare           = 0.1   // a tenth of the body text
	minPadShare        = 0.125 // 2 px at body 16, the former padding floor
	minColumnShare     = 1.5   // 24 px at body 16, the narrowest subject column
	minRowGapShare     = 0.125 // 2 px at body 16 between a row's text and edge
)

// The bar and the line are deliberate ink tokens: a shorter bar or line would
// vanish, so they do not follow the type scale.
const (
	minInkPx = 1
	minBarPx = 2
)

// bodyPx returns a share of the body text in whole pixels, rounded and never
// below one pixel.
func bodyPx(body, share float64) int {
	return max(minInkPx, int(math.Round(body*share)))
}

// weekMinimum is the smallest inner area that holds the week grid.
func weekMinimum(body float64) (width, height int) {
	return bodyPx(body, minGridWidthShare), bodyPx(body, minGridHeightShare)
}

// weekTextFloor is the smallest text the grid shrinks to. render.MinSize is
// the readability floor: below it the renderer draws no text.
func weekTextFloor(body float64) float64 {
	return max(body*textFloorShare, float64(render.MinSize))
}

// weekPadding is the inner padding of the grid from the body text: a tenth
// of the body, and never less than the former two-pixel floor.
func weekPadding(body float64) int {
	return max(bodyPx(body, padShare), bodyPx(body, minPadShare))
}

// weekColumnMin is the narrowest subject column that still reads.
func weekColumnMin(body float64) int {
	return bodyPx(body, minColumnShare)
}

// weekRowGap is the gap between a row's text and its edge.
func weekRowGap(body float64) int {
	return bodyPx(body, minRowGapShare)
}

// week draws the selected days as a grid: the weekday and date as the heading,
// the period times in the left gutter and the subjects in the cells. The first
// column is the start day or today. A day without a lesson keeps its column and
// shows "Frei" across the whole body. Today's heading is inverted, and the cell
// of the current lesson is bold with a bar on its left. Adjacent equal subjects
// span one cell when no break separates them; a break is a gray bar across the
// grid. The outer right edge and the line below the footer stay open, like the
// row lines that start left of the gutter.
func (p *timetable) week(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	area := img.Rect.Inset(w.Layout.PaddingPx)
	body := req.TextPx(w)
	if minW, minH := weekMinimum(body); area.Dx() < minW || area.Dy() < minH {
		return plugin.TooSmall(w)
	}
	c, err := p.childFor(w.Arg())
	if err != nil {
		return err
	}
	n := min(max(w.Arg().Int("days", 5), 1), 7)
	now := p.now.In(p.loc)
	today := midnight(now)
	first, err := weekStart(today, strings.ToLower(w.Arg().String("start", "mon")))
	if err != nil {
		return err
	}

	columns := make([]time.Time, n)
	runs := make([][]run, n)
	rows := 0
	todayCol := -1
	lineRatio := 1.0
	for i := range columns {
		columns[i] = first.AddDate(0, 0, i)
		runs[i] = c.runs(weekdayIndex(columns[i]))
		if columns[i].Equal(today) {
			todayCol = i
		}
		for _, r := range runs[i] {
			rows = max(rows, r.last+1)
			lines := len(strings.Split(r.subject, "\n"))
			span := r.last - r.first + 1
			lineRatio = max(lineRatio, float64(lines)/float64(span))
		}
	}
	if rows == 0 {
		return p.emptyWeek(req, w, img, area)
	}

	// The breaks are part of the time axis: a lesson is one unit and a break is
	// its length in lesson units. Without the bars, the rows share the height.
	ranges := w.Arg().String("times", "start") == "range"
	showBreaks := w.Arg().Bool("breaks", true)
	gapUnits := 0.0
	if showBreaks {
		for r := 0; r < rows-1; r++ {
			gapUnits += float64(c.breakMinutes(r)) / float64(c.duration)
		}
	}

	// Shrink the type until the grid fits, but never below the page's minimum.
	showEnd := w.Arg().Bool("end", true)
	floor := weekTextFloor(body)
	scale := design.NewScale(body, area.Dy())
	size := max(scale.Micro, floor)
	pad := weekPadding(body)
	colMin := weekColumnMin(body)
	rowGap := weekRowGap(body)
	gutterSample := "00:00"
	if ranges {
		gutterSample = "00:00–00:00"
	}
	var lineH, headH, footH, gutter, colW, rowH int
	breakPx := make([]int, rows)
	for {
		lineH = int(size*1.15 + 0.5)
		headH = 2*lineH + pad
		footH = 0
		if showEnd {
			footH = lineH
		}
		gutter = render.Measure(gutterSample, size, false) + 2*pad
		colW = (area.Dx() - gutter) / n
		// Keep the subject text readable in the column. The Sticky's small
		// physical width otherwise ellipsizes even "Deutsch".
		if maxByCol := float64(colW) * 0.20; size > maxByCol {
			if next := max(maxByCol, floor); next < size {
				size = next
				continue
			}
		}
		rowH = int(float64(area.Dy()-headH-footH) / (float64(rows) + gapUnits))
		total := rows * rowH
		for r := 0; r < rows-1; r++ {
			breakPx[r] = 0
			if showBreaks {
				breakPx[r] = breakHeight(c.breakMinutes(r), c.duration, rowH)
			}
			total += breakPx[r]
		}
		if colW >= colMin && float64(rowH) >= lineRatio*float64(lineH) && rowH >= int(size)+rowGap && total <= area.Dy()-headH-footH {
			break
		}
		if size <= floor {
			return plugin.TooSmall(w)
		}
		size = max(size*0.9, floor)
	}

	x0 := area.Min.X + gutter
	gridTop := area.Min.Y + headH
	gridW := n * colW
	// ys[r] is the top of row r; a break adds its band between two rows.
	ys := make([]int, rows+1)
	ys[0] = gridTop
	for r := 0; r < rows; r++ {
		ys[r+1] = ys[r] + rowH
		if r < rows-1 {
			ys[r+1] += breakPx[r]
		}
	}
	current := c.currentPeriod(now)
	// todayCol was found with the runs above.

	// Headings: weekday and date, today inverted.
	for i := range n {
		day := columns[i]
		cell := image.Rect(x0+i*colW, area.Min.Y, x0+(i+1)*colW, gridTop)
		ink := color.Color(color.Black)
		if day.Equal(today) {
			render.FillSolid(img, cell.Inset(1))
			ink = color.White
		}
		top := area.Min.Y + (headH-2*lineH)/2
		cx := cell.Min.X + colW/2
		render.Text(img, p.weekday(day), cx, top+lineH-int(size*0.25), render.Style{Size: size, Bold: true, Shrink: true}, colW-2, ink, render.Center)
		render.Text(img, p.shortDate(day), cx, top+2*lineH-int(size*0.25), render.Style{Size: size, Shrink: true}, colW-2, ink, render.Center)
	}

	// Grid lines, then the cells paint over the lines inside a merged run. The
	// outer right edge stays open, like the row lines that start left of the
	// gutter.
	render.HLine(img, area.Min.X, gridTop-1, x0+gridW, 1)
	for r := 0; r < rows; r++ {
		for i := 0; i < n; i++ {
			render.VLine(img, x0+i*colW, ys[r], ys[r]+rowH, 1)
		}
	}
	for r := 1; r < rows; r++ {
		if !showBreaks || !c.hasBreak(r-1) {
			render.HLine(img, area.Min.X, ys[r], x0+gridW, 1)
		}
	}
	for r := 0; r < rows-1; r++ {
		if breakPx[r] > 0 {
			render.Fill(img, image.Rect(area.Min.X, ys[r]+rowH, x0+gridW, ys[r]+rowH+breakPx[r]), "shade")
		}
	}
	for r := range rows {
		label := c.periods[r]
		if ranges {
			label += "–" + clock(c.minutes[r]+c.duration)
		}
		render.TextAt(img, label, x0-pad, ys[r]+rowH/2+int(size*0.36), size, false, color.Black, render.Right)
	}

	// A day without a lesson keeps its column. White out the lines and break
	// bars inside it, then write "Frei" across the whole body.
	for i := range n {
		if len(runs[i]) > 0 {
			continue
		}
		body := image.Rect(x0+i*colW+1, gridTop, x0+(i+1)*colW-1, ys[rows])
		render.FillColor(img, body, color.White)
		render.VLine(img, x0+i*colW, gridTop, ys[rows], 1)
		if i+1 < n {
			render.VLine(img, x0+(i+1)*colW, gridTop, ys[rows], 1)
		}
		emptySize := max(min(scale.Hero, float64(body.Dy())*0.6), floor)
		base := body.Min.Y + body.Dy()/2 + int(emptySize*0.36)
		render.Text(img, p.text("Frei", "Free"), body.Min.X+body.Dx()/2, base,
			render.Style{Size: emptySize, Bold: true, Shrink: true}, body.Dx()-2*pad, color.Black, render.Center)
	}

	bar := max(minBarPx, int(size/5))
	for i := range n {
		for _, r := range runs[i] {
			cell := image.Rect(x0+i*colW+1, ys[r.first]+1, x0+(i+1)*colW-1, ys[r.last]+rowH-1)
			if r.last > r.first {
				render.FillColor(img, cell, color.White)
			}
			bold := i == todayCol && current >= r.first && current <= r.last
			x, width := cell.Min.X+pad, cell.Dx()-2*pad
			if bold {
				render.FillSolid(img, image.Rect(cell.Min.X, cell.Min.Y, cell.Min.X+bar, cell.Max.Y))
				x += bar + pad/2
				width -= bar + pad/2
			}
			if width <= 0 {
				continue
			}
			lines := strings.Split(r.subject, "\n")
			lh := int(size*1.15 + 0.5)
			top := cell.Min.Y + (cell.Dy()-len(lines)*lh)/2
			for k, line := range lines {
				base := top + (k+1)*lh - int(size*0.25)
				render.TextAt(img, render.Ellipsize(line, size, bold, width), x+width/2, base, size, bold, color.Black, render.Center)
			}
		}
	}
	if showEnd {
		footTop := ys[rows]
		// The footer hangs below the last row line, like the headings stand
		// above the first one, so no line closes it at the bottom.
		render.HLine(img, area.Min.X, footTop, x0+gridW, 1)
		for i := 0; i < n; i++ {
			render.VLine(img, x0+i*colW, footTop, footTop+footH, 1)
		}
		base := footTop + footH/2 + int(size*0.36)
		render.TextAt(img, p.text("Ende", "End"), x0-pad, base, size, true, color.Black, render.Right)
		for i := 0; i < n; i++ {
			cx := x0 + i*colW + colW/2
			render.Text(img, c.endTime(runs[i]), cx, base, render.Style{Size: size, Bold: true, Shrink: true}, colW-2, color.Black, render.Center)
		}
	}
	return nil
}

// emptyWeek draws the message of a week without any lesson.
func (p *timetable) emptyWeek(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted, area image.Rectangle) error {
	body := req.TextPx(w)
	size := max(design.NewScale(body, area.Dy()).Body, weekTextFloor(body))
	render.Text(img, p.text("Kein Unterricht", "No school"), area.Min.X+area.Dx()/2, area.Min.Y+area.Dy()/2, render.Style{Size: size, Shrink: true}, area.Dx(), color.Black, render.Center)
	return nil
}

// weekStart returns the first column: the named weekday of the current
// Monday-based week, or today. Monday is the start of the week.
func weekStart(today time.Time, start string) (time.Time, error) {
	if start == "today" {
		return today, nil
	}
	day := dayIndex(start)
	if day < 0 {
		return time.Time{}, fmt.Errorf("start: expected mon..sun or today, got %q", start)
	}
	return today.AddDate(0, 0, day-weekdayIndex(today)), nil
}

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// weekday is the short name of the day in the request's language.
func (p *timetable) weekday(day time.Time) string {
	names, ok := weekdayNames[p.lang]
	if !ok {
		names = weekdayNames["en"]
	}
	return names[weekdayIndex(day)]
}

var weekdayNames = map[string][7]string{
	"de": {"Mo", "Di", "Mi", "Do", "Fr", "Sa", "So"},
	"en": {"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"},
}

// shortDate is the date line of a column heading.
func (p *timetable) shortDate(day time.Time) string {
	if p.lang == "de" {
		return fmt.Sprintf("%d.%d.", day.Day(), int(day.Month()))
	}
	return fmt.Sprintf("%s %d", day.Month().String()[:3], day.Day())
}

// noSchool is the message of a day without a subject.
func (p *timetable) noSchool(day time.Time) string {
	if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		return p.text("Wochenende", "Weekend")
	}
	return p.text("Kein Unterricht", "No school")
}
