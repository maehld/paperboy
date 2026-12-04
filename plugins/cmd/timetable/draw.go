package main

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// run is a subject over one or more consecutive periods. Two periods with the
// same subject and no break become one run, so the week grid draws one cell and
// the day list one line.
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
	return i >= 0 && i+1 < len(c.minutes) && c.minutes[i+1] > c.minutes[i]+c.duration
}

// gap reports whether a break separates two runs.
func (c *child) gap(prev, next run) bool {
	return c.minutes[next.first] > c.minutes[prev.last]+c.duration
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

// startTime is the start of the run. The day list shows it with the number of
// periods, because a merged run ends at the last period.
func (c *child) startTime(r run) string {
	return c.periods[r.first]
}

// subjectText is the subject with its period count when a run covers more than
// one period: "2× Mathe".
func (c *child) subjectText(r run) string {
	if n := r.last - r.first + 1; n > 1 {
		return fmt.Sprintf("%d× %s", n, r.subject)
	}
	return r.subject
}

// dayLines is the text variant of the day widget: one line per period, with
// the time range and the subject.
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

// day draws the timetable of today and the following days as a list: a day
// heading, then one line per period with the time and the subject. Consecutive
// periods with the same subject share one line when no break separates them; a
// break is a gray bar. The current lesson is bold.
func (p *timetable) day(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	area := img.Rect.Inset(w.Style.Padding)
	if area.Dx() < 60 || area.Dy() < 24 {
		return plugin.TooSmall(w)
	}
	c, err := p.childFor(w.Arg())
	if err != nil {
		return err
	}
	days := min(max(w.Arg().Int("days", 1), 1), 3)
	now := p.now.In(p.loc)
	today := midnight(now)

	type plan struct {
		day     time.Time
		runs    []run
		gaps    []bool // gaps[i] is a break before runs[i]
		current int
	}
	plans := make([]plan, days)
	lines := 0
	for i := range plans {
		day := today.AddDate(0, 0, i)
		runs := c.runs(weekdayIndex(day))
		gaps := make([]bool, len(runs))
		for j := 1; j < len(runs); j++ {
			gaps[j] = c.gap(runs[j-1], runs[j])
		}
		plans[i] = plan{day: day, runs: runs, gaps: gaps, current: -1}
		if i == 0 {
			plans[i].current = c.currentPeriod(now)
		}
		lines++
		if len(runs) == 0 {
			lines++
			continue
		}
		for j := range runs {
			if gaps[j] {
				lines++
			}
			lines++
		}
	}

	scale := design.NewScale(req.TextPx(w), area.Dy())
	lineH := area.Dy() / lines
	size := max(min(scale.Body, float64(lineH)*0.62), req.PtPx(6.3), float64(render.MinSize))
	if float64(lineH) < size*1.1 {
		return plugin.TooSmall(w)
	}
	whenW := 0
	for _, plan := range plans {
		for _, r := range plan.runs {
			whenW = max(whenW, render.Measure(c.startTime(r), size, true))
		}
	}
	gap := 0
	if whenW > 0 {
		gap = int(size * 0.6)
		whenW += gap
		if area.Dx()-whenW < 20 {
			return plugin.TooSmall(w)
		}
	}

	y := area.Min.Y
	for i, plan := range plans {
		if i > 0 && w.Style.Rule > 0 {
			render.HLine(img, area.Min.X, y, area.Max.X, w.Style.Rule)
		}
		render.TextAt(img, p.dayLabel(plan.day, today), area.Min.X, centered(y, lineH, size), size, true, color.Black, render.Left)
		y += lineH
		if len(plan.runs) == 0 {
			render.TextAt(img, p.noSchool(plan.day), area.Min.X, centered(y, lineH, size), size, false, color.Black, render.Left)
			y += lineH
			continue
		}
		for j, r := range plan.runs {
			if j > 0 && plan.gaps[j] {
				h := max(2, int(size*0.35))
				top := y + (lineH-h)/2
				render.Fill(img, image.Rect(area.Min.X, top, area.Max.X, top+h), "shade")
				y += lineH
			}
			bold := plan.current >= r.first && plan.current <= r.last
			base := centered(y, lineH, size)
			render.TextAt(img, c.startTime(r), area.Min.X+whenW-gap, base, size, true, color.Black, render.Right)
			textW := max(area.Dx()-whenW, 1)
			render.TextAt(img, render.Ellipsize(c.subjectText(r), size, bold, textW), area.Min.X+whenW, base, size, bold, color.Black, render.Left)
			y += lineH
		}
	}
	return nil
}

// week draws Monday to the selected day as a grid: the weekday and date as the
// heading, the period times in the left gutter and the subjects in the cells.
// Today's heading is inverted, and the cell of the current lesson is bold with
// a bar on its left. Adjacent equal subjects span one cell when no break
// separates them; a break is a gray bar across the grid.
func (p *timetable) week(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	area := img.Rect.Inset(w.Style.Padding)
	if area.Dx() < 80 || area.Dy() < 40 {
		return plugin.TooSmall(w)
	}
	c, err := p.childFor(w.Arg())
	if err != nil {
		return err
	}
	n := min(max(w.Arg().Int("days", 5), 1), 7)
	now := p.now.In(p.loc)
	today := midnight(now)
	monday := today.AddDate(0, 0, -weekdayIndex(today))

	runs := make([][]run, n)
	rows := 0
	for i := range runs {
		runs[i] = c.runs(i)
		for _, r := range runs[i] {
			rows = max(rows, r.last+1)
		}
	}
	if rows == 0 {
		return p.emptyWeek(req, w, img, area)
	}

	// Count the breaks between the shown rows, so the bands fit.
	breaks := 0
	for r := 0; r < rows-1; r++ {
		if c.hasBreak(r) {
			breaks++
		}
	}

	// Shrink the type until the grid fits, but never below the page's minimum.
	floor := max(req.PtPx(6.3), float64(render.MinSize))
	size := max(design.NewScale(req.TextPx(w), area.Dy()).Micro, floor)
	pad := max(int(req.PtPx(1.5)), 2)
	var lineH, breakH, headH, gutter, colW, rowH int
	for {
		lineH = int(size*1.15 + 0.5)
		breakH = max(2, int(size*0.28+0.5))
		headH = 2*lineH + pad
		gutter = render.Measure("00:00", size, false) + 2*pad
		colW = (area.Dx() - gutter) / n
		rowH = (area.Dy() - headH - breaks*breakH) / rows
		if colW >= 24 && rowH >= lineH && rowH >= int(size)+2 {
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
		if r < rows-1 && c.hasBreak(r) {
			ys[r+1] += breakH
		}
	}
	current := c.currentPeriod(now)
	todayCol := weekdayIndex(today)

	// Headings: weekday and date, today inverted.
	for i := range n {
		day := monday.AddDate(0, 0, i)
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

	// Grid lines, then the cells paint over the lines inside a merged run.
	render.HLine(img, area.Min.X, gridTop-1, x0+gridW, 1)
	for r := 0; r < rows; r++ {
		for i := 0; i <= n; i++ {
			render.VLine(img, x0+i*colW, ys[r], ys[r]+rowH, 1)
		}
	}
	for r := 1; r < rows; r++ {
		if !c.hasBreak(r - 1) {
			render.HLine(img, area.Min.X, ys[r], x0+gridW, 1)
		}
	}
	for r := 0; r < rows-1; r++ {
		if c.hasBreak(r) {
			render.Fill(img, image.Rect(area.Min.X, ys[r]+rowH, x0+gridW, ys[r]+rowH+breakH), "shade")
		}
	}
	for r := range rows {
		render.TextAt(img, c.periods[r], x0-pad, ys[r]+rowH/2+int(size*0.36), size, false, color.Black, render.Right)
	}

	bar := max(2, int(size/5))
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
			base := cell.Min.Y + cell.Dy()/2 + int(size*0.36)
			text := render.Ellipsize(c.subjectText(r), size, bold, width)
			render.TextAt(img, text, x+width/2, base, size, bold, color.Black, render.Center)
		}
	}
	return nil
}

// emptyWeek draws the message of a week without any lesson.
func (p *timetable) emptyWeek(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted, area image.Rectangle) error {
	size := max(design.NewScale(req.TextPx(w), area.Dy()).Body, req.PtPx(6.3), float64(render.MinSize))
	render.Text(img, p.text("Kein Unterricht", "No school"), area.Min.X+area.Dx()/2, area.Min.Y+area.Dy()/2, render.Style{Size: size, Shrink: true}, area.Dx(), color.Black, render.Center)
	return nil
}

// centered is the text baseline of one line that starts at top.
func centered(top, lineH int, size float64) int {
	return top + lineH/2 + int(size*0.36)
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

// dayLabel names a day of the day widget.
func (p *timetable) dayLabel(day, today time.Time) string {
	switch {
	case day.Equal(today):
		return p.text("Heute", "Today")
	case day.Equal(today.AddDate(0, 0, 1)):
		return p.text("Morgen", "Tomorrow")
	}
	if p.lang == "de" {
		return fmt.Sprintf("%s, %d.%d.", p.weekday(day), day.Day(), int(day.Month()))
	}
	return fmt.Sprintf("%s, %s %d", p.weekday(day), day.Month().String()[:3], day.Day())
}

// noSchool is the message of a day without a subject.
func (p *timetable) noSchool(day time.Time) string {
	if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		return p.text("Wochenende", "Weekend")
	}
	return p.text("Kein Unterricht", "No school")
}
