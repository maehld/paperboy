package main

import (
	"fmt"
	"image"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// Shares of the base text for the widget layouts. They reproduce the former
// integer pixels at a body of 16 px and keep their branch when the body and
// the cell double (ADR 0208). The base text comes from the type scale, which
// keeps render.MinSize as the readability floor.
const (
	titleRowShare  = 0.95 // the title line of a feed row
	lineRowShare   = 0.75 // a meta or summary line of a feed row
	headerGapShare = 0.2  // between the header rule and the first row
	// headlineShare is the share of the room below the meta line that the
	// headline title takes, up to the hero role. headlineLead is the pitch of
	// one title line in its own size; the drawing and the line count use it
	// together.
	headlineShare = 0.32
	headlineLead  = 1.02
	// The headline caps its title at a count of lines: three with a summary,
	// four without. A count does not follow the scale.
	headlineLinesWithSummary = 3
	headlineLines            = 4
	// inkFloor is the least room that a share of the text keeps: one pixel.
	inkFloor = 1
)

// Render draws the feed list or the headline.
func (p *rss) Render(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	switch w.Widget {
	case "feed":
		return p.renderFeed(req, w, img)
	case "headline":
		return p.renderHeadline(req, w, img)
	}
	return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
}

func (p *rss) renderFeed(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	name := w.Arg().String("feed", "all")
	list, err := p.snap.entries(name)
	if err != nil {
		return err
	}
	mode, err := timeMode(w)
	if err != nil {
		return err
	}
	inner := img.Rect.Inset(w.Layout.PaddingPx)
	if inner.Empty() {
		return plugin.TooSmall(w)
	}
	scale := design.NewScale(req.TextPx(w), inner.Dy())
	base := scale.Body
	rule := max(w.Layout.RulePx, 1)
	muted := design.Muted(img)
	now := p.now(req)
	source := p.sourcesOn(w, name)

	if w.Arg().Bool("header", false) {
		title := name
		if name == "" || name == "all" {
			title = req.T("Alle Quellen", "All feeds")
		}
		size := scale.Detail
		render.Text(img, title, inner.Min.X, inner.Min.Y+int(size), render.Style{Size: size, Bold: true, Shrink: true}, inner.Dx(), render.Black, render.Left)
		inner.Min.Y += int(size * 1.6)
		render.HLine(img, inner.Min.X, inner.Min.Y, inner.Max.X, rule)
		inner.Min.Y += rule + headerGap(base)
	}
	if inner.Empty() {
		return plugin.TooSmall(w)
	}
	if len(list) == 0 {
		render.Text(img, req.T("Keine Meldungen", "No entries"), inner.Min.X, inner.Min.Y+int(base), render.Style{Size: base, Shrink: true}, inner.Dx(), render.Black, render.Left)
		return nil
	}

	metaSize := scale.Tiny
	sumSize := scale.Tiny
	lineStep := int(base * lineRowShare)
	summaries := w.Arg().Bool("summary", false)
	metaOn := mode != "none" || source

	fit := layoutFeed(inner, scale, list, metaOn, summaries, w.Arg().Int("items", 0))
	rows := fit.rows
	titleSize := fit.title
	titleH := int(titleSize * titleRowShare)
	row := inner.Dy() / rows
	withSummary := fit.summary

	y := inner.Min.Y
	for i := 0; i < rows; i++ {
		e := list[i]
		contentH := titleH + boolInt(metaOn)*lineStep
		if withSummary {
			contentH += lineStep
		}
		if i > 0 {
			render.HLine(img, inner.Min.X, y, inner.Max.X, rule)
		}
		baseline := y + max((row-contentH)/2, 0) + titleH
		title := render.Ellipsize(e.Title, titleSize, true, inner.Dx())
		render.Text(img, title, inner.Min.X, baseline, render.Style{Size: titleSize, Bold: true}, inner.Dx(), render.Black, render.Left)
		if metaOn {
			meta := p.entryMeta(e, now, mode, req, source)
			if meta != "" {
				baseline += lineStep
				render.Text(img, meta, inner.Min.X, baseline, render.Style{Size: metaSize}, inner.Dx(), muted, render.Left)
			}
		}
		if withSummary && e.Summary != "" {
			baseline += lineStep
			render.Text(img, render.Ellipsize(e.Summary, sumSize, false, inner.Dx()), inner.Min.X, baseline, render.Style{Size: sumSize}, inner.Dx(), muted, render.Left)
		}
		y += row
	}
	return nil
}

func (p *rss) renderHeadline(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	name := w.Arg().String("feed", "all")
	list, err := p.snap.entries(name)
	if err != nil {
		return err
	}
	mode, err := timeMode(w)
	if err != nil {
		return err
	}
	inner := img.Rect.Inset(w.Layout.PaddingPx)
	if inner.Empty() {
		return plugin.TooSmall(w)
	}
	scale := design.NewScale(req.TextPx(w), inner.Dy())
	base := scale.Body
	if len(list) == 0 {
		render.Text(img, req.T("Keine Meldungen", "No entries"), inner.Min.X, inner.Min.Y+int(base), render.Style{Size: base, Shrink: true}, inner.Dx(), render.Black, render.Left)
		return nil
	}
	e := list[0]
	muted := design.Muted(img)

	meta := strings.ToUpper(e.Source)
	if t := p.timeText(e.Time, p.now(req), mode, req); t != "" {
		meta += "  ·  " + t
	}
	metaSize := scale.Tiny
	render.Text(img, render.Ellipsize(meta, metaSize, false, inner.Dx()), inner.Min.X, inner.Min.Y+int(metaSize), render.Style{Size: metaSize}, inner.Dx(), muted, render.Left)

	y := inner.Min.Y + int(metaSize*1.7)
	if y >= inner.Max.Y {
		return nil
	}
	room := inner.Dy() - int(metaSize*1.7)

	// The title grows with the cell, up to the hero role. With a summary it
	// keeps a line of room free for it.
	summary := w.Arg().Bool("summary", true) && e.Summary != ""
	fit := fitHeadline(room, scale, summary)
	for _, line := range wrapLines(e.Title, fit.size, true, inner.Dx(), fit.maxLines) {
		next := y + int(fit.size*headlineLead)
		if next > inner.Max.Y {
			break
		}
		y = next
		render.Text(img, line, inner.Min.X, y, render.Style{Size: fit.size, Bold: true}, inner.Dx(), render.Black, render.Left)
	}

	if summary {
		ssize := scale.Tiny
		step := int(ssize * 1.35)
		y += int(base * 0.35)
		room := inner.Max.Y - y - int(base*0.3)
		if room >= step {
			for _, line := range wrapLines(e.Summary, ssize, false, inner.Dx(), min(room/step, 3)) {
				if y+step > inner.Max.Y-int(ssize*0.3) {
					break
				}
				y += step
				render.Text(img, line, inner.Min.X, y, render.Style{Size: ssize}, inner.Dx(), muted, render.Left)
			}
		}
	}
	return nil
}

// entryMeta joins the age and, when the list mixes feeds, the feed's name.
func (p *rss) entryMeta(e entry, now time.Time, mode string, req *plugin.Request, source bool) string {
	var parts []string
	if t := p.timeText(e.Time, now, mode, req); t != "" {
		parts = append(parts, t)
	}
	if source && e.Source != "" {
		parts = append(parts, e.Source)
	}
	return strings.Join(parts, "  ·  ")
}

// timeText renders the age of an entry the way the widget's time arg asks.
func (p *rss) timeText(t, now time.Time, mode string, req *plugin.Request) string {
	if mode == "none" || t.IsZero() {
		return ""
	}
	if mode == "clock" {
		return t.In(req.Location()).Format("15:04")
	}
	return relativeTime(t, now, req)
}

// relativeTime says how old an entry is: minutes, hours, "yesterday", a
// weekday within the last week, otherwise the date.
func relativeTime(t, now time.Time, req *plugin.Request) string {
	if t.IsZero() {
		return ""
	}
	lang := req.Lang()
	loc := req.Location()
	now = now.In(loc)
	d := now.Sub(t.In(loc))
	if d < 0 {
		d = 0
	}
	days := calendarDays(t.In(loc), now)
	switch {
	case d < time.Minute:
		return req.T("gerade eben", "just now")
	case d < time.Hour:
		return fmt.Sprintf(req.T("vor %d Min", "%d min ago"), int(d.Minutes()))
	case days == 0:
		return fmt.Sprintf(req.T("vor %d Std", "%d h ago"), int(d.Hours()))
	case days == 1:
		return req.T("gestern", "yesterday")
	case days < 7:
		return weekday(t.In(loc).Weekday(), lang)
	}
	return dateText(t.In(loc), now, lang)
}

// compactAge is the short form for character displays: 12m, 5h, 2d, then a
// date.
func compactAge(t, now time.Time, req *plugin.Request) string {
	if t.IsZero() {
		return ""
	}
	loc := req.Location()
	now = now.In(loc)
	d := now.Sub(t.In(loc))
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "0m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	days := calendarDays(t.In(loc), now)
	if days < 7 {
		return fmt.Sprintf("%dd", days)
	}
	return dateText(t.In(loc), now, req.Lang())
}

func calendarDays(t, now time.Time) int {
	a := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	b := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return int(b.Sub(a).Hours() / 24)
}

func weekday(d time.Weekday, lang string) string {
	names := weekdays[lang]
	if names == nil {
		names = weekdays["en"]
	}
	return names[int(d)]
}

var weekdays = map[string][]string{
	"de": {"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"},
	"en": {"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"},
}

func dateText(t, now time.Time, lang string) string {
	if lang == "de" {
		if t.Year() == now.Year() {
			return t.Format("02.01.")
		}
		return t.Format("02.01.06")
	}
	if t.Year() == now.Year() {
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2, 2006")
}

// titlesFit reports whether every title fits the width at this size.
func titlesFit(list []entry, size float64, width int) bool {
	for _, e := range list {
		if render.Measure(e.Title, size, true) > width {
			return false
		}
	}
	return true
}

// feedRowPitch is the natural pitch of a feed row: the title line plus one
// line for the meta and the summary each. The shares reproduce the former
// integer steps at a body of 16 px (15, 27 and 39 px) and double with the
// body, so a doubled cell keeps its row count. design.RowPitch fits one line
// of text, but a feed row stacks up to three, so the widget keeps its own
// pitch.
func feedRowPitch(base float64, lines int) int {
	return max(int(base*(titleRowShare+lineRowShare*float64(lines))), inkFloor)
}

// feedLayout is the row layout of the feed widget.
type feedLayout struct {
	rows    int
	title   float64
	summary bool
}

// layoutFeed fits a non-empty feed list into inner. All titles share one
// size: the largest that fits every visible title, down to the micro role.
// The pitch and the title size follow the base text, so the same logical cell
// keeps its rows, its titles and its summary at 100 % and 200 %.
func layoutFeed(inner image.Rectangle, scale design.Scale, list []entry, meta, summaries bool, limit int) feedLayout {
	lines := boolInt(meta) + boolInt(summaries)
	rows := inner.Dy() / feedRowPitch(scale.Body, lines)
	if limit > 0 {
		rows = min(rows, limit)
	}
	rows = min(rows, len(list))
	if rows < 1 {
		rows = 1
	}
	title := scale.Body
	for title > scale.Micro && !titlesFit(list[:rows], title, inner.Dx()) {
		title--
	}
	need := int(title*titleRowShare) + lines*int(scale.Body*lineRowShare)
	row := inner.Dy() / rows
	return feedLayout{rows: rows, title: title, summary: summaries && row >= need}
}

// headerGap is the space between the header rule and the first row.
func headerGap(base float64) int {
	return max(int(base*headerGapShare), inkFloor)
}

// headlineFit is the title size and line count of the headline widget.
type headlineFit struct {
	size     float64
	maxLines int
}

// fitHeadline returns the title size and the lines it may use in a cell with
// room pixels below the meta line. The size follows the room and the type
// scale; the line count uses the same pitch as the drawing, so it matches the
// lines that fit. A doubled cell with a doubled body gets the same lines at
// twice the pixel size.
func fitHeadline(room int, scale design.Scale, summary bool) headlineFit {
	capLines := headlineLines
	if summary {
		capLines = headlineLinesWithSummary
	}
	size := max(min(scale.Hero, float64(room)*headlineShare), scale.Body)
	step := max(int(size*headlineLead), inkFloor)
	maxLines := min(max(room/step, 1), capLines)
	return headlineFit{size: size, maxLines: maxLines}
}

// timeMode validates the widget's time arg.
func timeMode(w plugin.WidgetRequest) (string, error) {
	mode := w.Arg().String("time", "relative")
	for _, m := range timeModes {
		if mode == m {
			return mode, nil
		}
	}
	return "", fmt.Errorf("time: %q is not relative, clock or none", mode)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// wrapLines breaks s at spaces into at most maxLines lines of width pixels.
func wrapLines(s string, size float64, bold bool, width, maxLines int) []string {
	if maxLines < 1 {
		return nil
	}
	var lines []string
	line := ""
	for _, word := range strings.Fields(s) {
		try := word
		if line != "" {
			try = line + " " + word
		}
		if render.Measure(try, size, bold) <= width {
			line = try
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
		line = word
	}
	if line != "" {
		lines = append(lines, line)
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = render.Ellipsize(lines[maxLines-1]+"…", size, bold, width)
	}
	return lines
}
