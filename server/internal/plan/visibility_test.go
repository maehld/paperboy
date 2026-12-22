package plan

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// visibilityPlan keeps one page per kind of visibility; together the windows
// cover the week.
const visibilityPlan = `
windows:
  day:   { from: "06:00", to: "22:00" }
  night: { from: "22:00", to: "06:00" }
  work:  { from: "08:00", to: "17:00", weekdays: [mon, tue, wed, thu, fri] }

pages:
  - { page: tag,   visible: day }
  - { page: nacht, visible: night }
  - immer
  - { page: buero, visible: work }
  - { page: alarm, visible: never }
`

// TestVisibilityRotation checks which pages a device sees at a moment.
func TestVisibilityRotation(t *testing.T) {
	p := parse(t, visibilityPlan)
	for _, tc := range []struct {
		when time.Time
		want string
	}{
		{at(t, 2026, time.October, 20, 12, 0), "tag,immer,buero"}, // Tuesday
		{at(t, 2026, time.October, 20, 23, 0), "nacht,immer"},     // Tuesday night
		{at(t, 2026, time.October, 24, 12, 0), "tag,immer"},       // Saturday
		{at(t, 2026, time.October, 21, 5, 59), "nacht,immer"},     // night ends
		{at(t, 2026, time.October, 21, 6, 0), "tag,immer"},        // day starts, work not yet
		{at(t, 2026, time.October, 20, 21, 59), "tag,immer"},      // before 22:00
		{at(t, 2026, time.October, 20, 22, 0), "nacht,immer"},     // day page leaves
	} {
		got := strings.Join(p.Effective("", tc.when), ",")
		if got != tc.want {
			t.Fatalf("%s: %q, want %q", tc.when.Format("Mon 15:04"), got, tc.want)
		}
	}
	// A trigger lifts a page outside its window and a never page alike.
	if got := strings.Join(p.Effective("tag", at(t, 2026, time.October, 20, 23, 0)), ","); got != "tag,nacht,immer" {
		t.Fatalf("trigger lifts the day page: %q", got)
	}
	if got := strings.Join(p.Effective("alarm", at(t, 2026, time.October, 20, 12, 0)), ","); got != "tag,immer,buero,alarm" {
		t.Fatalf("trigger lifts a never page at its place: %q", got)
	}
	if !p.InRotation("immer", at(t, 2026, time.October, 20, 3, 0)) ||
		p.InRotation("alarm", at(t, 2026, time.October, 20, 3, 0)) ||
		p.InRotation("buero", at(t, 2026, time.October, 24, 12, 0)) {
		t.Fatal("InRotation does not follow the windows")
	}
}

// TestWeekdayIsTheWeekdayOfTheMoment pins the rule of ADR 0158 for a window
// that crosses midnight: the weekday is the one of the moment.
func TestWeekdayIsTheWeekdayOfTheMoment(t *testing.T) {
	p := parse(t, `
windows:
  friday: { from: "22:00", to: "06:00", weekdays: [fri] }
pages:
  - immer
  - { page: freitag, visible: friday }
`)
	if !p.InRotation("freitag", at(t, 2026, time.October, 23, 23, 0)) {
		t.Fatal("friday evening belongs to the window")
	}
	if p.InRotation("freitag", at(t, 2026, time.October, 24, 3, 0)) {
		t.Fatal("saturday morning is saturday, not friday")
	}
	// The window is a set of minutes per weekday: Friday owns 00:00-06:00 and
	// 22:00-24:00, so the tail of Thursday night belongs to it.
	if !p.InRotation("freitag", at(t, 2026, time.October, 23, 3, 0)) {
		t.Fatal("the weekday of the moment makes friday morning belong to it")
	}
}

// TestVisibilityInterval checks a refresh window with weekdays.
func TestVisibilityInterval(t *testing.T) {
	p := parse(t, `
windows:
  work: { from: "08:00", to: "17:00", weekdays: [mon, tue, wed, thu, fri] }
pages: [immer]
refresh:
  default: 1h
  windows:
    - { window: work, interval: 10m }
`)
	if got := p.Interval(at(t, 2026, time.October, 20, 12, 0)); got != 10*time.Minute {
		t.Fatalf("tuesday noon: %s", got)
	}
	if got := p.Interval(at(t, 2026, time.October, 24, 12, 0)); got != time.Hour {
		t.Fatalf("saturday noon: %s", got)
	}
}

// TestVisibilityEdges checks which window edges wake the device: the one that
// removes the shown page, and under first the one that changes the first page.
func TestVisibilityEdges(t *testing.T) {
	p := parse(t, visibilityPlan)
	sunday := at(t, 2026, time.October, 18, 5, 59)
	// The shown page leaves at 06:00.
	if got := p.UntilNextChange(sunday, "nacht", nil); got != time.Minute {
		t.Fatalf("leaving page: %s", got)
	}
	// An entering page does not wake the device.
	if got := p.UntilNextChange(sunday, "immer", nil); got != 0 {
		t.Fatalf("entering page must not wake: %s", got)
	}
	// Nothing changes for a never page, so nothing wakes it.
	if got := p.UntilNextChange(sunday, "alarm", nil); got != 0 {
		t.Fatalf("never page: %s", got)
	}
	// first watches the first page of the rotation.
	if got := p.UntilNextChange(sunday, "immer", func(at time.Time) string {
		if list := p.Effective("", at); len(list) > 0 {
			return list[0]
		}
		return ""
	}); got != time.Minute {
		t.Fatalf("first page changes at 06:00: %s", got)
	}
	if got := p.UntilNextChange(sunday, "immer", nil); got != 0 {
		t.Fatalf("current keeps the page: %s", got)
	}
	// The preview names every edge.
	if got := p.NextChange(sunday); got != time.Minute {
		t.Fatalf("next change: %s", got)
	}
}

// TestVisibilityEdgeWithWeekday checks that the weekday boundary at local
// midnight counts as an edge when it removes the shown page.
func TestVisibilityEdgeWithWeekday(t *testing.T) {
	p := parse(t, `
windows:
  friday: { from: "22:00", to: "06:00", weekdays: [fri] }
pages: [immer, { page: freitag, visible: friday }]
`)
	// Friday 23:00: the page belongs to Friday only, so midnight ends it.
	if got := p.UntilNextChange(at(t, 2026, time.October, 23, 23, 0), "freitag", nil); got != time.Hour {
		t.Fatalf("midnight edge: %s", got)
	}
	// An always page does not care about the weekday boundary.
	if got := p.UntilNextChange(at(t, 2026, time.October, 23, 23, 0), "immer", nil); got != 0 {
		t.Fatalf("always page: %s", got)
	}
}

// TestPlanTimezoneApplies checks that Effective, InRotation and the change
// lookups use the plan timezone when the moment arrives in another zone
// (#841).
func TestPlanTimezoneApplies(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(strings.NewReader(`
windows:
  abend: { from: "22:00", to: "23:00", weekdays: [fri] }
pages:
  - immer
  - { page: abend, visible: abend }
`), loc)
	if err != nil {
		t.Fatal(err)
	}
	// Friday 22:30 in Tokyo is Friday 13:30 UTC.
	fridayEvening := time.Date(2026, time.October, 23, 13, 30, 0, 0, time.UTC)
	if !p.InRotation("abend", fridayEvening) {
		t.Fatal("Friday evening in Tokyo is inside the window")
	}
	if got := strings.Join(p.Effective("", fridayEvening), ","); got != "immer,abend" {
		t.Fatalf("effective at Friday evening in Tokyo: %q", got)
	}
	if got := p.UntilNextChange(fridayEvening, "abend", nil); got != 30*time.Minute {
		t.Fatalf("until window ends in Tokyo: %s", got)
	}
	if got := p.NextChange(fridayEvening); got != 30*time.Minute {
		t.Fatalf("next change in Tokyo: %s", got)
	}
	// Friday 22:30 UTC is Saturday 07:30 in Tokyo, so neither the weekday
	// nor the time of day matches the Friday evening window.
	saturdayMorning := time.Date(2026, time.October, 23, 22, 30, 0, 0, time.UTC)
	if p.InRotation("abend", saturdayMorning) {
		t.Fatal("Saturday morning in Tokyo is outside the window")
	}
	if got := strings.Join(p.Effective("", saturdayMorning), ","); got != "immer" {
		t.Fatalf("effective at Saturday morning in Tokyo: %q", got)
	}
}

// TestVisibilityParseErrors covers the new keys and their rules.
func TestVisibilityParseErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{"unknown window", "windows:\n  day: {from: \"06:00\", to: \"22:00\"}\npages: [{page: a, visible: nacht}]\n",
			`window "nacht" is not declared`},
		{"reserved name", "windows:\n  never: {from: \"06:00\", to: \"22:00\"}\npages: [a]\n", "is a visibility, not a window"},
		{"coverage gap", "windows:\n  m: {from: \"08:00\", to: \"16:00\"}\npages: [{page: a, visible: m}]\n", "no page is visible at"},
		{"all never", "pages: [{page: a, visible: never}]\n", "no page is ever visible"},
		{"hidden and visible", "windows:\n  d: {from: \"06:00\", to: \"22:00\"}\npages: [{page: a, hidden: true, visible: d}]\n",
			"hidden and visible name the same thing"},
		{"empty list", "pages: [{page: a, visible: []}]\n", "visible takes always, never or a window"},
		{"always in a list", "pages: [{page: a, visible: [always, day]}]\n", "cannot stand in a list"},
		{"bad window name", "pages: [{page: a, visible: [Day]}]\n", "only a-z, 0-9 and -"},
		{"window without edges", "windows:\n  d: {from: \"06:00\"}\npages: [a]\n", "from and to are required"},
		{"window same edges", "windows:\n  d: {from: \"06:00\", to: \"06:00\"}\npages: [a]\n", "from and to must differ"},
		{"bad weekday", "windows:\n  d: {from: \"06:00\", to: \"22:00\", weekdays: [funday]}\npages: [a]\n",
			"unknown weekday"},
		{"unknown refresh window", "pages: [a]\nrefresh:\n  windows:\n    - {window: d, interval: 10m}\n",
			`window "d" is not declared`},
		{"refresh window without interval", "windows:\n  d: {from: \"06:00\", to: \"22:00\"}\npages: [a]\nrefresh:\n  windows:\n    - {window: d}\n",
			"interval must be at least 1s"},
		{"refresh window with edges", "windows:\n  d: {from: \"06:00\", to: \"22:00\"}\npages: [a]\nrefresh:\n  windows:\n    - {window: d, from: \"06:00\", to: \"22:00\", interval: 10m}\n",
			"takes no from and to"},
		{"unknown window key", "windows:\n  d: {from: \"06:00\", to: \"22:00\", x: 1}\npages: [a]\n", "field x not found"},
		{"duplicate window", "windows:\n  d: {from: \"06:00\", to: \"22:00\"}\npages: [{page: a, visible: [d, d]}]\n", "is listed twice"},
	} {
		if err := parseErr(t, tc.src); !strings.Contains(err, tc.want) {
			t.Fatalf("%s: got %q, want %q", tc.name, err, tc.want)
		}
	}
}

// TestVisibilityWindowsMayOverlap checks that only refresh windows must not
// overlap; two visibility windows may share a minute.
func TestVisibilityWindowsMayOverlap(t *testing.T) {
	p := parse(t, `
windows:
  morning: { from: "06:00", to: "12:00" }
  noon:    { from: "11:00", to: "18:00" }
pages:
  - { page: a, visible: [morning, noon] }
  - b
`)
	if !p.InRotation("a", at(t, 2026, time.October, 20, 11, 30)) {
		t.Fatal("an overlapping window must count")
	}
}

// TestHiddenAliasWarns reads the key that visible replaces and warns about it.
func TestHiddenAliasWarns(t *testing.T) {
	p := parse(t, "pages: [a, {page: b, hidden: true}]\n")
	if !p.Pages[1].Visible.Never || p.Pages[0].Visible.Never {
		t.Fatalf("alias: %+v", p.Pages)
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "hidden") {
		t.Fatalf("warnings: %v", p.Warnings)
	}
	// A plan without the old key stays quiet.
	if q := parse(t, "pages: [a]\n"); len(q.Warnings) != 0 {
		t.Fatalf("warnings: %v", q.Warnings)
	}
}

// TestInlineRefreshWindowIsAdopted reads the old inline form and names it, so
// the next save writes the new one.
func TestInlineRefreshWindowIsAdopted(t *testing.T) {
	p := parse(t, `
pages: [a]
refresh:
  default: 1h
  windows:
    - { from: "08:00", to: "16:00", interval: 10m }
`)
	if len(p.Refresh.Windows) != 1 || p.Refresh.Windows[0].Window != "0800-1600" {
		t.Fatalf("window: %+v", p.Refresh.Windows)
	}
	if _, ok := p.Windows["0800-1600"]; !ok {
		t.Fatalf("named window: %+v", p.Windows)
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "0800-1600") {
		t.Fatalf("warnings: %v", p.Warnings)
	}
	if got := p.Interval(at(t, 2026, time.October, 20, 9, 0)); got != 10*time.Minute {
		t.Fatalf("interval: %s", got)
	}
	data, err := Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "- {window: 0800-1600, interval: 10m}") {
		t.Fatalf("encode:\n%s", data)
	}
	if _, err := Parse(bytes.NewReader(data), nil); err != nil {
		t.Fatalf("reparse: %v\n%s", err, data)
	}
}

// TestVisibilityJSON keeps the written form in the editor API.
func TestVisibilityJSON(t *testing.T) {
	p := parse(t, visibilityPlan)
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`{"page":"tag","visible":"day"}`,
		`{"page":"alarm","visible":"never"}`,
		`{"page":"buero","visible":"work"}`,
		`"windows":{"day":{"from":"06:00","to":"22:00"}`,
		`"weekdays":["mon","tue","wed","thu","fri"]`,
	} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("missing %s in %s", want, data)
		}
	}
	var back Plan
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Pages, back.Pages) || !reflect.DeepEqual(p.Windows, back.Windows) {
		t.Fatalf("JSON round trip changed the plan\nwant %+v\ngot  %+v", p.Pages, back.Pages)
	}
	// A list of windows stays a list.
	var many Plan
	if err := json.Unmarshal([]byte(`{"pages":[{"page":"a","visible":["x","y"]}],"windows":{"x":{"from":"06:00","to":"12:00"},"y":{"from":"18:00","to":"22:00"}}}`), &many); err != nil {
		t.Fatal(err)
	}
	if len(many.Pages[0].Visible.Windows) != 2 {
		t.Fatalf("list: %+v", many.Pages[0].Visible)
	}
}

// TestWindowsCoverTheWeek checks that two windows can cover the week without a
// page that is always visible.
func TestWindowsCoverTheWeek(t *testing.T) {
	p := parse(t, `
windows:
  day:   { from: "06:00", to: "22:00" }
  night: { from: "22:00", to: "06:00" }
pages:
  - { page: tag,   visible: day }
  - { page: nacht, visible: night }
`)
	for _, tc := range []struct {
		when time.Time
		want string
	}{
		{at(t, 2026, time.October, 20, 12, 0), "tag"},
		{at(t, 2026, time.October, 20, 23, 0), "nacht"},
		{at(t, 2026, time.October, 24, 3, 0), "nacht"},
	} {
		if got := strings.Join(p.Effective("", tc.when), ","); got != tc.want {
			t.Fatalf("%s: %q, want %q", tc.when.Format("Mon 15:04"), got, tc.want)
		}
	}
}

// TestHiddenFalseWarns names the key that visible replaces also when it is
// false, because the key itself is old (ADR 0192).
func TestHiddenFalseWarns(t *testing.T) {
	p := parse(t, "pages: [a, {page: b, hidden: false}]\n")
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "hidden: false") {
		t.Fatalf("warnings: %v", p.Warnings)
	}
	if p.Pages[1].Visible.Never || len(p.Pages[1].Visible.Windows) != 0 {
		t.Fatalf("hidden: false must stay always: %+v", p.Pages[1].Visible)
	}
}

// TestRefreshWindowWithWeekdays checks the interval and the edges of a refresh
// window that names one weekday.
func TestRefreshWindowWithWeekdays(t *testing.T) {
	p := parse(t, `
windows:
  work: { from: "08:00", to: "17:00", weekdays: [mon] }
pages: [immer]
refresh:
  default: 1h
  windows:
    - { window: work, interval: 10m }
`)
	if got := p.Interval(at(t, 2026, time.October, 19, 12, 0)); got != 10*time.Minute {
		t.Fatalf("monday noon: %s", got)
	}
	if got := p.Interval(at(t, 2026, time.October, 20, 12, 0)); got != time.Hour {
		t.Fatalf("tuesday noon: %s", got)
	}
	// Monday noon ends at 17:00, five hours away.
	if got := p.UntilNextChange(at(t, 2026, time.October, 19, 12, 0), "", nil); got != 5*time.Hour {
		t.Fatalf("monday edge: %s", got)
	}
	// Wednesday noon: neither midnight nor 17:00 changes the interval, so the
	// next change is next Monday 08:00. The week of the DST change is one hour
	// longer.
	if got := p.UntilNextChange(at(t, 2026, time.October, 21, 12, 0), "", nil); got != 117*time.Hour {
		t.Fatalf("wednesday edge: %s", got)
	}
}

// TestUntilNextChangeWithinEightDays ignores an edge further away.
func TestUntilNextChangeWithinEightDays(t *testing.T) {
	p := parse(t, `
pages: [a]
triggers:
  - when: [{ value: date, from: "2026-11-01" }]
    page: a
`)
	if got := p.UntilNextChange(at(t, 2026, time.October, 21, 12, 0), "", nil); got != 0 {
		t.Fatalf("a date ten days away must not wake: %s", got)
	}
}

// TestSpanJSONRejectsUnknownKeys keeps the editor API as strict as the file.
func TestSpanJSONRejectsUnknownKeys(t *testing.T) {
	var p Plan
	err := json.Unmarshal([]byte(`{"pages":["a"],"windows":{"d":{"from":"06:00","to":"22:00","weekday":["mon"]}}}`), &p)
	if err == nil || !strings.Contains(err.Error(), "field weekday not found") {
		t.Fatalf("error: %v", err)
	}
}
