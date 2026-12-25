package main

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

func berlin(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func at(t *testing.T, y int, m time.Month, d, h, min int) time.Time {
	t.Helper()
	return time.Date(y, m, d, h, min, 0, 0, berlin(t))
}

// config is one valid config section with two children.
func config() plugin.Values {
	return plugin.Values{
		"children": map[string]any{
			"anna": map[string]any{
				"periods": []any{"08:00", "08:45", "09:45", "10:30"},
				"week": map[string]any{
					"mon": []any{"Mathe", "Mathe", "Deutsch", "Sport"},
					"tue": []any{"Bio", "Chemie", "Mathe", "Mathe"},
					"sat": []any{"Kunst"},
				},
			},
			"ben": map[string]any{
				"periods":  []any{"08:00", "09:00"},
				"duration": "60m",
				"week": map[string]any{
					"mon": []any{"Physik", ""},
				},
			},
		},
	}
}

func configured(t *testing.T) *timetable {
	t.Helper()
	p := &timetable{}
	if err := p.Configure(config(), &plugin.Request{}); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestConfigure(t *testing.T) {
	p := configured(t)
	if len(p.names) != 2 || p.names[0] != "anna" || p.names[1] != "ben" {
		t.Fatalf("names %v", p.names)
	}
	anna := p.children["anna"]
	if anna.duration != 45 || len(anna.periods) != 4 || anna.minutes[1] != 8*60+45 {
		t.Fatalf("anna %+v", anna)
	}
	if got := anna.week[0]; len(got) != 4 || got[0] != "Mathe" || got[2] != "Deutsch" {
		t.Fatalf("monday %q", got)
	}
	if got := p.children["ben"].duration; got != 60 {
		t.Fatalf("ben duration %d", got)
	}
}

func TestConfigureErrors(t *testing.T) {
	cases := map[string]plugin.Values{
		"missing children": {},
		"empty children":   {"children": map[string]any{}},
		"unknown child key": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{"08:00"}, "week": map[string]any{"mon": []any{"Mathe"}}, "x": 1},
		}},
		"unknown day": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{"08:00"}, "week": map[string]any{"monday": []any{"Mathe"}}},
		}},
		"bad time": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{"8 Uhr"}, "week": map[string]any{"mon": []any{"Mathe"}}},
		}},
		"unsorted times": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{"09:00", "08:00"}, "week": map[string]any{"mon": []any{"Mathe"}}},
		}},
		"too many subjects": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{"08:00"}, "week": map[string]any{"mon": []any{"Mathe", "Deutsch"}}},
		}},
		"missing week": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{"08:00"}},
		}},
		"bad duration": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{"08:00"}, "duration": "45", "week": map[string]any{"mon": []any{"Mathe"}}},
		}},
		"duration too long": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{"08:00"}, "duration": "4h", "week": map[string]any{"mon": []any{"Mathe"}}},
		}},
		"subject is a number": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{"08:00"}, "week": map[string]any{"mon": []any{3}}},
		}},
		"top-level key": {"periods": []any{"08:00"}},
		"empty child name": {"children": map[string]any{
			" ": map[string]any{"periods": []any{"08:00"}, "week": map[string]any{"mon": []any{"Mathe"}}},
		}},
		"child is not a map": {"children": map[string]any{"anna": "Mathe"}},
		"day is not a list": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{"08:00"}, "week": map[string]any{"mon": "Mathe"}},
		}},
		"duration is a number": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{"08:00"}, "duration": 45, "week": map[string]any{"mon": []any{"Mathe"}}},
		}},
		"overlapping lessons": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{"08:00", "08:30"}, "duration": "45m", "week": map[string]any{"mon": []any{"Mathe", "Deutsch"}}},
		}},
		"duplicate child name": {"children": map[string]any{
			"anna":  map[string]any{"periods": []any{"08:00"}, "week": map[string]any{"mon": []any{"Mathe"}}},
			" anna": map[string]any{"periods": []any{"08:00"}, "week": map[string]any{"mon": []any{"Deutsch"}}},
		}},
		"empty periods": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{}, "week": map[string]any{"mon": []any{"Mathe"}}},
		}},
		"periods not a list": {"children": map[string]any{
			"anna": map[string]any{"periods": "08:00", "week": map[string]any{"mon": []any{"Mathe"}}},
		}},
		"period not a string": {"children": map[string]any{
			"anna": map[string]any{"periods": []any{8}, "week": map[string]any{"mon": []any{"Mathe"}}},
		}},
	}
	for name, cfg := range cases {
		if err := (&timetable{}).Configure(cfg, &plugin.Request{}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestRuns(t *testing.T) {
	c := &child{
		periods:  []string{"08:00", "08:45", "09:45", "10:30", "11:30"},
		minutes:  []int{480, 525, 585, 630, 690},
		duration: 45,
		week: [7][]string{
			{"Mathe", "Mathe", "Mathe", "", ""},
			{"Mathe", "", "Mathe", "Mathe", "-"},
			{"Mathe", "mathe", "Deutsch", "Deutsch", "Sport"},
			{"", "-", "–", "—", ""},
			{"Mathe", "Mathe", "Mathe", "Mathe", ""},
		},
	}
	cases := []struct {
		day  int
		want []run
	}{
		{0, []run{{0, 1, "Mathe"}, {2, 2, "Mathe"}}}, // the break between 08:45 and 09:45 ends the run
		{1, []run{{0, 0, "Mathe"}, {2, 3, "Mathe"}}},
		{2, []run{{0, 1, "Mathe"}, {2, 3, "Deutsch"}, {4, 4, "Sport"}}},
		{3, nil},
		{4, []run{{0, 1, "Mathe"}, {2, 3, "Mathe"}}},
	}
	for _, tc := range cases {
		got := c.runs(tc.day)
		if len(got) != len(tc.want) {
			t.Fatalf("day %d: %v, want %v", tc.day, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("day %d run %d = %+v, want %+v", tc.day, i, got[i], tc.want[i])
			}
		}
	}
	if got := c.runs(9); got != nil {
		t.Errorf("day 9 = %v", got)
	}
}

func TestSubjectText(t *testing.T) {
	c := &child{}
	cases := []struct {
		r    run
		want string
	}{
		{run{0, 0, "Mathe"}, "Mathe"},
		{run{0, 1, "Mathe"}, "2× Mathe"},
		{run{0, 2, "Mathe"}, "3× Mathe"},
		{run{1, 2, "Deutsch"}, "2× Deutsch"},
		{run{0, 0, "Mathe\nLK"}, "Mathe LK"},
		{run{0, 1, "Mathe\nLK"}, "2× Mathe LK"},
	}
	for _, tc := range cases {
		if got := c.subjectText(tc.r); got != tc.want {
			t.Errorf("%+v = %q, want %q", tc.r, got, tc.want)
		}
	}
}

func TestParseSubject(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`Sach-\nunterricht`, "Sach-\nunterricht"},
		{"  Mathe \n LK  ", "Mathe\nLK"},
		{"Mathe\n\nLK", "Mathe\n\nLK"},
		{"\n ", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := parseSubject(tc.in); got != tc.want {
			t.Errorf("parseSubject(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBreaks(t *testing.T) {
	c := &child{minutes: []int{480, 525, 585, 630}, duration: 45}
	want := []bool{false, true, false, false}
	for i, w := range want {
		if got := c.hasBreak(i); got != w {
			t.Errorf("hasBreak(%d) = %v, want %v", i, got, w)
		}
	}
	if got := c.breakMinutes(1); got != 15 {
		t.Errorf("breakMinutes(1) = %d, want 15", got)
	}
	if got := c.breakMinutes(0); got != 0 {
		t.Errorf("breakMinutes(0) = %d, want 0", got)
	}
	for _, tc := range []struct{ gap, row, want int }{
		{0, 60, 0},
		{5, 60, 7},
		{15, 60, 20},
		{45, 60, 60},
		{60, 60, 80},
	} {
		if got := breakHeight(tc.gap, 45, tc.row); got != tc.want {
			t.Errorf("breakHeight(%d, 45, %d) = %d, want %d", tc.gap, tc.row, got, tc.want)
		}
	}
}

func TestCurrentPeriod(t *testing.T) {
	c := &child{minutes: []int{480, 525, 585, 630}, duration: 45}
	cases := []struct {
		h, m int
		want int
	}{
		{7, 59, -1},
		{8, 0, 0},
		{8, 44, 0},
		{8, 45, 1},
		{9, 29, 1},
		{9, 30, -1},
		{9, 45, 2},
		{10, 29, 2},
		{10, 30, 3},
		{11, 15, -1},
	}
	for _, tc := range cases {
		now := time.Date(2026, 12, 7, tc.h, tc.m, 0, 0, time.UTC)
		if got := c.currentPeriod(now); got != tc.want {
			t.Errorf("%02d:%02d = %d, want %d", tc.h, tc.m, got, tc.want)
		}
	}
}

func TestDayLines(t *testing.T) {
	p := configured(t)
	now := at(t, 2026, 12, 7, 9, 0) // Monday
	if err := p.Prepare(&plugin.Request{Language: "de", Timezone: "Europe/Berlin", Now: now}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(p.dayLines(p.children["anna"], 0, now), "\n"); got != "08:00 2× Mathe\n09:45 Deutsch\n10:30 Sport" {
		t.Errorf("today:\n%s", got)
	}
	if got := strings.Join(p.dayLines(p.children["anna"], 1, now), "\n"); got != "08:00 Bio\n08:45 Chemie\n09:45 2× Mathe" {
		t.Errorf("tomorrow:\n%s", got)
	}
	saturday := at(t, 2026, 12, 5, 9, 0)
	if got := strings.Join(p.dayLines(p.children["anna"], 0, saturday), "\n"); got != "08:00 Kunst" {
		t.Errorf("saturday:\n%s", got)
	}
	sunday := at(t, 2026, 12, 6, 9, 0)
	if got := strings.Join(p.dayLines(p.children["anna"], 0, sunday), "\n"); got != "Wochenende" {
		t.Errorf("sunday:\n%s", got)
	}
}

func TestDateLabels(t *testing.T) {
	day := at(t, 2026, 12, 9, 0, 0)
	en := &timetable{lang: "en"}
	if got := en.shortDate(day); got != "Dec 9" {
		t.Errorf("English date = %q", got)
	}
	if got := (&timetable{lang: "fr"}).weekday(day); got != "Wed" {
		t.Errorf("fallback weekday = %q", got)
	}
}

func TestChildFor(t *testing.T) {
	p := configured(t)
	c, err := p.childFor(plugin.Values{"child": ""})
	if err != nil || c != p.children["anna"] {
		t.Errorf("empty child: %v %v", c, err)
	}
	if _, err := p.childFor(plugin.Values{"child": "carla"}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("unknown child: %v", err)
	}
}

func TestValues(t *testing.T) {
	p := configured(t)
	now := at(t, 2026, 12, 7, 9, 0)
	m := plugin.Handle(p, &plugin.Request{
		Action: plugin.ActionValues, Language: "de", Timezone: "Europe/Berlin", Now: now,
		Values: []string{"today", "tomorrow"}, ValueArgs: plugin.Values{"child": "anna"},
	})
	if m.Error != "" {
		t.Fatal(m.Error)
	}
	if got := *m.Values["today"].Text; got != "08:00 2× Mathe\n09:45 Deutsch\n10:30 Sport" {
		t.Errorf("today:\n%s", got)
	}
	if got := *m.Values["tomorrow"].Text; got != "08:00 Bio\n08:45 Chemie\n09:45 2× Mathe" {
		t.Errorf("tomorrow:\n%s", got)
	}
	if m.MaxAge != int((30*time.Minute)/time.Second) {
		t.Errorf("max_age %d", m.MaxAge)
	}

	bad := plugin.Handle(p, &plugin.Request{Action: plugin.ActionValues, Values: []string{"today"}})
	if bad.Error != "" {
		t.Errorf("missing child: %+v", bad)
	}
	fallback := plugin.Handle(p, &plugin.Request{
		Action: plugin.ActionValues, Language: "de", Timezone: "Europe/Berlin", Now: now,
		Values: []string{"today"},
	})
	if fallback.Error != "" || fallback.Values["today"].Text == nil ||
		*fallback.Values["today"].Text != "08:00 2× Mathe\n09:45 Deutsch\n10:30 Sport" {
		t.Errorf("fallback child: %+v", fallback)
	}
	empty := plugin.Handle(p, &plugin.Request{
		Action: plugin.ActionValues, Language: "de", Timezone: "Europe/Berlin", Now: now,
		Values: []string{"today"}, ValueArgs: plugin.Values{"child": ""},
	})
	if empty.Error == "" || !strings.Contains(empty.Error, "is not one of") {
		t.Errorf("empty child: %+v", empty)
	}
	bad = plugin.Handle(p, &plugin.Request{Action: plugin.ActionValues, Values: []string{"today"}, ValueArgs: plugin.Values{"child": "carla"}})
	if bad.Error == "" || !strings.Contains(bad.Error, "is not one of") {
		t.Errorf("unknown child: %+v", bad)
	}
	bad = plugin.Handle(p, &plugin.Request{Action: plugin.ActionValues, Values: []string{"today"}, ValueArgs: plugin.Values{"child": "anna", "x": 1}})
	if bad.Error == "" || !strings.Contains(bad.Error, "unknown keys") {
		t.Errorf("unknown arg: %+v", bad)
	}
}

func TestMaxAge(t *testing.T) {
	p := configured(t)
	loc := berlin(t)
	cases := []struct {
		now  time.Time
		want time.Duration
	}{
		{time.Date(2026, 12, 7, 8, 0, 0, 0, loc), 45 * time.Minute}, // end of the first period
		{time.Date(2026, 12, 7, 8, 44, 0, 0, loc), time.Minute},
		{time.Date(2026, 12, 7, 8, 45, 0, 0, loc), 15 * time.Minute}, // ben's first period ends at 09:00
		{time.Date(2026, 12, 7, 9, 30, 0, 0, loc), 15 * time.Minute}, // next period starts
		{time.Date(2026, 12, 7, 23, 59, 0, 0, loc), time.Minute},
	}
	for _, tc := range cases {
		got := p.MaxAge(&plugin.Request{Timezone: "Europe/Berlin", Now: tc.now})
		if got != tc.want {
			t.Errorf("%s = %s, want %s", tc.now.Format("15:04"), got, tc.want)
		}
	}
}

func TestNextChange(t *testing.T) {
	p := configured(t)
	loc := berlin(t)
	req := func(now time.Time) *plugin.Request {
		return &plugin.Request{Timezone: "Europe/Berlin", Now: now}
	}
	anna := plugin.WidgetRequest{Widget: "week", Args: map[string]any{"child": "anna"}}
	ben := plugin.WidgetRequest{Widget: "week", Args: map[string]any{"child": "ben"}}
	// 08:00: Anna's first period ends at 08:45; Ben's starts at 09:00.
	now := time.Date(2026, 12, 7, 8, 0, 0, 0, loc)
	if got, want := p.NextChange(req(now), anna), time.Date(2026, 12, 7, 8, 45, 0, 0, loc); !got.Equal(want) {
		t.Errorf("anna NextChange = %v, want %v", got, want)
	}
	if got, want := p.NextChange(req(now), ben), time.Date(2026, 12, 7, 9, 0, 0, 0, loc); !got.Equal(want) {
		t.Errorf("ben NextChange = %v, want %v", got, want)
	}
	// No period is left: the hint is local midnight.
	evening := time.Date(2026, 12, 7, 20, 0, 0, 0, loc)
	if got, want := p.NextChange(req(evening), anna), time.Date(2026, 12, 8, 0, 0, 0, 0, loc); !got.Equal(want) {
		t.Errorf("evening NextChange = %v, want %v", got, want)
	}
	// An unknown child cannot be rendered, so it has no hint.
	if got := p.NextChange(req(now), plugin.WidgetRequest{Args: map[string]any{"child": "nope"}}); !got.IsZero() {
		t.Errorf("unknown child NextChange = %v", got)
	}
}

func TestRenderViaProtocol(t *testing.T) {
	p := configured(t)
	now := at(t, 2026, 12, 7, 9, 0)
	req := &plugin.Request{
		Action: plugin.ActionRender, Levels: 4, Language: "de", Timezone: "Europe/Berlin", Now: now,
		Page: plugin.PageInfo{Width: 800, Height: 480},
		Widgets: []plugin.WidgetRequest{
			{Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 240}, PaddingPx: 8, RulePx: 1, BodyPx: 28},
				Args: map[string]any{"child": "anna"}},
			{Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 440}, PaddingPx: 8, RulePx: 1, BodyPx: 28},
				Args: map[string]any{"child": "ben", "days": 1, "start": "today"}},
		},
	}
	m := plugin.Handle(p, req)
	if m.Error != "" || len(m.Widgets) != 2 {
		t.Fatalf("%+v", m)
	}
	for i, res := range m.Widgets {
		if res.Error != "" || len(res.PNG) == 0 {
			t.Fatalf("widget %d: %+v", i, res)
		}
		img, err := png.Decode(bytes.NewReader(res.PNG))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() != req.Widgets[i].Layout.Cell.Width || img.Bounds().Dy() != req.Widgets[i].Layout.Cell.Height {
			t.Errorf("widget %d size %v", i, img.Bounds())
		}
		ink := 0
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				if r, g, b, _ := img.At(x, y).RGBA(); r+g+b < 3*0x8000 {
					ink++
				}
			}
		}
		if ink == 0 {
			t.Errorf("widget %d drew nothing", i)
		}
	}
	if want := int(30 * time.Minute / time.Second); m.MaxAge != want {
		t.Errorf("max_age %d, want %d", m.MaxAge, want)
	}
}

func TestRenderTooSmall(t *testing.T) {
	p := configured(t)
	now := at(t, 2026, 12, 7, 9, 0)
	req := &plugin.Request{
		Action: plugin.ActionRender, Levels: 2, Language: "de", Timezone: "Europe/Berlin", Now: now,
		Page: plugin.PageInfo{Width: 800, Height: 480},
		Widgets: []plugin.WidgetRequest{
			{Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 80, Height: 40}}, Args: map[string]any{"child": "anna"}},
			{Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 120, Height: 100}}, Args: map[string]any{"child": "anna"}},
		},
	}
	m := plugin.Handle(p, req)
	for i, res := range m.Widgets {
		if !strings.Contains(res.Error, "cell too small") {
			t.Errorf("widget %d: %+v", i, res)
		}
	}
}

// TestWeekThresholdsFollowTheBody pins the former pixel values at body 16.
// The 80 × 40 px minimum, the two-pixel padding, the 24 px column and the
// two-pixel row gap double at 32 px. The same page therefore takes the same
// branch (ADR 0208).
func TestWeekThresholdsFollowTheBody(t *testing.T) {
	for _, tc := range []struct {
		name          string
		body          float64
		w, h          int
		pad, col, gap int
	}{
		{"100 %", 16, 80, 40, 2, 24, 2},
		{"200 %", 32, 160, 80, 4, 48, 4},
	} {
		if w, h := weekMinimum(tc.body); w != tc.w || h != tc.h {
			t.Errorf("%s: minimum %d × %d, want %d × %d", tc.name, w, h, tc.w, tc.h)
		}
		if got := weekPadding(tc.body); got != tc.pad {
			t.Errorf("%s: padding %d, want %d", tc.name, got, tc.pad)
		}
		if got := weekColumnMin(tc.body); got != tc.col {
			t.Errorf("%s: column minimum %d, want %d", tc.name, got, tc.col)
		}
		if got := weekRowGap(tc.body); got != tc.gap {
			t.Errorf("%s: row gap %d, want %d", tc.name, got, tc.gap)
		}
	}
	for _, tc := range []struct {
		name string
		body float64
		want float64
	}{
		{"100 %", 16, 6.4},
		{"200 %", 32, 12.8},
		{"below the shares", 4, float64(render.MinSize)},
	} {
		if got := weekTextFloor(tc.body); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s: text floor %v, want %v", tc.name, got, tc.want)
		}
	}
}

// weekShot renders one week widget. It returns the widget error, or the
// decoded image when the widget drew.
func weekShot(t *testing.T, p *timetable, now time.Time, width, height int, body float64, pad int) (image.Image, string) {
	t.Helper()
	m := plugin.Handle(p, &plugin.Request{
		Action: plugin.ActionRender, Levels: 4, Language: "de", Timezone: "Europe/Berlin", Now: now,
		Page: plugin.PageInfo{Width: width, Height: height},
		Widgets: []plugin.WidgetRequest{{
			Widget: "week",
			Layout: plugin.Layout{
				Cell:      plugin.CellSize{Width: width, Height: height},
				BodyPx:    body,
				PaddingPx: pad,
				RulePx:    1,
			},
			Args: map[string]any{"child": "anna"},
		}},
	})
	if m.Error != "" || len(m.Widgets) != 1 {
		t.Fatalf("%d × %d: %+v", width, height, m)
	}
	if m.Widgets[0].Error != "" {
		return nil, m.Widgets[0].Error
	}
	img, err := png.Decode(bytes.NewReader(m.Widgets[0].PNG))
	if err != nil {
		t.Fatal(err)
	}
	return img, ""
}

// TestWeekScalesWithTheBody renders the same week at 100 % on 800 × 480 and at
// 200 % on 1600 × 960. Both take the grid branch and draw the same five day
// columns and the footer, so the page stays proportional.
func TestWeekScalesWithTheBody(t *testing.T) {
	p := configured(t)
	now := at(t, 2026, 12, 7, 9, 0)
	small, err := weekShot(t, p, now, 800, 480, 16, 8)
	if err != "" {
		t.Fatal(err)
	}
	large, err := weekShot(t, p, now, 1600, 960, 32, 16)
	if err != "" {
		t.Fatal(err)
	}

	// Five vertical lines bound the five day columns: the gutter boundary and
	// the four inner day boundaries. The outer right edge stays open. The large
	// grid doubles every spacing, so it shows the same columns.
	sc := gridColumns(small, 480*27/100, 480*93/100)
	lc := gridColumns(large, 960*27/100, 960*93/100)
	if len(sc) != 5 || len(lc) != 5 {
		t.Fatalf("column boundaries: 100 %% %v, 200 %% %v", sc, lc)
	}
	for i := 1; i < len(sc); i++ {
		want := 2 * (sc[i] - sc[i-1])
		if got := lc[i] - lc[i-1]; got < want-2 || got > want+2 {
			t.Errorf("column %d spans %d px at 200 %%, want %d", i, got, want)
		}
	}

	// The top grid line and the line above the footer span the grid at both
	// scales. No line closes the footer.
	sr := gridRows(small, 800*5/100, 800*99/100)
	lr := gridRows(large, 1600*5/100, 1600*99/100)
	if len(sr) != 2 || len(lr) != 2 {
		t.Fatalf("horizontal lines: 100 %% %v, 200 %% %v", sr, lr)
	}
	for i := 1; i < len(sr); i++ {
		want := 2 * (sr[i] - sr[i-1])
		if got := lr[i] - lr[i-1]; got < want-4 || got > want+4 {
			t.Errorf("row %d spans %d px at 200 %%, want %d", i, got, want)
		}
	}

	// Every day column carries its content (a subject or "Frei"), and the
	// heading, the gutter and the footer keep their ink.
	for _, shot := range []struct {
		name string
		img  image.Image
		cols []int
		w, h int
	}{
		{"100 %", small, sc, 800, 480},
		{"200 %", large, lc, 1600, 960},
	} {
		for i := 0; i < len(shot.cols)-1; i++ {
			day := image.Rect(shot.cols[i]+2, shot.h*30/100, shot.cols[i+1]-2, shot.h*90/100)
			if !hasInk(shot.img, day) {
				t.Errorf("%s: day column %d is blank", shot.name, i)
			}
		}
		if !hasInk(shot.img, image.Rect(0, 0, shot.w, shot.h*6/100)) {
			t.Errorf("%s: the heading is blank", shot.name)
		}
		if !hasInk(shot.img, image.Rect(0, shot.h*30/100, shot.cols[0], shot.h*80/100)) {
			t.Errorf("%s: the gutter is blank", shot.name)
		}
		if !hasInk(shot.img, image.Rect(0, shot.h*94/100, shot.w, shot.h)) {
			t.Errorf("%s: the footer is blank", shot.name)
		}
	}
}

// TestWeekOpenEdges guards the open outline: the grid draws no line at its
// outer right edge and no line closes the footer at the bottom. The headings
// above the first row line and the footer's vertical lines stay.
func TestWeekOpenEdges(t *testing.T) {
	p := configured(t)
	now := at(t, 2026, 12, 7, 9, 0)
	img, err := weekShot(t, p, now, 800, 420, 28, 8)
	if err != "" {
		t.Fatal(err)
	}
	b := img.Bounds()
	cols := gridColumns(img, b.Dy()*30/100, b.Dy()*90/100)
	if len(cols) != 5 {
		t.Fatalf("column boundaries %v, want 5", cols)
	}
	// The boundaries are evenly spaced, so the last gap repeats once to the
	// outer right edge that carries no line.
	outer := cols[len(cols)-1] + (cols[len(cols)-1] - cols[len(cols)-2])
	if outer >= b.Dx() {
		t.Fatalf("outer edge %d outside the widget %v", outer, b)
	}
	if hasInk(img, image.Rect(outer, b.Dy()*30/100, outer+1, b.Dy())) {
		t.Error("the outer right edge carries a line")
	}
	rows := gridRows(img, 8, outer)
	if len(rows) == 0 {
		t.Fatal("no horizontal lines")
	}
	bottom := b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		if inkAt(img, cols[0], y) {
			bottom = y
		}
	}
	if last := rows[len(rows)-1]; bottom <= last {
		t.Errorf("the footer ends on a line: bottom %d, last line %d", bottom, last)
	}
}

// TestWeekBoundariesScaleWithTheBody keeps the column minimum at the
// boundary. The 120 × 200 cell and its 240 × 400 double are too narrow at
// both scales. The 150 × 200 cell and its 300 × 400 double draw at both
// scales.
func TestWeekBoundariesScaleWithTheBody(t *testing.T) {
	p := configured(t)
	now := at(t, 2026, 12, 7, 9, 0)
	for _, tc := range []struct {
		name string
		w, h int
		body float64
		pad  int
		draw bool
	}{
		{"100 % on 120 × 200", 120, 200, 16, 4, false},
		{"200 % on 240 × 400", 240, 400, 32, 8, false},
		{"100 % on 150 × 200", 150, 200, 16, 4, true},
		{"200 % on 300 × 400", 300, 400, 32, 8, true},
	} {
		img, err := weekShot(t, p, now, tc.w, tc.h, tc.body, tc.pad)
		if tc.draw {
			if err != "" || img == nil {
				t.Errorf("%s: %q, want a drawing", tc.name, err)
			}
			continue
		}
		if !strings.Contains(err, "cell too small") {
			t.Errorf("%s: %q, want ErrTooSmall", tc.name, err)
		}
	}
}

// hasInk reports whether r holds a dark pixel.
func hasInk(img image.Image, r image.Rectangle) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if inkAt(img, x, y) {
				return true
			}
		}
	}
	return false
}

// inkAt reports whether the pixel is darker than mid-gray.
func inkAt(img image.Image, x, y int) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	return r+g+b < 3*0x8000
}

// gridColumns returns the x positions of vertical lines that cover at least
// 80 % of the band from y0 to y1. Text stays below that share.
func gridColumns(img image.Image, y0, y1 int) []int {
	var cols []int
	b := img.Bounds()
	for x := b.Min.X; x < b.Max.X; x++ {
		dark := 0
		for y := y0; y < y1; y++ {
			if inkAt(img, x, y) {
				dark++
			}
		}
		if dark >= (y1-y0)*8/10 {
			cols = append(cols, x)
		}
	}
	return cols
}

// gridRows returns the y positions of horizontal lines that cover at least
// 90 % of the band from x0 to x1.
func gridRows(img image.Image, x0, x1 int) []int {
	var rows []int
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		dark := 0
		for x := x0; x < x1; x++ {
			if inkAt(img, x, y) {
				dark++
			}
		}
		if dark >= (x1-x0)*9/10 {
			rows = append(rows, y)
		}
	}
	return rows
}

func TestRenderArgs(t *testing.T) {
	p := configured(t)
	now := at(t, 2026, 12, 7, 9, 0)
	req := &plugin.Request{
		Action: plugin.ActionRender, Levels: 2, Language: "de", Timezone: "Europe/Berlin", Now: now,
		Page: plugin.PageInfo{Width: 800, Height: 480},
		Widgets: []plugin.WidgetRequest{
			{Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 240}}, Args: map[string]any{"child": "carla"}},
			{Widget: "nope", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 240}}},
			{Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 240}}, Args: map[string]any{"child": "anna", "days": 99}},
		},
	}
	m := plugin.Handle(p, req)
	if !strings.Contains(m.Widgets[0].Error, "is not one of") {
		t.Errorf("unknown child: %+v", m.Widgets[0])
	}
	if !strings.Contains(m.Widgets[1].Error, "unknown widget") {
		t.Errorf("unknown widget: %+v", m.Widgets[1])
	}
	// days is clamped, so the widget still draws.
	if m.Widgets[2].Error != "" || len(m.Widgets[2].PNG) == 0 {
		t.Errorf("clamped days: %+v", m.Widgets[2])
	}
}

func TestEndTime(t *testing.T) {
	p := configured(t)
	anna := p.children["anna"]
	cases := []struct {
		day  int
		want string
	}{
		{0, "11:15"}, // Monday ends with the fourth period
		{1, "11:15"},
		{5, "08:45"}, // Saturday has one period
		{6, "–"},     // Sunday has no lesson
	}
	for _, tc := range cases {
		if got := anna.endTime(anna.runs(tc.day)); got != tc.want {
			t.Errorf("endTime(day %d) = %q, want %q", tc.day, got, tc.want)
		}
	}
}

func TestRenderRange(t *testing.T) {
	p := configured(t)
	now := at(t, 2026, 12, 7, 9, 0)
	render := func(args map[string]any) []byte {
		m := plugin.Handle(p, &plugin.Request{
			Action: plugin.ActionRender, Levels: 4, Language: "de", Timezone: "Europe/Berlin", Now: now,
			Page: plugin.PageInfo{Width: 800, Height: 480},
			Widgets: []plugin.WidgetRequest{{
				Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 240}, PaddingPx: 8, RulePx: 1, BodyPx: 28},
				Args: args,
			}},
		})
		if m.Error != "" || len(m.Widgets) != 1 || m.Widgets[0].Error != "" || len(m.Widgets[0].PNG) == 0 {
			t.Fatalf("%v: %+v", args, m)
		}
		return m.Widgets[0].PNG
	}
	start := render(map[string]any{"child": "anna"})
	ranges := render(map[string]any{"child": "anna", "times": "range"})
	if bytes.Equal(start, ranges) {
		t.Error("times: range did not change the image")
	}
	noBreaks := render(map[string]any{"child": "anna", "breaks": false})
	if bytes.Equal(start, noBreaks) {
		t.Error("breaks: false did not change the image")
	}
	noEnd := render(map[string]any{"child": "anna", "end": false})
	if bytes.Equal(start, noEnd) {
		t.Error("end: false did not change the image")
	}
	lean := render(map[string]any{"child": "anna", "times": "range", "breaks": false, "end": false})
	if bytes.Equal(ranges, lean) {
		t.Error("breaks: false and end: false did not change the range image")
	}
}

func TestRenderShortBreaks(t *testing.T) {
	p := &timetable{}
	cfg := plugin.Values{"children": map[string]any{
		"short": map[string]any{
			"periods": []any{"08:00", "08:50", "09:40", "10:30", "11:20", "12:10"},
			"week":    map[string]any{"mon": []any{"Mathe", "Deutsch", "Englisch", "Sport", "Kunst", "Musik"}},
		},
	}}
	if err := p.Configure(cfg, &plugin.Request{}); err != nil {
		t.Fatal(err)
	}
	now := at(t, 2026, 12, 7, 9, 0)
	m := plugin.Handle(p, &plugin.Request{
		Action: plugin.ActionRender, Levels: 4, Language: "de", Timezone: "Europe/Berlin", Now: now,
		Page: plugin.PageInfo{Width: 800, Height: 480},
		Widgets: []plugin.WidgetRequest{{
			Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 219}, PaddingPx: 8, RulePx: 1, BodyPx: 28},
			Args: map[string]any{"child": "short"},
		}},
	})
	if m.Error != "" || len(m.Widgets) != 1 || m.Widgets[0].Error != "" || len(m.Widgets[0].PNG) == 0 {
		t.Fatalf("%+v", m)
	}
}

func TestEnglish(t *testing.T) {
	p := configured(t)
	sunday := at(t, 2026, 12, 6, 9, 0)
	if err := p.Prepare(&plugin.Request{Language: "en", Timezone: "Europe/Berlin", Now: sunday}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(p.dayLines(p.children["anna"], 0, sunday), "\n"); got != "Weekend" {
		t.Errorf("sunday lines = %q", got)
	}
	m := plugin.Handle(p, &plugin.Request{
		Action: plugin.ActionRender, Levels: 4, Language: "en", Timezone: "Europe/Berlin", Now: sunday,
		Page: plugin.PageInfo{Width: 800, Height: 480},
		Widgets: []plugin.WidgetRequest{
			{Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 240}, PaddingPx: 8, RulePx: 1, BodyPx: 28},
				Args: map[string]any{"child": "anna"}},
		},
	})
	if m.Error != "" || len(m.Widgets) != 1 {
		t.Fatalf("%+v", m)
	}
	for i, res := range m.Widgets {
		if res.Error != "" || len(res.PNG) == 0 {
			t.Errorf("widget %d: %+v", i, res)
		}
	}
}

func TestFreeDay(t *testing.T) {
	p := &timetable{}
	cfg := plugin.Values{"children": map[string]any{
		"free": map[string]any{
			"periods": []any{"08:00", "08:45"},
			"week":    map[string]any{"mon": []any{"", "-"}},
		},
	}}
	if err := p.Configure(cfg, &plugin.Request{}); err != nil {
		t.Fatal(err)
	}
	now := at(t, 2026, 12, 7, 9, 0)
	if err := p.Prepare(&plugin.Request{Language: "de", Timezone: "Europe/Berlin", Now: now}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(p.dayLines(p.children["free"], 0, now), "\n"); got != "Kein Unterricht" {
		t.Errorf("free day = %q", got)
	}
	m := plugin.Handle(p, &plugin.Request{
		Action: plugin.ActionRender, Levels: 4, Language: "de", Timezone: "Europe/Berlin", Now: now,
		Page: plugin.PageInfo{Width: 800, Height: 480},
		Widgets: []plugin.WidgetRequest{
			{Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 240}, PaddingPx: 8, RulePx: 1, BodyPx: 28},
				Args: map[string]any{"child": "free", "days": 1}},
		},
	})
	if m.Error != "" || len(m.Widgets) != 1 {
		t.Fatalf("%+v", m)
	}
	for i, res := range m.Widgets {
		if res.Error != "" || len(res.PNG) == 0 {
			t.Errorf("widget %d: %+v", i, res)
		}
	}
}

func TestValuesUnknown(t *testing.T) {
	p := configured(t)
	now := at(t, 2026, 12, 7, 9, 0)
	m := plugin.Handle(p, &plugin.Request{
		Action: plugin.ActionValues, Language: "de", Timezone: "Europe/Berlin", Now: now,
		Values: []string{"nope"}, ValueArgs: plugin.Values{"child": "anna"},
	})
	if m.Error == "" || !strings.Contains(m.Error, "unknown value") {
		t.Errorf("%+v", m)
	}
}

func TestMaxAgeWithoutNow(t *testing.T) {
	p := configured(t)
	if got := p.MaxAge(&plugin.Request{Timezone: "Europe/Berlin"}); got <= 0 {
		t.Errorf("max_age without now = %s", got)
	}
}

func TestWeekStart(t *testing.T) {
	loc := berlin(t)
	friday := time.Date(2026, 12, 4, 0, 0, 0, 0, loc)
	cases := []struct {
		start string
		want  string
	}{
		{"mon", "2026-11-30"},
		{"tue", "2026-12-01"},
		{"fri", "2026-12-04"},
		{"sun", "2026-12-06"},
		{"today", "2026-12-04"},
	}
	for _, tc := range cases {
		got, err := weekStart(friday, tc.start)
		if err != nil || got.Format("2006-01-02") != tc.want {
			t.Errorf("weekStart(%s) = %v, %v", tc.start, got, err)
		}
	}
	if _, err := weekStart(friday, "nope"); err == nil {
		t.Error("unknown start accepted")
	}
}

// TestRenderFreeColumn guards the "Frei" word: a day without a lesson keeps
// its column, and the body of that column carries ink away from the lines.
func TestRenderFreeColumn(t *testing.T) {
	p := &timetable{}
	cfg := plugin.Values{"children": map[string]any{
		"frei": map[string]any{
			"periods": []any{"08:00"},
			"week":    map[string]any{"fri": []any{"Mathe"}},
		},
	}}
	if err := p.Configure(cfg, &plugin.Request{}); err != nil {
		t.Fatal(err)
	}
	friday := at(t, 2026, 12, 4, 9, 0)
	m := plugin.Handle(p, &plugin.Request{
		Action: plugin.ActionRender, Levels: 4, Language: "de", Timezone: "Europe/Berlin", Now: friday,
		Page: plugin.PageInfo{Width: 800, Height: 480},
		Widgets: []plugin.WidgetRequest{{
			Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 438}, PaddingPx: 8, RulePx: 1, BodyPx: 28},
			Args: map[string]any{"child": "frei", "start": "fri", "days": 2},
		}},
	})
	if m.Error != "" || len(m.Widgets) != 1 || m.Widgets[0].Error != "" {
		t.Fatalf("%+v", m)
	}
	img, err := png.Decode(bytes.NewReader(m.Widgets[0].PNG))
	if err != nil {
		t.Fatal(err)
	}
	// The second column is Saturday. Scan its body between the heading and the
	// footer, away from the grid lines.
	b := img.Bounds()
	ink := 0
	for y := b.Dy() * 45 / 100; y < b.Dy()*75/100; y++ {
		for x := b.Dx() * 60 / 100; x < b.Dx()-10; x++ {
			if r, g, bl, _ := img.At(x, y).RGBA(); r+g+bl < 3*0x8000 {
				ink++
			}
		}
	}
	if ink == 0 {
		t.Error("the free day column is blank")
	}
	// The free column is the last one, so it must not redraw the open right
	// edge: the gutter boundary and the boundary between the two days stay.
	if cols := gridColumns(img, b.Dy()*45/100, b.Dy()*85/100); len(cols) != 2 {
		t.Errorf("column boundaries %v, want 2", cols)
	}
}

func TestRenderDefaultChild(t *testing.T) {
	p := configured(t)
	now := at(t, 2026, 12, 7, 9, 0)
	render := func(args map[string]any) []byte {
		m := plugin.Handle(p, &plugin.Request{
			Action: plugin.ActionRender, Levels: 4, Language: "de", Timezone: "Europe/Berlin", Now: now,
			Page: plugin.PageInfo{Width: 800, Height: 480},
			Widgets: []plugin.WidgetRequest{{
				Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 240}, PaddingPx: 8, RulePx: 1, BodyPx: 28},
				Args: args,
			}},
		})
		if m.Error != "" || len(m.Widgets) != 1 || m.Widgets[0].Error != "" || len(m.Widgets[0].PNG) == 0 {
			t.Fatalf("%v: %+v", args, m)
		}
		return m.Widgets[0].PNG
	}
	with := render(map[string]any{"child": "anna"})
	without := render(map[string]any{})
	if !bytes.Equal(with, without) {
		t.Error("an omitted child does not select the first child")
	}
}

func TestRenderStart(t *testing.T) {
	p := configured(t)
	friday := at(t, 2026, 12, 4, 9, 0)
	render := func(args map[string]any) []byte {
		m := plugin.Handle(p, &plugin.Request{
			Action: plugin.ActionRender, Levels: 4, Language: "de", Timezone: "Europe/Berlin", Now: friday,
			Page: plugin.PageInfo{Width: 800, Height: 480},
			Widgets: []plugin.WidgetRequest{{
				Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 240}, PaddingPx: 8, RulePx: 1, BodyPx: 28},
				Args: args,
			}},
		})
		if m.Error != "" || len(m.Widgets) != 1 || m.Widgets[0].Error != "" || len(m.Widgets[0].PNG) == 0 {
			t.Fatalf("%v: %+v", args, m)
		}
		return m.Widgets[0].PNG
	}
	monday := render(map[string]any{"child": "anna"})
	fri := render(map[string]any{"child": "anna", "start": "fri"})
	if bytes.Equal(monday, fri) {
		t.Error("start: fri did not move the columns")
	}
	today := render(map[string]any{"child": "anna", "start": "today"})
	if !bytes.Equal(fri, today) {
		t.Error("start: today is not the Friday of the current week")
	}
	three := render(map[string]any{"child": "anna", "start": "fri", "days": 3})
	five := render(map[string]any{"child": "anna", "start": "fri", "days": 5})
	if bytes.Equal(three, five) {
		t.Error("days did not continue into the next week")
	}
}

func TestRenderMultiline(t *testing.T) {
	p := &timetable{}
	cfg := plugin.Values{"children": map[string]any{
		"anna": map[string]any{
			"periods": []any{"08:00", "08:45"},
			"week":    map[string]any{"mon": []any{`Sach-\nunterricht`, "Mathe"}},
		},
	}}
	if err := p.Configure(cfg, &plugin.Request{}); err != nil {
		t.Fatal(err)
	}
	now := at(t, 2026, 12, 7, 9, 0)
	m := plugin.Handle(p, &plugin.Request{
		Action: plugin.ActionRender, Levels: 4, Language: "de", Timezone: "Europe/Berlin", Now: now,
		Page: plugin.PageInfo{Width: 800, Height: 480},
		Widgets: []plugin.WidgetRequest{
			{Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 240}, PaddingPx: 8, RulePx: 1, BodyPx: 28},
				Args: map[string]any{"child": "anna"}},
			{Widget: "week", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 240}, PaddingPx: 8, RulePx: 1, BodyPx: 28},
				Args: map[string]any{"child": "anna", "start": "today"}},
		},
	})
	if m.Error != "" || len(m.Widgets) != 2 {
		t.Fatalf("%+v", m)
	}
	for i, res := range m.Widgets {
		if res.Error != "" || len(res.PNG) == 0 {
			t.Errorf("widget %d: %+v", i, res)
		}
	}
}

func TestDescribe(t *testing.T) {
	p := configured(t)
	d := p.Describe()
	if d.Title != "Timetable" || d.Version == "" {
		t.Fatalf("%+v", d)
	}
	if len(d.Widgets) != 1 || len(d.Values) != 2 {
		t.Fatalf("widgets %d values %d", len(d.Widgets), len(d.Values))
	}
	child := d.Widgets[0].Args["child"]
	if len(child.Enum) != 2 || child.Required || child.EnumLabels[""] == "" {
		t.Fatalf("child arg %+v", child)
	}
}

// TestCurrentLessonChangesImage guards the bold mark and the bar: the same
// widget at a time with and without a lesson must differ.
func TestCurrentLessonChangesImage(t *testing.T) {
	p := configured(t)
	render := func(now time.Time, widget string) []byte {
		m := plugin.Handle(p, &plugin.Request{
			Action: plugin.ActionRender, Levels: 4, Language: "de", Timezone: "Europe/Berlin", Now: now,
			Page: plugin.PageInfo{Width: 800, Height: 480},
			Widgets: []plugin.WidgetRequest{{
				Widget: widget, Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 438}, PaddingPx: 8, RulePx: 1, BodyPx: 28},
				Args: map[string]any{"child": "anna"},
			}},
		})
		if m.Error != "" || len(m.Widgets) != 1 || m.Widgets[0].Error != "" {
			t.Fatalf("%s at %s: %+v", widget, now.Format("15:04"), m)
		}
		return m.Widgets[0].PNG
	}
	lesson := at(t, 2026, 12, 7, 8, 10)
	noLesson := at(t, 2026, 12, 7, 9, 40)
	if bytes.Equal(render(lesson, "week"), render(noLesson, "week")) {
		t.Error("the current lesson did not change the image")
	}
}
