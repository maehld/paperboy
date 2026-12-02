package main

import (
	"errors"
	"image"
	"image/color"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// agendaPlugin returns a plugin at Tuesday 2026-11-03 08:00 Berlin with the
// events of data and a configured range of 14 days.
func agendaPlugin(t *testing.T, data string) *calendarPlugin {
	t.Helper()
	return agendaPluginAt(t, time.Date(2026, 11, 3, 8, 0, 0, 0, berlin), data)
}

// agendaPluginAt is agendaPlugin at another point in time, with the events
// expanded around it.
func agendaPluginAt(t *testing.T, now time.Time, data string) *calendarPlugin {
	t.Helper()
	p := &calendarPlugin{loc: berlin, lang: "de", now: now}
	p.opts.days = 14
	from := midnight(now.In(berlin)).AddDate(0, 0, -20)
	occ, warn := expandICS(t, data, from, from.AddDate(0, 0, 60))
	if len(warn) > 0 {
		t.Fatal(warn)
	}
	for _, o := range occ {
		p.events = append(p.events, toEvent(o, berlin, "de"))
	}
	return p
}

func agendaText(t *testing.T, p *calendarPlugin, args map[string]any, _ int) []string {
	t.Helper()
	lines, err := p.agendaValue(plugin.WidgetRequest{Widget: "agenda", Args: args})
	if err != nil {
		t.Fatal(err)
	}
	return lines
}

// agendaCell lays the agenda out as the image path does for a cell of width ×
// height pixels and lines lines.
func agendaCell(t *testing.T, p *calendarPlugin, args map[string]any, lines, width, height int) ([]agendaLine, string) {
	t.Helper()
	area := image.Rect(0, 0, width, height)
	got, _, more := p.agendaLayout(lines, p.agendaArgs(args, lines > 1), area, 0.6*float64(height/lines))
	return got, more
}

// eventLine returns the first event line of the image layout, so a test can
// check what a cell shows without a whole canvas.
func eventLine(t *testing.T, p *calendarPlugin, args map[string]any, lines, width, height int) (agendaLine, bool) {
	t.Helper()
	got, _ := agendaCell(t, p, args, lines, width, height)
	for _, l := range got {
		if l.event {
			return l, true
		}
	}
	return agendaLine{}, false
}

func TestAgendaSmallCell(t *testing.T) {
	p := agendaPlugin(t, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T150000", "DTEND;TZID=Europe/Berlin:20261103T160000", "SUMMARY:Zahnarzt"),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261103T170000", "DTEND;TZID=Europe/Berlin:20261103T180000", "SUMMARY:Abendessen"),
	))
	// One line on a Sticky's 6×2 cell: the event instead of a heading, and the
	// summary behind it rather than an empty cell (issue #160).
	lines, more := agendaCell(t, p, map[string]any{"days": 1}, 1, 772, 92)
	if len(lines) != 1 || !lines[0].event || lines[0].heading {
		t.Fatalf("one line = %+v", lines)
	}
	if lines[0].text != "Zahnarzt" || more != "· +1 weitere" {
		t.Errorf("one line = %+v, summary %q", lines, more)
	}
	// The value gives a text page every record, because the page decides how
	// much of it fits.
	if got, want := agendaText(t, p, map[string]any{"days": 1, "headings": true}, 2), []string{"Heute:", "15:00 Zahnarzt", "17:00 Abendessen"}; !reflect.DeepEqual(got, want) {
		t.Errorf("value = %q, want %q", got, want)
	}
	// A free day still says so.
	lines, _ = agendaCell(t, agendaPlugin(t, ics()), map[string]any{"days": 1}, 1, 772, 92)
	if len(lines) != 1 || lines[0].event || lines[0].text != "Keine Termine" {
		t.Errorf("free day = %+v", lines)
	}
}

func TestAgendaTruncationKeepsEvents(t *testing.T) {
	p := agendaPlugin(t, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T150000", "DTEND;TZID=Europe/Berlin:20261103T160000", "SUMMARY:Zahnarzt"),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261103T160000", "DTEND;TZID=Europe/Berlin:20261103T170000", "SUMMARY:Abholen"),
		vevent("UID:c", "DTSTART;TZID=Europe/Berlin:20261103T170000", "DTEND;TZID=Europe/Berlin:20261103T180000", "SUMMARY:Abendessen"),
		vevent("UID:d", "DTSTART;TZID=Europe/Berlin:20261103T190000", "DTEND;TZID=Europe/Berlin:20261103T200000", "SUMMARY:Kino"),
	))
	// Two lines, wide enough: heading and event, the summary behind the event.
	lines, more := agendaCell(t, p, map[string]any{"days": 1}, 2, 772, 152)
	if len(lines) != 2 || !lines[0].heading || !lines[1].event || more != "· +3 weitere" {
		t.Errorf("two lines = %+v, summary %q", lines, more)
	}
	// Too narrow for that: the summary takes the free line.
	lines, more = agendaCell(t, p, map[string]any{"days": 1}, 2, 240, 152)
	if more != "" || len(lines) != 2 || !lines[0].event || lines[1].text != "+3 weitere" {
		t.Errorf("narrow = %+v, summary %q", lines, more)
	}
	// A title that fills the line leaves no room for the summary either.
	long := agendaPlugin(t, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T150000", "DTEND;TZID=Europe/Berlin:20261103T160000", "SUMMARY:"+strings.Repeat("Zahnarztkontrolle ", 6)),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261103T170000", "DTEND;TZID=Europe/Berlin:20261103T180000", "SUMMARY:Abendessen"),
	))
	lines, more = agendaCell(t, long, map[string]any{"days": 1}, 2, 772, 152)
	if more != "" || len(lines) != 2 || lines[1].text != "+1 weitere" {
		t.Errorf("long title = %+v, summary %q", lines, more)
	}
}

// The "+N more" summary can be turned off: the lines then carry events only,
// and nothing names the ones that are left out.
func TestAgendaMoreOff(t *testing.T) {
	p := agendaPlugin(t, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T150000", "DTEND;TZID=Europe/Berlin:20261103T160000", "SUMMARY:Zahnarzt"),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261103T160000", "DTEND;TZID=Europe/Berlin:20261103T170000", "SUMMARY:Abholen"),
		vevent("UID:c", "DTSTART;TZID=Europe/Berlin:20261103T170000", "DTEND;TZID=Europe/Berlin:20261103T180000", "SUMMARY:Abendessen"),
		vevent("UID:d", "DTSTART;TZID=Europe/Berlin:20261103T190000", "DTEND;TZID=Europe/Berlin:20261103T200000", "SUMMARY:Kino"),
	))
	args := map[string]any{"days": 1, "more": false}
	// One line, wide enough for the summary with the argument on.
	lines, more := agendaCell(t, p, args, 1, 772, 92)
	if more != "" || len(lines) != 1 || !lines[0].event || lines[0].text != "Zahnarzt" {
		t.Errorf("one line = %+v, summary %q", lines, more)
	}
	// The line that the summary would take carries another event instead.
	lines, more = agendaCell(t, p, args, 3, 240, 228)
	if more != "" || len(lines) != 3 || !lines[1].event || !lines[2].event {
		t.Errorf("three lines = %+v, summary %q", lines, more)
	}
	// The value lists every event; only a cell has lines to fill.
	if got := agendaText(t, p, map[string]any{"days": 1, "headings": true, "more": false}, 3); len(got) != 5 || got[0] != "Heute:" || got[4] != "19:00 Kino" {
		t.Errorf("value = %q", got)
	}
}

func TestAgendaDays(t *testing.T) {
	data := ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T093000", "DTEND;TZID=Europe/Berlin:20261103T103000", "SUMMARY:Standup"),
		// crosses midnight into Wednesday: listed on its start day only
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261103T230000", "DTEND;TZID=Europe/Berlin:20261104T010000", "SUMMARY:Night"),
		// starts on day 3: outside a two-day range
		vevent("UID:c", "DTSTART;TZID=Europe/Berlin:20261105T000000", "DTEND;TZID=Europe/Berlin:20261105T010000", "SUMMARY:Thursday"),
		// multi-day, started yesterday: overlaps today
		vevent("UID:d", "DTSTART;VALUE=DATE:20261102", "DTEND;VALUE=DATE:20261105", "SUMMARY:Trip"),
		vevent("UID:e", "DTSTART;VALUE=DATE:20261104", "DTEND;VALUE=DATE:20261105", "SUMMARY:Holiday"),
	)
	p := agendaPlugin(t, data)
	got := agendaText(t, p, map[string]any{"days": 2}, 10)
	want := []string{"Heute:", "* Trip", "09:30 Standup", "23:00 Night", "Morgen:", "* Holiday"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("days 2 = %q, want %q", got, want)
	}
	got = agendaText(t, p, map[string]any{"days": 3}, 10)
	if got[len(got)-1] != "00:00 Thursday" {
		t.Errorf("days 3 = %q", got)
	}
	if got := agendaText(t, p, nil, 10); len(got) != 8 {
		t.Errorf("default range = %q", got)
	}
}

func TestAgendaEmptyDays(t *testing.T) {
	data := ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261104T093000", "DTEND;TZID=Europe/Berlin:20261104T103000", "SUMMARY:Dentist"),
	)
	p := agendaPlugin(t, data)
	got := agendaText(t, p, map[string]any{"days": 3}, 10)
	want := []string{"Heute:", "Keine Termine", "Morgen:", "09:30 Dentist", "Do, 5.11.:", "Keine Termine"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("empty days = %q, want %q", got, want)
	}
	got = agendaText(t, p, map[string]any{"days": 2, "empty": false}, 10)
	if want := []string{"Morgen:", "09:30 Dentist"}; !reflect.DeepEqual(got, want) {
		t.Errorf("empty false = %q, want %q", got, want)
	}
	got = agendaText(t, p, map[string]any{"days": 2, "headings": false}, 10)
	if want := []string{"Keine Termine", "Mi 09:30 Dentist"}; !reflect.DeepEqual(got, want) {
		t.Errorf("no headings = %q, want %q", got, want)
	}
	// without the days argument free days stay hidden
	if got := agendaText(t, p, nil, 10); !reflect.DeepEqual(got, []string{"Morgen:", "09:30 Dentist"}) {
		t.Errorf("default = %q", got)
	}
}

func TestAgendaDaysClamped(t *testing.T) {
	p := agendaPlugin(t, ics())
	p.opts.days = 3
	if o := p.agendaArgs(plugin.Values{"days": 40}, true); o.days != 3 || !o.empty {
		t.Errorf("above range: %+v", o)
	}
	if o := p.agendaArgs(plugin.Values{"days": 0}, true); o.days != 1 {
		t.Errorf("below range: %+v", o)
	}
	if o := p.agendaArgs(nil, true); o.days != 3 || o.empty {
		t.Errorf("default: %+v", o)
	}
}

func TestAgendaImageDays(t *testing.T) {
	p := agendaPlugin(t, ics())
	p.lang = "en"
	w := plugin.WidgetRequest{Widget: "agenda", Width: 300, Height: 200, Args: map[string]any{"days": 2, "lines": 6}}
	w.Style.Padding = 4
	for _, levels := range []int{2, 16} {
		img := render.NewCanvas(300, 200, levels)
		if err := p.Render(&plugin.Request{}, w, img); err != nil {
			t.Fatalf("%d levels: %v", levels, err)
		}
	}
	lines, _ := p.agendaLines(6, p.agendaArgs(w.Arg(), true))
	if len(lines) != 4 {
		t.Errorf("lines = %+v", lines)
	}
}

// birthdayText asks the birthdays value for its lines.
func birthdayText(t *testing.T, p *calendarPlugin, args map[string]any, _ int) []string {
	t.Helper()
	lines, err := p.agendaValue(plugin.WidgetRequest{Widget: "birthdays", Args: args})
	if err != nil {
		t.Fatal(err)
	}
	return lines
}

func TestBirthdayAge(t *testing.T) {
	p := agendaPlugin(t, ics(
		vevent("UID:a", "SUMMARY:Anna", "DTSTART;VALUE=DATE:19851105", "RRULE:FREQ=YEARLY"),
		vevent("UID:b", "SUMMARY:Jahrestag", "DTSTART;VALUE=DATE:19901106", "RRULE:FREQ=YEARLY"),
	))
	p.opts.birthdays = []string{"Geburtstage"}
	p.events[0].Calendar = "Geburtstage"

	// Without the argument the title stays as it is.
	got := agendaText(t, p, map[string]any{"days": 4, "empty": false}, 10)
	want := []string{"Do, 5.11.:", "* Anna", "Fr, 6.11.:", "* Jahrestag"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("titles = %q, want %q", got, want)
	}
	// The age belongs to the birthday calendar only, and a text display keeps
	// it short.
	got = agendaText(t, p, map[string]any{"days": 4, "empty": false, "age": true}, 10)
	want = []string{"Do, 5.11.:", "* Anna (41)", "Fr, 6.11.:", "* Jahrestag"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ages = %q, want %q", got, want)
	}
	// The image spells the age out.
	if line, ok := eventLine(t, p, map[string]any{"days": 4, "empty": false, "age": true}, 4, 772, 304); !ok || p.lineText(line, true) != "Anna wird 41" {
		t.Errorf("image line = %+v", line)
	}
	// English follows the request language.
	p.lang = "en"
	if got := agendaText(t, p, map[string]any{"days": 4, "empty": false, "age": true}, 10); got[1] != "* Anna (41)" {
		t.Errorf("english text = %q", got)
	}
	if line, ok := eventLine(t, p, map[string]any{"days": 4, "empty": false, "age": true}, 4, 772, 304); !ok || p.lineText(line, true) != "Anna turns 41" {
		t.Errorf("english image line = %+v", line)
	}
}

func TestBirthdaysWidget(t *testing.T) {
	p := agendaPlugin(t, ics(
		vevent("UID:a", "SUMMARY:Anna", "DTSTART;VALUE=DATE:19851105", "RRULE:FREQ=YEARLY"),
		vevent("UID:b", "SUMMARY:Zahnarzt", "DTSTART;TZID=Europe/Berlin:20261105T150000", "DTEND;TZID=Europe/Berlin:20261105T160000"),
	))
	p.opts.birthdays = []string{"Geburtstage"}
	for i := range p.events {
		if p.events[i].Title == "Anna" {
			p.events[i].Calendar = "Geburtstage"
		}
	}
	// Only the birthday, always with its age.
	got := birthdayText(t, p, map[string]any{"days": 4}, 4)
	want := []string{"Do, 5.11.:", "Anna (41)"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("birthdays = %q, want %q", got, want)
	}
	// A day without one is not a line of its own.
	if len(got) > 3 {
		t.Errorf("free days shown: %q", got)
	}
	// Without birthdays in range the cell says so.
	if got := birthdayText(t, p, map[string]any{"days": 1}, 4); !reflect.DeepEqual(got, []string{"Keine Geburtstage"}) {
		t.Errorf("empty = %q", got)
	}
	// The image path draws the same lines.
	img := render.NewCanvas(300, 200, 2)
	w := plugin.WidgetRequest{Widget: "birthdays", Width: 300, Height: 200, Args: map[string]any{"days": 4, "lines": 4}}
	w.Style.Padding = 4
	if err := p.Render(&plugin.Request{}, w, img); err != nil {
		t.Fatal(err)
	}
}

func TestBirthdayAgePlausible(t *testing.T) {
	p := agendaPlugin(t, ics(
		// Born 2026: the day of birth itself is no birthday to announce.
		vevent("UID:a", "SUMMARY:Baby", "DTSTART;VALUE=DATE:20261105"),
		// A year that no living person reaches is ignored instead of shown.
		vevent("UID:b", "SUMMARY:Urahn", "DTSTART;VALUE=DATE:18501106", "RRULE:FREQ=YEARLY"),
	))
	p.opts.birthdays = []string{"Test"}
	got := agendaText(t, p, map[string]any{"age": true, "days": 4, "empty": false}, 10)
	want := []string{"Do, 5.11.:", "* Baby", "Fr, 6.11.:", "* Urahn"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ages = %q, want %q", got, want)
	}
}

func TestBirthdayLeapDay(t *testing.T) {
	data := ics(vevent("UID:a", "SUMMARY:Lisa", "DTSTART;VALUE=DATE:19880229", "RRULE:FREQ=YEARLY"))
	// A leap year shows the birthday on 29 February.
	p := agendaPluginAt(t, time.Date(2028, 2, 25, 8, 0, 0, 0, berlin), data)
	p.opts.birthdays = []string{"Test"}
	if got := agendaText(t, p, map[string]any{"age": true, "days": 6, "empty": false}, 4); !reflect.DeepEqual(got, []string{"Di, 29.2.:", "* Lisa (40)"}) {
		t.Errorf("leap year = %q", got)
	}
	// In a common year the yearly rule falls on 28 February, so the birthday
	// does not vanish three years out of four.
	p = agendaPluginAt(t, time.Date(2027, 2, 25, 8, 0, 0, 0, berlin), data)
	p.opts.birthdays = []string{"Test"}
	if got := agendaText(t, p, map[string]any{"age": true, "days": 6, "empty": false}, 4); !reflect.DeepEqual(got, []string{"So, 28.2.:", "* Lisa (39)"}) {
		t.Errorf("common year = %q", got)
	}
}

func TestBirthdaysDefaultWindow(t *testing.T) {
	p := agendaPluginAt(t, time.Date(2026, 11, 3, 8, 0, 0, 0, berlin), ics(
		vevent("UID:a", "SUMMARY:Anna", "DTSTART;VALUE=DATE:19851203", "RRULE:FREQ=YEARLY"),
	))
	p.opts.birthdays = []string{"Test"}
	// The agenda range stays at 7 days, but birthdays reach the loaded window:
	// the month grid needs 42 days, so a birthday 30 days ahead still appears.
	p.opts.days = 7
	if got := birthdayText(t, p, nil, 4); !reflect.DeepEqual(got, []string{"Do, 3.12.:", "Anna (41)"}) {
		t.Errorf("default window = %q", got)
	}
	// An explicit window below the default still applies.
	if got := birthdayText(t, p, map[string]any{"days": 20}, 4); !reflect.DeepEqual(got, []string{"Keine Geburtstage"}) {
		t.Errorf("days 20 = %q", got)
	}
}

// A cell without room is reported for every widget, before any data is read.
func TestTooSmallCell(t *testing.T) {
	p := &calendarPlugin{}
	req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin"}
	w := plugin.WidgetRequest{Width: 10, Height: 10, Style: plugin.Style{Padding: 8, Rule: 1, TextPx: 16}}
	for _, name := range []string{"agenda", "birthdays", "month", "week"} {
		w.Widget = name
		err := p.Render(req, w, render.NewCanvas(10, 10, 2))
		if !errors.Is(err, plugin.ErrTooSmall) {
			t.Errorf("%s in a 10x10 cell: error = %v, want ErrTooSmall", name, err)
		}
	}
}

// The widgets with a summary declare the argument, so the editors show a
// switch for it.
func TestMoreArgumentDeclared(t *testing.T) {
	p := &calendarPlugin{}
	for _, w := range p.Describe().Widgets {
		arg, ok := w.Args["more"]
		if !ok || arg.Type != "bool" || arg.Default != true {
			t.Errorf("%s: more = %+v, declared %v", w.Widget, arg, ok)
		}
	}
}

// TestValues answers the values of a text page: lines for the lists and the
// first event that has not ended.
func TestValues(t *testing.T) {
	p := agendaPlugin(t, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T150000", "DTEND;TZID=Europe/Berlin:20261103T160000", "SUMMARY:Zahnarzt"),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261104T090000", "DTEND;TZID=Europe/Berlin:20261104T093000", "SUMMARY:Standup"),
	))
	values, err := p.Values(&plugin.Request{Values: []string{"agenda", "birthdays", "week", "next", "next-at"}})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["agenda"]; v.Text == nil {
		t.Fatalf("agenda = %+v", v)
	} else if lines := strings.Split(*v.Text, "\n"); len(lines) < 3 || lines[0] != "Heute:" || lines[1] != "15:00 Zahnarzt" {
		t.Fatalf("agenda lines = %q", lines)
	}
	if v := values["birthdays"]; v.Text == nil || *v.Text != "Keine Geburtstage" {
		t.Errorf("birthdays = %+v", v)
	}
	if v := values["week"]; v.Text == nil {
		t.Fatalf("week = %+v", v)
	} else if lines := strings.Split(*v.Text, "\n"); len(lines) != 7 {
		t.Errorf("week lines = %q", lines)
	}
	if v := values["next"]; v.Text == nil || *v.Text != "Zahnarzt" {
		t.Errorf("next = %+v", v)
	}
	if v := values["next-at"]; v.Timestamp == nil || *v.Timestamp != "2026-11-03T14:00:00Z" {
		t.Errorf("next-at = %+v", v)
	}
	if _, err := p.Values(&plugin.Request{Values: []string{"nope"}}); !errors.Is(err, plugin.ErrUnknownValue) {
		t.Errorf("unknown value: %v", err)
	}
}

// The past_today argument keeps the events of today that already ended and
// marks them. An ended event of an earlier day stays out, and the text value
// leaves the past out because it cannot strike a line.
func TestAgendaPastToday(t *testing.T) {
	p := agendaPluginAt(t, time.Date(2026, 11, 3, 13, 0, 0, 0, berlin), ics(
		vevent("UID:y", "DTSTART;TZID=Europe/Berlin:20261102T090000", "DTEND;TZID=Europe/Berlin:20261102T100000", "SUMMARY:Gestern"),
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T090000", "DTEND;TZID=Europe/Berlin:20261103T100000", "SUMMARY:Zahnarzt"),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261103T140000", "DTEND;TZID=Europe/Berlin:20261103T150000", "SUMMARY:Abholen"),
	))
	lines, hidden := p.agendaLines(5, p.agendaArgs(map[string]any{"days": 1}, true))
	if hidden != 0 || len(lines) != 2 || lines[1].past {
		t.Fatalf("past_today off = %+v, hidden %d", lines, hidden)
	}
	lines, hidden = p.agendaLines(5, p.agendaArgs(map[string]any{"days": 1, "past_today": true}, true))
	if hidden != 0 || len(lines) != 3 {
		t.Fatalf("past_today on = %+v, hidden %d", lines, hidden)
	}
	if !lines[1].past || lines[1].text != "Zahnarzt" || lines[2].past {
		t.Errorf("past_today on = %+v", lines)
	}
	// A day with only ended events is not empty.
	only := agendaPluginAt(t, time.Date(2026, 11, 3, 13, 0, 0, 0, berlin), ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T090000", "DTEND;TZID=Europe/Berlin:20261103T100000", "SUMMARY:Zahnarzt"),
	))
	lines, _ = only.agendaLines(5, only.agendaArgs(map[string]any{"days": 1, "empty": true, "past_today": true}, true))
	if len(lines) != 2 || !lines[1].past {
		t.Errorf("only past = %+v", lines)
	}
	// A text page cannot strike, so the value leaves the past out even when the
	// argument is passed.
	got := agendaText(t, p, map[string]any{"days": 1, "past_today": true}, 5)
	if want := []string{"Heute:", "14:00 Abholen"}; !reflect.DeepEqual(got, want) {
		t.Errorf("value = %q, want %q", got, want)
	}
}

// A past line gives way only while the visible lines hold no upcoming event.
// A cell with room for both keeps today's past events and cuts the list at the
// end instead; a small cell names the hidden past events on the day heading.
func TestAgendaPastGivesWay(t *testing.T) {
	now := time.Date(2026, 11, 3, 13, 0, 0, 0, berlin)
	p := agendaPluginAt(t, now, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T090000", "DTEND;TZID=Europe/Berlin:20261103T100000", "SUMMARY:Zahnarzt"),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261103T140000", "DTEND;TZID=Europe/Berlin:20261103T150000", "SUMMARY:Abholen"),
	))
	args := map[string]any{"days": 1, "past_today": true}

	// One line: the past gives way so the upcoming event stays visible. The
	// cell has no heading to carry the count.
	lines, hidden := p.agendaLines(1, p.agendaArgs(args, false))
	if len(lines) != 1 || !lines[0].event || lines[0].past || lines[0].text != "Abholen" || lines[0].note != "" || hidden != 0 {
		t.Errorf("one line = %+v, hidden %d", lines, hidden)
	}

	// Two lines with a heading: the past gives way, the heading names it.
	lines, hidden = p.agendaLines(2, p.agendaArgs(args, true))
	if len(lines) != 2 || !lines[0].heading || lines[0].note != "+1 vergangener" || !lines[1].event || lines[1].past || hidden != 0 {
		t.Errorf("two lines = %+v, hidden %d", lines, hidden)
	}
	p.lang = "en"
	lines, _ = p.agendaLines(2, p.agendaArgs(args, true))
	if len(lines) != 2 || lines[0].note != "+1 past" {
		t.Errorf("english note = %+v", lines)
	}

	// A cell with room for both keeps the past and cuts the last upcoming event.
	big := agendaPluginAt(t, now, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T090000", "DTEND;TZID=Europe/Berlin:20261103T100000", "SUMMARY:Zahnarzt"),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261103T140000", "DTEND;TZID=Europe/Berlin:20261103T150000", "SUMMARY:Abholen"),
		vevent("UID:c", "DTSTART;TZID=Europe/Berlin:20261103T150000", "DTEND;TZID=Europe/Berlin:20261103T160000", "SUMMARY:Kino"),
	))
	lines, hidden = big.agendaLines(3, big.agendaArgs(args, true))
	if len(lines) != 3 || !lines[0].heading || !lines[1].past || lines[2].past || lines[2].text != "Abholen" || hidden != 1 {
		t.Errorf("large cell = %+v, hidden %d", lines, hidden)
	}
	if lines[0].note != "" {
		t.Errorf("a kept past line got a note: %+v", lines[0])
	}

	// A cell can hide past and upcoming events at the same time. The heading
	// counts the past, the bottom summary counts the upcoming.
	both := agendaPluginAt(t, now, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T080000", "DTEND;TZID=Europe/Berlin:20261103T090000", "SUMMARY:Zahnarzt"),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261103T090000", "DTEND;TZID=Europe/Berlin:20261103T100000", "SUMMARY:Apotheke"),
		vevent("UID:c", "DTSTART;TZID=Europe/Berlin:20261103T140000", "DTEND;TZID=Europe/Berlin:20261103T150000", "SUMMARY:Abholen"),
		vevent("UID:d", "DTSTART;TZID=Europe/Berlin:20261103T150000", "DTEND;TZID=Europe/Berlin:20261103T160000", "SUMMARY:Kino"),
	))
	lines, hidden = both.agendaLines(3, both.agendaArgs(args, true))
	if len(lines) != 3 || lines[0].note != "+1 vergangener" || !lines[1].past || lines[2].past || hidden != 1 {
		t.Errorf("past and upcoming hidden = %+v, hidden %d", lines, hidden)
	}

	// The heading uses the plural when more than one past event gives way.
	many := agendaPluginAt(t, now, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T080000", "DTEND;TZID=Europe/Berlin:20261103T090000", "SUMMARY:Zahnarzt"),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261103T090000", "DTEND;TZID=Europe/Berlin:20261103T100000", "SUMMARY:Apotheke"),
		vevent("UID:c", "DTSTART;TZID=Europe/Berlin:20261103T140000", "DTEND;TZID=Europe/Berlin:20261103T150000", "SUMMARY:Abholen"),
	))
	lines, hidden = many.agendaLines(2, many.agendaArgs(args, true))
	if len(lines) != 2 || lines[0].note != "+2 vergangene" || !lines[1].event || lines[1].past || hidden != 0 {
		t.Errorf("two past hidden = %+v, hidden %d", lines, hidden)
	}

	// A cell that holds only past events keeps them.
	only := agendaPluginAt(t, now, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T090000", "DTEND;TZID=Europe/Berlin:20261103T100000", "SUMMARY:Zahnarzt"),
	))
	lines, hidden = only.agendaLines(1, only.agendaArgs(args, false))
	if len(lines) != 1 || !lines[0].event || !lines[0].past || hidden != 0 {
		t.Errorf("only past = %+v, hidden %d", lines, hidden)
	}
}

// The past events that give way are named on the day heading in the secondary
// ink, so a small cell still says that they exist. A narrow cell drops the
// note instead of cutting the heading.
func TestAgendaPastNoteInk(t *testing.T) {
	p := agendaPluginAt(t, time.Date(2026, 11, 3, 13, 0, 0, 0, berlin), ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T090000", "DTEND;TZID=Europe/Berlin:20261103T100000", "SUMMARY:Zahnarzt"),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261103T140000", "DTEND;TZID=Europe/Berlin:20261103T150000", "SUMMARY:Abholen"),
	))
	for _, tc := range []struct {
		name          string
		width, levels int
		want          color.Color
		absent        bool
	}{
		{"four levels", 400, 4, render.DarkGray, false},
		{"sixteen levels", 400, 16, render.DarkGray, false},
		{"one bit", 400, 2, render.Black, false},
		{"narrow cell", 70, 4, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := plugin.WidgetRequest{Widget: "agenda", Width: tc.width, Height: 150,
				Args:  map[string]any{"days": 1, "lines": 2, "past_today": true},
				Style: plugin.Style{Padding: 4, Rule: 1, TextPx: 16}}
			img := render.NewCanvas(tc.width, 150, tc.levels)
			if err := p.agenda(&plugin.Request{Now: p.now}, w, img); err != nil {
				t.Fatal(err)
			}
			area := img.Rect.Inset(w.Style.Padding)
			lineH := area.Dy() / 2
			size := max(min(design.NewScale(w.Style.TextPx, area.Dy()).Detail, 0.6*float64(lineH)), render.MinSize)
			today := midnight(p.now.In(p.loc))
			x := area.Min.X + render.Measure(p.dayLabel(today, today), size, true) + int(size*0.6)
			note := image.Rect(x, area.Min.Y, area.Max.X, area.Min.Y+lineH)
			if tc.absent {
				if hasInk(img, note, render.DarkGray) || hasInk(img, note, render.Black) {
					t.Error("a narrow cell drew the note")
				}
				return
			}
			if !hasInk(img, note, tc.want) {
				t.Errorf("note missing in %v", tc.want)
			}
			if tc.levels >= 4 && hasInk(img, note, render.Black) {
				t.Error("note is black, want the secondary ink")
			}
		})
	}
}

// hasInk reports whether r holds a pixel of the given tone.
func hasInk(img *image.Paletted, r image.Rectangle, tone color.Color) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.At(x, y) == tone {
				return true
			}
		}
	}
	return false
}

// A past line fades to the secondary ink on a panel with gray levels. A
// one-bit panel has no gray, so it strikes the line through instead.
func TestAgendaPastLine(t *testing.T) {
	p := agendaPluginAt(t, time.Date(2026, 11, 3, 13, 0, 0, 0, berlin), ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T090000", "DTEND;TZID=Europe/Berlin:20261103T100000", "SUMMARY:Zahnarzt"),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261103T140000", "DTEND;TZID=Europe/Berlin:20261103T150000", "SUMMARY:Abholen"),
	))
	w := plugin.WidgetRequest{Widget: "agenda", Width: 400, Height: 150,
		Args:  map[string]any{"days": 1, "lines": 3, "past_today": true},
		Style: plugin.Style{Padding: 4, Rule: 1, TextPx: 16}}
	renderAgenda := func(levels int) *image.Paletted {
		img := render.NewCanvas(400, 150, levels)
		if err := p.agenda(&plugin.Request{Now: p.now}, w, img); err != nil {
			t.Fatal(err)
		}
		return img
	}
	area := renderAgenda(4).Rect.Inset(w.Style.Padding)
	lineH := area.Dy() / 3
	size := max(min(design.NewScale(w.Style.TextPx, area.Dy()).Detail, 0.6*float64(lineH)), render.MinSize)
	baseline := func(i int) int { return area.Min.Y + i*lineH + lineH/2 + int(size*0.36) }
	whenW := min(render.Measure("09:00", size, false), area.Dx()/2)
	x := area.Min.X + whenW + int(size*0.6)/2
	y := baseline(1) - int(math.Round(size*0.28))
	title := func(i int) image.Rectangle {
		return image.Rect(area.Min.X+whenW+int(size*0.6), area.Min.Y+i*lineH+lineH/4, area.Max.X, area.Min.Y+(i+1)*lineH)
	}
	all, _, _ := p.agendaLayout(3, p.agendaArgs(w.Arg(), true), area, size)
	if len(all) != 3 || !all[1].past || all[1].running || all[2].past {
		t.Fatalf("past lines = %+v", all)
	}

	// Four levels: gray ink and no strike. The upcoming line stays black.
	gray := renderAgenda(4)
	if c := gray.At(x, y); c != render.White {
		t.Errorf("gray past line at (%d,%d) = %v, want no strike", x, y, c)
	}
	if !hasInk(gray, title(1), render.DarkGray) || hasInk(gray, title(1), render.Black) {
		t.Error("past line is not gray")
	}
	if !hasInk(gray, title(2), render.Black) {
		t.Error("upcoming line is not black")
	}

	// One bit: no gray, so the strike marks the past line.
	mono := renderAgenda(2)
	if c := mono.At(x, y); c != render.Black {
		t.Errorf("strike at (%d,%d) = %v, want black", x, y, c)
	}
	if c := mono.At(x, baseline(2)-int(math.Round(size*0.28))); c != render.White {
		t.Errorf("upcoming line at (%d,%d) = %v, want white", x, baseline(2)-int(math.Round(size*0.28)), c)
	}
}

// A timed event that runs now draws its time and title in bold. An upcoming
// event and an all-day event stay regular.
func TestAgendaRunningBold(t *testing.T) {
	now := time.Date(2026, 11, 3, 13, 0, 0, 0, berlin)
	p := agendaPluginAt(t, now, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T120000", "DTEND;TZID=Europe/Berlin:20261103T140000", "SUMMARY:Zahnarztkontrolle"),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261103T140000", "DTEND;TZID=Europe/Berlin:20261103T150000", "SUMMARY:Zahnarztkontrolle"),
	))
	w := plugin.WidgetRequest{Widget: "agenda", Width: 500, Height: 200,
		Args:  map[string]any{"days": 1, "lines": 2, "headings": false},
		Style: plugin.Style{Padding: 4, Rule: 1, TextPx: 24}}
	img := render.NewCanvas(500, 200, 4)
	if err := p.agenda(&plugin.Request{Now: p.now}, w, img); err != nil {
		t.Fatal(err)
	}
	area := img.Rect.Inset(w.Style.Padding)
	lineH := area.Dy() / 2
	size := max(min(design.NewScale(w.Style.TextPx, area.Dy()).Detail, 0.6*float64(lineH)), render.MinSize)
	all, whenW, _ := p.agendaLayout(2, p.agendaArgs(w.Arg(), false), area, size)
	if len(all) != 2 || !all[0].running || all[1].running {
		t.Fatalf("running flags = %+v", all)
	}
	// The time column is measured with the bold face of the running line.
	if !all[0].event || whenW != render.Measure(all[0].when, size, true) || whenW <= render.Measure(all[0].when, size, false) {
		t.Errorf("time column = %d, running %q bold %d regular %d", whenW, all[0].when,
			render.Measure(all[0].when, size, true), render.Measure(all[0].when, size, false))
	}
	textX := area.Min.X + whenW + int(size*0.6)
	inkRight := func(i int) int {
		for x := area.Max.X - 1; x >= textX; x-- {
			for y := area.Min.Y + i*lineH; y < area.Min.Y+(i+1)*lineH; y++ {
				if img.At(x, y) != render.White {
					return x
				}
			}
		}
		return -1
	}
	if running, upcoming := inkRight(0), inkRight(1); running <= upcoming {
		t.Errorf("running title is not bold: %d <= %d", running, upcoming)
	}

	// An all-day event is not a running timed event.
	allDay := agendaPluginAt(t, now, ics(
		vevent("UID:c", "DTSTART;VALUE=DATE:20261103", "DTEND;VALUE=DATE:20261104", "SUMMARY:Urlaub"),
	))
	lines, _ := allDay.agendaLines(2, allDay.agendaArgs(map[string]any{"days": 1}, true))
	if len(lines) != 2 || !lines[1].event || lines[1].running {
		t.Errorf("all-day line = %+v", lines)
	}
}

// Only the agenda widget declares past_today; the values of a text page do not.
func TestPastTodayArgumentDeclared(t *testing.T) {
	p := &calendarPlugin{}
	for _, w := range p.Describe().Widgets {
		if _, ok := w.Args["past_today"]; ok != (w.Widget == "agenda") {
			t.Errorf("%s: past_today declared %v", w.Widget, ok)
		}
	}
	for _, v := range p.Describe().Values {
		if _, ok := v.Args["past_today"]; ok {
			t.Errorf("value %s declares past_today", v.Name)
		}
	}
}
