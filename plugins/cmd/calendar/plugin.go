package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// stderr receives the log lines; tests replace it to inspect them.
var stderr io.Writer = os.Stderr

// calendarPlugin draws the calendar widgets "agenda", "month" and "week".
type calendarPlugin struct {
	plugin.Demand

	opts options
	loc  *time.Location
	lang string
	now  time.Time

	events    []event  // snapshot for the current request
	calendars []string // the names of the loaded calendars, for the widget filter

	mu              sync.Mutex
	loaded          []event
	loadedCalendars []string
	at              time.Time
	loadErr         error
	ready           chan struct{} // closed after the first load
}

// Start loads the calendars in the background, right away and then every
// -refresh, and reports a change when the events differ.
func (p *calendarPlugin) Start(ctx context.Context, notify func(widgets ...string)) {
	if p.ready == nil {
		p.ready = make(chan struct{})
	}
	go func() {
		first := true
		var last string
		var lastWarnings string
		var next time.Time
		for {
			if !next.IsZero() {
				if !p.Wait(ctx, 0) {
					return
				}
				if wait := time.Until(next); wait > 0 {
					select {
					case <-ctx.Done():
						return
					case <-time.After(wait):
					}
					continue
				}
			}
			b, warnings, err := p.load(ctx)
			p.mu.Lock()
			if err != nil {
				p.loadErr = err
				fmt.Fprintln(stderr, "calendar:", err)
			} else {
				p.loaded, p.loadedCalendars, p.at, p.loadErr = b.Events, b.Calendars, time.Now(), nil
			}
			p.mu.Unlock()
			if err == nil {
				logCalendarWarnings(&lastWarnings, warnings, os.Stderr)
				sum, _ := json.Marshal(b.Events)
				if !first && string(sum) != last {
					notify()
				}
				last = string(sum)
			}
			if first {
				close(p.ready)
				first = false
			}
			next = time.Now().Add(p.opts.refresh)
		}
	}()
}

// load reads all sources for a window that starts a week before the first of
// the month, so the month grid shows past days too.
func (p *calendarPlugin) load(ctx context.Context) (branch, []string, error) {
	o := p.opts
	local := time.Now().In(o.location)
	from := midnight(local).AddDate(0, 0, -(local.Day() - 1 + 7))
	o.days = max(o.days, 42) + local.Day() - 1 + 7
	o.maxEvents = max(o.maxEvents, 1000)
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	return collect(ctx, o, newClient(o.user, o.password), from)
}

// logCalendarWarnings prints the sorted warnings when the set changed, so a
// repeated refresh stays quiet.
func logCalendarWarnings(last *string, warnings []string, out io.Writer) {
	key := strings.Join(warnings, "\n")
	if key == *last {
		return
	}
	*last = key
	for _, w := range warnings {
		fmt.Fprintln(out, "calendar:", w)
	}
}

func (p *calendarPlugin) Describe() plugin.Description {
	image := []string{plugin.KindImage}
	calendars := plugin.Arg{Type: "list", Description: "only these calendars; default all"}
	if choices := p.calendarChoices(); len(choices) > 0 {
		calendars.Enum = choices
	}
	valueArgs := p.valueArgs(true)
	return plugin.Description{
		Title:   "Calendar",
		Version: version(),
		Config:  configKeys,
		// Values give a text page the agenda, the birthdays and the week
		// without a widget (ADR 0111). They read the arguments of the widget
		// they replace (ADR 0120).
		Values: []plugin.ValueSpec{
			{Name: "agenda", Title: "Upcoming events", Type: plugin.ValueText, Args: valueArgs},
			{Name: "birthdays", Title: "Next birthdays", Type: plugin.ValueText, Args: valueArgs},
			{Name: "week", Title: "The next seven days", Type: plugin.ValueText, Args: valueArgs},
			{Name: "next", Title: "Next event", Type: plugin.ValueText, Args: valueArgs},
			{Name: "next-at", Title: "Next event at", Type: plugin.ValueTimestamp, Args: valueArgs},
		},
		Widgets: []plugin.WidgetInfo{
			{
				Widget: "agenda", Title: "Upcoming events", Kinds: image,
				MinWidth: 160, MinHeight: 80,
				Args: map[string]plugin.Arg{
					"location":   {Type: "bool", Default: false, Description: "append the location to the title"},
					"headings":   {Type: "bool", Default: true, Description: "day headings"},
					"days":       {Type: "int", Description: "days to show starting today, 1 to the configured days (clamped); default: the configured days"},
					"empty":      {Type: "bool", Description: "show days without events with \"No events\"; default true when days is set"},
					"past_today": {Type: "bool", Default: false, Description: "show the events of today that have ended in gray, struck through on one-bit panels"},
					"age":        {Type: "bool", Default: false, Description: "append the age of birthdays from the configured birthday calendars"},
					"more":       {Type: "bool", Default: true, Description: "show \"+N more\" for upcoming events that did not fit"},
					"calendars":  calendars,
				},
			},
			{
				Widget: "birthdays", Title: "Next birthdays", Kinds: image,
				MinWidth: 160, MinHeight: 80,
				Args: map[string]plugin.Arg{
					"headings":  {Type: "bool", Default: true, Description: "day headings"},
					"days":      {Type: "int", Description: "days to show starting today, 1 to the loaded window (the configured days, but at least the month grid's 42 days); default: the loaded window"},
					"more":      {Type: "bool", Default: true, Description: "show \"+N more\" for birthdays that did not fit"},
					"calendars": calendars,
				},
			},
			{
				Widget: "month", Title: "Month grid", Kinds: image,
				MinWidth: 210, MinHeight: 160,
				Args: map[string]plugin.Arg{
					"titles":    {Type: "bool", Default: true, Description: "event titles in the day cells when they fit; otherwise up to four blocks in a row, one per event"},
					"more":      {Type: "bool", Default: true, Description: "show \"+N\" for events that did not fit; false fills the day cells with titles"},
					"calendars": calendars,
				},
			},
			{
				Widget: "week", Title: "Week view", Kinds: image,
				MinWidth: 320, MinHeight: 160,
				Args: map[string]plugin.Arg{
					"days":      {Type: "int", Default: 7, Description: "number of day columns, 1 to 14 (5 for a work week); text displays show as many days as lines"},
					"start":     {Type: "string", Default: "week", Description: "first column: week = start of the week (Monday for German, Sunday otherwise), today = today (default week; today on text displays)", Enum: []any{"week", "today"}},
					"more":      {Type: "bool", Default: true, Description: "show \"+N more\" for events that did not fit"},
					"calendars": calendars,
				},
			},
		},
	}
}

// valueArgs is the union of the arguments the values read: a values request
// carries one argument set for several values (ADR 0120). withChoices adds the
// calendar enum for the editor; checking a request does not need it, because
// eventsFor already rejects an unknown calendar.
func (p *calendarPlugin) valueArgs(withChoices bool) map[string]plugin.Arg {
	calendars := plugin.Arg{Type: "list", Description: "only these calendars; default all"}
	if withChoices {
		if choices := p.calendarChoices(); len(choices) > 0 {
			calendars.Enum = choices
		}
	}
	return map[string]plugin.Arg{
		"days":      {Type: "int", Description: "days from today, 1 to the loaded window; default the configured days"},
		"headings":  {Type: "bool", Default: true, Description: "day headings"},
		"start":     {Type: "string", Default: "week", Description: "first day of the week: week = Monday for German, Sunday otherwise, today = today", Enum: []any{"week", "today"}},
		"age":       {Type: "bool", Default: false, Description: "append the age of birthdays"},
		"location":  {Type: "bool", Default: false, Description: "append the location to the title"},
		"empty":     {Type: "bool", Description: "show days without events with \"No events\"; default true when days is set"},
		"more":      {Type: "bool", Default: true, Description: "show \"+N more\" for events that did not fit"},
		"calendars": calendars,
	}
}

// calendarChoices lists the loaded calendar names for the widget arg's enum,
// so the editors offer one check box per calendar. Before the first load it
// falls back to the configured names and waits for the load when those are
// empty too.
func (p *calendarPlugin) calendarChoices() []any {
	p.mu.Lock()
	ready := p.ready
	names := append([]string(nil), p.loadedCalendars...)
	if len(names) == 0 {
		names = append([]string(nil), p.opts.calendars...)
		if len(p.opts.holidays) > 0 {
			holiday := holidayCalendarName(p.opts.language)
			found := false
			for _, n := range names {
				if strings.EqualFold(n, holiday) {
					found = true
					break
				}
			}
			if !found {
				names = append(names, holiday)
			}
		}
	}
	p.mu.Unlock()
	if len(names) == 0 && ready != nil {
		select {
		case <-ready:
		case <-time.After(10 * time.Second):
		}
		p.mu.Lock()
		names = append([]string(nil), p.loadedCalendars...)
		p.mu.Unlock()
	}
	if len(names) == 0 {
		return nil
	}
	out := make([]any, len(names))
	for i, name := range names {
		out[i] = name
	}
	return out
}

// ValidateConfig checks the calendar config without loading calendars
// (ADR 0267).
func (p *calendarPlugin) ValidateConfig(cfg plugin.Values, req *plugin.Request) error {
	if _, errs := parseConfig(cfg, req.Lang(), req.Location()); len(errs) > 0 {
		return errs
	}
	return nil
}

// Configure reads the config section; the calendars load in Start.
func (p *calendarPlugin) Configure(cfg plugin.Values, req *plugin.Request) error {
	if req.Version != 0 && req.Version < 9 {
		return fmt.Errorf("calendar needs Paperboy protocol 9 or newer; this Paperboy reports %d", req.Version)
	}
	o, err := parseConfig(cfg, req.Lang(), req.Location())
	if err != nil {
		return err
	}
	p.opts = o
	if p.ready == nil {
		p.ready = make(chan struct{})
	}
	return nil
}

// MaxAge lets Paperboy reuse the images for 15 minutes: changed calendars
// are reported as events, and ended events leave the agenda within that time.
func (p *calendarPlugin) MaxAge(*plugin.Request) time.Duration { return 15 * time.Minute }

func (p *calendarPlugin) Prepare(req *plugin.Request) error {
	p.loc = req.Location()
	p.lang = req.Language
	if p.lang != "de" {
		p.lang = "en"
	}
	p.now = req.Now
	if p.now.IsZero() {
		p.now = time.Now()
	}
	select {
	case <-p.ready:
	case <-time.After(10 * time.Second):
		return fmt.Errorf("calendars are still loading")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.loaded == nil && p.loadErr != nil {
		return p.loadErr
	}
	if p.loadErr != nil && p.opts.staleAfter > 0 && !p.at.IsZero() {
		if age := time.Since(p.at); age > p.opts.staleAfter {
			return fmt.Errorf("calendar data is stale: last update %s ago: %w", age.Round(time.Second), p.loadErr)
		}
	}
	p.events = p.loaded
	p.calendars = p.loadedCalendars
	return nil
}

func (p *calendarPlugin) Render(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	switch w.Widget {
	case "agenda", "birthdays":
		return p.agenda(req, w, img)
	case "month":
		return p.month(req, w, img)
	case "week":
		return p.week(req, w, img)
	default:
		return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
	}
}

// NextChange reports the earliest deterministic moment the rendered widget can
// change (ADR 0265). It reads the same arguments as Render, so different
// calendars, days and cells get their own boundary. Unpredictable CalDAV
// changes stay under the plan ceiling.
func (p *calendarPlugin) NextChange(req *plugin.Request, w plugin.WidgetRequest) time.Time {
	now := p.now
	if now.IsZero() {
		now = req.Now
	}
	if now.IsZero() {
		return time.Time{}
	}
	now = now.In(p.loc)
	switch w.Widget {
	case "agenda", "birthdays":
		return p.nextAgendaChange(w, now)
	case "month":
		return p.nextMonthChange(w, now)
	case "week":
		return p.nextWeekChange(w, now)
	default:
		return time.Time{}
	}
}

// nextAgendaChange returns the next event start, event end or local midnight
// that can change the agenda or birthdays output. The range and filter follow
// widgetArgs; hidden lines may make the hint earlier than the visible change.
func (p *calendarPlugin) nextAgendaChange(w plugin.WidgetRequest, now time.Time) time.Time {
	opts, err := p.widgetArgs(w, true)
	if err != nil {
		return time.Time{}
	}
	today := midnight(now)
	next := today.AddDate(0, 0, 1)
	horizon := today.AddDate(0, 0, opts.days)
	for _, e := range p.parsed(opts.events) {
		if opts.birthdays && !p.birthday(e) {
			continue
		}
		if !e.start.Before(horizon) {
			continue
		}
		if ended(e, now) && (!opts.pastToday || !e.end.After(today)) {
			continue
		}
		if e.start.After(now) && e.start.Before(next) {
			next = e.start
		}
		if e.end.After(now) && e.end.Before(next) {
			next = e.end
		}
	}
	return next
}

// nextWeekChange is local midnight. The today marker moves then, and a week
// that starts at today rolls to the next day. The grid does not mark ended
// events, so event boundaries within a day do not change it.
func (p *calendarPlugin) nextWeekChange(w plugin.WidgetRequest, now time.Time) time.Time {
	if _, err := p.eventsFor(w); err != nil {
		return time.Time{}
	}
	return midnight(now).AddDate(0, 0, 1)
}

// nextMonthChange returns local midnight or an event end before it, when the
// month grid marks an event as ended.
func (p *calendarPlugin) nextMonthChange(w plugin.WidgetRequest, now time.Time) time.Time {
	events, err := p.eventsFor(w)
	if err != nil {
		return time.Time{}
	}
	today := midnight(now)
	next := today.AddDate(0, 0, 1)
	for _, e := range p.parsed(events) {
		if e.end.After(now) && e.end.Before(next) {
			next = e.end
		}
	}
	return next
}

// agendaValue answers the agenda or the birthdays as one line per record for
// a text page (ADR 0111): day headings, times and titles, without a width.
func (p *calendarPlugin) agendaValue(w plugin.WidgetRequest) ([]string, error) {
	opts, err := p.widgetArgs(w, true)
	if err != nil {
		return nil, err
	}
	// A text page cannot strike a line, so the value never shows the events of
	// today that already ended.
	opts.pastToday = false
	lines, _ := p.agendaLines(100, opts)
	if len(lines) == 0 {
		return []string{p.emptyText(opts)}, nil
	}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		switch {
		case l.heading:
			out = append(out, l.text+":")
		case l.when != "":
			out = append(out, shortWhen(l.when)+" "+p.lineText(l, false))
		default:
			out = append(out, p.lineText(l, false))
		}
	}
	return out, nil
}

// weekValue answers the week as one line per day for a text page.
func (p *calendarPlugin) weekValue(w plugin.WidgetRequest) ([]string, error) {
	evs, err := p.eventsFor(w)
	if err != nil {
		return nil, err
	}
	return p.weekLines(w, evs), nil
}

// Values answers the declared values of a text page (ADR 0111). agenda,
// birthdays and week carry one line per record; next and next-at name the
// first event that has not ended.
func (p *calendarPlugin) Values(req *plugin.Request) (map[string]plugin.Value, error) {
	if err := req.ValueArgs.Check(p.valueArgs(false)); err != nil {
		return nil, err
	}
	w := plugin.WidgetRequest{Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 40, Height: 7}}, Args: req.ValueArgs}
	out := make(map[string]plugin.Value, len(req.Values))
	for _, name := range req.Values {
		switch name {
		case "agenda", "birthdays":
			w.Widget = name
			lines, err := p.agendaValue(w)
			if err != nil {
				return nil, err
			}
			out[name] = plugin.TextValue(strings.Join(lines, "\n"))
		case "week":
			w.Widget = "week"
			lines, err := p.weekValue(w)
			if err != nil {
				return nil, err
			}
			out[name] = plugin.TextValue(strings.Join(lines, "\n"))
		case "next", "next-at":
			evs, err := p.eventsFor(w)
			if err != nil {
				return nil, err
			}
			e, ok := p.nextEvent(evs)
			if !ok {
				out[name] = plugin.TextValue("–")
				continue
			}
			if name == "next" {
				out[name] = plugin.TextValue(strings.TrimSpace(e.title))
				continue
			}
			out[name] = plugin.TimestampValue(e.start)
		default:
			return nil, fmt.Errorf("%w %q", plugin.ErrUnknownValue, name)
		}
	}
	return out, nil
}

// nextEvent is the event that ends last in the future, so an ongoing event
// counts as next.
func (p *calendarPlugin) nextEvent(events []event) (parsedEvent, bool) {
	now := p.now.In(p.loc)
	var best parsedEvent
	found := false
	for _, e := range p.parsed(events) {
		ongoing := e.end.After(now) || (e.end.Equal(e.start) && !e.start.Before(now))
		if !ongoing {
			continue
		}
		if !found || e.start.Before(best.start) {
			best, found = e, true
		}
	}
	return best, found
}

// shortWhen keeps the time column of a text agenda narrow.
func shortWhen(s string) string {
	switch s {
	case "ganztägig", "all day":
		return "*"
	}
	return s
}

func (p *calendarPlugin) text(de, en string) string {
	if p.lang == "de" {
		return de
	}
	return en
}

// ---- agenda ----

// The time column of an all-day birthday or holiday on image displays.
const (
	birthdayIcon = "🎂"
	holidayIcon  = "📅"
)

type agendaLine struct {
	heading  bool
	event    bool
	past     bool // an event of today that already ended
	running  bool // a timed event that has started and not ended yet
	summary  bool // the "+N more" line, without a time column
	when     string
	icon     string // image time column: a glyph instead of the all-day text
	text     string // title, or the heading or the "no events" text
	note     string // heading only: the past events the cell hides
	location string // appended to the title when the cell asks for it
	age      int    // birthday age in years, 0 when unknown
}

// lead is the time column of a line on an image display. A birthday or holiday
// shows its icon instead of the all-day text; a weekday prefix stays.
func (p *calendarPlugin) lead(l agendaLine) string {
	if l.icon == "" {
		return l.when
	}
	if l.when == "" {
		return l.icon
	}
	allDay := p.text("ganztägig", "all day")
	if prefix, ok := strings.CutSuffix(l.when, allDay); ok {
		if prefix = strings.TrimSpace(prefix); prefix != "" {
			return prefix + " " + l.icon
		}
		return l.icon
	}
	return l.when
}

// lineText returns what a cell shows for an event line; text displays put the
// age in parentheses to keep the line short.
func (p *calendarPlugin) lineText(l agendaLine, wide bool) string {
	text := l.text
	if l.age > 0 {
		if wide {
			text += " " + fmt.Sprintf(p.text("wird %d", "turns %d"), l.age)
		} else {
			text += fmt.Sprintf(" (%d)", l.age)
		}
	}
	if l.location != "" {
		text += " · " + l.location
	}
	return text
}

// agendaTextFor fits the title and its detail into width. The title stays;
// the location and the age drop before the title gets an ellipsis. It reports
// whether the title had to be shortened.
func (p *calendarPlugin) agendaTextFor(l agendaLine, size float64, bold bool, width int) (string, bool) {
	text := p.lineText(l, true)
	if render.Measure(text, size, bold) <= width {
		return text, false
	}
	if l.location != "" {
		l.location = ""
		text = p.lineText(l, true)
		if render.Measure(text, size, bold) <= width {
			return text, false
		}
	}
	if l.age > 0 {
		l.age = 0
		text = p.lineText(l, true)
		if render.Measure(text, size, bold) <= width {
			return text, false
		}
	}
	return render.Ellipsize(l.text, size, bold, width), true
}

type parsedEvent struct {
	start, end time.Time
	first      time.Time // DTSTART of the series; the birth date of a birthday
	allDay     bool
	title      string
	location   string
	calendar   string
	birthday   bool
	holiday    bool
}

func (p *calendarPlugin) parsed(events []event) []parsedEvent {
	var out []parsedEvent
	for _, e := range events {
		s, err1 := time.Parse(time.RFC3339, e.Start)
		en, err2 := time.Parse(time.RFC3339, e.End)
		if err1 != nil {
			continue
		}
		if err2 != nil || en.Before(s) {
			en = s
		}
		first, err := time.Parse(time.RFC3339, e.First)
		if err != nil {
			first = s
		}
		out = append(out, parsedEvent{start: s, end: en, first: first, allDay: e.AllDay, title: e.Title, location: e.Location, calendar: e.Calendar, birthday: e.Birthday, holiday: e.Holiday})
	}
	return out
}

// ended reports whether the event has ended before now. A zero-length event
// that starts now has not ended yet.
func ended(e parsedEvent, now time.Time) bool {
	return !e.end.After(now) && !(e.end.Equal(e.start) && !e.start.Before(now))
}

// birthday reports whether an event is a birthday: either the CardDAV contacts
// already marked it, or it belongs to one of the configured birthday
// calendars, matched by display name like the calendars section.
func (p *calendarPlugin) birthday(e parsedEvent) bool {
	if e.birthday {
		return true
	}
	for _, name := range p.opts.birthdays {
		if strings.EqualFold(strings.TrimSpace(name), e.calendar) {
			return true
		}
	}
	return false
}

// birthdayAge returns the age a person turns on the day of the occurrence. The
// year comes from DTSTART of the recurring series, which the Apple and
// Nextcloud birthday calendars carry. It reports false for other calendars,
// implausible years and the day of birth itself.
func (p *calendarPlugin) birthdayAge(e parsedEvent) (int, bool) {
	if !p.birthday(e) || e.first.IsZero() {
		return 0, false
	}
	year := e.first.In(p.loc).Year()
	age := e.start.In(p.loc).Year() - year
	if year < 1900 || age < 1 || age > 130 {
		return 0, false
	}
	return age, true
}

func (p *calendarPlugin) agenda(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	rule := max(w.Layout.RulePx, 1)
	area := img.Rect.Inset(w.Layout.PaddingPx)
	// The rows fill the cell at the display type's row role. More height shows
	// more rows; no argument forces a count (ADR 0216, 0218).
	role := req.RowPx(w)
	pitch := design.RowPitch(role, rule)
	if area.Empty() || area.Dy() < pitch {
		return plugin.TooSmall(w)
	}
	scale := design.NewScale(req.TextPx(w), area.Dy())
	rows, size := area.Dy()/pitch, role

	opts, err := p.widgetArgs(w, rows > 1)
	if err != nil {
		return err
	}
	all, _, inline := p.agendaLayout(rows, opts, area, size)
	if len(all) == 0 {
		// An empty cell centers its message at the natural row pitch.
		rowH, top := design.PlaceRows(area.Dy(), 1, size, rule)
		baseline := area.Min.Y + top + rowH/2 + int(size*0.36)
		render.Text(img, p.emptyText(opts), area.Min.X+area.Dx()/2, baseline,
			render.Style{Size: size, Shrink: true}, area.Dx(), color.Black, render.Center)
		return nil
	}
	if len(all) < rows {
		// A short list keeps its natural pitch and centers its block.
		rows = len(all)
	}
	rowH, top := design.PlaceRows(area.Dy(), max(rows, 1), size, rule)

	// The shared row owns the columns, the day heading and the secondary ink.
	// The titles are fitted here, so the style keeps the size that FitRows
	// chose.
	styleRows := make([]design.Row, len(all))
	for i, l := range all {
		styleRows[i] = design.Row{Heading: l.heading, Lead: p.lead(l), LeadBold: l.running}
	}
	st, ok := design.MeasureRows(area, styleRows, scale, design.RowOptions{Role: size, Rule: rule, Fixed: true})
	if !ok {
		return plugin.TooSmall(w)
	}
	noteSize := min(st.Meta, size)
	note, noteWidth := "", 0
	if inline != "" {
		note = strings.TrimPrefix(inline, "· ")
		noteWidth = render.Measure(inline, noteSize, false) + int(size*0.6)
	}
	for i, l := range all {
		box := image.Rect(area.Min.X, area.Min.Y+top+i*rowH, area.Max.X, area.Min.Y+top+(i+1)*rowH)
		switch {
		case l.heading:
			design.DrawRow(img, box, design.Row{Heading: true, Title: l.text, Note: l.note},
				st, i > 0 && rule > 0)
		case l.summary:
			baseline := box.Min.Y + box.Dy()/2 + int(noteSize*0.36)
			text := render.Ellipsize(l.text, noteSize, false, area.Dx())
			render.TextAt(img, text, area.Min.X, baseline, noteSize, false, color.Black, render.Left)
		default:
			width := st.TitleWidth(area.Dx())
			lineNote := ""
			if i == len(all)-1 && note != "" {
				width -= noteWidth
				lineNote = note
			}
			text, _ := p.agendaTextFor(l, size, l.running, width)
			design.DrawRow(img, box, design.Row{
				Lead: p.lead(l), Title: text, LeadBold: l.running, TitleBold: l.running,
				Muted: l.past, Note: lineNote,
			}, st, false)
		}
	}
	return nil
}

// agendaLayout fits the agenda into a cell of lines lines: it returns the lines
// to draw, the width of the time column and the "+N more" summary when that one
// goes behind the last line instead of taking a line of its own.
func (p *calendarPlugin) agendaLayout(lines int, o agendaOpts, area image.Rectangle, size float64) ([]agendaLine, int, string) {
	gap := int(size * 0.6)
	columns := func(all []agendaLine) (whenW, textX int) {
		for _, l := range all {
			if lead := p.lead(l); !l.heading && lead != "" {
				whenW = max(whenW, render.Measure(lead, size, l.running))
			}
		}
		whenW = min(whenW, area.Dx()/2)
		textX = area.Min.X
		if whenW > 0 {
			textX += whenW + gap
		}
		return whenW, textX
	}

	// A heading is only worth a line when another one is left for the events it
	// introduces, otherwise a small cell would show the day and claim that it
	// has no events.
	all, hidden := p.agendaLines(lines, o)
	if len(all) == 0 {
		return nil, 0, ""
	}
	whenW, textX := columns(all)
	// The summary follows the last event when it fits next to it without cutting
	// the title. Otherwise it needs a line of its own, and only a cell with more
	// than one line has one to spare.
	var inline string
	if hidden > 0 && o.more {
		more := p.moreText(hidden)
		// The separator matches the location that titles carry.
		behind := "· " + more
		switch {
		case p.agendaMoreFits(all[len(all)-1], behind, size, gap, area.Max.X-textX):
			inline = behind
		case lines > 1:
			all, hidden = p.agendaLines(lines-1, o)
			whenW, textX = columns(all)
			if hidden > 0 {
				all = append(all, agendaLine{summary: true, text: p.moreText(hidden)})
			}
		}
	}
	return all, whenW, inline
}

// moreText counts the events that did not fit.
func (p *calendarPlugin) moreText(n int) string {
	return fmt.Sprintf(p.text("+%d weitere", "+%d more"), n)
}

// pastText counts the ended events of today that did not fit.
func (p *calendarPlugin) pastText(n int) string {
	if p.lang == "de" {
		if n == 1 {
			return "+1 vergangener"
		}
		return fmt.Sprintf("+%d vergangene", n)
	}
	return fmt.Sprintf("+%d past", n)
}

// agendaMoreFits reports whether the summary fits behind the line without
// cutting its title; day headings and free days do not take one. The detail
// of the line drops first, as it does in the cell.
func (p *calendarPlugin) agendaMoreFits(l agendaLine, more string, size float64, gap, width int) bool {
	if !l.event {
		return false
	}
	_, cut := p.agendaTextFor(l, size, l.running, width-gap-render.Measure(more, size, false))
	return !cut
}

// agendaOpts are the arguments of one agenda widget.
type agendaOpts struct {
	headings, location bool
	age                bool // append the age of birthdays
	more               bool // show "+N more" for events that did not fit
	birthdays          bool // only events of the configured birthday calendars
	days               int  // days from today, 1 to the configured days
	empty              bool // show days without events
	pastToday          bool // keep the events of today that ended
	events             []event
}

// agendaArgs reads the agenda arguments; days is clamped to 1..configured days.
func (p *calendarPlugin) agendaArgs(a plugin.Values, headings bool) agendaOpts {
	limit := max(p.opts.days, 1)
	_, set := a["days"]
	return agendaOpts{
		headings:  a.Bool("headings", headings),
		location:  a.Bool("location", false),
		age:       a.Bool("age", false),
		more:      a.Bool("more", true),
		days:      min(max(a.Int("days", limit), 1), limit),
		empty:     a.Bool("empty", set),
		pastToday: a.Bool("past_today", false),
	}
}

// widgetArgs reads the arguments of the agenda or the birthdays widget and
// narrows the events to the calendars it asks for.
func (p *calendarPlugin) widgetArgs(w plugin.WidgetRequest, headings bool) (agendaOpts, error) {
	evs, err := p.eventsFor(w)
	if err != nil {
		return agendaOpts{}, err
	}
	var o agendaOpts
	if w.Widget == "birthdays" {
		o = p.birthdayArgs(w.Arg(), headings)
	} else {
		o = p.agendaArgs(w.Arg(), headings)
	}
	o.events = evs
	return o, nil
}

// eventsFor narrows the loaded events to the widget's calendars argument. An
// unknown name is an error that lists the available calendars, so a renamed
// calendar does not silently leave an empty cell. CheckEnums already rejects
// it once the describe answer carries the enum; this also covers the phase
// before the first load, when the enum is still missing.
func (p *calendarPlugin) eventsFor(w plugin.WidgetRequest) ([]event, error) {
	wanted := w.Arg().Strings("calendars")
	if len(wanted) == 0 {
		return p.events, nil
	}
	known := make(map[string]bool, len(p.calendars))
	for _, name := range p.calendars {
		known[strings.ToLower(strings.TrimSpace(name))] = true
	}
	picked := make(map[string]bool, len(wanted))
	for _, name := range wanted {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" {
			continue
		}
		if !known[key] {
			return nil, fmt.Errorf("calendar %q not found; available: %s", strings.TrimSpace(name), strings.Join(p.calendars, ", "))
		}
		picked[key] = true
	}
	if len(picked) == 0 {
		return p.events, nil
	}
	out := make([]event, 0, len(p.events))
	for _, e := range p.events {
		if picked[strings.ToLower(strings.TrimSpace(e.Calendar))] {
			out = append(out, e)
		}
	}
	return out, nil
}

// birthdayArgs reads the arguments of the birthdays widget: only birthdays,
// always with the age and never a day without one. The window reaches as far as
// the loaded events do, which is at least the 42 days the month grid needs.
func (p *calendarPlugin) birthdayArgs(a plugin.Values, headings bool) agendaOpts {
	limit := max(p.opts.days, 42)
	return agendaOpts{
		birthdays: true,
		age:       true,
		headings:  a.Bool("headings", headings),
		more:      a.Bool("more", true),
		days:      min(max(a.Int("days", limit), 1), limit),
	}
}

// emptyText is the message of a cell without events to show.
func (p *calendarPlugin) emptyText(o agendaOpts) string {
	if o.birthdays {
		return p.text("Keine Geburtstage", "No birthdays")
	}
	return p.text("Keine Termine", "No events")
}

// agendaFit is one agendaList result: the lines the cell shows and the events
// it hides.
type agendaFit struct {
	lines          []agendaLine
	hiddenPast     int // ended events of today that did not fit
	hiddenUpcoming int // events that have not ended and did not fit
	shown          int // event lines in lines, past and upcoming
}

// agendaLines returns at most maxLines lines and the number of upcoming events
// that did not fit. Neither a day heading nor a day without events may use the
// last line of a small cell while events are left, otherwise the cell would
// report that there are none.
func (p *calendarPlugin) agendaLines(maxLines int, o agendaOpts) ([]agendaLine, int) {
	fit := p.agendaList(maxLines, o)
	if fit.shown == 0 && fit.hiddenPast+fit.hiddenUpcoming > 0 {
		if o.headings {
			o.headings = false
			fit = p.agendaList(maxLines, o)
		}
		if fit.shown == 0 && o.empty {
			o.empty = false
			fit = p.agendaList(maxLines, o)
		}
	}
	return fit.lines, fit.hiddenUpcoming
}

// agendaList builds the agenda lines, cuts them to maxLines and counts the
// events that did not fit and those that did.
func (p *calendarPlugin) agendaList(maxLines int, o agendaOpts) agendaFit {
	headings, location := o.headings, o.location
	now := p.now.In(p.loc)
	today := midnight(now)
	type dated struct {
		parsedEvent
		day   time.Time
		empty bool
		past  bool
	}
	var upcoming []dated
	horizon := today.AddDate(0, 0, o.days)
	events := o.events
	if events == nil {
		events = p.events
	}
	for _, e := range p.parsed(events) {
		if o.birthdays && !p.birthday(e) {
			continue
		}
		if !e.start.Before(horizon) {
			continue
		}
		ended := ended(e, now)
		// A past event stays only when the cell asks for it and the event
		// ended today; an ended event of an earlier day is not part of today.
		if ended && (!o.pastToday || !e.end.After(today)) {
			continue
		}
		day := midnight(e.start.In(p.loc))
		if day.Before(today) {
			day = today
		}
		upcoming = append(upcoming, dated{parsedEvent: e, day: day, past: ended})
	}
	if o.empty {
		busy := map[time.Time]bool{}
		for _, d := range upcoming {
			busy[d.day] = true
		}
		for i := range o.days {
			if day := today.AddDate(0, 0, i); !busy[day] {
				upcoming = append(upcoming, dated{day: day, empty: true})
			}
		}
	}
	sort.SliceStable(upcoming, func(i, j int) bool {
		a, b := upcoming[i], upcoming[j]
		if !a.day.Equal(b.day) {
			return a.day.Before(b.day)
		}
		if a.empty != b.empty {
			return a.empty
		}
		if a.allDay != b.allDay {
			return a.allDay
		}
		return a.start.Before(b.start)
	})
	var all []agendaLine
	var lastDay time.Time
	for _, d := range upcoming {
		if headings && !d.day.Equal(lastDay) {
			all = append(all, agendaLine{heading: true, text: p.dayLabel(d.day, today)})
			lastDay = d.day
		}
		if d.empty {
			line := agendaLine{text: p.emptyText(o)}
			if !headings && !d.day.Equal(today) {
				line.when = weekday(d.day, p.lang)
			}
			all = append(all, line)
			continue
		}
		running := !d.allDay && !d.past && !d.start.After(now)
		line := agendaLine{event: true, past: d.past, running: running, when: p.when(d.parsedEvent, d.day, today, headings), text: strings.TrimSpace(d.title)}
		if d.allDay {
			switch {
			case p.birthday(d.parsedEvent):
				line.icon = birthdayIcon
			case d.holiday:
				line.icon = holidayIcon
			}
		}
		if o.birthdays && headings {
			// The day heading already names the date; a birthday is all-day.
			line.when = ""
		}
		if location && strings.TrimSpace(d.location) != "" {
			line.location = strings.TrimSpace(d.location)
		}
		if o.age {
			if age, ok := p.birthdayAge(d.parsedEvent); ok {
				line.age = age
			}
		}
		all = append(all, line)
	}
	// A past line gives way only while the visible lines show no upcoming
	// event. A cell with room for both keeps today's past events and cuts the
	// list at the end instead, so the checkbox does not cost the context it
	// explains. A cell that holds only past events keeps them.
	hiddenPast := 0
	for len(all) > maxLines && !hasUpcoming(all[:maxLines]) && hasUpcoming(all[maxLines:]) {
		drop := -1
		for i := range all {
			if all[i].past {
				drop = i
				break
			}
		}
		if drop < 0 {
			break
		}
		all = append(all[:drop], all[drop+1:]...)
		hiddenPast++
	}
	keep := len(all)
	if keep > maxLines {
		keep = maxLines
		for keep > 0 && all[keep-1].heading {
			keep--
		}
	}
	hiddenUpcoming := 0
	for _, l := range all[keep:] {
		if !l.event {
			continue
		}
		if l.past {
			hiddenPast++
		} else {
			hiddenUpcoming++
		}
	}
	shown := 0
	for _, l := range all[:keep] {
		if l.event {
			shown++
		}
	}
	// The hidden past events belong above the list, so today's heading names
	// them instead of the bottom summary, which counts upcoming events only.
	if hiddenPast > 0 {
		label := p.dayLabel(today, today)
		for i := range all[:keep] {
			if all[i].heading && all[i].text == label {
				all[i].note = p.pastText(hiddenPast)
				break
			}
		}
	}
	return agendaFit{lines: all[:keep], hiddenPast: hiddenPast, hiddenUpcoming: hiddenUpcoming, shown: shown}
}

// hasUpcoming reports whether the lines hold an event that has not ended.
func hasUpcoming(lines []agendaLine) bool {
	for _, l := range lines {
		if l.event && !l.past {
			return true
		}
	}
	return false
}

func (p *calendarPlugin) when(e parsedEvent, day, today time.Time, headings bool) string {
	allDay := p.text("ganztägig", "all day")
	var w string
	switch {
	case e.allDay:
		w = allDay
	case e.start.In(p.loc).Before(day):
		end := e.end.In(p.loc)
		if end.Before(day.AddDate(0, 0, 1)) {
			w = p.text("bis ", "until ") + end.Format("15:04")
		} else {
			w = allDay
		}
	default:
		w = e.start.In(p.loc).Format("15:04")
	}
	if !headings && !day.Equal(today) {
		w = weekday(day, p.lang) + " " + w
	}
	return w
}

func (p *calendarPlugin) dayLabel(day, today time.Time) string {
	switch {
	case day.Equal(today):
		return p.text("Heute", "Today")
	case day.Equal(today.AddDate(0, 0, 1)):
		return p.text("Morgen", "Tomorrow")
	}
	if p.lang == "de" {
		return fmt.Sprintf("%s, %d.%d.", weekday(day, p.lang), day.Day(), int(day.Month()))
	}
	return fmt.Sprintf("%s, %s %d", weekday(day, p.lang), day.Month().String()[:3], day.Day())
}

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// ---- month ----

var monthNames = map[string][12]string{
	"de": {"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"},
	"en": {"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
}

// The month grid takes its minimum size, the width that keeps a title line
// and its event bars from the page's body text, so the same logical cell picks
// the same branch at 100 % and 200 % (ADR 0208). The shares reproduce the old
// pixels at a body of 16 px.
const (
	monthMinWidthShare     = 4.375 // 70 px
	monthMinHeightShare    = 3.75  // 60 px
	monthTitleWidthShare   = 3.125 // 50 px
	monthBarMinWidthShare  = 0.625 // 10 px
	monthBarMaxWidthShare  = 1.25  // 20 px
	monthBarMinHeightShare = 0.25  // 4 px
	monthBarMaxHeightShare = 0.75  // 12 px
	monthBarGapShare       = 0.125 // 2 px
)

// Deliberate pixels: a bar and the gap between two bars stay visible when a
// narrow cell cannot hold the scaled sizes.
const (
	monthBarMinPx = 2
	monthBarGapPx = 1
)

// The day cell inset and the gate below the day number follow the body text
// like the bars. At a body of 16 px they are the former 3 and 2 px.
const (
	monthInsetShare = 3.0 / 16 // 3 px
	monthAvailShare = 2.0 / 16 // 2 px
)

// bodyPx rounds a share of the page's base text to whole pixels.
func bodyPx(body, share float64) int {
	return int(math.Round(body * share))
}

// monthEvent is one event of a day cell: its title and whether it has ended.
type monthEvent struct {
	title string
	past  bool
}

// monthTitles splits the events of one day cell into the lines that fit and the
// number behind them. The counter needs a line of its own and never takes the
// only line that shows a title: an entry is worth more than the count. Without
// the count every line carries a title.
func monthTitles(events []monthEvent, room int, more bool) (shown []monthEvent, hidden int) {
	if room <= 0 {
		return nil, 0
	}
	if len(events) <= room {
		return events, 0
	}
	if !more || room == 1 {
		return events[:room], 0
	}
	return events[:room-1], len(events) - (room - 1)
}

// monthBlocks returns one block per event at the bottom left of a day cell, in
// a row, at most four. inset keeps the blocks off the cell border.
func monthBlocks(cell image.Rectangle, count, w, h, gap, inset int) []image.Rectangle {
	n := min(count, 4)
	if n <= 0 {
		return nil
	}
	w = max(min(w, (cell.Dx()-2*inset-(n-1)*gap)/n), monthBarMinPx)
	y := cell.Max.Y - inset - h
	x := cell.Min.X + inset
	out := make([]image.Rectangle, 0, n)
	for range n {
		out = append(out, image.Rect(x, y, x+w, y+h))
		x += w + gap
	}
	return out
}

// monthBars returns the width, height and gap of the event bars in a day cell.
// The bars follow the body text, so a doubled page keeps the same bar count.
// avail caps the height that is left under the day number.
func monthBars(cell image.Rectangle, avail int, body float64) (w, h, gap int) {
	w = min(max(cell.Dx()/4, bodyPx(body, monthBarMinWidthShare)), bodyPx(body, monthBarMaxWidthShare))
	h = min(min(max(cell.Dy()/7, bodyPx(body, monthBarMinHeightShare)), bodyPx(body, monthBarMaxHeightShare)), avail)
	gap = max(h/3, bodyPx(body, monthBarGapShare))
	return w, h, gap
}

// month draws the current month as a grid from Monday to Sunday. Today is
// inverted; days with events show their titles when the cell is tall enough,
// otherwise one block per event at the bottom left, side by side.
func (p *calendarPlugin) month(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	pad := w.Layout.PaddingPx
	area := img.Rect.Inset(pad)
	body := req.TextPx(w)
	if float64(area.Dx()) < body*monthMinWidthShare || float64(area.Dy()) < body*monthMinHeightShare {
		return plugin.TooSmall(w)
	}
	now := p.now.In(p.loc)
	today := midnight(now)
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, p.loc)
	offset := (int(first.Weekday()) + 6) % 7 // Monday first
	gridStart := first.AddDate(0, 0, -offset)
	daysInMonth := first.AddDate(0, 1, -1).Day()
	weeks := (offset + daysInMonth + 6) / 7

	titleH := area.Dy() * 12 / 100
	headH := area.Dy() * 7 / 100
	title := fmt.Sprintf("%s %d", monthNames[p.lang][now.Month()-1], now.Year())
	render.Text(img, title, area.Min.X, area.Min.Y+titleH*78/100, render.Style{Size: float64(titleH) * 0.75, Bold: true, Shrink: true},
		area.Dx(), color.Black, render.Left)

	cols := 7
	cellW := area.Dx() / cols
	gridW := cellW * cols
	x0 := area.Min.X + (area.Dx()-gridW)/2
	headTop := area.Min.Y + titleH
	gridTop := headTop + headH
	cellH := (area.Max.Y - gridTop) / weeks
	levels := render.Levels(img.Palette)

	names := weekdayNames[p.lang]
	for c := range cols {
		name := names[(c+1)%7]
		cx := x0 + c*cellW + cellW/2
		render.Text(img, name, cx, headTop+headH*75/100, render.Style{Size: float64(headH) * 0.8, Bold: true, Shrink: true},
			cellW-2, color.Black, render.Center)
	}
	pen := design.NewPen(w.Layout.RulePx)
	render.HLine(img, x0, gridTop-1, x0+gridW, pen.Frame)

	evs, err := p.eventsFor(w)
	if err != nil {
		return err
	}
	byDay := p.eventsByDay(evs, gridStart, weeks*7)
	numSize := min(float64(cellH)*0.32, float64(cellW)*0.42)
	scale := design.NewScale(body, cellH)
	lineSize := max(min(float64(cellH)*0.22, scale.Micro), body*0.4, render.MinSize)
	inset := bodyPx(body, monthInsetShare)
	availGate := bodyPx(body, monthAvailShare)
	for i := range weeks * 7 {
		day := gridStart.AddDate(0, 0, i)
		c, r := i%7, i/7
		cell := image.Rect(x0+c*cellW, gridTop+r*cellH, x0+(c+1)*cellW, gridTop+(r+1)*cellH)
		if c >= 5 && levels > 2 {
			render.Fill(img, cell.Inset(1), "shade")
		}
		inMonth := day.Month() == now.Month()
		num := fmt.Sprint(day.Day())
		numX := cell.Min.X + 4
		numBase := cell.Min.Y + int(numSize) + inset
		ink := color.Color(color.Black)
		if day.Equal(today) {
			box := image.Rect(cell.Min.X+1, cell.Min.Y+1, cell.Min.X+render.Measure(num, numSize, true)+8, cell.Min.Y+int(numSize)+7)
			render.FillSolid(img, box)
			ink = color.White
		} else if !inMonth && levels > 2 {
			ink = render.DarkGray
		}
		if inMonth || levels > 2 || day.Equal(today) {
			render.TextAt(img, num, numX, numBase, numSize, day.Equal(today) || inMonth, ink, render.Left)
		}
		evs := byDay[i]
		if len(evs) == 0 || !inMonth {
			continue
		}
		top := numBase + inset
		room := (cell.Max.Y - availGate - top) / int(lineSize*1.15)
		if w.Arg().Bool("titles", true) && room >= 1 && cellW >= bodyPx(body, monthTitleWidthShare) {
			shown, hidden := monthTitles(evs, room, w.Arg().Bool("more", true))
			for j, t := range shown {
				base := top + (j+1)*int(lineSize*1.15) - availGate
				render.TextAt(img, render.Ellipsize(t.title, lineSize, false, cell.Dx()-2*inset), cell.Min.X+inset, base, lineSize, false, color.Black, render.Left)
			}
			if hidden > 0 {
				base := top + (len(shown)+1)*int(lineSize*1.15) - availGate
				render.TextAt(img, fmt.Sprintf("+%d", hidden), cell.Min.X+inset, base, lineSize, true, color.Black, render.Left)
			}
			continue
		}
		// Without room for titles: one block per event, side by side at the
		// bottom. The number of blocks shows how many events the day has.
		avail := cell.Max.Y - inset - top
		if avail < availGate {
			continue
		}
		blocks := min(len(evs), 4)
		bw, bh, gap := monthBars(cell, avail, body)
		if blocks*bw+(blocks-1)*gap > cell.Dx()-2*inset {
			gap = monthBarGapPx
			bw = max((cell.Dx()-2*inset-(blocks-1)*gap)/blocks, monthBarMinPx)
		}
		for j, block := range monthBlocks(cell, blocks, bw, bh, gap, inset) {
			if j < len(evs) && evs[j].past {
				if levels > 2 {
					render.FillColor(img, block, render.DarkGray)
				} else {
					render.Fill(img, block, "shade")
				}
				continue
			}
			render.FillSolid(img, block)
		}
	}
	for c := 0; c <= cols; c++ {
		render.VLine(img, x0+c*cellW, gridTop, gridTop+weeks*cellH, pen.Hairline)
	}
	for r := 1; r <= weeks; r++ {
		render.HLine(img, x0, gridTop+r*cellH, x0+gridW, pen.Hairline)
	}
	return nil
}

// eventsByDay lists the events of every day of the grid, all-day events first,
// each with the mark whether it has ended.
func (p *calendarPlugin) eventsByDay(events []event, start time.Time, days int) [][]monthEvent {
	out := make([][]monthEvent, days)
	evs := p.parsed(events)
	sort.SliceStable(evs, func(i, j int) bool {
		if evs[i].allDay != evs[j].allDay {
			return evs[i].allDay
		}
		return evs[i].start.Before(evs[j].start)
	})
	now := p.now.In(p.loc)
	for i := range days {
		dayStart := start.AddDate(0, 0, i)
		dayEnd := dayStart.AddDate(0, 0, 1)
		for _, e := range evs {
			if e.start.Before(dayEnd) && (e.end.After(dayStart) || (e.end.Equal(e.start) && !e.start.Before(dayStart))) {
				out[i] = append(out[i], monthEvent{title: e.title, past: ended(e, now)})
			}
		}
	}
	return out
}
