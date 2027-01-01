package main

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/design"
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

func at(y int, m time.Month, d, h, min int, loc *time.Location) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, loc)
}

func request(t *testing.T, now time.Time, args map[string]any) (*plugin.Request, plugin.WidgetRequest) {
	t.Helper()
	loc := berlin(t)
	return &plugin.Request{
		Language: "de", Timezone: "Europe/Berlin", Now: now.In(loc),
		Page: plugin.PageInfo{Width: 800, Height: 480},
	}, plugin.WidgetRequest{
		Widget: "countdown", Args: args,
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 120},
			PaddingPx: 8, RulePx: 1, BodyPx: 28},
	}
}

func TestParseDate(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 11, 20, 12, 0, loc)
	cases := []struct {
		in     string
		want   time.Time
		yearly bool
		timed  bool
	}{
		{"2026-12-24", at(2026, 12, 24, 0, 0, loc), false, false},
		{"2026-12-24T18:30", at(2026, 12, 24, 18, 30, loc), false, true},
		{"12-24", at(2026, 12, 24, 0, 0, loc), true, false},
		{"01-01", at(2027, 1, 1, 0, 0, loc), true, false},
		{"11-20", at(2026, 11, 20, 0, 0, loc), true, false},
	}
	for _, c := range cases {
		got, yearly, timed, err := parseDate(c.in, now, loc)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if !got.Equal(c.want) || yearly != c.yearly || timed != c.timed {
			t.Errorf("%s = %v yearly=%v timed=%v, want %v %v %v", c.in, got, yearly, timed, c.want, c.yearly, c.timed)
		}
	}
	for _, bad := range []string{"", "24.12.2026", "2026-02-30", "12-24 18:00"} {
		if _, _, _, err := parseDate(bad, now, loc); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	// A yearly date on the day itself stays in this year.
	if got, _, _, _ := parseDate("12-24", at(2026, 12, 24, 15, 0, loc), loc); got.Year() != 2026 {
		t.Errorf("yearly date on its day became %v", got)
	}
}

func TestParseSince(t *testing.T) {
	loc := berlin(t)
	target := at(2026, 7, 26, 0, 0, loc)
	cases := map[string]time.Time{
		"2026-07-12":       at(2026, 7, 12, 0, 0, loc),
		"2026-07-12T18:00": at(2026, 7, 12, 18, 0, loc),
		"07-12":            at(2026, 7, 12, 0, 0, loc),
		"08-01":            at(2025, 8, 1, 0, 0, loc),
	}
	for in, want := range cases {
		got, err := parseSince(in, target, loc)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if !got.Equal(want) {
			t.Errorf("%s = %v, want %v", in, got, want)
		}
	}
	for _, bad := range []string{"", "12.07.2026", "2026-13-01"} {
		if _, err := parseSince(bad, target, loc); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestEvaluate(t *testing.T) {
	loc := berlin(t)
	eval := func(now, target time.Time, timed bool, since time.Time, bar bool) state {
		return (&args{now: now, target: target, timed: timed, since: since, bar: bar, loc: loc}).evaluate()
	}
	if st := eval(at(2026, 11, 20, 12, 0, loc), at(2026, 12, 24, 0, 0, loc), false, time.Time{}, false); st.days != 34 || st.passed || st.today {
		t.Errorf("christmas: %+v", st)
	}
	if st := eval(at(2026, 12, 24, 12, 0, loc), at(2026, 12, 24, 0, 0, loc), false, time.Time{}, false); !st.today {
		t.Errorf("christmas day: %+v", st)
	}
	if st := eval(at(2026, 12, 25, 0, 1, loc), at(2026, 12, 24, 0, 0, loc), false, time.Time{}, false); !st.passed {
		t.Errorf("after christmas: %+v", st)
	}
	// A DST change does not shift a calendar count.
	if st := eval(at(2026, 3, 28, 12, 0, loc), at(2026, 3, 29, 0, 0, loc), false, time.Time{}, false); st.days != 1 {
		t.Errorf("DST day count %d, want 1", st.days)
	}
	// A timed target counts hours in its last day, and days before that.
	if st := eval(at(2026, 12, 24, 12, 0, loc), at(2026, 12, 24, 18, 0, loc), true, time.Time{}, false); !st.timed || st.remain != 6*time.Hour {
		t.Errorf("timed last day: %+v", st)
	}
	if st := eval(at(2026, 12, 23, 18, 1, loc), at(2026, 12, 24, 18, 0, loc), true, time.Time{}, false); !st.timed {
		t.Errorf("23h59 left is not timed: %+v", st)
	}
	if st := eval(at(2026, 12, 23, 18, 0, loc), at(2026, 12, 24, 18, 0, loc), true, time.Time{}, false); st.timed || st.days != 1 {
		t.Errorf("24h left: %+v", st)
	}
	if st := eval(at(2026, 12, 24, 18, 0, loc), at(2026, 12, 24, 18, 0, loc), true, time.Time{}, false); !st.passed {
		t.Errorf("timed target reached is not passed: %+v", st)
	}
	// The bar covers the span from since to target.
	st := (&args{
		now: at(2026, 12, 16, 0, 0, loc), target: at(2026, 12, 31, 0, 0, loc),
		since: at(2026, 12, 1, 0, 0, loc), bar: true, loc: loc,
	}).evaluate()
	if math.Abs(st.fraction-0.5) > 0.001 {
		t.Errorf("fraction %v, want 0.5", st.fraction)
	}
	for _, before := range []time.Time{at(2026, 11, 1, 0, 0, loc), at(2027, 1, 5, 0, 0, loc)} {
		st := (&args{now: before, target: at(2026, 12, 31, 0, 0, loc), since: at(2026, 12, 1, 0, 0, loc), bar: true, loc: loc}).evaluate()
		if st.fraction < 0 || st.fraction > 1 {
			t.Errorf("fraction %v outside 0..1", st.fraction)
		}
	}
}

func TestValue(t *testing.T) {
	loc := berlin(t)
	a := &args{loc: loc}
	cases := []struct {
		st   state
		lang string
		want string
	}{
		{state{days: 34}, "de", "34 Tage"},
		{state{days: 1}, "de", "1 Tag"},
		{state{days: 1}, "en", "1 day"},
		{state{passed: true}, "de", "vorbei"},
		{state{passed: true}, "en", "passed"},
		{state{today: true}, "de", "heute"},
		{state{today: true}, "en", "today"},
		{state{timed: true, remain: 5*time.Hour + 20*time.Minute}, "de", "5 Std 20 Min"},
		{state{timed: true, remain: 5*time.Hour + 20*time.Minute}, "en", "5 h 20 min"},
		{state{timed: true, remain: 5 * time.Hour}, "de", "5 Std"},
		{state{timed: true, remain: 20 * time.Minute}, "de", "20 Min"},
		{state{timed: true, remain: 10 * time.Second}, "de", "1 Min"},
	}
	for _, c := range cases {
		req := &plugin.Request{Language: c.lang}
		// value reads the request language through req.T.
		if got := a.value(req, c.st); got != c.want {
			t.Errorf("%+v %s = %q, want %q", c.st, c.lang, got, c.want)
		}
	}
}

func TestValues(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 11, 20, 12, 0, loc)
	req, _ := request(t, now, nil)
	req.Values = []string{"value", "target", "days", "percent"}
	req.ValueArgs = plugin.Values{"date": "12-24", "since": "01-01"}
	values, err := countdown{}.Values(req)
	if err != nil {
		t.Fatal(err)
	}
	if v := values["value"]; v.Text == nil || *v.Text != "34 Tage" {
		t.Errorf("value = %+v", v)
	}
	if v := values["days"]; v.Number == nil || *v.Number != 34 {
		t.Errorf("days = %+v", v)
	}
	if v := values["target"]; v.Timestamp == nil || *v.Timestamp != "2026-12-24T00:00:00+01:00" {
		t.Errorf("target = %+v", v)
	}
	if v := values["percent"]; v.Number == nil || *v.Number < 80 || *v.Number > 100 {
		t.Errorf("percent = %+v", v)
	}
	// Without a reference date there is no passed share.
	req.ValueArgs = plugin.Values{"date": "12-24"}
	values, err = countdown{}.Values(req)
	if err != nil {
		t.Fatal(err)
	}
	if v := values["percent"]; v.Text == nil || *v.Text != "\u2013" {
		t.Errorf("percent without since = %+v", v)
	}
	// A countdown without a date has no target.
	req.ValueArgs = nil
	if _, err := (countdown{}).Values(req); err == nil {
		t.Error("a countdown without a date was accepted")
	}
	// The label belongs to the cell, not to the value arguments.
	req.ValueArgs = plugin.Values{"date": "12-24", "label": "Weihnachten"}
	if _, err := (countdown{}).Values(req); err == nil {
		t.Error("a label argument was accepted; the cell carries the label")
	}
}

func TestRenderViaProtocol(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 11, 20, 12, 0, loc)
	req, w := request(t, now, map[string]any{"label": "Weihnachten", "date": "12-24", "since": "01-01"})
	req.Action, req.Levels = plugin.ActionRender, 4
	second := w
	second.Layout.Cell.Width, second.Args = 800, map[string]any{"label": "Urlaub", "date": "2026-12-24T18:00", "since": "2026-12-01"}
	req.Widgets = []plugin.WidgetRequest{w, second}
	m := plugin.Handle(countdown{}, req)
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
	// The day count changes at local midnight.
	if want := int(at(2026, 11, 21, 0, 0, loc).Sub(now) / time.Second); m.MaxAge != want {
		t.Errorf("max_age %d, want %d", m.MaxAge, want)
	}

	// A countdown in its last day counts minutes and refreshes sooner.
	req, w = request(t, now, map[string]any{"date": "2026-11-20T18:00"})
	req.Action, req.Levels = plugin.ActionRender, 2
	req.Widgets = []plugin.WidgetRequest{w}
	if m := plugin.Handle(countdown{}, req); m.MaxAge != 30 {
		t.Errorf("max_age %d, want 30", m.MaxAge)
	}
}

func TestRenderFails(t *testing.T) {
	loc := berlin(t)
	req, w := request(t, at(2026, 11, 20, 12, 0, loc), map[string]any{})
	req.Action, req.Levels = plugin.ActionRender, 2
	req.Widgets = []plugin.WidgetRequest{w}
	m := plugin.Handle(countdown{}, req)
	if len(m.Widgets) != 1 || !strings.Contains(m.Widgets[0].Error, "date is required") {
		t.Fatalf("%+v", m)
	}
	req.Widgets[0].Args = map[string]any{"date": "24.12.2026"}
	if m := plugin.Handle(countdown{}, req); len(m.Widgets) != 1 || !strings.Contains(m.Widgets[0].Error, "date:") {
		t.Fatalf("%+v", m)
	}
	req.Widgets[0].Args = map[string]any{"date": "2026-12-24", "since": "2026-12-31"}
	if m := plugin.Handle(countdown{}, req); len(m.Widgets) != 1 || !strings.Contains(m.Widgets[0].Error, "since must be before date") {
		t.Fatalf("%+v", m)
	}
	req.Widgets[0].Args = map[string]any{"date": "2026-12-24", "style": styleRing}
	if m := plugin.Handle(countdown{}, req); len(m.Widgets) != 1 || !strings.Contains(m.Widgets[0].Error, "style: \"ring\" needs since") {
		t.Fatalf("%+v", m)
	}
	req.Widgets[0].Args = map[string]any{"date": "2026-12-24", "style": "arc"}
	if m := plugin.Handle(countdown{}, req); len(m.Widgets) != 1 || !strings.Contains(m.Widgets[0].Error, "is not one of") {
		t.Fatalf("%+v", m)
	}
	req.Widgets[0].Args = map[string]any{"date": "2026-12-24", "marks": true}
	if m := plugin.Handle(countdown{}, req); len(m.Widgets) != 1 || !strings.Contains(m.Widgets[0].Error, "unknown keys: marks") {
		t.Fatalf("%+v", m)
	}
	if m := plugin.Handle(countdown{}, &plugin.Request{Action: plugin.ActionRender, Levels: 2,
		Widgets: []plugin.WidgetRequest{{Widget: "nope", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 20, Height: 2}}}}}); len(m.Widgets) != 1 || !strings.Contains(m.Widgets[0].Error, "unknown widget") {
		t.Fatalf("%+v", m)
	}
}

func TestRenderSizes(t *testing.T) {
	loc := berlin(t)
	sizes := [][2]int{{800, 60}, {400, 120}, {400, 240}, {120, 40}, {20, 20}}
	for _, style := range []string{styleText, styleMarks, styleRing, styleDigital, styleLaunch} {
		for _, levels := range []int{2, 4, 16} {
			for _, size := range sizes {
				req, w := request(t, at(2026, 11, 20, 12, 0, loc), map[string]any{
					"label": "Weihnachten", "date": "12-24", "since": "01-01", "style": style,
				})
				req.Levels, w.Layout.Cell.Width, w.Layout.Cell.Height = levels, size[0], size[1]
				if err := (countdown{}).Render(req, w, render.NewCanvas(size[0], size[1], levels)); err != nil {
					t.Fatalf("%v levels %d style %s: %v", size, levels, style, err)
				}
			}
		}
	}
}

func TestTallyMarks(t *testing.T) {
	cases := []struct {
		style string
		st    state
		want  int
	}{
		{styleMarks, state{days: 12}, 12},
		{styleMarks, state{days: 1}, 1},
		{styleMarks, state{days: 30}, 30},
		{styleMarks, state{days: 31}, 0},
		{styleMarks, state{today: true}, 0},
		{styleMarks, state{passed: true, days: -1}, 0},
		{styleMarks, state{timed: true}, 0},
		{styleText, state{days: 12}, 0},
		{styleRing, state{days: 12}, 0},
	}
	for _, c := range cases {
		a := &args{style: c.style}
		if got := a.tallyMarks(c.st); got != c.want {
			t.Errorf("style=%s %+v = %d, want %d", c.style, c.st, got, c.want)
		}
	}
}

func TestTallyLayout(t *testing.T) {
	s := design.NewScale(16, 200)
	if p, ok := tallyLayout(6, image.Rect(0, 0, 400, 200), 1, s); !ok {
		t.Fatal("six groups do not fit a 400x200 cell")
	} else if p.rows*p.cols < 6 || p.height < minMarkHeight(s) {
		t.Errorf("plan %+v", p)
	}
	if _, ok := tallyLayout(6, image.Rect(0, 0, 20, 10), 1, s); ok {
		t.Error("six groups fit a 20x10 cell")
	}
	if _, ok := tallyLayout(0, image.Rect(0, 0, 100, 100), 1, s); ok {
		t.Error("no groups were laid out")
	}
}

// The fifth mark is the stroke across; every mark adds ink.
func TestMarkGroup(t *testing.T) {
	p := tallyPlan{height: 20, step: 7, stroke: 2}
	ink := func(count int) int {
		img := render.NewCanvas(40, 24, 2)
		drawMarkGroup(img, 2, 2, p, count)
		n := 0
		for y := 0; y < img.Rect.Dy(); y++ {
			for x := 0; x < img.Rect.Dx(); x++ {
				if r, g, b, _ := img.At(x, y).RGBA(); r+g+b < 3*0x8000 {
					n++
				}
			}
		}
		return n
	}
	last := 0
	for count := 1; count <= 5; count++ {
		n := ink(count)
		if n <= last {
			t.Errorf("%d marks drew %d ink, not more than %d", count, n, last)
		}
		last = n
	}
}

// TestRenderMarks checks the fallback: only a count the strokes can carry
// replaces the number.
func TestRenderMarks(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 12, 4, 12, 0, loc)
	paint := func(style, date string) *image.Paletted {
		req, w := request(t, now, map[string]any{"date": date, "style": style})
		req.Levels, w.Layout.Cell.Width, w.Layout.Cell.Height = 4, 400, 240
		img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, req.Levels)
		if err := (countdown{}).Render(req, w, img); err != nil {
			t.Fatal(err)
		}
		return img
	}
	same := func(a, b *image.Paletted) bool { return bytes.Equal(a.Pix, b.Pix) }
	if same(paint(styleMarks, "2026-12-16"), paint(styleText, "2026-12-16")) {
		t.Error("twelve days drew the same with and without marks")
	}
	if !same(paint(styleMarks, "2027-02-01"), paint(styleText, "2027-02-01")) {
		t.Error("more than 30 days did not fall back to the number")
	}
	if !same(paint(styleMarks, "2026-12-04"), paint(styleText, "2026-12-04")) {
		t.Error("the target day did not fall back to the number")
	}
	if drawTally(render.NewCanvas(20, 10, 2), image.Rect(0, 0, 20, 10), 12, 1, design.NewScale(16, 10)) {
		t.Error("twelve marks fit a 20x10 cell")
	}
}

func TestRingValue(t *testing.T) {
	a := &args{}
	req := &plugin.Request{Language: "de"}
	cases := []struct {
		st    state
		value string
		unit  string
	}{
		{state{days: 34}, "34", "Tage"},
		{state{days: 1}, "1", "Tag"},
		{state{today: true}, "heute", ""},
		{state{passed: true, days: -1}, "vorbei", ""},
		{state{timed: true, remain: 5*time.Hour + 20*time.Minute}, "5 Std 20 Min", ""},
	}
	for _, c := range cases {
		value, unit := a.ringValue(req, c.st)
		if value != c.value || unit != c.unit {
			t.Errorf("%+v = %q %q, want %q %q", c.st, value, unit, c.value, c.unit)
		}
	}
}

// TestRenderRing checks that the ring replaces the text and that a cell too
// small for it keeps the text.
func TestRenderRing(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 12, 16, 12, 0, loc)
	paint := func(style string, width, height int) *image.Paletted {
		req, w := request(t, now, map[string]any{
			"label": "Weihnachten", "date": "2026-12-31", "since": "2026-12-01", "style": style,
		})
		req.Levels, w.Layout.Cell.Width, w.Layout.Cell.Height = 4, width, height
		img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, req.Levels)
		if err := (countdown{}).Render(req, w, img); err != nil {
			t.Fatal(err)
		}
		return img
	}
	if bytes.Equal(paint(styleRing, 400, 240).Pix, paint(styleText, 400, 240).Pix) {
		t.Error("the ring drew the same as the text")
	}
	if img := paint(styleRing, 400, 130); img.ColorIndexAt(200, 10) != 0 {
		t.Error("the ring did not use the room from the dropped header")
	}
	plain := func(style string) *image.Paletted {
		req, w := request(t, now, map[string]any{
			"date": "2026-12-31", "since": "2026-12-01", "style": style,
		})
		req.Levels, w.Layout.Cell.Width, w.Layout.Cell.Height = 4, 100, 50
		img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, req.Levels)
		if err := (countdown{}).Render(req, w, img); err != nil {
			t.Fatal(err)
		}
		return img
	}
	if !bytes.Equal(plain(styleRing).Pix, plain(styleText).Pix) {
		t.Error("a cell too small for the ring did not fall back to the text")
	}
}

// TestSevenSegText checks the digits and prefixes of the two seven-segment
// styles at every state.
func TestSevenSegText(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 11, 20, 12, 30, loc)
	cases := []struct {
		name  string
		style string
		date  string
		text  string
		ok    bool
	}{
		{"digital days", styleDigital, "2026-12-24", "34", true},
		{"digital today", styleDigital, "2026-11-20", "00", true},
		{"digital timed", styleDigital, "2026-11-20T18:05", "05:35", true},
		{"digital passed", styleDigital, "2026-11-19", "", false},
		{"launch days", styleLaunch, "2026-12-24", "T-0034", true},
		{"launch today", styleLaunch, "2026-11-20", "T-0000", true},
		{"launch timed", styleLaunch, "2026-11-20T18:05", "T-05:35", true},
		{"launch passed days", styleLaunch, "2026-11-18", "T+0002", true},
		{"launch passed timed", styleLaunch, "2026-11-20T12:10", "T+00:20", true},
		{"launch passed timed day", styleLaunch, "2026-11-19T12:00", "T+0001", true},
		{"launch passed 24 hours", styleLaunch, "2026-11-19T12:25", "T+0001", true},
		{"launch passed 23h55", styleLaunch, "2026-11-19T12:35", "T+23:55", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req, w := request(t, now, map[string]any{"date": c.date, "style": c.style})
			a, err := parseArgs(req, w)
			if err != nil {
				t.Fatal(err)
			}
			text, ok := a.sevenSeg(a.evaluate())
			if ok != c.ok || text != c.text {
				t.Errorf("= %q %v, want %q %v", text, ok, c.text, c.ok)
			}
		})
	}
	// Less than a minute left still shows one minute rather than 00:00.
	a := &args{
		style: styleDigital, timed: true, loc: loc,
		now:    at(2026, 11, 20, 12, 29, loc).Add(50 * time.Second),
		target: at(2026, 11, 20, 12, 30, loc),
	}
	if text, _ := a.sevenSeg(a.evaluate()); text != "00:01" {
		t.Errorf("ten seconds left = %q, want 00:01", text)
	}
}

// TestMaxAgeLaunchCountsUp checks that a launch countdown requests the fast
// refresh while it shows T+HH:MM, but not after the day digits start.
func TestMaxAgeLaunchCountsUp(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 11, 20, 12, 30, loc)
	midnight := at(2026, 11, 21, 0, 0, loc).Sub(now)
	cases := []struct {
		name string
		args map[string]any
		want time.Duration
	}{
		{"launch future timed", map[string]any{"date": "2026-11-20T18:00", "style": styleLaunch}, 30 * time.Second},
		{"launch counts up 20 min", map[string]any{"date": "2026-11-20T12:10", "style": styleLaunch}, 30 * time.Second},
		{"launch counts up 23h55", map[string]any{"date": "2026-11-19T12:35", "style": styleLaunch}, 30 * time.Second},
		{"launch counts days", map[string]any{"date": "2026-11-19T12:25", "style": styleLaunch}, at(2026, 11, 21, 12, 25, loc).Sub(now)},
		{"launch counts days before midnight", map[string]any{"date": "2026-11-19T01:00", "style": styleLaunch}, at(2026, 11, 21, 1, 0, loc).Sub(now)},
		{"launch passed date", map[string]any{"date": "2026-11-19", "style": styleLaunch}, midnight},
		{"digital passed timed", map[string]any{"date": "2026-11-20T12:10", "style": styleDigital}, midnight},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req, w := request(t, now, c.args)
			req.Widgets = []plugin.WidgetRequest{w}
			if got := (countdown{}).MaxAge(req); got != c.want {
				t.Errorf("max_age %v, want %v", got, c.want)
			}
		})
	}
}

// TestRenderSevenSeg checks that both styles draw their own segments, keep
// the text fallback in a tiny cell and that every glyph produces ink.
func TestRenderSevenSeg(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 11, 20, 12, 30, loc)
	paint := func(style string, w, h int) *image.Paletted {
		req, widget := request(t, now, map[string]any{
			"label": "Weihnachten", "date": "2026-12-24", "style": style,
		})
		req.Levels, widget.Layout.Cell.Width, widget.Layout.Cell.Height = 2, w, h
		img := render.NewCanvas(w, h, 2)
		if err := (countdown{}).Render(req, widget, img); err != nil {
			t.Fatalf("%s %dx%d: %v", style, w, h, err)
		}
		return img
	}
	text, digital, launch := paint(styleText, 400, 160), paint(styleDigital, 400, 160), paint(styleLaunch, 400, 160)
	if bytes.Equal(digital.Pix, text.Pix) {
		t.Error("the digital style drew the same as the text")
	}
	if bytes.Equal(launch.Pix, digital.Pix) {
		t.Error("the launch style drew the same as the digital style")
	}
	if !bytes.Equal(paint(styleDigital, 40, 24).Pix, paint(styleText, 40, 24).Pix) {
		t.Error("a cell too small for digits did not fall back to the text")
	}
	s := design.NewScale(16, 100)
	for _, ch := range []rune("0123456789-:T+") {
		img := render.NewCanvas(80, 100, 2)
		if !drawSevenSeg(img, img.Rect, string(ch), s, s.Hero) || !rectHasInk(img, img.Rect) {
			t.Errorf("glyph %q did not draw", ch)
		}
	}
	if drawSevenSeg(render.NewCanvas(20, 10, 2), image.Rect(0, 0, 20, 10), "00", design.NewScale(16, 10), 0) {
		t.Error("digits fit a 20x10 cell")
	}
}

// TestCountdownValueGrowsInAFullScreenCell checks that the value grows with
// the cell up to the hero's cell share (ADR 0210). The text, the seven-segment
// digits and the ring value grow, while the label, bar and date stay outside
// the measured band at their role sizes.
func TestCountdownValueGrowsInAFullScreenCell(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 11, 20, 12, 0, loc)
	paint := func(style string) *image.Paletted {
		req, w := request(t, now, map[string]any{
			"label": "Ferien", "date": "2026-11-27", "since": "2026-11-01", "style": style,
		})
		req.Levels = 2
		w.Layout = plugin.Layout{
			Cell:      plugin.CellSize{Width: 800, Height: 480},
			BodyPx:    16,
			PaddingPx: 8,
			RulePx:    1,
		}
		img := render.NewCanvas(800, 480, req.Levels)
		if err := (countdown{}).Render(req, w, img); err != nil {
			t.Fatalf("%s: %v", style, err)
		}
		return img
	}
	band := image.Rect(8, 50, 792, 400)
	for _, style := range []string{styleText, styleDigital, styleLaunch} {
		if bounds, ok := inkBounds(paint(style), band); !ok || bounds.Dy() < 80 {
			t.Errorf("%s: value ink %v in %v, want a grown value", style, bounds, band)
		}
	}
	// The central box stays inside the ring's opening, where only its value
	// draws.
	opening := image.Rect(300, 140, 500, 340)
	if bounds, ok := inkBounds(paint(styleRing), opening); !ok || bounds.Dy() < 50 {
		t.Errorf("ring: value ink %v in %v, want a grown value", bounds, opening)
	}
}

// TestValueSizeGrowsToTheCellCap pins the growth cap and the width and tick
// limits of the main text.
func TestValueSizeGrowsToTheCellCap(t *testing.T) {
	s := design.NewScale(16, 464)
	cap := heroCap(480, 464)
	if math.Abs(cap-480*heroCellShare) > 0.001 {
		t.Fatalf("hero cap = %.2f, want %.2f", cap, 480*heroCellShare)
	}
	r := image.Rect(0, 0, 784, 423)
	size := valueSize("7 Tage", r, s, cap, false, 4)
	if size <= s.Hero || size > cap {
		t.Errorf("full width value size = %.1f, want above hero %.1f and at most cap %.1f", size, s.Hero, cap)
	}
	narrow := valueSize("7 Tage", image.Rect(0, 0, 220, 423), s, cap, false, 4)
	if narrow > s.Hero && render.Measure("7 Tage", narrow, true) > 220 {
		t.Errorf("narrow value %.1f overflows 220 px with width %d", narrow, render.Measure("7 Tage", narrow, true))
	}
	if narrow >= size {
		t.Errorf("narrow value %.1f did not stop below the full width value %.1f", narrow, size)
	}
	passed := valueSize("vorbei", image.Rect(0, 0, 220, 423), s, cap, true, 4)
	if tw := render.Measure("vorbei", passed, true); passed > s.Hero && tw+int(passed*0.9)+4 > 220 {
		t.Errorf("passed value %.1f drops its tick in 220 px: text %d + tick %d + gap 4", passed, tw, int(passed*0.9))
	}
}

// TestRenderRingAtANonIntegerBody pins the shared ring minimum. The old
// rounded reservation was 137 px while the ring needs 137.083 px, so the ring
// was rejected after the date and header had made room for it. The cell here
// leaves a 180 px main area once the header drops.
func TestRenderRingAtANonIntegerBody(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 12, 16, 12, 0, loc)
	req, w := request(t, now, map[string]any{
		"label": "Weihnachten", "date": "2026-12-31", "since": "2026-12-01", "style": styleRing,
	})
	req.Levels = 2
	w.Layout.Cell.Width, w.Layout.Cell.Height = 800, 200
	w.Layout.PaddingPx = 10
	w.Layout.BodyPx = 39.1667
	img := render.NewCanvas(800, 200, 2)
	if err := (countdown{}).Render(req, w, img); err != nil {
		t.Fatal(err)
	}
	// The one-bit ring draws its outline at the top of the largest circle.
	if img.ColorIndexAt(400, 12) != 0 {
		t.Error("the ring was not drawn after the header made room for it")
	}
}

// The branch thresholds follow the body text: each share reproduces the former
// absolute pixel at a body of 16 px and keeps the same share at 32 px.
func TestMinimumsFollowTheBody(t *testing.T) {
	small := design.NewScale(16, 240)
	large := design.NewScale(32, 480)
	for _, c := range []struct {
		name string
		got  int
		want int
	}{
		{"bar at 100 %", barHeight(16, 1), 6},
		{"bar at 200 %", barHeight(32, 2), 11},
		{"bar at a small body", barHeight(10, 1), 4},
		{"bar at a body of 20", barHeight(20, 1), 7},
		{"label room at 100 %", bodyPx(16, labelRoomShare), 6},
		{"label room at 200 %", bodyPx(32, labelRoomShare), 12},
		{"layout floor at 100 %", int(minText(small)), 6},
		{"layout floor at 200 %", int(minText(large)), 12},
		{"mark height at 100 %", minMarkHeight(small), 14},
		{"mark height at 200 %", minMarkHeight(large), 28},
		{"ring at 100 %", design.MinRingDiameter(small), 56},
		{"ring at 200 %", design.MinRingDiameter(large), 112},
		{"seven-segment at 100 %", minDigitHeight(small), 20},
		{"seven-segment at 200 %", minDigitHeight(large), 40},
	} {
		if c.got != c.want {
			t.Errorf("%s = %d px, want %d", c.name, c.got, c.want)
		}
	}
}

// TestInlineLabelNeedsBodyRoom keeps the label out of a cell with only 10 px
// beside the value at body 32. The former 6 px floor would have drawn it.
func TestInlineLabelNeedsBodyRoom(t *testing.T) {
	s := design.NewScale(32, 0)
	value, gap := "34 Tage", 8
	size := math.Min(s.Title, 32*0.9)
	r := image.Rect(0, 0, render.Measure(value, size, true)+gap+10, 32)
	painted := func(label string) *image.Paletted {
		img := render.NewCanvas(r.Dx(), r.Dy(), 2)
		drawInline(img, r, label, value, s, gap)
		return img
	}
	if !bytes.Equal(painted("Weihnachten").Pix, painted("").Pix) {
		t.Error("the inline label drew in 10 px of room at body 32")
	}
}

// TestMarksFallBackInAShortCellAtBothScales keeps the number in a cell that
// has no room for a row of its own. The strokes need 0.875 × Body, so a main
// area of 20 px still keeps the number at 200 %; the former fixed 14 px floor
// would have drawn the marks there.
func TestMarksFallBackInAShortCellAtBothScales(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 12, 16, 12, 0, loc)
	scales := []struct {
		name      string
		w, h      int
		body      float64
		pad, rule int
	}{
		{"100 %", 120, 26, 16, 8, 1},
		{"200 %", 240, 52, 32, 16, 2},
	}
	for _, sc := range scales {
		t.Run(sc.name, func(t *testing.T) {
			paint := func(style string) *image.Paletted {
				req, w := request(t, now, map[string]any{
					"date": "2026-12-31", "style": style,
				})
				req.Levels = 2
				w.Layout = plugin.Layout{
					Cell:      plugin.CellSize{Width: sc.w, Height: sc.h},
					BodyPx:    sc.body,
					PaddingPx: sc.pad,
					RulePx:    sc.rule,
				}
				img := render.NewCanvas(sc.w, sc.h, req.Levels)
				if err := (countdown{}).Render(req, w, img); err != nil {
					t.Fatalf("%s: %v", style, err)
				}
				return img
			}
			if !bytes.Equal(paint(styleMarks).Pix, paint(styleText).Pix) {
				t.Error("the marks did not fall back to the number")
			}
		})
	}
}

// TestPassedTextKeepsTheSameBranchInAShortCell draws a passed countdown in a
// 5 px main area at 100 % and a 10 px main area at 200 %. Both stay empty: the
// layout floor follows the body text, so the 200 % cell does not draw the value
// that the 100 % cell drops.
func TestPassedTextKeepsTheSameBranchInAShortCell(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 12, 16, 12, 0, loc)
	scales := []struct {
		name      string
		w, h      int
		body      float64
		pad, rule int
	}{
		{"100 %", 400, 21, 16, 8, 1},
		{"200 %", 800, 42, 32, 16, 2},
	}
	for _, sc := range scales {
		t.Run(sc.name, func(t *testing.T) {
			req, w := request(t, now, map[string]any{"date": "2026-12-01"})
			req.Levels = 2
			w.Layout = plugin.Layout{
				Cell:      plugin.CellSize{Width: sc.w, Height: sc.h},
				BodyPx:    sc.body,
				PaddingPx: sc.pad,
				RulePx:    sc.rule,
			}
			img := render.NewCanvas(sc.w, sc.h, req.Levels)
			if err := (countdown{}).Render(req, w, img); err != nil {
				t.Fatal(err)
			}
			if rectHasInk(img, img.Rect) {
				t.Error("the passed text drew in a main area below the layout floor")
			}
		})
	}
}

// meterInk reports whether a row below the middle has ink at both inner edges.
// Only the full-width bar does that; the target date is right-aligned and the
// ring and the marks stay centred.
func meterInk(img *image.Paletted, inner image.Rectangle) bool {
	white := uint8(len(img.Palette) - 1)
	for y := inner.Min.Y + inner.Dy()/2; y < inner.Max.Y; y++ {
		if img.ColorIndexAt(inner.Min.X, y) != white && img.ColorIndexAt(inner.Max.X-1, y) != white {
			return true
		}
	}
	return false
}

// TestRenderScalesWithTheBody renders the same countdown on an 800 × 480 page
// at 100 % and on a 1600 × 960 page at 200 %. The doubled cell keeps the
// header, the bar, the marks, the ring and the target date, so no absolute
// threshold changes a branch between the two scales.
func TestRenderScalesWithTheBody(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 12, 16, 12, 0, loc)
	scales := []struct {
		name         string
		pageW, pageH int
		w, h         int
		body         float64
		pad, rule    int
	}{
		{"100 % on 800 × 480", 800, 480, 400, 120, 16, 8, 1},
		{"200 % on 1600 × 960", 1600, 960, 800, 240, 32, 16, 2},
	}
	for _, sc := range scales {
		t.Run(sc.name, func(t *testing.T) {
			paint := func(style string) *image.Paletted {
				req, w := request(t, now, map[string]any{
					"label": "Weihnachten", "date": "2026-12-31", "since": "2026-12-01", "style": style,
				})
				req.Levels = 2
				req.Page = plugin.PageInfo{Width: sc.pageW, Height: sc.pageH}
				w.Layout = plugin.Layout{
					Cell:      plugin.CellSize{Width: sc.w, Height: sc.h},
					BodyPx:    sc.body,
					PaddingPx: sc.pad,
					RulePx:    sc.rule,
				}
				img := render.NewCanvas(sc.w, sc.h, req.Levels)
				if err := (countdown{}).Render(req, w, img); err != nil {
					t.Fatalf("%s: %v", style, err)
				}
				return img
			}
			text, marks, ring, digital, launch := paint(styleText), paint(styleMarks), paint(styleRing), paint(styleDigital), paint(styleLaunch)
			if !rectHasInk(text, text.Rect) {
				t.Fatal("the text style drew nothing")
			}
			// The ring, the marks and the seven-segment styles keep their own
			// drawing instead of the fallback to the number.
			if bytes.Equal(marks.Pix, text.Pix) {
				t.Error("the marks fell back to the number")
			}
			if bytes.Equal(ring.Pix, text.Pix) {
				t.Error("the ring fell back to the number")
			}
			if bytes.Equal(digital.Pix, text.Pix) || bytes.Equal(launch.Pix, digital.Pix) {
				t.Error("the seven-segment styles fell back to the number")
			}
			// The label sits at the top left and the target date at the bottom
			// right of every cell.
			dateRect := image.Rect(sc.w*3/4, sc.h-sc.h/8, sc.w-sc.pad, sc.h)
			for name, img := range map[string]*image.Paletted{
				"text": text, "ring": ring, "digital": digital, "launch": launch,
			} {
				if !rectHasInk(img, image.Rect(sc.pad, 0, sc.w/4, sc.h/8)) {
					t.Errorf("%s: the label is missing", name)
				}
				if !rectHasInk(img, dateRect) {
					t.Errorf("%s: the target date is missing", name)
				}
			}
			// The bar spans the cell in the text, marks and seven-segment
			// styles; the ring omits it.
			inner := image.Rect(sc.pad, sc.pad, sc.w-sc.pad, sc.h-sc.pad)
			if !meterInk(text, inner) || !meterInk(marks, inner) || !meterInk(digital, inner) || !meterInk(launch, inner) {
				t.Error("the bar is missing")
			}
			if meterInk(ring, inner) {
				t.Error("the ring kept the bar")
			}
		})
	}
}

// TestDrawMainRing checks the ring itself: the passed half is dark and the
// future half is not.
func TestDrawMainRing(t *testing.T) {
	img := render.NewCanvas(200, 200, 4)
	a := &args{style: styleRing}
	req := &plugin.Request{Language: "de"}
	st := state{days: 34, bar: true, fraction: 0.5}
	drawMain(img, img.Rect, a, req, st, "34 Tage", design.NewScale(28, 200), 1, 7, 0)

	dark := func(x, y int) bool {
		r, g, b, _ := img.At(x, y).RGBA()
		return r+g+b < 3*0x8000
	}
	// The largest circle has its centre at (100, 100) and an outer radius of
	// 98. The passed half runs from the top clockwise to the bottom.
	if !dark(184, 100) {
		t.Error("the passed half of the ring is not drawn")
	}
	if dark(16, 100) {
		t.Error("the future half of the ring is drawn black")
	}
}

// A cell without room is reported, so Paperboy draws its notice instead of an
// empty cell.
func TestTooSmallCell(t *testing.T) {
	req, w := request(t, at(2026, 11, 20, 12, 0, berlin(t)), map[string]any{"date": "2026-12-24"})
	req.Levels, w.Layout.Cell.Width, w.Layout.Cell.Height = 2, 10, 10
	if err := (countdown{}).Render(req, w, render.NewCanvas(10, 10, 2)); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("countdown in a 10x10 cell: error = %v, want ErrTooSmall", err)
	}
}

// testDisplay is one example display type: its panel, the text scale of its
// view distance and the derived page style (ADR 0202).
type testDisplay struct {
	name          string
	width, height int
	ppi, scale    float64
	levels        int
}

var countdownDisplays = []testDisplay{
	{"e1001", 800, 480, 125, 1.41, 4},
	{"e1003", 1872, 1404, 227, 1.59, 16},
}

// layout is the page layout Paperboy derives for a widget cell of the display.
func (d testDisplay) layout(w, h int) plugin.Layout {
	base := min(16*d.scale*d.ppi/72, 0.12*float64(d.height))
	return plugin.Layout{
		Cell:      plugin.CellSize{Width: w, Height: h},
		BodyPx:    base,
		PaddingPx: max(int(math.Round(0.28*base)), 2),
		RulePx:    max(int(math.Round(0.04*base)), 1),
	}
}

// pageCell is the pixel rectangle of a widget that spans cols x rows of the
// 6 x 8 reference grid below the status bar.
func (d testDisplay) pageCell(cols, rows int) (int, int) {
	status := int(math.Round(24 * d.ppi / 72))
	return d.width * cols / 6, (d.height - status) * rows / 8
}

// rectHasInk reports whether a part of the canvas holds a non-white pixel.
func rectHasInk(img *image.Paletted, r image.Rectangle) bool {
	white := uint8(len(img.Palette) - 1)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				return true
			}
		}
	}
	return false
}

// inkBounds returns the bounding box of the non-white pixels in r.
func inkBounds(img *image.Paletted, r image.Rectangle) (image.Rectangle, bool) {
	white := uint8(len(img.Palette) - 1)
	var out image.Rectangle
	found := false
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) == white {
				continue
			}
			p := image.Pt(x, y)
			if !found {
				out, found = image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))}, true
				continue
			}
			out = out.Union(image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))})
		}
	}
	return out, found
}

// The ring stays inside its cell at the example view distances. The gap
// between the value and its unit is pinned in the design package.
func TestRingFitsTheCellAtTheViewDistance(t *testing.T) {
	loc := berlin(t)
	now := at(2026, 12, 6, 12, 0, loc)
	for _, d := range countdownDisplays {
		t.Run(d.name, func(t *testing.T) {
			w, h := d.pageCell(3, 4)
			req := &plugin.Request{
				Language: "de", Timezone: "Europe/Berlin", Now: now,
				Page: plugin.PageInfo{Width: d.width, Height: d.height},
			}
			img := render.NewCanvas(w, h, d.levels)
			widget := plugin.WidgetRequest{Widget: "countdown", Layout: d.layout(w, h),
				Args: map[string]any{
					"label": "Silvester", "date": "12-31", "since": "01-01", "style": styleRing,
				}}
			if err := (countdown{}).Render(req, widget, img); err != nil {
				t.Fatalf("%dx%d: %v", w, h, err)
			}
			if rectHasInk(img, image.Rect(0, 0, w, 1)) {
				t.Errorf("%dx%d: the top row is clipped", w, h)
			}
			if rectHasInk(img, image.Rect(0, h-1, w, h)) {
				t.Errorf("%dx%d: the bottom row is clipped", w, h)
			}
			if !rectHasInk(img, img.Rect) {
				t.Errorf("%dx%d: the cell stayed empty", w, h)
			}
		})
	}
}
