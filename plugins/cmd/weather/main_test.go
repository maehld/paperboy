package main

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// testPayload builds an Open-Meteo response for 2026-10-22 09:00 UTC at UTC+2,
// with 48 hourly entries from local midnight and five daily entries.
func testPayload(t *testing.T) map[string]any {
	t.Helper()
	localMidnight := time.Date(2026, 10, 21, 22, 0, 0, 0, time.UTC)
	hours := make([]int64, 48)
	temps := make([]float64, 48)
	precip := make([]float64, 48)
	rain := make([]float64, 48)
	showers := make([]float64, 48)
	snow := make([]float64, 48)
	codes := make([]int, 48)
	probs := make([]*float64, 48)
	for i := range hours {
		hours[i] = localMidnight.Add(time.Duration(i) * time.Hour).Unix()
		temps[i] = 8 + float64(i)/3
		p := float64(i * 2 % 50)
		probs[i] = &p
		codes[i] = 3
	}
	// Rain from 14:00 to 16:00, snow from 18:00 to 19:00 and a mixed hour at
	// 20:00, all local time.
	for i := 14; i < 16; i++ {
		precip[i], rain[i], codes[i] = 0.4, 0.4, 61
	}
	precip[18], snow[18], codes[18] = 0.5, 0.5, 71
	precip[20], rain[20], snow[20] = 0.5, 0.2, 0.3
	days := make([]int64, 5)
	for i := range days {
		days[i] = localMidnight.AddDate(0, 0, i).Unix()
	}
	sunrise := make([]int64, 5)
	sunset := make([]int64, 5)
	for i := range sunrise {
		sunrise[i] = localMidnight.AddDate(0, 0, i).Add(6 * time.Hour).Unix()
		sunset[i] = localMidnight.AddDate(0, 0, i).Add(16 * time.Hour).Unix()
	}
	current := time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC)
	return map[string]any{
		"utc_offset_seconds": 7200,
		"current": map[string]any{
			"time": current.Unix(), "temperature_2m": 12.44, "apparent_temperature": 10.9,
			"relative_humidity_2m": 78, "precipitation": 0.123, "weather_code": 3,
			"wind_speed_10m": 14.2, "is_day": 1,
		},
		"hourly": map[string]any{
			"time": hours, "temperature_2m": temps, "precipitation": precip,
			"precipitation_probability": probs, "rain": rain, "showers": showers,
			"snowfall": snow, "weather_code": codes,
		},
		"daily": map[string]any{
			"time":                          days,
			"weather_code":                  []int{3, 61, 0, 2, 80},
			"temperature_2m_max":            []float64{15.24, 14, 18, 19.3, 16},
			"temperature_2m_min":            []float64{8.06, 7, 9, 10, 8},
			"precipitation_probability_max": []*float64{ptr(40.0), ptr(80.0), ptr(0.0), ptr(10.0), ptr(60.0)},
			"precipitation_sum":             []float64{3.42, 8, 0, 1.2, 2.1},
			"sunrise":                       sunrise,
			"sunset":                        sunset,
		},
	}
}

func ptr(v float64) *float64 { return &v }

// serve starts a fake Open-Meteo endpoint and returns its base URL.
func serve(t *testing.T, payload any, status int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/forecast" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("timezone") != "auto" || q.Get("timeformat") != "unixtime" {
			t.Errorf("timezone/timeformat: %q", r.URL.RawQuery)
		}
		if q.Get("latitude") != "52.52" || q.Get("longitude") != "13.4" {
			t.Errorf("location: %q %q", q.Get("latitude"), q.Get("longitude"))
		}
		w.WriteHeader(status)
		if status != http.StatusOK {
			w.Write([]byte("upstream is down"))
			return
		}
		json.NewEncoder(w).Encode(payload)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestFetchAndBranch(t *testing.T) {
	base := serve(t, testPayload(t), http.StatusOK)
	f, err := fetch(context.Background(), http.DefaultClient, base, 52.52, 13.4)
	if err != nil {
		t.Fatal(err)
	}
	b, err := branchOf(f, "de")
	if err != nil {
		t.Fatal(err)
	}
	if b.Updated != "2026-10-22T09:00:00Z" {
		t.Fatalf("updated = %q", b.Updated)
	}
	c := b.Current
	if c.Time != "2026-10-22T09:00:00Z" || c.Temp != 12.4 || c.Apparent != 10.9 || c.Humidity != 78 ||
		c.Precip != 0.12 || c.Wind != 14.2 || c.Beaufort != 3 || c.Code != 3 || !c.IsDay ||
		c.Symbol != "cloudy" || c.Text != "Bedeckt" {
		t.Fatalf("current = %+v", c)
	}
	if c.PrecipProb == nil || *c.PrecipProb != 22 {
		t.Fatalf("current precipitation probability = %v", c.PrecipProb)
	}
	if b.Today.Min != 8.1 || b.Today.Max != 15.2 || b.Today.Sunrise != "2026-10-22T04:00:00Z" ||
		b.Today.Sunset != "2026-10-22T14:00:00Z" || b.Today.Text != "Bedeckt" {
		t.Fatalf("today = %+v", b.Today)
	}
	if b.Today.PrecipProb == nil || *b.Today.PrecipProb != 40 {
		t.Fatalf("today precipitation probability = %v", b.Today.PrecipProb)
	}
	if b.Today.Precip != 3.42 {
		t.Fatalf("today precipitation = %v", b.Today.Precip)
	}
	if len(b.Days) != 5 || b.Days[0].Date != "2026-10-22" || b.Days[0].Label != "Do" ||
		b.Days[1].Label != "Fr" || b.Days[0].Max != 15.2 || b.Days[1].Text != "Leichter Regen" {
		t.Fatalf("days = %+v", b.Days)
	}
	if len(b.Hours) != hoursPerDay {
		t.Fatalf("%d hours, want %d", len(b.Hours), hoursPerDay)
	}
	if b.Hours[0].Time != "2026-10-21T22:00:00Z" || b.Hours[len(b.Hours)-1].Time != "2026-10-22T21:00:00Z" {
		t.Fatalf("hour range: %s .. %s", b.Hours[0].Time, b.Hours[len(b.Hours)-1].Time)
	}
	if b.Hours[0].Values["precip_prob"] != 0 || b.Hours[11].Values["temp"] != round1(8+11.0/3) {
		t.Fatalf("hour values = %+v", b.Hours)
	}
	if b.Hours[14].Values["precip"] != 0.4 || b.Hours[14].Type != precipRain ||
		b.Hours[18].Type != precipSnow || b.Hours[20].Type != precipMixed || b.Hours[0].Type != "" {
		t.Fatalf("hour types = %+v", b.Hours[0].Type)
	}
	want := []precipEvent{
		{Type: precipRain, Start: "2026-10-22T12:00:00Z", End: "2026-10-22T14:00:00Z"},
		{Type: precipSnow, Start: "2026-10-22T16:00:00Z", End: "2026-10-22T17:00:00Z"},
		{Type: precipMixed, Start: "2026-10-22T18:00:00Z", End: "2026-10-22T19:00:00Z"},
	}
	if len(b.Events) != len(want) {
		t.Fatalf("events = %+v", b.Events)
	}
	for i := range want {
		if b.Events[i] != want[i] {
			t.Fatalf("event %d = %+v, want %+v", i, b.Events[i], want[i])
		}
	}
}

func TestFetchReportsUpstreamErrors(t *testing.T) {
	base := serve(t, nil, http.StatusInternalServerError)
	_, err := fetch(context.Background(), http.DefaultClient, base, 52.52, 13.4)
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") || !strings.Contains(err.Error(), "upstream is down") {
		t.Fatalf("error = %v", err)
	}
}

func TestBranchRejectsIncompleteResponse(t *testing.T) {
	if _, err := branchOf(&openMeteo{}, "de"); err == nil {
		t.Fatal("empty response accepted")
	}
	base := serve(t, map[string]any{"current": map[string]any{"time": 1}}, http.StatusOK)
	if _, err := fetch(context.Background(), http.DefaultClient, base, 52.52, 13.4); err == nil ||
		!strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("error = %v", err)
	}
}

func TestHourIndex(t *testing.T) {
	times := []int64{100, 200, 300}
	tests := []struct {
		now  int64
		want int
	}{{50, -1}, {100, 0}, {250, 1}, {300, 2}, {400, 2}}
	for _, tt := range tests {
		if got := hourIndex(times, tt.now); got != tt.want {
			t.Fatalf("hourIndex(%d) = %d, want %d", tt.now, got, tt.want)
		}
	}
}

func TestConditionText(t *testing.T) {
	tests := []struct {
		code     int
		language string
		want     string
	}{
		{0, "de", "Klar"},
		{0, "en", "Clear"},
		{95, "de", "Gewitter"},
		{42, "de", "Unbekannt"},
		{42, "en", "Unknown"},
	}
	for _, tt := range tests {
		if got := conditionText(tt.code, tt.language); got != tt.want {
			t.Fatalf("conditionText(%d, %s) = %q, want %q", tt.code, tt.language, got, tt.want)
		}
	}
}

func TestWeekday(t *testing.T) {
	d := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC) // Thursday
	if got := weekday(d, "de"); got != "Do" {
		t.Fatalf("de = %q", got)
	}
	if got := weekday(d, "en"); got != "Thu" {
		t.Fatalf("en = %q", got)
	}
}

func TestPrecipType(t *testing.T) {
	tests := []struct {
		code                int
		rain, showers, snow float64
		prob                float64
		want                string
	}{
		{3, 0, 0, 0, 0, ""},
		{3, 0, 0, 0, 40, ""}, // a probability without a precipitation code
		{61, 0, 0, 0, 40, precipRain},
		{71, 0, 0, 0, 60, precipSnow},
		{61, 0.2, 0, 0, 0, precipRain},
		{71, 0, 0, 0.3, 0, precipSnow},
		{61, 0.2, 0, 0.3, 0, precipMixed},
		{3, 0.2, 0.1, 0, 0, precipRain},
		{95, 0, 0, 0, 90, precipRain},
		{86, 0, 0, 0, 10, precipSnow},
	}
	for _, tt := range tests {
		if got := precipType(tt.code, tt.rain, tt.showers, tt.snow, tt.prob); got != tt.want {
			t.Fatalf("precipType(%d, %g, %g, %g, %g) = %q, want %q", tt.code, tt.rain, tt.showers, tt.snow, tt.prob, got, tt.want)
		}
	}
}

// Events are the contiguous hours above the threshold, snow and rain in one
// run make a mixed event.
func TestEventsOf(t *testing.T) {
	at := func(hour int) string {
		return time.Date(2026, 10, 22, hour, 0, 0, 0, time.UTC).Format(time.RFC3339)
	}
	hour := func(h int, amount float64, typ string) point {
		return point{Time: at(h), Values: map[string]float64{"precip": amount}, Type: typ}
	}
	points := []point{
		hour(10, 0.05, precipRain), // below the threshold
		hour(11, 0.4, precipRain),
		hour(12, 0.3, precipRain),
		hour(13, 0, ""),
		hour(14, 0.5, precipSnow),
		hour(15, 0.2, precipRain),
	}
	got := eventsOf(points)
	want := []precipEvent{
		{Type: precipRain, Start: at(11), End: at(13)},
		{Type: precipMixed, Start: at(14), End: at(16)},
	}
	if len(got) != len(want) {
		t.Fatalf("events = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("event %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if len(eventsOf(nil)) != 0 {
		t.Fatal("empty series has events")
	}
}

func TestEventText(t *testing.T) {
	rain := precipEvent{Type: precipRain, Start: "2026-10-22T12:00:00Z", End: "2026-10-22T14:00:00Z"}
	snow := precipEvent{Type: precipSnow, Start: "2026-10-22T16:00:00Z", End: "2026-10-22T17:00:00Z"}
	mixed := precipEvent{Type: precipMixed, Start: "2026-10-22T18:00:00Z", End: "2026-10-22T19:00:00Z"}
	tests := []struct {
		name   string
		now    time.Time
		lang   string
		events []precipEvent
		want   string
	}{
		{"before", time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC), "de", []precipEvent{rain}, "Regen ab 14:00, ca. 2 h"},
		{"running", time.Date(2026, 10, 22, 12, 30, 0, 0, time.UTC), "de", []precipEvent{rain}, "Regen bis 16:00"},
		{"over", time.Date(2026, 10, 22, 15, 0, 0, 0, time.UTC), "de", []precipEvent{rain}, "Kein Regen heute"},
		{"skips finished", time.Date(2026, 10, 22, 15, 0, 0, 0, time.UTC), "de", []precipEvent{rain, snow}, "Schnee ab 18:00, ca. 1 h"},
		{"snow", time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC), "de", []precipEvent{snow}, "Schnee ab 18:00, ca. 1 h"},
		{"mixed", time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC), "de", []precipEvent{mixed}, "Regen+Schnee ab 20:00, ca. 1 h"},
		{"english", time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC), "en", []precipEvent{rain}, "Rain from 14:00, about 2 h"},
		{"none", time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC), "en", nil, "No rain today"},
	}
	for _, tt := range tests {
		req := &plugin.Request{Language: tt.lang, Timezone: "Europe/Berlin", Now: tt.now}
		p := &weather{cur: &branch{Events: tt.events}, req: req, loc: req.Location(), lang: tt.lang}
		if got := p.eventText(); got != tt.want {
			t.Fatalf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestBeaufort(t *testing.T) {
	tests := []struct {
		kmh  float64
		want int
	}{
		{0, 0}, {0.9, 0}, {1, 1}, {5.9, 1}, {12, 3}, {19.9, 3}, {20, 4},
		{29, 5}, {50, 7}, {103, 11}, {117.9, 11}, {118, 12}, {200, 12},
	}
	for _, tt := range tests {
		if got := beaufort(tt.kmh); got != tt.want {
			t.Fatalf("beaufort(%g) = %d, want %d", tt.kmh, got, tt.want)
		}
	}
}

func TestSymbol(t *testing.T) {
	tests := []struct {
		code  int
		isDay bool
		want  string
	}{
		{0, true, "day-sunny"}, {1, true, "day-sunny"}, {0, false, "night-clear"},
		{1, false, "night-clear"}, {2, true, "day-cloudy"},
		{2, false, "night-alt-partly-cloudy"}, {3, true, "cloudy"},
		{3, false, "cloudy"}, {45, true, "fog"}, {48, false, "fog"},
		{51, true, "sprinkle"}, {53, false, "sprinkle"}, {55, true, "sprinkle"},
		{56, true, "sleet"}, {57, false, "sleet"}, {66, true, "sleet"},
		{67, false, "sleet"}, {61, true, "rain"}, {63, false, "rain"},
		{65, true, "rain"}, {80, true, "rain"}, {81, false, "rain"},
		{82, true, "rain"}, {71, true, "snow"}, {73, false, "snow"},
		{75, true, "snow"}, {77, false, "snow"}, {85, true, "snow"},
		{86, false, "snow"}, {95, true, "thunderstorm"}, {96, false, "thunderstorm"},
		{99, true, "thunderstorm"}, {42, true, "cloudy"}, {42, false, "cloudy"},
	}
	for _, tt := range tests {
		if got := symbol(tt.code, tt.isDay); got != tt.want {
			t.Fatalf("symbol(%d, %t) = %q, want %q", tt.code, tt.isDay, got, tt.want)
		}
	}
}

func TestConditionKey(t *testing.T) {
	cases := map[int]string{
		0: "clear", 2: "partly-cloudy", 3: "overcast", 61: "light-rain",
		71: "light-snow", 95: "thunderstorm", 99: "thunderstorm-heavy-hail",
	}
	for code, want := range cases {
		if got := conditionKey(code); got != want {
			t.Fatalf("conditionKey(%d) = %q, want %q", code, got, want)
		}
	}
	if got := conditionKey(42); got != "unknown" {
		t.Fatalf("an unknown code is %q", got)
	}
	seen := map[string]bool{}
	for _, key := range conditionKeys() {
		if seen[key] {
			t.Fatalf("duplicate condition key %q", key)
		}
		seen[key] = true
	}
	if !seen["unknown"] || !seen["overcast"] {
		t.Fatalf("condition keys = %v", conditionKeys())
	}
}

// Every pictogram the widgets can name must exist in the embedded font, so a
// wrong code point fails here instead of leaving a cell empty.
func TestIcons(t *testing.T) {
	for code := range conditions {
		for _, isDay := range []bool{true, false} {
			name := symbol(code, isDay)
			m := icon(name)
			if m == nil {
				t.Fatalf("icon(%q) for code %d is missing", name, code)
			}
		}
	}
	for name := range iconRunes {
		if icon(name) == nil {
			t.Fatalf("icon(%q) is missing", name)
		}
	}
	for i := 0; i < moonGlyphs; i++ {
		if icon(moonGlyphName(i)) == nil {
			t.Fatalf("icon(%q) is missing", moonGlyphName(i))
		}
	}
}

// A widget draws on every palette the protocol knows; a 16-level display
// (ADR 0105) must not need anything but the levels the plugin already gets.
func TestRenderWidgets(t *testing.T) {
	base := serve(t, testPayload(t), http.StatusOK)
	f, err := fetch(context.Background(), http.DefaultClient, base, 52.52, 13.4)
	if err != nil {
		t.Fatal(err)
	}
	b, err := branchOf(f, "de")
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range [][3]int{{800, 480, 125}, {936, 351, 227}, {400, 200, 125}} {
		w, h, ppi := size[0], size[1], size[2]
		req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin",
			Now:  time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC),
			Page: plugin.PageInfo{Width: w, Height: h}}
		p := &weather{cur: &b, req: req, loc: req.Location(), lang: "de"}
		layout := plugin.Layout{Cell: plugin.CellSize{Width: w, Height: h},
			PaddingPx: 8, RulePx: 1, BodyPx: 16 * float64(ppi) / 72}
		for _, levels := range []int{2, 4, 16} {
			for _, name := range []string{"current", "days", "hours", "sun", "moon", "values"} {
				img := render.NewCanvas(w, h, levels)
				wr := plugin.WidgetRequest{Widget: name, Layout: layout}
				if err := p.Render(req, wr, img); err != nil {
					t.Fatalf("%s at %dx%d with %d levels: %v", name, w, h, levels, err)
				}
			}
		}
	}
}

// The moon keeps its former minimums at a body of 16 px, so the 100 % output
// stays the same, and doubles them at 32 px. The sun takes its gate from the
// arc, so its span, rise and glyph floor stay fixed.
func TestSunMoonMinimumsFollowTheBody(t *testing.T) {
	for _, tc := range []struct {
		name string
		body float64
		mark int
		ink  int
	}{
		{"100 %", 16, 8, 2},
		{"200 %", 32, 16, 4},
	} {
		for _, share := range []struct {
			name  string
			value float64
		}{
			{"moon glyph", moonGlyphShare},
			{"moon text column", moonColumnShare},
		} {
			if got := bodyPx(tc.body, share.value); got != tc.mark {
				t.Errorf("%s at %s = %d, want %d", share.name, tc.name, got, tc.mark)
			}
		}
		if got := bodyPx(tc.body, inkShare); got != tc.ink {
			t.Errorf("ink token at %s = %d, want %d", tc.name, got, tc.ink)
		}
	}
	for _, tc := range []struct {
		name string
		got  int
		want int
	}{
		{"sun glyph floor", sunGlyphPx, 8},
		{"sun arc span", sunArcSpanPx, 8},
		{"sun arc rise", sunArcHeightPx, 4},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, tc.got, tc.want)
		}
	}
	// A gap follows the text size and never drops below the ink token. Both
	// terms count at a body of 16 px, so the gap doubles exactly.
	for _, tc := range []struct {
		name       string
		body, size float64
		want       int
	}{
		{"gap at 100 %", 16, 16, 2},
		{"gap at 200 %", 32, 32, 4},
		{"floor at 100 %", 16, 8, 2},
		{"floor at 200 %", 32, 16, 4},
	} {
		if got := gapPx(tc.body, tc.size); got != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// The sun takes its gate from the arc, so a narrow or short cell answers
// ErrTooSmall at both scales. The moon keeps a gap that doubles with the body,
// so both cells draw.
func TestSunAndMoonBoundariesFollowTheBody(t *testing.T) {
	base := serve(t, testPayload(t), http.StatusOK)
	f, err := fetch(context.Background(), http.DefaultClient, base, 52.52, 13.4)
	if err != nil {
		t.Fatal(err)
	}
	b, err := branchOf(f, "de")
	if err != nil {
		t.Fatal(err)
	}
	req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin",
		Now: time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC)}
	p := &weather{cur: &b, req: req, loc: req.Location(), lang: "de"}

	for _, tc := range []struct {
		name          string
		widget        string
		width, height int
		pad, rule     int
		body          float64
	}{
		// No drawable span: the glyphs and their times leave no arc width.
		{"sun span at 100 %", "sun", 30, 60, 4, 1, 16},
		{"sun span at 200 %", "sun", 60, 120, 8, 2, 32},
		// No drawable rise: the label and the times leave no arc height.
		{"sun rise at 100 %", "sun", 800, 16, 4, 1, 16},
		{"sun rise at 200 %", "sun", 1600, 32, 8, 2, 32},
	} {
		wr := plugin.WidgetRequest{Widget: tc.widget, Layout: plugin.Layout{
			Cell:      plugin.CellSize{Width: tc.width, Height: tc.height},
			BodyPx:    tc.body,
			PaddingPx: tc.pad,
			RulePx:    tc.rule,
		}}
		err := p.Render(req, wr, render.NewCanvas(tc.width, tc.height, 4))
		if !errors.Is(err, plugin.ErrTooSmall) {
			t.Errorf("%s: error = %v, want ErrTooSmall", tc.name, err)
		}
	}

	// The former body-share gate rejected these cells. The fixed arc limits
	// let both draw, so they pin the drawing branch at 100 % and 200 %.
	for _, tc := range []struct {
		name          string
		width, height int
		pad, rule     int
		body          float64
	}{
		{"sun at 100 %", 50, 42, 4, 1, 16},
		{"sun at 200 %", 100, 84, 8, 2, 32},
	} {
		img := render.NewCanvas(tc.width, tc.height, 4)
		wr := plugin.WidgetRequest{Widget: "sun", Layout: plugin.Layout{
			Cell:      plugin.CellSize{Width: tc.width, Height: tc.height},
			BodyPx:    tc.body,
			PaddingPx: tc.pad,
			RulePx:    tc.rule,
		}}
		if err := p.Render(req, wr, img); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if inkIn(img, img.Rect) == 0 {
			t.Errorf("%s drew no ink", tc.name)
		}
	}

	for _, tc := range []struct {
		name          string
		widget        string
		width, height int
		pad, rule     int
		body          float64
	}{
		{"moon at 100 %", "moon", 28, 20, 4, 1, 16},
		{"moon at 200 %", "moon", 56, 40, 8, 2, 32},
	} {
		wr := plugin.WidgetRequest{Widget: tc.widget, Layout: plugin.Layout{
			Cell:      plugin.CellSize{Width: tc.width, Height: tc.height},
			BodyPx:    tc.body,
			PaddingPx: tc.pad,
			RulePx:    tc.rule,
		}}
		if err := p.Render(req, wr, render.NewCanvas(tc.width, tc.height, 4)); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

// The Sticky's 800 x 114 cell at text_scale 3.28 has a body of 52.48 px and an
// inner height of 84 px. The label and the times yield to the arc instead of
// the widget answering ErrTooSmall, and the arc keeps its drawable span.
func TestSunDrawsOnTheStickyCell(t *testing.T) {
	base := serve(t, testPayload(t), http.StatusOK)
	f, err := fetch(context.Background(), http.DefaultClient, base, 52.52, 13.4)
	if err != nil {
		t.Fatal(err)
	}
	b, err := branchOf(f, "de")
	if err != nil {
		t.Fatal(err)
	}
	req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin",
		Now: time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC)}
	p := &weather{cur: &b, req: req, loc: req.Location(), lang: "de"}

	const width, height = 800, 114
	wr := plugin.WidgetRequest{Widget: "sun", Layout: plugin.Layout{
		Cell:      plugin.CellSize{Width: width, Height: height},
		BodyPx:    16 * 3.28,
		PaddingPx: 15,
		RulePx:    2,
	}}
	img := render.NewCanvas(width, height, 4)
	if err := p.Render(req, wr, img); err != nil {
		t.Fatalf("sun at 800 x 114 with text_scale 3.28: %v", err)
	}
	// The label sits above the arc, the two glyphs over the arc ends and the
	// two local times below the glyphs.
	bands := []struct {
		name string
		rect image.Rectangle
	}{
		{"daylight label", image.Rect(0, 0, width, height/4)},
		{"arc", image.Rect(width/4, height*2/5, width*3/4, height/2)},
		{"left glyph", image.Rect(0, height/2, width/4, height*3/4)},
		{"right glyph", image.Rect(width*3/4, height/2, width, height*3/4)},
		{"left time", image.Rect(0, height*3/4, width/4, height)},
		{"right time", image.Rect(width*3/4, height*3/4, width, height)},
	}
	for _, band := range bands {
		if inkIn(img, band.rect) == 0 {
			t.Errorf("the %s is missing", band.name)
		}
	}
}

// The arc needs a span and a rise that still draw. Both are structural limits:
// one pixel less answers ErrTooSmall.
func TestSunArcNeedsADrawableSpanAndRise(t *testing.T) {
	for _, tc := range []struct {
		name              string
		x0, x1, top, base int
		want              bool
	}{
		{"exact span and rise", 0, 8, 0, 4, true},
		{"wider", 0, 9, 0, 4, true},
		{"higher", 0, 8, 0, 5, true},
		{"one pixel too narrow", 0, 7, 0, 4, false},
		{"one pixel too flat", 0, 8, 0, 3, false},
		{"inverted", 8, 0, 4, 0, false},
	} {
		if got := sunArcFits(tc.x0, tc.x1, tc.top, tc.base); got != tc.want {
			t.Errorf("%s: fits = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestSunAndMoonFollowTheBodyScale renders the same page at 100 % on 800 × 480
// and at 200 % on 1600 × 960. Both scales take the drawing branch, double every
// edge of the ink and keep the same parts: the sun its arc with the label and
// the times, the moon its glyph and the text column.
func TestSunAndMoonFollowTheBodyScale(t *testing.T) {
	base := serve(t, testPayload(t), http.StatusOK)
	f, err := fetch(context.Background(), http.DefaultClient, base, 52.52, 13.4)
	if err != nil {
		t.Fatal(err)
	}
	b, err := branchOf(f, "de")
	if err != nil {
		t.Fatal(err)
	}
	req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin",
		Now: time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC)}
	p := &weather{cur: &b, req: req, loc: req.Location(), lang: "de"}

	scales := []struct {
		name          string
		width, height int
		pad, rule     int
		body          float64
	}{
		{"100 %", 800, 480, 8, 1, 16},
		{"200 %", 1600, 960, 16, 2, 32},
	}
	for _, widget := range []string{"sun", "moon"} {
		t.Run(widget, func(t *testing.T) {
			var imgs []*image.Paletted
			var boxes []image.Rectangle
			var inks []int
			for _, sc := range scales {
				img := render.NewCanvas(sc.width, sc.height, 4)
				wr := plugin.WidgetRequest{Widget: widget, Layout: plugin.Layout{
					Cell:      plugin.CellSize{Width: sc.width, Height: sc.height},
					BodyPx:    sc.body,
					PaddingPx: sc.pad,
					RulePx:    sc.rule,
				}}
				if err := p.Render(req, wr, img); err != nil {
					t.Fatalf("%s at %s: %v", widget, sc.name, err)
				}
				box, ok := inkBox(img)
				if !ok {
					t.Fatalf("%s at %s drew nothing", widget, sc.name)
				}
				imgs = append(imgs, img)
				boxes = append(boxes, box)
				inks = append(inks, countInk(img))
			}

			// Every edge of the ink lands at twice the pixel offset.
			for _, e := range []struct {
				name         string
				small, large int
			}{
				{"left", boxes[0].Min.X, boxes[1].Min.X},
				{"top", boxes[0].Min.Y, boxes[1].Min.Y},
				{"right", boxes[0].Max.X, boxes[1].Max.X},
				{"bottom", boxes[0].Max.Y, boxes[1].Max.Y},
			} {
				if d := math.Abs(float64(2*e.small - e.large)); d > 4 {
					t.Errorf("%s edge moved by %v px: %d at 100 %%, %d at 200 %%", e.name, d, e.small, e.large)
				}
			}
			if ratio := float64(inks[1]) / float64(inks[0]); ratio < 3.4 || ratio > 4.6 {
				t.Errorf("the ink grew by %.2f, want about 4", ratio)
			}

			for i, sc := range scales {
				// The sun keeps the daylight label above the arc and the
				// local times below it. A centred polar note would leave the
				// top and the bottom quarter empty.
				if widget == "sun" {
					if inkIn(imgs[i], image.Rect(sc.pad, 0, sc.width-sc.pad, sc.height/4)) == 0 {
						t.Errorf("%s at %s: the daylight label is missing", widget, sc.name)
					}
					if inkIn(imgs[i], image.Rect(sc.pad, sc.height*3/4, sc.width-sc.pad, sc.height)) == 0 {
						t.Errorf("%s at %s: the times are missing", widget, sc.name)
					}
				}
				// The moon keeps the phase glyph on the left and the name
				// with the illuminated share on the right.
				if widget == "moon" {
					if inkIn(imgs[i], image.Rect(sc.pad, 0, sc.width/2, sc.height)) == 0 {
						t.Errorf("%s at %s: the glyph is missing", widget, sc.name)
					}
					if inkIn(imgs[i], image.Rect(sc.width/2, 0, sc.width-sc.pad, sc.height)) == 0 {
						t.Errorf("%s at %s: the phase text is missing", widget, sc.name)
					}
				}
			}
		})
	}
}

// inkBox returns the bounding box of the ink on a canvas.
func inkBox(img *image.Paletted) (image.Rectangle, bool) {
	minX, minY, maxX, maxY := img.Rect.Max.X, img.Rect.Max.Y, img.Rect.Min.X, img.Rect.Min.Y
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if int(img.ColorIndexAt(x, y)) == len(img.Palette)-1 {
				continue
			}
			minX, minY = min(minX, x), min(minY, y)
			maxX, maxY = max(maxX, x), max(maxY, y)
		}
	}
	if maxX < minX || maxY < minY {
		return image.Rectangle{}, false
	}
	return image.Rect(minX, minY, maxX+1, maxY+1), true
}

// inkIn counts the ink inside r.
func inkIn(img *image.Paletted, r image.Rectangle) int {
	n := 0
	for y := max(r.Min.Y, img.Rect.Min.Y); y < min(r.Max.Y, img.Rect.Max.Y); y++ {
		for x := max(r.Min.X, img.Rect.Min.X); x < min(r.Max.X, img.Rect.Max.X); x++ {
			if int(img.ColorIndexAt(x, y)) != len(img.Palette)-1 {
				n++
			}
		}
	}
	return n
}

// The legend of the hours widget names the fill patterns; `legend: false`
// drops it on a cell that needs the room.
func TestHoursLegendCanBeSwitchedOff(t *testing.T) {
	base := serve(t, testPayload(t), http.StatusOK)
	f, err := fetch(context.Background(), http.DefaultClient, base, 52.52, 13.4)
	if err != nil {
		t.Fatal(err)
	}
	b, err := branchOf(f, "de")
	if err != nil {
		t.Fatal(err)
	}
	req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin",
		Now:  time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC),
		Page: plugin.PageInfo{Width: 800, Height: 120}}
	p := &weather{cur: &b, req: req, loc: req.Location(), lang: "de"}
	draw := func(args map[string]any) *image.Paletted {
		img := render.NewCanvas(800, 120, 4)
		wr := plugin.WidgetRequest{Widget: "hours", Args: args,
			Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 120},
				PaddingPx: 8, RulePx: 1, BodyPx: 52}}
		if err := p.Render(req, wr, img); err != nil {
			t.Fatal(err)
		}
		return img
	}
	count := func(img *image.Paletted, r image.Rectangle) int {
		n := 0
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if int(img.ColorIndexAt(x, y)) != len(img.Palette)-1 {
					n++
				}
			}
		}
		return n
	}
	area := image.Rect(400, 0, 800, 29)
	if count(draw(nil), area) == 0 {
		t.Fatal("the legend drew no ink")
	}
	if n := count(draw(map[string]any{"legend": false}), area); n != 0 {
		t.Fatalf("legend: false left %d pixels in the title row", n)
	}
}

// The hero of the current widget carries two ranked details: the apparent
// temperature with the wind, then the range. The next precipitation is the
// note, so it stays while a detail drops.
func TestCurrentHeroSplitsDetails(t *testing.T) {
	base := serve(t, testPayload(t), http.StatusOK)
	f, err := fetch(context.Background(), http.DefaultClient, base, 52.52, 13.4)
	if err != nil {
		t.Fatal(err)
	}
	b, err := branchOf(f, "de")
	if err != nil {
		t.Fatal(err)
	}
	req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin",
		Now:  time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC),
		Page: plugin.PageInfo{Width: 1872, Height: 498}}
	p := &weather{cur: &b, req: req, loc: req.Location(), lang: "de"}
	h := p.currentHero()
	if len(h.Details) != 2 {
		t.Fatalf("%d details, want 2: %q", len(h.Details), h.Details)
	}
	if !strings.Contains(h.Details[0], "gefühlt") || !strings.Contains(h.Details[0], "Wind") {
		t.Fatalf("the first detail does not carry the apparent temperature and the wind: %q", h.Details[0])
	}
	if strings.Contains(h.Details[1], "Wind") || !strings.Contains(h.Details[1], "/") {
		t.Fatalf("the second detail does not carry the range: %q", h.Details[1])
	}
	if h.Value == "" || h.Caption == "" || h.Note == "" {
		t.Fatalf("the hero lost its value, condition or next precipitation: %+v", h)
	}
	if !h.KeepCaption {
		t.Fatal("the hero does not keep the condition on a short cell")
	}
}

// TestValues checks the declared values of a text page: the readings stay
// numbers with their unit, and the forecast carries one line per day.
func TestValues(t *testing.T) {
	base := serve(t, testPayload(t), http.StatusOK)
	f, err := fetch(context.Background(), http.DefaultClient, base, 52.52, 13.4)
	if err != nil {
		t.Fatal(err)
	}
	b, err := branchOf(f, "de")
	if err != nil {
		t.Fatal(err)
	}
	req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin",
		Now:  time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC),
		Page: plugin.PageInfo{Width: 20, Height: 4}}
	p := &weather{cur: &b, req: req, loc: req.Location(), lang: "de"}
	names := []string{"temperature", "apparent", "humidity", "precipitation", "precipitation-probability",
		"precipitation-today", "precipitation-next", "wind", "beaufort", "condition", "condition-key",
		"min-today", "max-today", "sunrise", "sunset", "daylight", "moon-phase", "moon-illumination",
		"updated", "forecast"}
	values, err := p.Values(&plugin.Request{Values: names})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if v, ok := values[name]; !ok || v.Type() == "" {
			t.Fatalf("%s: %+v", name, v)
		}
	}
	if v := values["temperature"]; v.Number == nil || *v.Number != 12.4 {
		t.Fatalf("temperature = %+v", v)
	}
	if v := values["condition"]; v.Text == nil || *v.Text != "Bedeckt" {
		t.Fatalf("condition = %+v", v)
	}
	if v := values["condition-key"]; v.Enum == nil || *v.Enum != "overcast" {
		t.Fatalf("condition-key = %+v", v)
	}
	if v := values["precipitation-today"]; v.Number == nil || *v.Number != 3.42 {
		t.Fatalf("precipitation-today = %+v", v)
	}
	if v := values["precipitation-next"]; v.Text == nil || *v.Text != "Regen ab 14:00, ca. 2 h" {
		t.Fatalf("precipitation-next = %+v", v)
	}
	if v := values["sunrise"]; v.Timestamp == nil || *v.Timestamp != "2026-10-22T04:00:00Z" {
		t.Fatalf("sunrise = %+v", v)
	}
	if v := values["daylight"]; v.Text == nil || *v.Text != "10 Std." {
		t.Fatalf("daylight = %+v", v)
	}
	phase, illumination := moonPhase(req.Now)
	if v := values["moon-phase"]; v.Text == nil || *v.Text != p.moonName(phase) {
		t.Fatalf("moon-phase = %+v", v)
	}
	if v := values["moon-illumination"]; v.Number == nil || math.Abs(*v.Number-illumination*100) > 1e-9 {
		t.Fatalf("moon-illumination = %+v", v)
	}
	if v := values["forecast"]; v.Text == nil {
		t.Fatalf("forecast = %+v", v)
	} else if lines := strings.Split(*v.Text, "\n"); len(lines) != 5 ||
		lines[0] != "Heute Bedeckt 15°/8°" || !strings.HasPrefix(lines[1], "Fr ") {
		t.Fatalf("forecast lines = %q", lines)
	}
	if _, err := p.Values(&plugin.Request{Values: []string{"nope"}}); !errors.Is(err, plugin.ErrUnknownValue) {
		t.Fatalf("unknown value: %v", err)
	}
}

// The values widget keeps its default set, its configured order and its
// localized labels. An explicit empty list draws nothing.
func TestValuesWidget(t *testing.T) {
	base := serve(t, testPayload(t), http.StatusOK)
	f, err := fetch(context.Background(), http.DefaultClient, base, 52.52, 13.4)
	if err != nil {
		t.Fatal(err)
	}
	b, err := branchOf(f, "de")
	if err != nil {
		t.Fatal(err)
	}
	req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin",
		Now:  time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC),
		Page: plugin.PageInfo{Width: 800, Height: 480}}
	p := &weather{cur: &b, req: req, loc: req.Location(), lang: "de"}
	layout := plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 200},
		PaddingPx: 8, RulePx: 1, BodyPx: 30}
	draw := func(args map[string]any) *image.Paletted {
		img := render.NewCanvas(800, 200, 4)
		wr := plugin.WidgetRequest{Widget: "values", Layout: layout, Args: args}
		if err := p.Render(req, wr, img); err != nil {
			t.Fatal(err)
		}
		return img
	}
	img := draw(nil)
	if ink := countInk(img); ink == 0 {
		t.Fatal("the default values drew nothing")
	}
	if ink := countInk(draw(map[string]any{"title": "Wetter"})); ink == 0 {
		t.Fatal("the titled values drew nothing")
	}
	if ink := countInk(draw(map[string]any{"values": []any{}})); ink != 0 {
		t.Fatalf("an explicit empty list drew %d pixels", ink)
	}
	wr := plugin.WidgetRequest{Widget: "values", Layout: layout,
		Args: map[string]any{"values": []any{"nope"}}}
	if err := p.Render(req, wr, render.NewCanvas(800, 200, 4)); !errors.Is(err, plugin.ErrUnknownValue) {
		t.Fatalf("unknown value: %v", err)
	}
}

func countInk(img *image.Paletted) int {
	n := 0
	for _, p := range img.Pix {
		if int(p) != len(img.Palette)-1 {
			n++
		}
	}
	return n
}

// The condition-key is an enum for plan conditions, while condition keeps the
// localized text of a text page. The values arg names its keys in the
// configured language.
func TestDescribeConditionAndValueLabels(t *testing.T) {
	w := &weather{language: "de"}
	d := w.Describe()
	var condition, conditionKey *plugin.ValueSpec
	for i := range d.Values {
		switch d.Values[i].Name {
		case "condition":
			condition = &d.Values[i]
		case "condition-key":
			conditionKey = &d.Values[i]
		}
	}
	if condition == nil || condition.Type != plugin.ValueText {
		t.Fatalf("condition = %+v", condition)
	}
	if conditionKey == nil || conditionKey.Type != plugin.ValueEnum || len(conditionKey.Enum) == 0 {
		t.Fatalf("condition-key = %+v", conditionKey)
	}
	keys := map[string]bool{}
	for _, key := range conditionKey.Enum {
		keys[key] = true
	}
	if !keys["overcast"] || !keys["unknown"] {
		t.Fatalf("condition keys = %v", conditionKey.Enum)
	}
	var values plugin.Arg
	for _, w := range d.Widgets {
		if w.Widget == "values" {
			values = w.Args["values"]
		}
	}
	if got := values.EnumLabels["humidity"]; got != "Luftfeuchte" {
		t.Fatalf("humidity label = %q", got)
	}
	if got := values.EnumLabels["condition"]; got != "Wetterlage" {
		t.Fatalf("condition label = %q", got)
	}
}

// The daylight text follows the request language and keeps the minutes.
func TestDaylightText(t *testing.T) {
	tests := []struct {
		lang string
		d    time.Duration
		want string
	}{
		{"de", 10*time.Hour + 30*time.Minute, "10 Std. 30 Min."},
		{"en", 10*time.Hour + 30*time.Minute, "10 h 30 min"},
		{"de", 10*time.Hour + 5*time.Minute, "10 Std. 5 Min."},
		{"de", 45 * time.Minute, "45 Min."},
		{"en", 10 * time.Hour, "10 h"},
	}
	for _, tt := range tests {
		p := &weather{req: &plugin.Request{Language: tt.lang}}
		if got := p.daylightText(tt.d); got != tt.want {
			t.Fatalf("daylightText(%s, %v) = %q, want %q", tt.lang, tt.d, got, tt.want)
		}
	}
}

// The moon phase counts from the new moon of 2000-01-06 18:14 UTC, with the
// eight named phases at their eighths and 28 glyphs around the cycle.
func TestMoonPhase(t *testing.T) {
	epoch := time.Unix(newMoonEpoch, 0)
	half := time.Duration(synodicMonth * 24 * float64(time.Hour) / 2)
	quarter := half / 2
	tests := []struct {
		at                       time.Time
		phase, illumination, tol float64
	}{
		{epoch, 0, 0, 1e-9},
		{epoch.Add(quarter), 0.25, 0.5, 1e-6},
		{epoch.Add(half), 0.5, 1, 1e-6},
		{epoch.Add(-quarter), 0.75, 0.5, 1e-6},
	}
	for _, tt := range tests {
		phase, illumination := moonPhase(tt.at)
		if math.Abs(phase-tt.phase) > tt.tol || math.Abs(illumination-tt.illumination) > tt.tol {
			t.Fatalf("moonPhase(%v) = %g, %g; want %g, %g", tt.at, phase, illumination, tt.phase, tt.illumination)
		}
	}
	if got := moonGlyphIndex(0); got != 0 {
		t.Fatalf("moonGlyphIndex(0) = %d", got)
	}
	if got := moonGlyphIndex(0.5); got != 14 {
		t.Fatalf("moonGlyphIndex(0.5) = %d", got)
	}
	if got := moonGlyphIndex(0.99); got != 0 {
		t.Fatalf("moonGlyphIndex(0.99) = %d", got)
	}
}

// The eight phase names follow the request language.
func TestMoonName(t *testing.T) {
	tests := []struct {
		phase  float64
		de, en string
	}{
		{0, "Neumond", "New moon"},
		{0.125, "Zunehmende Sichel", "Waxing crescent"},
		{0.25, "Erstes Viertel", "First quarter"},
		{0.375, "Zunehmender Mond", "Waxing gibbous"},
		{0.5, "Vollmond", "Full moon"},
		{0.625, "Abnehmender Mond", "Waning gibbous"},
		{0.75, "Letztes Viertel", "Last quarter"},
		{0.875, "Abnehmende Sichel", "Waning crescent"},
	}
	for _, tt := range tests {
		de := &weather{req: &plugin.Request{Language: "de"}}
		en := &weather{req: &plugin.Request{Language: "en"}}
		if got := de.moonName(tt.phase); got != tt.de {
			t.Fatalf("moonName(%g, de) = %q, want %q", tt.phase, got, tt.de)
		}
		if got := en.moonName(tt.phase); got != tt.en {
			t.Fatalf("moonName(%g, en) = %q, want %q", tt.phase, got, tt.en)
		}
	}
}

// A cell the padding eats up is reported, so Paperboy draws its notice instead
// of an empty cell.
func TestTooSmallCell(t *testing.T) {
	req := &plugin.Request{}
	w := plugin.WidgetRequest{Layout: plugin.Layout{Cell: plugin.CellSize{Width: 10, Height: 10},
		PaddingPx: 8, RulePx: 1, BodyPx: 16}}
	p := &weather{cur: &branch{}, req: req}
	for _, name := range []string{"current", "days", "hours", "sun", "moon"} {
		w.Widget = name
		err := p.Render(req, w, render.NewCanvas(10, 10, 2))
		if !errors.Is(err, plugin.ErrTooSmall) {
			t.Errorf("%s in a 10x10 cell: error = %v, want ErrTooSmall", name, err)
		}
	}
}
