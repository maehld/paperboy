package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

const (
	testAppID   = "d89443d2-327c-4a6f-89e5-496bbb0317db"
	testAccount = "9b2f0000-1111-2222-3333-444455556666"
	testSession = "5f1a7c62-1111-2222-3333-444455556666"
)

// fakeShare imitates the parts of the service the plugin uses and counts the
// requests, so a test can tell a full read from an incremental one.
type fakeShare struct {
	mu        sync.Mutex
	values    []reading // oldest first
	refuse    bool
	expire    string // fault code to answer once, empty for none
	auths     int
	logins    int
	reads     int
	lastCount int
	lastMin   int
}

func (f *fakeShare) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/General/AuthenticatePublisherAccount":
		f.auths++
		if f.refuse {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"Code":"AccountPasswordInvalid","Message":"Publisher account password failed"}`))
			return
		}
		json.NewEncoder(w).Encode(testAccount)
	case "/General/LoginPublisherAccountById":
		f.logins++
		if f.refuse {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"Code":"AccountPasswordInvalid","Message":"Publisher account password failed"}`))
			return
		}
		json.NewEncoder(w).Encode(testSession)
	case "/Publisher/ReadPublisherLatestGlucoseValues":
		f.reads++
		count, _ := strconv.Atoi(r.URL.Query().Get("maxCount"))
		minutes, _ := strconv.Atoi(r.URL.Query().Get("minutes"))
		f.lastCount, f.lastMin = count, minutes
		if f.expire != "" {
			code := f.expire
			f.expire = ""
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprintf(w, `{"Code":%q,"Message":"the session is gone"}`, code)
			return
		}
		if r.URL.Query().Get("sessionId") != testSession {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"Code":"SessionIdNotFound","Message":"Failed to find session object."}`))
			return
		}
		// The window ends at the newest reading, not at the wall clock: the
		// tests below run on a fixed date, so a window relative to time.Now()
		// would hide every reading a day after that date.
		var cut time.Time
		if n := len(f.values); n > 0 {
			cut = f.values[n-1].at.Add(-time.Duration(minutes) * time.Minute)
		}
		var out []string
		for i := len(f.values) - 1; i >= 0 && len(out) < count; i-- {
			v := f.values[i]
			if v.at.Before(cut) {
				continue
			}
			out = append(out, fmt.Sprintf(`{"WT":"/Date(%d)/","ST":"/Date(%d)/","Value":%g,"Trend":%q}`,
				v.at.UnixMilli(), v.at.UnixMilli(), v.value, v.trend))
		}
		w.Write([]byte("[" + strings.Join(out, ",") + "]"))
	default:
		http.NotFound(w, r)
	}
}

// series builds readings every five minutes ending at now, with a night low
// and a peak above the band.
func series(now time.Time, n int) []reading {
	out := make([]reading, 0, n)
	trends := []string{"Flat", "FortyFiveUp", "SingleUp", "FortyFiveDown"}
	for i := 0; i < n; i++ {
		at := now.Add(-time.Duration(n-1-i) * 5 * time.Minute)
		v := 120 + 60*math.Sin(float64(i)/18)
		if i == n/3 {
			v = 52
		}
		if i == n/2 {
			v = 295
		}
		out = append(out, reading{at: at, value: math.Round(v), trend: trends[i%len(trends)]})
	}
	return out
}

func newTestDexcom(t *testing.T, now time.Time) (*dexcom, *fakeShare, *plugin.Request) {
	t.Helper()
	f := &fakeShare{values: series(now, 288)}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)

	d := &dexcom{}
	req := &plugin.Request{
		Language: "de", Timezone: "Europe/Berlin", Now: now,
		Page: plugin.PageInfo{Width: 800, Height: 480},
	}
	err := d.Configure(plugin.Values{
		"account_name": "someone@example.com",
		"password":     "secret",
		"app_id":       testAppID,
		"region":       "us",
	}, req)
	if err != nil {
		t.Fatal(err)
	}
	// Run the plugin on the test's date, so pruning a day back and the window
	// of a poll follow the readings instead of the wall clock.
	clock = func() time.Time { return now }
	t.Cleanup(func() { clock = time.Now })
	// Point the client at the test server instead of the real host.
	d.mu.Lock()
	d.api = &shareClient{base: srv.URL, appID: testAppID, http: srv.Client()}
	d.mu.Unlock()
	// The protocol hands the stored state over after configure (ADR 0081).
	if err := d.LoadState(nil, nil); err != nil {
		t.Fatal(err)
	}
	return d, f, req
}

func layout(width, height int) plugin.Layout {
	return plugin.Layout{Cell: plugin.CellSize{Width: width, Height: height}, PaddingPx: 8, RulePx: 1, BodyPx: 16}
}

func TestParseDexDate(t *testing.T) {
	cases := []struct {
		in   string
		want time.Time
		ok   bool
	}{
		{`/Date(1700000000000)/`, time.UnixMilli(1700000000000).UTC(), true},
		{`/Date(1700000000000+0000)/`, time.UnixMilli(1700000000000).UTC(), true},
		{`/Date(1700000000000-0400)/`, time.UnixMilli(1700000000000).In(time.FixedZone("", -4*3600)), true},
		{"2026-11-13T10:00:00Z", time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC), true},
		{"", time.Time{}, false},
		{"nonsense", time.Time{}, false},
	}
	for _, c := range cases {
		got, ok := parseDexDate(c.in)
		if ok != c.ok {
			t.Errorf("parseDexDate(%q) ok = %v, want %v", c.in, ok, c.ok)
			continue
		}
		if ok && !got.Equal(c.want) {
			t.Errorf("parseDexDate(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestParseReadings(t *testing.T) {
	body := `[{"WT":"/Date(1700000300000)/","Value":112,"Trend":"Flat"},
	          {"WT":"/Date(1700000000000)/","Value":105,"Trend":"FortyFiveUp"}]`
	rs, err := parseReadings([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 2 || rs[0].value != 112 || rs[0].trend != "Flat" {
		t.Fatalf("%+v", rs)
	}
	quoted, _ := json.Marshal(body)
	rs, err = parseReadings(quoted)
	if err != nil || len(rs) != 2 {
		t.Fatalf("string-wrapped array: %+v %v", rs, err)
	}
	if _, err := parseReadings([]byte("<html>")); err == nil {
		t.Error("garbage parsed without error")
	}
}

func TestLimits(t *testing.T) {
	mg := defaults(unitMGDL)
	if mg.urgent != 55 || mg.low != 70 || mg.high != 180 || mg.min != 40 || mg.max != 300 {
		t.Errorf("mg/dL defaults = %+v", mg)
	}
	if mg.tightLow != 70 || mg.tightHigh != 140 {
		t.Errorf("mg/dL tight range = %+v", mg)
	}
	mmol := defaults(unitMMOL)
	if mmol.urgent != 3.1 || mmol.low != 3.9 || mmol.high != 10 || mmol.decimals != 1 {
		t.Errorf("mmol/L defaults = %+v", mmol)
	}
	if mmol.tightLow != 3.9 || mmol.tightHigh != 7.8 {
		t.Errorf("mmol/L tight range = %+v", mmol)
	}
	if err := mg.check(); err != nil {
		t.Errorf("mg default check: %v", err)
	}
	bad := mg
	bad.high = 20
	if err := bad.check(); err == nil {
		t.Error("a band above its own high passed the check")
	}
	bad = mg
	bad.tightHigh = 200
	if err := bad.check(); err == nil {
		t.Error("a tight range above the target range passed the check")
	}
	if detectUnit(112) != unitMGDL || detectUnit(5.9) != unitMMOL {
		t.Error("unit detection")
	}
}

// An unset tight range follows the target range, so a moved band keeps its
// order.
func TestTightRangeFollowsTarget(t *testing.T) {
	l := apply(defaults(unitMGDL), map[string]float64{"low": 100})
	if l.tightLow != 100 || l.tightHigh != 140 {
		t.Errorf("tight range = %g..%g with low 100", l.tightLow, l.tightHigh)
	}
	if err := l.check(); err != nil {
		t.Errorf("check: %v", err)
	}
	l = apply(defaults(unitMGDL), map[string]float64{"high": 120})
	if l.tightHigh != 120 {
		t.Errorf("tight high = %g with high 120", l.tightHigh)
	}
	if err := l.check(); err != nil {
		t.Errorf("check: %v", err)
	}
}

// The configuration must reject a broken threshold order and a missing
// account or region.
func TestConfigureValidation(t *testing.T) {
	req := &plugin.Request{Language: "de", Now: time.Now()}
	base := plugin.Values{
		"account_name": "someone@example.com",
		"password":     "secret",
		"app_id":       testAppID,
		"region":       "us",
	}
	for name, mutate := range map[string]func(plugin.Values){
		"no account":      func(v plugin.Values) { delete(v, "account_name") },
		"both accounts":   func(v plugin.Values) { v["account_id"] = testAccount },
		"no region":       func(v plugin.Values) { delete(v, "region") },
		"bad region":      func(v plugin.Values) { v["region"] = "de" },
		"bad app id":      func(v plugin.Values) { v["app_id"] = "nope" },
		"bad base":        func(v plugin.Values) { v["base"] = "share2.example.com" },
		"bad order":       func(v plugin.Values) { v["low"] = 400 },
		"urgent too high": func(v plugin.Values) { v["urgent"] = 90 },
		"fast refresh":    func(v plugin.Values) { v["refresh"] = "5s" },
		"unknown key":     func(v plugin.Values) { v["colour"] = "red" },
	} {
		cfg := plugin.Values{}
		for k, val := range base {
			cfg[k] = val
		}
		mutate(cfg)
		if err := (&dexcom{}).Configure(cfg, req); err == nil {
			t.Errorf("%s: configuration accepted", name)
		}
	}
	if err := (&dexcom{}).Configure(base, req); err != nil {
		t.Errorf("the plain configuration was rejected: %v", err)
	}
	// base overrides the host of the region.
	own := plugin.Values{}
	for k, val := range base {
		own[k] = val
	}
	own["base"] = "https://share.example/"
	d := &dexcom{}
	if err := d.Configure(own, req); err != nil {
		t.Fatalf("base: %v", err)
	}
	if d.api == nil || d.api.base != "https://share.example" {
		t.Errorf("base = %+v", d.api)
	}
}

func TestWidgets(t *testing.T) {
	now := time.Date(2026, 11, 13, 20, 0, 0, 0, time.UTC)
	d, f, req := newTestDexcom(t, now)
	if err := d.update(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.auths != 1 || f.logins != 1 {
		t.Errorf("%d authentications, %d logins", f.auths, f.logins)
	}
	if f.lastCount != maxReadings {
		t.Errorf("the first request asked for %d readings, want %d", f.lastCount, maxReadings)
	}

	sizes := []image.Rectangle{
		image.Rect(0, 0, 400, 240),
		image.Rect(0, 0, 266, 120),
		image.Rect(0, 0, 130, 90),
	}
	for _, levels := range []int{2, 4, 16} {
		for _, size := range sizes {
			for _, widget := range []string{"glucose", "graph", "agp", "ranges", "values"} {
				if widget == "agp" && (size.Dx() < 300 || size.Dy() < 160) {
					continue
				}
				if widget == "ranges" && (size.Dx() < 180 || size.Dy() < 70) {
					continue
				}
				img := render.NewCanvas(size.Dx(), size.Dy(), levels)
				w := plugin.WidgetRequest{Widget: widget, Layout: layout(size.Dx(), size.Dy())}
				if err := d.Render(req, w, img); err != nil {
					t.Fatalf("%s at %v with %d levels: %v", widget, size, levels, err)
				}
			}
		}
	}
	img := render.NewCanvas(266, 120, 2)
	w := plugin.WidgetRequest{Widget: "agp", Layout: layout(266, 120)}
	if err := d.Render(req, w, img); !errors.Is(err, plugin.ErrTooSmall) {
		t.Fatalf("agp in a small cell: %v", err)
	}

	img = render.NewCanvas(400, 240, 4)
	w = plugin.WidgetRequest{Widget: "graph", Layout: layout(400, 240),
		Args: map[string]any{"period": "hour"}}
	if err := d.Render(req, w, img); err != nil {
		t.Fatalf("hour graph: %v", err)
	}

	values, err := d.Values(&plugin.Request{Now: req.Now, Language: "de",
		Values: []string{"glucose", "trend", "delta", "age", "avg", "min", "max", "in-band", "count", "band"}})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["glucose"]; v.Number == nil {
		t.Errorf("glucose = %+v", v)
	}
	if v := values["count"]; v.Number == nil || *v.Number != maxReadings {
		t.Errorf("count = %+v", v)
	}
	if v := values["band"]; v.Text == nil || !strings.Contains(*v.Text, "mg/dL") {
		t.Errorf("band = %+v", v)
	}
	if v := values["age"]; v.Duration == nil || *v.Duration < 0 {
		t.Errorf("age = %+v", v)
	}
}

// A missing account name, an urgent value and a stale reading all have to draw
// without an error.
func TestAlarmStates(t *testing.T) {
	now := time.Date(2026, 11, 13, 20, 0, 0, 0, time.UTC)
	d, f, req := newTestDexcom(t, now)
	f.values = []reading{
		{at: now.Add(-10 * time.Minute), value: 70, trend: "SingleDown"},
		{at: now.Add(-5 * time.Minute), value: 48, trend: "DoubleDown"},
	}
	if err := d.update(context.Background()); err != nil {
		t.Fatal(err)
	}
	values, err := d.Values(&plugin.Request{Now: req.Now, Values: []string{"glucose", "trend"}})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["glucose"]; v.Number == nil || *v.Number != 48 {
		t.Errorf("glucose = %+v", v)
	}
	if v := values["trend"]; v.Direction == nil || *v.Direction != -2 {
		t.Errorf("trend = %+v", v)
	}
	img := render.NewCanvas(400, 240, 4)
	if err := d.Render(req, plugin.WidgetRequest{Widget: "glucose", Layout: layout(400, 240)}, img); err != nil {
		t.Fatal(err)
	}
}

// A Sticky cell of 6x3 is 800x180 px, while the base text of the page is 52 px
// tall: the chart has to draw there instead of staying blank. The
// heading and the scale labels follow the cell height, and without a header the
// plot gets the header's room too.
func TestGraphInAShortCell(t *testing.T) {
	now := time.Date(2026, 11, 13, 20, 0, 0, 0, time.UTC)
	d, _, req := newTestDexcom(t, now)
	if err := d.update(context.Background()); err != nil {
		t.Fatal(err)
	}
	draw := func(width, height int, header bool) *image.Paletted {
		img := render.NewCanvas(width, height, 4)
		w := plugin.WidgetRequest{Widget: "graph",
			Layout: plugin.Layout{Cell: plugin.CellSize{Width: width, Height: height}, PaddingPx: 15, RulePx: 2, BodyPx: 16 * 3.28},
			Args:   map[string]any{"header": header}}
		if err := d.Render(req, w, img); err != nil {
			t.Fatalf("graph at %dx%d, header %v: %v", width, height, header, err)
		}
		return img
	}
	withHeader := draw(800, 180, true)
	top, rows := inkRows(withHeader)
	if rows < 40 {
		t.Errorf("the 800x180 chart marks only %d rows", rows)
	}
	if top > 60 {
		t.Errorf("the 800x180 chart starts at row %d, want the header inside the first 60", top)
	}
	bare := draw(800, 180, false)
	bareTop, bareRows := inkRows(bare)
	if bareTop >= top {
		t.Errorf("without a header the chart starts at row %d, with one at %d", bareTop, top)
	}
	if bareRows <= rows {
		t.Errorf("without a header the chart marks %d rows, with one %d", bareRows, rows)
	}

	// A cell with no room left is reported, so Paperboy draws its notice
	// instead of an empty cell.
	img := render.NewCanvas(800, 60, 4)
	w := plugin.WidgetRequest{Widget: "graph",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 60}, PaddingPx: 15, RulePx: 2, BodyPx: 16 * 3.28}}
	if err := d.Render(req, w, img); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("graph at 800x60: error = %v, want ErrTooSmall", err)
	}
}

// The default graph covers the last 24 hours instead of the calendar day, so
// the chart still has data just after midnight.
func TestGraphWindowRolls(t *testing.T) {
	now := time.Date(2026, 11, 13, 0, 5, 0, 0, time.UTC)
	req := &plugin.Request{Now: now, Language: "de"}
	rs := []reading{{at: now.Add(-10 * time.Minute), value: 120}}

	start, end, title := graphWindow(req, rs, "day")
	if !end.Equal(now) || end.Sub(start) != 24*time.Hour {
		t.Errorf("day window is %v to %v, want 24 hours", start, end)
	}
	if title != "24 Stunden" {
		t.Errorf("day title = %q", title)
	}

	start, end, title = graphWindow(req, rs, "hour")
	if !end.Equal(rs[0].at) || end.Sub(start) != time.Hour {
		t.Errorf("hour window is %v to %v, want the last hour from the newest reading", start, end)
	}
	if title != "Letzte Stunde" {
		t.Errorf("hour title = %q", title)
	}
}

// The hourly labels follow the request timezone, not the UTC reading time.
func TestGraphWindowUsesRequestLocation(t *testing.T) {
	now := time.Date(2026, 11, 13, 20, 0, 0, 0, time.UTC)
	req := &plugin.Request{Now: now, Language: "de", Timezone: "Europe/Berlin"}
	rs := []reading{{at: time.Date(2026, 11, 13, 19, 30, 0, 0, time.UTC), value: 120}}
	start, end, _ := graphWindow(req, rs, "hour")
	if end.Location().String() != "Europe/Berlin" || start.Location().String() != "Europe/Berlin" {
		t.Fatalf("hour range locations = %v to %v, want Europe/Berlin", start.Location(), end.Location())
	}
	if got := start.Format("15:04"); got != "19:30" {
		t.Errorf("first label = %q, want 19:30", got)
	}
	if got := end.Format("15:04"); got != "20:30" {
		t.Errorf("last label = %q, want 20:30", got)
	}
}

// The trend of the values widget is drawn as the arrow of the glucose widget.
func TestValuesTrendArrow(t *testing.T) {
	now := time.Date(2026, 11, 13, 20, 0, 0, 0, time.UTC)
	d, _, req := newTestDexcom(t, now)
	d.mu.Lock()
	d.readings = []reading{
		{at: now.Add(-5 * time.Minute), value: 110, trend: "SingleUp"},
		{at: now, value: 120, trend: "SingleUp"},
	}
	d.mu.Unlock()

	img := render.NewCanvas(300, 60, 4)
	w := plugin.WidgetRequest{Widget: "values", Layout: layout(300, 60),
		Args: map[string]any{"values": []any{"trend"}}}
	if err := d.Render(req, w, img); err != nil {
		t.Fatal(err)
	}
	if !hasInk(img, image.Rect(0, 0, 60, 60)) {
		t.Error("the row has no label")
	}
	if !hasInk(img, image.Rect(240, 0, 300, 60)) {
		t.Error("the arrow is missing at the right edge")
	}
}

// The sign has to draw at every gray level and at the smallest glucose cell,
// and it takes the left side without hiding the value.
func TestSigns(t *testing.T) {
	now := time.Date(2026, 11, 13, 20, 0, 0, 0, time.UTC)
	d, _, req := newTestDexcom(t, now)
	if err := d.update(context.Background()); err != nil {
		t.Fatal(err)
	}
	sizes := []image.Rectangle{
		{Max: image.Pt(400, 240)},
		{Max: image.Pt(267, 180)},
		{Max: image.Pt(130, 90)},
	}
	for _, sign := range []string{"outline", "solid"} {
		for _, levels := range []int{2, 4, 16} {
			for _, size := range sizes {
				img := render.NewCanvas(size.Dx(), size.Dy(), levels)
				w := plugin.WidgetRequest{Widget: "glucose", Layout: layout(size.Dx(), size.Dy()),
					Args: map[string]any{"sign": sign}}
				if err := d.Render(req, w, img); err != nil {
					t.Fatalf("glucose with the %s smiley at %v and %d levels: %v", sign, size, levels, err)
				}
			}
		}
	}

	img := render.NewCanvas(400, 240, 4)
	w := plugin.WidgetRequest{Widget: "glucose", Layout: layout(400, 240),
		Args: map[string]any{"sign": "outline"}}
	if err := d.Render(req, w, img); err != nil {
		t.Fatal(err)
	}
	if !hasInk(img, image.Rect(60, 0, 170, 200)) {
		t.Error("the sign is missing left of the reading")
	}
	if !hasInk(img, image.Rect(180, 0, 400, 200)) {
		t.Error("the reading is missing beside the sign")
	}

}

// A stale reading shows the crescent in gray and loses the alarm box, also
// when the last value was out of the band.
func TestStaleSign(t *testing.T) {
	now := time.Date(2026, 11, 13, 20, 0, 0, 0, time.UTC)
	d, _, req := newTestDexcom(t, now)
	d.mu.Lock()
	d.readings = []reading{{at: now.Add(-staleAfter - time.Minute), value: 48, trend: "DoubleDown"}}
	d.mu.Unlock()
	img := render.NewCanvas(400, 240, 4)
	w := plugin.WidgetRequest{Widget: "glucose", Layout: layout(400, 240),
		Args: map[string]any{"sign": "outline"}}
	if err := d.Render(req, w, img); err != nil {
		t.Fatalf("glucose with a stale reading: %v", err)
	}
}

// hasInk reports whether the area holds a pixel that is not white.
func hasInk(img *image.Paletted, area image.Rectangle) bool {
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a > 0 {
				if r, _, _, _ := img.At(x, y).RGBA(); r < 0xffff {
					return true
				}
			}
		}
	}
	return false
}

// inkRows counts the rows with a non-white pixel and names the first one.
func inkRows(img *image.Paletted) (first, count int) {
	first = -1
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r < 0xffff {
				if first < 0 {
					first = y
				}
				count++
				break
			}
		}
	}
	return first, count
}

// After the first read, a poll asks for the values of the gap only.
func TestIncrementalFetch(t *testing.T) {
	now := time.Now()
	d, f, _ := newTestDexcom(t, now)
	if err := d.update(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := f.lastCount
	if first != maxReadings {
		t.Fatalf("first request asked for %d readings", first)
	}
	// Two more readings arrived, both newer than the stored ones.
	f.values = append(f.values, reading{at: now.Add(5 * time.Minute), value: 130, trend: "Flat"},
		reading{at: now.Add(10 * time.Minute), value: 135, trend: "Flat"})
	if err := d.update(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.lastCount > 4 {
		t.Errorf("the second request asked for %d readings, want at most 4", f.lastCount)
	}
	if f.lastMin > dayWindow {
		t.Errorf("the window %d minutes exceeds a day", f.lastMin)
	}
	if got := len(d.readings); got != len(f.values) {
		t.Errorf("%d readings stored, want %d", got, len(f.values))
	}
}

// The first successful fetch tells Paperboy that the widgets changed, so a
// cached "no data" result does not stay for the whole interval.
func TestFirstFetchNotifies(t *testing.T) {
	now := time.Now()
	d, f, _ := newTestDexcom(t, now)
	if err := d.LoadState(nil, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changed := make(chan struct{}, 1)
	d.Start(ctx, func(...string) { changed <- struct{}{} })
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Fatal("no notify after the first fetch")
	}
	f.mu.Lock()
	reads := f.reads
	f.mu.Unlock()
	if reads == 0 {
		t.Fatal("no fetch")
	}
}

// The stored state keeps the session and the readings, so a restart costs no
// login and asks for the gap only.
func TestStateRoundTrip(t *testing.T) {
	now := time.Now()
	d, f, req := newTestDexcom(t, now)
	if err := d.update(context.Background()); err != nil {
		t.Fatal(err)
	}
	state := d.State()
	if len(state) == 0 {
		t.Fatal("no state")
	}

	second, f2, _ := newTestDexcom(t, now)
	if err := second.LoadState(state, nil); err != nil {
		t.Fatal(err)
	}
	if got := len(second.readings); got != len(d.readings) {
		t.Fatalf("%d readings restored, want %d", got, len(d.readings))
	}
	if second.session != testSession || second.resolved != testAccount {
		t.Errorf("session %q, account %q", second.session, second.resolved)
	}
	if _, err := second.sessionID(); err != nil {
		t.Fatalf("the restored session was not used: %v", err)
	}
	if f2.auths != 0 || f2.logins != 0 {
		t.Errorf("%d authentications, %d logins after the restart", f2.auths, f2.logins)
	}
	minutes, count := second.window()
	if count > maxReadings || minutes > dayWindow {
		t.Errorf("window after a restart = %d minutes, %d readings", minutes, count)
	}
	if count > 40 {
		t.Errorf("a restart asked for %d readings instead of the gap", count)
	}
	_ = req
	_ = f
}

// The plugin has no state before Paperboy hands it back; an empty state there
// would replace what was stored before the state request runs (ADR 0081). Once
// loaded, it answers only after a change.
func TestStateIsSentOnlyWhenChanged(t *testing.T) {
	d := &dexcom{}
	if state := d.State(); len(state) != 0 {
		t.Fatalf("state before LoadState: %q", state)
	}
	if err := d.LoadState(nil, nil); err != nil {
		t.Fatal(err)
	}
	if state := d.State(); len(state) != 0 {
		t.Fatalf("state after an unchanged LoadState: %q", state)
	}
	d.readings = []reading{{at: time.Now(), value: 120}}
	d.dirty = true
	if state := d.State(); len(state) == 0 {
		t.Fatal("no state after a change")
	}
	if state := d.State(); len(state) != 0 {
		t.Fatalf("the same state was sent twice: %q", state)
	}
}

// A state of another account or region is ignored.
func TestStateOfAnotherAccount(t *testing.T) {
	now := time.Now()
	d, _, req := newTestDexcom(t, now)
	if err := d.update(context.Background()); err != nil {
		t.Fatal(err)
	}
	state := d.State()

	other := &dexcom{}
	if err := other.Configure(plugin.Values{
		"account_name": "other@example.com", "password": "secret",
		"app_id": testAppID, "region": "eu",
	}, req); err != nil {
		t.Fatal(err)
	}
	if err := other.LoadState(state, nil); err != nil {
		t.Fatal(err)
	}
	if len(other.readings) != 0 || other.session != "" {
		t.Error("the state of another account or region was taken over")
	}
}

// A session the service forgot or timed out costs one new login, not a restart.
func TestExpiredSession(t *testing.T) {
	for _, code := range []string{"SessionIdNotFound", "SessionNotValid", "SessionNotFound"} {
		t.Run(code, func(t *testing.T) {
			now := time.Now()
			d, f, _ := newTestDexcom(t, now)
			if err := d.update(context.Background()); err != nil {
				t.Fatal(err)
			}
			if f.logins != 1 {
				t.Fatalf("%d logins", f.logins)
			}
			f.expire = code
			if err := d.update(context.Background()); err != nil {
				t.Fatalf("the expired session was not renewed: %v", err)
			}
			if f.logins != 2 {
				t.Errorf("%d logins after the expiry, want 2", f.logins)
			}
		})
	}
}

// Refused credentials end up in the error, not in a silent default.
func TestRefusedCredentials(t *testing.T) {
	now := time.Now()
	d, f, _ := newTestDexcom(t, now)
	f.refuse = true
	err := d.update(context.Background())
	if err == nil {
		t.Fatal("refused credentials were accepted")
	}
	if !strings.Contains(err.Error(), "AccountPasswordInvalid") {
		t.Errorf("the error does not name the reason: %v", err)
	}
}

type failingTransport struct{ err error }

func (t failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, t.err }

// A network error must not repeat the request URL with its session ID.
func TestReadingsErrorRedactsSessionID(t *testing.T) {
	const session = "super-secret-session-id"
	c := &shareClient{
		base:  "https://share.example.test",
		appID: testAppID,
		http:  &http.Client{Transport: failingTransport{err: errors.New("dial failed")}},
	}
	_, err := c.readings(session, 30, 10)
	if err == nil {
		t.Fatal("network error not reported")
	}
	msg := err.Error()
	if strings.Contains(msg, session) || strings.Contains(msg, "sessionId") ||
		strings.Contains(msg, "ReadPublisherLatestGlucoseValues") {
		t.Errorf("error leaks the request URL: %v", err)
	}
	if !strings.Contains(msg, "share.example.test") || !strings.Contains(msg, "dial failed") {
		t.Errorf("error lost host or cause: %v", err)
	}
}

// The background log line must not repeat the session ID either.
func TestStartLogsRedactedSessionID(t *testing.T) {
	const session = "super-secret-session-id"
	var log bytes.Buffer
	old := stderr
	stderr = &log
	t.Cleanup(func() { stderr = old })

	d := &dexcom{
		api: &shareClient{
			base:  "https://share.example.test",
			appID: testAppID,
			http:  &http.Client{Transport: failingTransport{err: errors.New("dial failed")}},
		},
		session: session,
		refresh: time.Hour,
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.Start(ctx, func(...string) {})
	d.mu.Lock()
	ready := d.ready
	d.mu.Unlock()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("dexcom did not finish its first load")
	}
	cancel()

	if !strings.Contains(log.String(), "dexcom:") {
		t.Fatalf("no log line: %q", log.String())
	}
	if strings.Contains(log.String(), session) || strings.Contains(log.String(), "sessionId") {
		t.Errorf("log leaks the session ID: %s", log.String())
	}
}

// The state value is the plan's input (ADR 0127): it answers one key only
// while the newest reading is current, and urgent wins over low and high.
func TestStateValue(t *testing.T) {
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	req := &plugin.Request{Now: now, Values: []string{"state"}}
	d := &dexcom{unit: unitMGDL, set: map[string]float64{"low": 100}}
	check := func(want string, what string) {
		t.Helper()
		got, err := d.Values(req)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		v := got["state"]
		if want == "" {
			if v.Type() != "" {
				t.Fatalf("%s: %s, want no value", what, *v.Enum)
			}
			return
		}
		if v.Type() != plugin.ValueEnum || v.Enum == nil || *v.Enum != want {
			t.Fatalf("%s: %+v, want %q", what, v, want)
		}
	}
	// No reading yet: no state.
	check("", "no readings")
	// A low reading of 5 minutes ago.
	d.readings = []reading{{at: now.Add(-5 * time.Minute), value: 95}}
	check("low", "low")
	// The urgent range wins over low and high.
	d.readings = []reading{{at: now.Add(-5 * time.Minute), value: 50}}
	check("urgent", "urgent")
	d.readings = []reading{{at: now.Add(-5 * time.Minute), value: 300}}
	check("high", "high")
	d.readings = []reading{{at: now.Add(-5 * time.Minute), value: 120}}
	check("normal", "in band")
	// A stale reading has no state, even when it is low.
	d.readings = []reading{{at: now.Add(-staleAfter - time.Minute), value: 60}}
	check("", "stale")
}

// The plugin as the widget host talks to it: describe, configure, render and
// values over the JSON lines of the protocol.
func TestProtocol(t *testing.T) {
	now := time.Now()
	f := &fakeShare{values: series(now, 288)}
	srv := httptest.NewServer(f)
	defer srv.Close()
	old := shareRegions["us"]
	shareRegions["us"] = srv.URL
	defer func() { shareRegions["us"] = old }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	d := &dexcom{}
	done := make(chan error, 1)
	go func() { done <- plugin.ServeIO(ctx, d, inR, outW) }()
	enc := json.NewEncoder(inW)
	dec := json.NewDecoder(outR)
	next := func() plugin.Message {
		t.Helper()
		var m plugin.Message
		if err := dec.Decode(&m); err != nil {
			t.Fatalf("read answer: %v", err)
		}
		if m.Error != "" {
			t.Fatalf("answer %s: %s", m.ID, m.Error)
		}
		if m.Version != plugin.Version {
			t.Fatalf("answer %s speaks version %d", m.ID, m.Version)
		}
		return m
	}

	send := func(r plugin.Request) {
		t.Helper()
		r.Version = plugin.Version
		if err := enc.Encode(r); err != nil {
			t.Fatalf("write request: %v", err)
		}
	}

	send(plugin.Request{ID: "1", Action: plugin.ActionDescribe, Language: "de", Now: now})
	m := next()
	if m.Description == nil || len(m.Description.Widgets) != 5 || m.Description.Version == "" {
		t.Fatalf("description = %+v", m.Description)
	}

	send(plugin.Request{ID: "2", Action: plugin.ActionConfigure, Language: "de", Timezone: "Europe/Berlin", Now: now,
		Config: map[string]any{
			"account_name": "someone@example.com", "password": "secret",
			"app_id": testAppID, "region": "us",
		}})
	next()

	if err := d.update(ctx); err != nil {
		t.Fatalf("update: %v", err)
	}

	send(plugin.Request{ID: "3", Action: plugin.ActionRender, Language: "de", Now: now, Levels: 4,
		Page:    plugin.PageInfo{Width: 800, Height: 480},
		Widgets: []plugin.WidgetRequest{{Widget: "glucose", Layout: layout(400, 240)}}})
	m = next()
	if len(m.Widgets) != 1 || len(m.Widgets[0].PNG) == 0 || m.Widgets[0].Error != "" {
		t.Fatalf("render answer = %+v", m.Widgets)
	}

	send(plugin.Request{ID: "4", Action: plugin.ActionValues, Language: "de", Now: now,
		Page:   plugin.PageInfo{Width: 20, Height: 4},
		Values: []string{"glucose", "band"}})
	m = next()
	if len(m.Values) != 2 || m.Values["glucose"].Number == nil || m.Values["band"].Text == nil {
		t.Fatalf("values answer = %+v", m.Values)
	}

	send(plugin.Request{ID: "5", Action: plugin.ActionRender, Language: "de", Now: now, Levels: 4,
		Page:    plugin.PageInfo{Width: 800, Height: 480},
		Widgets: []plugin.WidgetRequest{{Widget: "nope", Layout: layout(100, 100)}}})
	m = next()
	if len(m.Widgets) != 1 || m.Widgets[0].Error == "" {
		t.Fatalf("an unknown widget did not fail: %+v", m.Widgets)
	}

	inW.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the plugin did not end with its input")
	}
}
