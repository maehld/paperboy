package main

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/design"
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

// After the first success, failures keep the forecast only within stale_after.
func TestPrepareReportsStaleData(t *testing.T) {
	base := serve(t, testPayload(t), http.StatusOK)
	req := &plugin.Request{Version: plugin.Version, Language: "de", Timezone: "Europe/Berlin"}
	w := &weather{ready: make(chan struct{})}
	if err := w.Configure(plugin.Values{"lat": 52.52, "lon": 13.4, "base": base}, req); err != nil {
		t.Fatal(err)
	}
	b, err := w.load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	close(w.ready)
	w.mu.Lock()
	w.data, w.at, w.loadErr = &b, time.Now().Add(-w.staleAfter-time.Second), errors.New("open-meteo down")
	w.mu.Unlock()
	if err := w.Prepare(req); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("err = %v, want a stale-data error", err)
	}
	w.mu.Lock()
	w.at = time.Now().Add(-w.staleAfter / 2)
	w.mu.Unlock()
	if err := w.Prepare(req); err != nil {
		t.Fatalf("data within stale_after: %v", err)
	}
	// Data that is old only because no display needed the plugin stays usable.
	w.mu.Lock()
	w.at = time.Now().Add(-w.staleAfter - time.Second)
	w.loadErr = nil
	w.mu.Unlock()
	if err := w.Prepare(req); err != nil {
		t.Fatalf("idle data: %v", err)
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
// stays the same, and doubles them at 32 px. The sun follows the body text with
// its chart minimum, header share and one-bit row steps; only its glyph floor
// stays a fixed token.
func TestSunMoonMinimumsFollowTheBody(t *testing.T) {
	for _, tc := range []struct {
		name           string
		body           float64
		mark, ink      int
		chartW, chartH int
	}{
		{"100 %", 16, 8, 2, 32, 12},
		{"200 %", 32, 16, 4, 64, 24},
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
		if got := bodyPx(tc.body, sunChartWidthShare); got != tc.chartW {
			t.Errorf("sun chart width at %s = %d, want %d", tc.name, got, tc.chartW)
		}
		if got := bodyPx(tc.body, sunChartHeightShare); got != tc.chartH {
			t.Errorf("sun chart height at %s = %d, want %d", tc.name, got, tc.chartH)
		}
	}
	for _, tc := range []struct {
		name string
		got  int
		want int
	}{
		{"sun glyph floor", sunGlyphPx, 8},
		{"sun day row step", sunDayStep, 4},
		{"sun night row step", sunNightStep, 2},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, tc.got, tc.want)
		}
	}
	for _, tc := range []struct {
		name string
		got  float64
		want float64
	}{
		{"sun horizon share", sunHorizonShare, 0.55},
		{"sun header share", sunHeaderShare, 0.18},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %v, want %v", tc.name, tc.got, tc.want)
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

// The sun gates on the chart, so a cell narrower than two body widths or
// shorter than three quarters of a body height answers ErrTooSmall at both
// scales. The moon keeps a gap that doubles with the body, so both cells draw.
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
		// The plot is narrower than two body widths.
		{"sun width at 100 %", "sun", 30, 60, 4, 1, 16},
		{"sun width at 200 %", "sun", 60, 120, 8, 2, 32},
		// The curve is shorter than three quarters of a body height.
		{"sun curve at 100 %", "sun", 100, 30, 4, 1, 16},
		{"sun height at 100 %", "sun", 800, 16, 4, 1, 16},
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

	// The chart gate accepts these cells at both scales, so they pin the
	// drawing branch at 100 % and 200 %.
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
// inner height of 84 px. The header stays at the top, the chart keeps a
// drawable plot, and the two fills stay apart instead of the widget answering
// ErrTooSmall.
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
	bodySize := 16 * 3.28
	rect := image.Rect(0, 0, width, height).Inset(15)
	span, ok := sunCurveSpan(p, rect, bodySize)
	if !ok {
		t.Fatal("the Sticky has no marker size")
	}
	if span < bodyPx(bodySize, sunChartHeightShare) {
		t.Errorf("the Sticky curve span is %d, want at least %d", span, bodyPx(bodySize, sunChartHeightShare))
	}
	rise, set, _ := p.sunTimes()
	header := sunHeaderLayout(rect, bodySize, design.NewScale(bodySize, rect.Dy()), rise, set, p.daylightText(set.Sub(rise)))
	if !header.ok {
		t.Error("the Sticky lost its header")
	}
	sunH, plotTop := sunChartTop(rect, bodySize, header)
	x := sunX(rect, sunMinute(req.Now.In(p.loc)))
	if inkIn(img, image.Rect(x-sunH, plotTop, x+sunH+1, plotTop+sunH)) == 0 {
		t.Error("the Sticky lost its day marker")
	}
	// The header sits at the top. The fills and the curve share the body.
	bands := []struct {
		name string
		rect image.Rectangle
	}{
		{"header", image.Rect(0, 0, width, height/4)},
		{"chart", image.Rect(0, height/4, width, height)},
	}
	for _, band := range bands {
		if inkIn(img, band.rect) == 0 {
			t.Errorf("the %s is missing", band.name)
		}
	}
	chart := image.Rect(0, height/4, width, height)
	if toneIn(img, chart, render.LightGray) == 0 {
		t.Error("the day fill is missing")
	}
	if toneIn(img, chart, render.DarkGray) == 0 {
		t.Error("the night fill is missing")
	}
}

// Four or more gray levels fill the day area light and the night area dark. A
// one-bit panel fills the day with one black row in four and the night with one
// in two.
func TestSunFillsTheDayAndNightAreas(t *testing.T) {
	base := serve(t, testPayload(t), http.StatusOK)
	f, err := fetch(context.Background(), http.DefaultClient, base, 52.52, 13.4)
	if err != nil {
		t.Fatal(err)
	}
	b, err := branchOf(f, "de")
	if err != nil {
		t.Fatal(err)
	}
	// 22:00 local keeps the now sun out of the day area.
	req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin",
		Now: time.Date(2026, 10, 22, 20, 0, 0, 0, time.UTC)}
	p := &weather{cur: &b, req: req, loc: req.Location(), lang: "de"}
	draw := func(levels int) *image.Paletted {
		img := render.NewCanvas(800, 120, levels)
		wr := plugin.WidgetRequest{Widget: "sun", Layout: plugin.Layout{
			Cell:      plugin.CellSize{Width: 800, Height: 120},
			BodyPx:    16,
			PaddingPx: 8,
			RulePx:    1,
		}}
		if err := p.Render(req, wr, img); err != nil {
			t.Fatalf("sun with %d levels: %v", levels, err)
		}
		return img
	}

	gray := draw(4)
	horizon := sunHorizonRow(gray, 8)
	if horizon < 0 {
		t.Fatal("the horizon line is missing")
	}
	if toneIn(gray, image.Rect(8, 0, 792, horizon), render.LightGray) == 0 {
		t.Error("the day area has no light gray")
	}
	if toneIn(gray, image.Rect(8, horizon+1, 792, 112), render.DarkGray) == 0 {
		t.Error("the night area has no dark gray")
	}

	one := draw(2)
	horizon = sunHorizonRow(one, 8)
	if horizon < 0 {
		t.Fatal("the one-bit horizon line is missing")
	}
	// The middle column is deep in the day fill.
	x := 8 + (791-8)/2
	curve := -1
	for y := 120 / 4; y < horizon; y++ {
		if int(one.ColorIndexAt(x, y)) == 0 {
			curve = y
			break
		}
	}
	if curve < 0 {
		t.Fatalf("the day curve is missing at x %d", x)
	}
	for y := curve + sunDayStep; y+sunDayStep <= horizon-2; y++ {
		if n := sunBlackRows(one, x, y, sunDayStep); n != 1 {
			t.Fatalf("the day fill has %d black rows in %d at x %d, want 1", n, sunDayStep, x)
		}
	}
	// The left edge is deep in the night fill.
	x = 9
	last := horizon
	for y := horizon + 1; y < 112; y++ {
		if int(one.ColorIndexAt(x, y)) == 0 {
			last = y
		}
	}
	if last == horizon {
		t.Fatalf("the night curve is missing at x %d", x)
	}
	for y := horizon + 3; y+sunNightStep <= last-1; y++ {
		if n := sunBlackRows(one, x, y, sunNightStep); n != 1 {
			t.Fatalf("the night fill has %d black rows in %d at x %d, want 1", n, sunNightStep, x)
		}
	}
}

// The header centres the sunrise glyph on the digits of its time. Their ink
// covers the same rows; the glyph is one pixel taller at most.
func TestSunHeaderGlyphAlignsWithTheTimes(t *testing.T) {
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
	rise, set, _ := p.sunTimes()
	body := 16.0
	rect := image.Rect(8, 8, 792, 112)
	header := sunHeaderLayout(rect, body, design.NewScale(body, rect.Dy()), rise, set, p.daylightText(set.Sub(rise)))
	if !header.ok {
		t.Fatal("the header dropped on an 800 x 120 cell")
	}

	img := render.NewCanvas(800, 120, 4)
	wr := plugin.WidgetRequest{Widget: "sun", Layout: plugin.Layout{
		Cell:      plugin.CellSize{Width: 800, Height: 120},
		BodyPx:    body,
		PaddingPx: 8,
		RulePx:    1,
	}}
	if err := p.Render(req, wr, img); err != nil {
		t.Fatal(err)
	}
	text := rise.Format("15:04")
	textW := render.Measure(text, float64(header.size), false)
	glyph, okGlyph := inkBoxIn(img, image.Rect(rect.Min.X, header.iconTop, rect.Min.X+header.glyphH, header.iconTop+header.glyphH))
	timeBox, okTime := inkBoxIn(img, image.Rect(rect.Min.X+header.glyphH+header.gap, 0,
		rect.Min.X+header.glyphH+header.gap+textW, max(header.baseline+header.size, header.iconTop+header.glyphH)+2))
	if !okGlyph || !okTime {
		t.Fatalf("glyph %v or time %v drew nothing", glyph, timeBox)
	}
	if d := abs(glyph.Min.Y - timeBox.Min.Y); d > 1 {
		t.Errorf("glyph top %d, time top %d: differ by %d", glyph.Min.Y, timeBox.Min.Y, d)
	}
	if d := abs(glyph.Max.Y - timeBox.Max.Y); d > 1 {
		t.Errorf("glyph bottom %d, time bottom %d: differ by %d", glyph.Max.Y, timeBox.Max.Y, d)
	}
}

// The markers sit in the white area outside the filled curve: the sun above
// the day curve, the moon below the night curve. The curve stays visible, and
// a small cell keeps the marker inside the canvas.
func TestSunMarkersSitOutsideTheCurve(t *testing.T) {
	base := serve(t, testPayload(t), http.StatusOK)
	f, err := fetch(context.Background(), http.DefaultClient, base, 52.52, 13.4)
	if err != nil {
		t.Fatal(err)
	}
	b, err := branchOf(f, "de")
	if err != nil {
		t.Fatal(err)
	}
	type geometry struct {
		b                    image.Rectangle
		sunH, gap, plotTop   int
		top, horizon, bottom int
		x, y                 int
	}
	weatherAt := func(now time.Time) *weather {
		req := &plugin.Request{Language: "de", Timezone: "Europe/Berlin", Now: now}
		return &weather{cur: &b, req: req, loc: req.Location(), lang: "de"}
	}
	measure := func(p *weather, now time.Time, width, height, pad int) geometry {
		rect := image.Rect(0, 0, width, height).Inset(pad)
		body := 16.0
		rise, set, _ := p.sunTimes()
		local := now.In(p.loc)
		label := p.daylightText(set.Sub(rise))
		if local.Before(rise) || local.After(set) {
			label = p.t("Nacht", "Night")
		}
		header := sunHeaderLayout(rect, body, design.NewScale(body, rect.Dy()), rise, set, label)
		sunH, plotTop := sunChartTop(rect, body, header)
		gap := markerGap(sunH)
		top, bottom := plotTop+sunH+gap, rect.Max.Y-1-sunH-gap
		horizon := top + int(math.Round(float64(bottom-top)*sunHorizonShare))
		minutes := sunMinute(local)
		x := min(max(sunX(rect, minutes), rect.Min.X+sunH/2), rect.Max.X-1-sunH/2)
		y := sunY(sunAltitude(minutes, sunMinute(rise), sunMinute(set)), top, horizon, bottom)
		return geometry{rect, sunH, gap, plotTop, top, horizon, bottom, x, y}
	}
	draw := func(p *weather, width, height, pad, levels int) *image.Paletted {
		img := render.NewCanvas(width, height, levels)
		wr := plugin.WidgetRequest{Widget: "sun", Layout: plugin.Layout{
			Cell:      plugin.CellSize{Width: width, Height: height},
			BodyPx:    16,
			PaddingPx: pad,
			RulePx:    1,
		}}
		if err := p.Render(p.req, wr, img); err != nil {
			t.Fatal(err)
		}
		return img
	}

	// 11:00 local is the apex of the day curve.
	dayNow := time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC)
	p := weatherAt(dayNow)
	img := draw(p, 800, 120, 8, 4)
	g := measure(p, dayNow, 800, 120, 8)
	sun, ok := inkBoxIn(img, image.Rect(g.x-g.sunH, g.plotTop, g.x+g.sunH+1, g.y))
	if !ok {
		t.Fatal("the day marker is missing")
	}
	if sun.Max.Y > g.y-g.gap {
		t.Errorf("the sun ink ends at %d, want above the curve at %d", sun.Max.Y, g.y)
	}
	if img.ColorIndexAt(g.x, g.y) != 0 {
		t.Error("the day marker erased the curve at now")
	}

	// 22:49 local puts the moon below the night curve.
	nightNow := time.Date(2026, 10, 22, 20, 49, 0, 0, time.UTC)
	p = weatherAt(nightNow)
	img = draw(p, 800, 120, 8, 4)
	g = measure(p, nightNow, 800, 120, 8)
	moon, ok := inkBoxIn(img, image.Rect(g.x-g.sunH, g.y+1, g.x+g.sunH+1, g.b.Max.Y))
	if !ok {
		t.Fatal("the night marker is missing")
	}
	if moon.Min.Y < g.y+g.gap {
		t.Errorf("the moon ink starts at %d, want below the curve at %d", moon.Min.Y, g.y)
	}
	if c := img.Palette[img.ColorIndexAt(g.x, g.y-1)]; c != render.DarkGray {
		t.Errorf("the band above the night curve is %v, want dark gray", c)
	}
	if idx := int(img.ColorIndexAt(g.x+g.sunH, g.y+g.gap+g.sunH/2)); idx != len(img.Palette)-1 {
		t.Error("the night marker does not sit on white")
	}

	// The small cell keeps the day marker complete and inside the canvas.
	p = weatherAt(dayNow)
	img = draw(p, 50, 42, 4, 4)
	g = measure(p, dayNow, 50, 42, 4)
	sun, ok = inkBoxIn(img, image.Rect(g.b.Min.X, g.plotTop, g.b.Max.X, g.y))
	if !ok {
		t.Fatal("the small cell has no day marker")
	}
	if sun.Min.X <= g.b.Min.X || sun.Max.X >= g.b.Max.X || sun.Min.Y < g.b.Min.Y || sun.Max.Y > g.y-g.gap {
		t.Errorf("the small cell clips the day marker: %v in %v", sun, g.b)
	}
}

// The header keeps its type down to the readability floor and drops when even
// that size cannot hold the times, the glyphs and the centre label.
func TestSunHeaderLayoutShrinksAndDrops(t *testing.T) {
	rise := time.Date(2026, 10, 22, 6, 0, 0, 0, time.Local)
	set := time.Date(2026, 10, 22, 16, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		name string
		rect image.Rectangle
		ok   bool
		size int // 0 means any size above render.MinSize
	}{
		{"drops", image.Rect(0, 0, 50, 42), false, 0},
		{"keeps", image.Rect(0, 0, 200, 80), true, 0},
		{"shrinks to the floor", image.Rect(0, 0, 70, 80), true, render.MinSize},
	} {
		h := sunHeaderLayout(tc.rect, 16, design.NewScale(16, tc.rect.Dy()), rise, set, "10 Std.")
		if h.ok != tc.ok {
			t.Errorf("%s: ok = %v, want %v", tc.name, h.ok, tc.ok)
			continue
		}
		if !tc.ok {
			continue
		}
		if tc.size == 0 {
			if h.size <= render.MinSize {
				t.Errorf("%s: size = %d, want above %d", tc.name, h.size, render.MinSize)
			}
			continue
		}
		if h.size != tc.size {
			t.Errorf("%s: size = %d, want %d", tc.name, h.size, tc.size)
		}
	}
}

// sunCurveSpan returns the curve span of a sun cell after the marker budget.
func sunCurveSpan(p *weather, rect image.Rectangle, body float64) (int, bool) {
	rise, set, _ := p.sunTimes()
	label := p.daylightText(set.Sub(rise))
	local := p.req.Now.In(p.loc)
	if local.Before(rise) || local.After(set) {
		label = p.t("Nacht", "Night")
	}
	header := sunHeaderLayout(rect, body, design.NewScale(body, rect.Dy()), rise, set, label)
	sunH, plotTop := sunChartTop(rect, body, header)
	if sunH < sunGlyphPx {
		return 0, false
	}
	gap := markerGap(sunH)
	return rect.Max.Y - 1 - sunH - gap - (plotTop + sunH + gap), true
}

// The chart needs two body widths across and a curve of three quarters of a
// body height. The marker budget gives way until the curve keeps that height.
func TestSunChartNeedsADrawablePlot(t *testing.T) {
	for _, tc := range []struct {
		name        string
		width, span int
		body        float64
		want        bool
	}{
		{"exact at 100 %", 32, 12, 16, true},
		{"wider", 33, 12, 16, true},
		{"higher", 32, 13, 16, true},
		{"one pixel too narrow", 31, 12, 16, false},
		{"one pixel too flat", 32, 11, 16, false},
		{"exact at 200 %", 64, 24, 32, true},
		{"one pixel too narrow at 200 %", 63, 24, 32, false},
		{"one pixel too flat at 200 %", 64, 23, 32, false},
	} {
		if got := sunChartFits(tc.width, tc.span, tc.body); got != tc.want {
			t.Errorf("%s: fits = %v, want %v", tc.name, got, tc.want)
		}
	}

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
		width, height int
		pad           int
		body          float64
		want          bool
	}{
		{"100 x 30 body 16", 100, 30, 4, 16, false},
		{"50 x 42 body 16", 50, 42, 4, 16, true},
		{"100 x 84 body 32", 100, 84, 8, 32, true},
		{"30 x 60 body 16", 30, 60, 4, 16, false},
		{"800 x 16 body 16", 800, 16, 4, 16, false},
		{"60 x 120 body 32", 60, 120, 8, 32, false},
	} {
		rect := image.Rect(0, 0, tc.width, tc.height).Inset(tc.pad)
		span, ok := sunCurveSpan(p, rect, tc.body)
		wr := plugin.WidgetRequest{Widget: "sun", Layout: plugin.Layout{
			Cell:      plugin.CellSize{Width: tc.width, Height: tc.height},
			BodyPx:    tc.body,
			PaddingPx: tc.pad,
			RulePx:    1,
		}}
		err := p.Render(req, wr, render.NewCanvas(tc.width, tc.height, 4))
		if !tc.want {
			if !errors.Is(err, plugin.ErrTooSmall) {
				t.Errorf("%s: error = %v, want ErrTooSmall", tc.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if !ok {
			t.Errorf("%s: no marker size fits", tc.name)
			continue
		}
		if span < bodyPx(tc.body, sunChartHeightShare) {
			t.Errorf("%s: curve span %d, want at least %d", tc.name, span, bodyPx(tc.body, sunChartHeightShare))
		}
	}
}

// TestSunAndMoonFollowTheBodyScale renders the same page at 100 % on 800 × 480
// and at 200 % on 1600 × 960. Both scales take the drawing branch, double every
// edge of the ink and keep the same parts: the sun its header and filled chart,
// the moon its glyph and the text column.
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

			// Every edge of the ink lands near twice the pixel offset; the
			// marker reserve rounds with the type scale.
			for _, e := range []struct {
				name         string
				small, large int
			}{
				{"left", boxes[0].Min.X, boxes[1].Min.X},
				{"top", boxes[0].Min.Y, boxes[1].Min.Y},
				{"right", boxes[0].Max.X, boxes[1].Max.X},
				{"bottom", boxes[0].Max.Y, boxes[1].Max.Y},
			} {
				if d := math.Abs(float64(2*e.small - e.large)); d > 8 {
					t.Errorf("%s edge moved by %v px: %d at 100 %%, %d at 200 %%", e.name, d, e.small, e.large)
				}
			}
			if ratio := float64(inks[1]) / float64(inks[0]); ratio < 3.4 || ratio > 4.6 {
				t.Errorf("the ink grew by %.2f, want about 4", ratio)
			}

			for i, sc := range scales {
				// The sun keeps a black header above the plot top and the
				// filled chart below it. A centred polar note would leave the
				// header empty.
				if widget == "sun" {
					rect := image.Rect(sc.pad, sc.pad, sc.width-sc.pad, sc.height-sc.pad)
					rise, set, _ := p.sunTimes()
					header := sunHeaderLayout(rect, sc.body, design.NewScale(sc.body, rect.Dy()), rise, set,
						p.daylightText(set.Sub(rise)))
					_, plotTop := sunChartTop(rect, sc.body, header)
					if blackIn(imgs[i], image.Rect(rect.Min.X, rect.Min.Y, rect.Max.X, plotTop)) == 0 {
						t.Errorf("%s at %s: the header is missing", widget, sc.name)
					}
					if inkIn(imgs[i], image.Rect(rect.Min.X, plotTop, rect.Max.X, rect.Max.Y)) == 0 {
						t.Errorf("%s at %s: the chart is missing", widget, sc.name)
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

// The moon names the next main phase below the illuminated share. A cell with
// room draws the line in the right column; a short cell drops it and keeps the
// glyph, the name and the share.
func TestMoonEventLine(t *testing.T) {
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

	for _, width := range []int{800, 400} {
		img := render.NewCanvas(width, 120, 4)
		wr := plugin.WidgetRequest{Widget: "moon", Layout: plugin.Layout{
			Cell:      plugin.CellSize{Width: width, Height: 120},
			BodyPx:    16,
			PaddingPx: 8,
			RulePx:    1,
		}}
		if err := p.Render(req, wr, img); err != nil {
			t.Fatalf("moon at %dx120: %v", width, err)
		}
		// The right column holds three lines: name, share and event.
		if got := textLines(img, image.Rect(width/2, 8, width-8, 112)); got != 3 {
			t.Errorf("moon at %dx120: text lines in the right column = %d, want 3", width, got)
		}
	}

	// The same width with a height that fits the name and the share only.
	img := render.NewCanvas(400, 62, 4)
	wr := plugin.WidgetRequest{Widget: "moon", Layout: plugin.Layout{
		Cell:      plugin.CellSize{Width: 400, Height: 62},
		BodyPx:    16,
		PaddingPx: 8,
		RulePx:    1,
	}}
	if err := p.Render(req, wr, img); err != nil {
		t.Fatalf("moon at 400x62: %v", err)
	}
	if got := textLines(img, image.Rect(200, 8, 392, 54)); got != 2 {
		t.Errorf("moon at 400x62: text lines in the right column = %d, want 2", got)
	}
	// The width gate drops the event line first. With the fixture the line is
	// 85 px wide at Tiny, so 189 px still draw it and 188 px drop it.
	linesAt := func(width int) int {
		img := render.NewCanvas(width, 120, 4)
		wr := plugin.WidgetRequest{Widget: "moon", Layout: plugin.Layout{
			Cell:      plugin.CellSize{Width: width, Height: 120},
			BodyPx:    16,
			PaddingPx: 8,
			RulePx:    1,
		}}
		if err := p.Render(req, wr, img); err != nil {
			t.Fatalf("moon at %dx120: %v", width, err)
		}
		return textLines(img, image.Rect(width/2, 8, width-8, 112))
	}
	wide, narrow := linesAt(189), linesAt(188)
	if wide != 3 {
		t.Errorf("moon at 189x120: text lines = %d, want 3", wide)
	}
	if narrow != wide-1 {
		t.Errorf("moon at 188x120: text lines = %d, want %d", narrow, wide-1)
	}
}

// inkBox returns the bounding box of the ink on a canvas.
func inkBox(img *image.Paletted) (image.Rectangle, bool) {
	return inkBoxIn(img, img.Rect)
}

// inkBoxIn returns the bounding box of the ink inside r.
func inkBoxIn(img *image.Paletted, r image.Rectangle) (image.Rectangle, bool) {
	r = r.Intersect(img.Rect)
	minX, minY, maxX, maxY := r.Max.X, r.Max.Y, r.Min.X, r.Min.Y
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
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

// toneIn counts the pixels of one gray tone inside r.
func toneIn(img *image.Paletted, r image.Rectangle, tone color.Gray) int {
	index := -1
	for i, c := range img.Palette {
		if c == tone {
			index = i
			break
		}
	}
	if index < 0 {
		return 0
	}
	r = r.Intersect(img.Rect)
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if int(img.ColorIndexAt(x, y)) == index {
				n++
			}
		}
	}
	return n
}

// sunHorizonRow returns the first row whose ink spans almost the whole padded
// width, the horizon line of the sun chart.
func sunHorizonRow(img *image.Paletted, pad int) int {
	x1 := img.Rect.Max.X - pad
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		if inkIn(img, image.Rect(pad, y, x1, y+1)) >= (x1-pad)*3/4 {
			return y
		}
	}
	return -1
}

// sunBlackRows counts the black pixels in a vertical run at x.
func sunBlackRows(img *image.Paletted, x, y, n int) int {
	black := 0
	for i := 0; i < n; i++ {
		if int(img.ColorIndexAt(x, y+i)) == 0 {
			black++
		}
	}
	return black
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

// blackIn counts the black pixels inside r, so gray fills do not count.
func blackIn(img *image.Paletted, r image.Rectangle) int {
	n := 0
	for y := max(r.Min.Y, img.Rect.Min.Y); y < min(r.Max.Y, img.Rect.Max.Y); y++ {
		for x := max(r.Min.X, img.Rect.Min.X); x < min(r.Max.X, img.Rect.Max.X); x++ {
			if int(img.ColorIndexAt(x, y)) == 0 {
				n++
			}
		}
	}
	return n
}

// textLines counts the bands of rows that carry ink inside r. Bands one row
// apart join, because a glyph can leave a scanline empty inside a line.
func textLines(img *image.Paletted, r image.Rectangle) int {
	lines, gap := 0, 2
	for y := max(r.Min.Y, img.Rect.Min.Y); y < min(r.Max.Y, img.Rect.Max.Y); y++ {
		if inkIn(img, image.Rect(r.Min.X, y, r.Max.X, y+1)) > 0 {
			if gap > 1 {
				lines++
			}
			gap = 0
			continue
		}
		gap++
	}
	return lines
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

// The current widget declares the cell where it shows all hero lines at text
// scale 100 %.
func TestCurrentPreferredSize(t *testing.T) {
	w := &weather{language: "de"}
	for _, widget := range w.Describe().Widgets {
		if widget.Widget == "current" {
			if widget.MinWidth != 160 || widget.MinHeight != 80 ||
				widget.PreferredWidth != 320 || widget.PreferredHeight != 160 {
				t.Fatalf("current size hints = min %dx%d, preferred %dx%d",
					widget.MinWidth, widget.MinHeight, widget.PreferredWidth, widget.PreferredHeight)
			}
			return
		}
	}
	t.Fatal("no current widget declared")
}

// The current widget draws all hero lines in its preferred cell at text scale
// 100 %.
func TestCurrentFitsPreferredCell(t *testing.T) {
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
		Page: plugin.PageInfo{Width: 320, Height: 160}}
	p := &weather{cur: &b, req: req, loc: req.Location(), lang: "de"}
	layout := plugin.Layout{Cell: plugin.CellSize{Width: 320, Height: 160},
		BodyPx: 16, PaddingPx: 4, RulePx: 1, RowPx: 16}
	img := render.NewCanvas(320, 160, 2)
	if err := p.Render(req, plugin.WidgetRequest{Widget: "current", Layout: layout}, img); err != nil {
		t.Fatalf("current at preferred cell: %v", err)
	}
	if countInk(img) == 0 {
		t.Fatal("current at preferred cell drew no ink")
	}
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
// eight named phases at their eighths.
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
}

// The geometric moon fills the dark side with light gray on gray panels and
// outlines the whole disc on one-bit panels. The lit side follows the phase.
func TestMoonShape(t *testing.T) {
	box := image.Rect(0, 0, 80, 80)
	left := image.Rect(0, 0, 40, 80)
	right := image.Rect(40, 0, 80, 80)

	for _, levels := range []int{4, 16} {
		waxing := render.NewCanvas(80, 80, levels)
		drawMoon(waxing, box, 0.25)
		if toneIn(waxing, left, render.LightGray) == 0 {
			t.Errorf("%d levels: first quarter has no gray dark side", levels)
		}
		if toneIn(waxing, right, render.LightGray) != 0 {
			t.Errorf("%d levels: first quarter gray on the lit side", levels)
		}
		if blackIn(waxing, right) <= blackIn(waxing, left)*2 {
			t.Errorf("%d levels: first quarter lit side is not right: %d vs %d",
				levels, blackIn(waxing, right), blackIn(waxing, left))
		}
		if blackIn(waxing, image.Rect(0, 0, 20, 80)) != 0 {
			t.Errorf("%d levels: first quarter dark side has an outline", levels)
		}

		waning := render.NewCanvas(80, 80, levels)
		drawMoon(waning, box, 0.75)
		if toneIn(waning, right, render.LightGray) == 0 {
			t.Errorf("%d levels: last quarter has no gray dark side", levels)
		}
		if blackIn(waning, left) <= blackIn(waning, right)*2 {
			t.Errorf("%d levels: last quarter lit side is not left: %d vs %d",
				levels, blackIn(waning, left), blackIn(waning, right))
		}
		if blackIn(waning, image.Rect(60, 0, 80, 80)) != 0 {
			t.Errorf("%d levels: last quarter dark side has an outline", levels)
		}
	}

	full := render.NewCanvas(80, 80, 4)
	drawMoon(full, box, 0.5)
	if toneIn(full, box, render.LightGray) != 0 {
		t.Error("full moon has a gray dark side")
	}
	if blackIn(full, box) < 3000 {
		t.Errorf("full moon black pixels = %d, want a filled disc", blackIn(full, box))
	}

	newMoon := render.NewCanvas(80, 80, 4)
	drawMoon(newMoon, box, 0)
	if toneIn(newMoon, box, render.LightGray) == 0 {
		t.Error("new moon has no gray disc")
	}

	mono := render.NewCanvas(80, 80, 2)
	drawMoon(mono, box, 0.25)
	if mono.ColorIndexAt(20, 40) != 1 {
		t.Errorf("one bit: dark side index = %d, want white", mono.ColorIndexAt(20, 40))
	}
	if mono.ColorIndexAt(60, 40) != 0 {
		t.Errorf("one bit: lit side index = %d, want black", mono.ColorIndexAt(60, 40))
	}
	if blackIn(mono, image.Rect(0, 0, 12, 80)) == 0 {
		t.Error("one bit: the dark side has no outline")
	}
	monoNew := render.NewCanvas(80, 80, 2)
	drawMoon(monoNew, box, 0)
	if monoNew.ColorIndexAt(40, 40) != 1 {
		t.Errorf("one bit new moon centre index = %d, want white", monoNew.ColorIndexAt(40, 40))
	}
	if blackIn(monoNew, box) == 0 {
		t.Error("one bit new moon has no outline")
	}
}

// The moon disc and the text column are centred as one group in a wide cell.
func TestMoonCentersGroup(t *testing.T) {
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
	img := render.NewCanvas(800, 120, 4)
	wr := plugin.WidgetRequest{Widget: "moon", Layout: plugin.Layout{
		Cell:      plugin.CellSize{Width: 800, Height: 120},
		BodyPx:    16,
		PaddingPx: 8,
		RulePx:    1,
	}}
	if err := p.Render(req, wr, img); err != nil {
		t.Fatalf("moon at 800x120: %v", err)
	}
	box, ok := inkBox(img)
	if !ok {
		t.Fatal("moon drew nothing")
	}
	if center := (box.Min.X + box.Max.X) / 2; center < 392 || center > 408 {
		t.Errorf("moon group ink centre = %d, want near 400 in %v", center, box)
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

// The next main phase is strictly after now: each quarter reports the event
// ahead, and a full moon reports the next new moon.
func TestNextMoonEvent(t *testing.T) {
	tests := []struct {
		phase float64
		full  bool
		days  int
	}{
		{0, true, 15},
		{0.25, true, 7},
		{0.5, false, 15},
		{0.75, false, 7},
		{0.999, false, 0},
	}
	for _, tt := range tests {
		full, days := nextMoonEvent(tt.phase)
		if full != tt.full {
			t.Fatalf("nextMoonEvent(%g): full = %v, want %v", tt.phase, full, tt.full)
		}
		if got := int(math.Round(days)); got != tt.days {
			t.Fatalf("nextMoonEvent(%g): days = %v, want %d", tt.phase, days, tt.days)
		}
	}
	// The phase normalises into the cycle: -0.75 is the same moment as 0.25.
	if full, days := nextMoonEvent(-0.75); !full || int(math.Round(days)) != 7 {
		t.Fatalf("nextMoonEvent(-0.75) = %v, %v; want full in 7 days", full, days)
	}
}

// The event line names the next main phase in the request language, with the
// today and one-day forms.
func TestNextMoonText(t *testing.T) {
	tests := []struct {
		phase  float64
		de, en string
	}{
		{0.499, "Vollmond heute", "Full moon today"},
		{0.47, "Vollmond in 1 Tag", "Full moon in 1 day"},
		{0, "Vollmond in 15 Tagen", "Full moon in 15 days"},
		{0.25, "Vollmond in 7 Tagen", "Full moon in 7 days"},
		{0.5, "Neumond in 15 Tagen", "New moon in 15 days"},
		{0.75, "Neumond in 7 Tagen", "New moon in 7 days"},
	}
	for _, tt := range tests {
		de := &weather{req: &plugin.Request{Language: "de"}}
		en := &weather{req: &plugin.Request{Language: "en"}}
		if got := de.nextMoonText(tt.phase); got != tt.de {
			t.Fatalf("nextMoonText(%g, de) = %q, want %q", tt.phase, got, tt.de)
		}
		if got := en.nextMoonText(tt.phase); got != tt.en {
			t.Fatalf("nextMoonText(%g, en) = %q, want %q", tt.phase, got, tt.en)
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
