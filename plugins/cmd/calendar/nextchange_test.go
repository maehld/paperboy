package main

import (
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

func TestAgendaNextChange(t *testing.T) {
	data := ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T150000",
			"DTEND;TZID=Europe/Berlin:20261103T160000", "SUMMARY:Zahnarzt"),
		vevent("UID:b", "DTSTART;TZID=Europe/Berlin:20261104T090000",
			"DTEND;TZID=Europe/Berlin:20261104T100000", "SUMMARY:Termin"),
	)
	day := time.Date(2026, 11, 3, 0, 0, 0, 0, berlin)
	nextDay := day.AddDate(0, 0, 1)
	at := func(h, m int) time.Time { return time.Date(2026, 11, 3, h, m, 0, 0, berlin) }
	w := plugin.WidgetRequest{Widget: "agenda", Args: map[string]any{"days": 1}}

	// The next event start makes the event running.
	p := agendaPlugin(t, data)
	if got := p.NextChange(&plugin.Request{Now: p.now}, w); !got.Equal(at(15, 0)) {
		t.Errorf("before the event = %v, want %v", got, at(15, 0))
	}
	// The event end makes it ended; before midnight the start is past.
	p = agendaPluginAt(t, at(15, 30), data)
	if got := p.NextChange(&plugin.Request{Now: p.now}, w); !got.Equal(at(16, 0)) {
		t.Errorf("while running = %v, want %v", got, at(16, 0))
	}
	// After the event, the next change is local midnight, also with past_today.
	for _, past := range []bool{false, true} {
		args := map[string]any{"days": 1, "past_today": past}
		p = agendaPluginAt(t, at(16, 30), data)
		got := p.NextChange(&plugin.Request{Now: p.now}, plugin.WidgetRequest{Widget: "agenda", Args: args})
		if !got.Equal(nextDay) {
			t.Errorf("past_today %v = %v, want %v", past, got, nextDay)
		}
	}
	// An event tomorrow starts after the day rollover, so midnight comes first.
	tomorrow := agendaPlugin(t, ics(
		vevent("UID:c", "DTSTART;TZID=Europe/Berlin:20261104T090000",
			"DTEND;TZID=Europe/Berlin:20261104T100000", "SUMMARY:Morgen"),
	))
	wide := plugin.WidgetRequest{Widget: "agenda", Args: map[string]any{"days": 2}}
	if got := tomorrow.NextChange(&plugin.Request{Now: tomorrow.now}, wide); !got.Equal(nextDay) {
		t.Errorf("tomorrow event = %v, want midnight %v", got, nextDay)
	}
}

// TestAgendaNextChangeUsesCalendarFilter checks that a widget hint follows the
// calendars argument of its own cell.
func TestAgendaNextChangeUsesCalendarFilter(t *testing.T) {
	p := filterPlugin(t)
	nextDay := time.Date(2026, 11, 4, 0, 0, 0, 0, berlin)
	for _, tc := range []struct {
		calendar string
		want     time.Time
	}{
		{"Familie", time.Date(2026, 11, 3, 18, 0, 0, 0, berlin)},
		{"Privat", time.Date(2026, 11, 3, 19, 30, 0, 0, berlin)},
		{"Arbeit", nextDay},
	} {
		w := plugin.WidgetRequest{Widget: "agenda", Args: map[string]any{
			"days": 2, "calendars": []any{tc.calendar},
		}}
		if got := p.NextChange(&plugin.Request{Now: p.now}, w); !got.Equal(tc.want) {
			t.Errorf("%s = %v, want %v", tc.calendar, got, tc.want)
		}
	}
	// An unknown calendar is an error for Render, so it gives no hint.
	w := plugin.WidgetRequest{Widget: "agenda", Args: map[string]any{"calendars": []any{"Fehlt"}}}
	if got := p.NextChange(&plugin.Request{Now: p.now}, w); !got.IsZero() {
		t.Errorf("unknown calendar = %v, want zero", got)
	}
}

func TestBirthdaysNextChange(t *testing.T) {
	p := filterPlugin(t)
	p.opts.birthdays = []string{"Geburtstage"}
	p.events = append(p.events, event{
		Start: "2026-11-04T23:00:00Z", End: "2026-11-05T23:00:00Z",
		First: "1985-11-04T23:00:00Z", AllDay: true, Title: "Anna", Calendar: "Geburtstage",
	})
	p.calendars = append(p.calendars, "Geburtstage")
	w := plugin.WidgetRequest{Widget: "birthdays", Args: map[string]any{"days": 4}}
	want := time.Date(2026, 11, 4, 0, 0, 0, 0, berlin)
	if got := p.NextChange(&plugin.Request{Now: p.now}, w); !got.Equal(want) {
		t.Errorf("birthdays = %v, want %v", got, want)
	}
}

func TestMonthAndWeekNextChange(t *testing.T) {
	data := ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T150000",
			"DTEND;TZID=Europe/Berlin:20261103T160000", "SUMMARY:Zahnarzt"),
	)
	end := time.Date(2026, 11, 3, 16, 0, 0, 0, berlin)
	nextDay := time.Date(2026, 11, 4, 0, 0, 0, 0, berlin)
	month := plugin.WidgetRequest{Widget: "month"}
	week := plugin.WidgetRequest{Widget: "week", Args: map[string]any{"days": 2, "start": "today"}}

	// The month grid grays an ended event, so its end comes before midnight.
	p := agendaPlugin(t, data)
	if got := p.NextChange(&plugin.Request{Now: p.now}, month); !got.Equal(end) {
		t.Errorf("month before the end = %v, want %v", got, end)
	}
	// The week grid shows all events without a past mark; only midnight matters.
	if got := p.NextChange(&plugin.Request{Now: p.now}, week); !got.Equal(nextDay) {
		t.Errorf("week = %v, want %v", got, nextDay)
	}
	// After the event both widgets wait for local midnight.
	p = agendaPluginAt(t, time.Date(2026, 11, 3, 16, 30, 0, 0, berlin), data)
	if got := p.NextChange(&plugin.Request{Now: p.now}, month); !got.Equal(nextDay) {
		t.Errorf("month after the end = %v, want %v", got, nextDay)
	}
	if got := p.NextChange(&plugin.Request{Now: p.now}, week); !got.Equal(nextDay) {
		t.Errorf("week after the event = %v, want %v", got, nextDay)
	}
	// An unknown calendar gives no hint for either rendered widget.
	p = filterPlugin(t)
	w := plugin.WidgetRequest{Widget: "week", Args: map[string]any{"calendars": []any{"Fehlt"}}}
	if got := p.NextChange(&plugin.Request{Now: p.now}, w); !got.IsZero() {
		t.Errorf("unknown calendar week = %v, want zero", got)
	}
	w = plugin.WidgetRequest{Widget: "month", Args: map[string]any{"calendars": []any{"Fehlt"}}}
	if got := p.NextChange(&plugin.Request{Now: p.now}, w); !got.IsZero() {
		t.Errorf("unknown calendar month = %v, want zero", got)
	}
}

// TestNextChangeReachesRenderResult runs a real render request through the SDK
// so the calendar hint reaches the widget result (ADR 0265).
func TestNextChangeReachesRenderResult(t *testing.T) {
	p := agendaPlugin(t, ics(
		vevent("UID:a", "DTSTART;TZID=Europe/Berlin:20261103T150000",
			"DTEND;TZID=Europe/Berlin:20261103T160000", "SUMMARY:Zahnarzt"),
	))
	p.ready = make(chan struct{})
	close(p.ready)
	p.loaded = p.events
	p.loadedCalendars = p.calendars
	d := testDisplay{name: "sticky", width: 800, height: 480, ppi: 236, scale: 1, levels: 4}
	req := &plugin.Request{
		Action: plugin.ActionRender, Levels: 4, Language: "de", Timezone: "Europe/Berlin", Now: p.now,
		Widgets: []plugin.WidgetRequest{{Widget: "agenda", Layout: d.layout(772, 436)}},
	}
	msg := plugin.Handle(p, req)
	if msg.Error != "" || len(msg.Widgets) != 1 || msg.Widgets[0].Error != "" {
		t.Fatalf("render: error %q widgets %+v", msg.Error, msg.Widgets)
	}
	got, ok := msg.Widgets[0].NextChangeTime()
	want := time.Date(2026, 11, 3, 15, 0, 0, 0, berlin)
	if !ok || !got.Equal(want) {
		t.Fatalf("result next_change = %v, %v, want %v", got, ok, want)
	}
}
