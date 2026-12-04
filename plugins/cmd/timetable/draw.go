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
// same subject become one run, so the week grid draws one cell and the day list
// one line.
type run struct {
	first, last int
	subject     string
}

// runs returns the subjects of a day, Monday = 0, with adjacent equal subjects
// merged.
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
		for j+1 < len(subs) && strings.EqualFold(strings.TrimSpace(subs[j+1]), subject) {
			j++
		}
		out = append(out, run{first: i, last: j, subject: subject})
		i = j
	}
	return out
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

// timeRange is the start of the run and, for a merged run, its end.
func (c *child) timeRange(r run) string {
	start := c.periods[r.first]
	if r.last == r.first {
		return start
	}
	end := c.minutes[r.last] + c.duration
	return start + "–" + fmt.Sprintf("%02d:%02d", end/60%24, end%60)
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
		out[i] = c.timeRange(r) + " " + r.subject
	}
	return out
}

// day draws the timetable of today and the following days as a list: a day
// heading, then one line per period with the time and the subject. Consecutive
// periods with the same subject share one line. The current lesson is bold.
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
		current int
	}
	plans := make([]plan, days)
	lines := 0
	for i := range plans {
		day := today.AddDate(0, 0, i)
		runs := c.runs(weekdayIndex(day))
		plans[i] = plan{day: day, runs: runs, current: -1}
		if i == 0 {
			plans[i].current = c.currentPeriod(now)
		}
		lines++
		if len(runs) == 0 {
			lines++
		} else {
			lines += len(runs)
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
			whenW = max(whenW, render.Measure(c.timeRange(r), size, true))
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
		for _, r := range plan.runs {
			bold := plan.current >= r.first && plan.current <= r.last
			base := centered(y, lineH, size)
			render.TextAt(img, c.timeRange(r), area.Min.X+whenW-gap, base, size, true, color.Black, render.Right)
			textW := max(area.Dx()-whenW, 1)
			render.TextAt(img, render.Ellipsize(r.subject, size, bold, textW), area.Min.X+whenW, base, size, bold, color.Black, render.Left)
			y += lineH
		}
	}
	return nil
}

// week draws Monday to the selected day as a grid: the weekday and date as the
// heading, the period times in the left gutter and the subjects in the cells.
// Today's heading is inverted, and the cell of the current lesson is bold with
// a bar on its left. Adjacent equal subjects span one cell.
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

	// Shrink the type until the grid fits, but never below the page's minimum.
	floor := max(req.PtPx(6.3), float64(render.MinSize))
	size := max(design.NewScale(req.TextPx(w), area.Dy()).Tiny, floor)
	pad := max(int(req.PtPx(1.5)), 2)
	var lineH, headH, gutter, colW, rowH int
	for {
		lineH = int(size*1.15 + 0.5)
		headH = 2*lineH + pad
		gutter = render.Measure("00:00", size, false) + 2*pad
		colW = (area.Dx() - gutter) / n
		rowH = (area.Dy() - headH) / rows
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
	gridH := rows * rowH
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
	for i := 0; i <= n; i++ {
		render.VLine(img, x0+i*colW, gridTop, gridTop+gridH, 1)
	}
	for r := 1; r < rows; r++ {
		render.HLine(img, area.Min.X, gridTop+r*rowH, x0+gridW, 1)
	}
	for r := range rows {
		render.TextAt(img, c.periods[r], x0-pad, gridTop+r*rowH+rowH/2+int(size*0.36), size, false, color.Black, render.Right)
	}

	bar := max(2, int(size/5))
	for i := range n {
		for _, r := range runs[i] {
			cell := image.Rect(x0+i*colW+1, gridTop+r.first*rowH+1, x0+(i+1)*colW-1, gridTop+(r.last+1)*rowH-1)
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
			render.TextAt(img, render.Ellipsize(r.subject, size, bold, width), x, base, size, bold, color.Black, render.Left)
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
