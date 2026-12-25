package main

import (
	"context"
	"errors"
	"fmt"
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

var testNow = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

func testRequest(lang string) *plugin.Request {
	return &plugin.Request{Version: plugin.Version, Language: lang, Timezone: "Europe/Berlin", Now: testNow}
}

func testPlanes() []aircraft {
	return []aircraft{
		{
			Hex: "abc123", Callsign: "DLH123", Registration: "D-AIZZ", Type: "A320", Desc: "AIRBUS A-320",
			Lat: 52.558, Lon: 13.471, AltM: 10000, HasAltitude: true, SpeedKmh: 780, HasSpeed: true,
			TrackDeg: 220, HasTrack: true, VerticalMps: 5, HasVertical: true, DistKm: 6, BearingDeg: 45,
		},
		{
			Hex: "def456", Callsign: "", Registration: "SP-RSQ", Type: "B738",
			Lat: 52.437, Lon: 13.519, AltM: 5500, HasAltitude: true, SpeedKmh: 650, HasSpeed: true,
			TrackDeg: 320, HasTrack: true, VerticalMps: -4, HasVertical: true, DistKm: 12, BearingDeg: 140,
		},
	}
}

func testFlight() *flight {
	f := &flight{
		lat: 52.52, lon: 13.405, radius: 25, rings: defaultRings,
		refresh: 10 * time.Minute, staleAfter: 30 * time.Minute,
		base:  defaultBase,
		clock: func() time.Time { return testNow },
		ready: make(chan struct{}),
	}
	close(f.ready)
	f.planes = testPlanes()
	f.fetched = testNow
	f.loaded = true
	return f
}

func TestFetch(t *testing.T) {
	var gotPath, gotAgent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAgent = r.UserAgent()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ac":[
			{"hex":"abc123","flight":" DLH123  ","r":"D-AIZZ","t":"A320","category":"A3","desc":"AIRBUS A-320",
			 "lat":52.558,"lon":13.471,"alt_baro":32808,"gs":420,"track":220,"baro_rate":1200},
			{"hex":"def456","flight":"","r":"SP-RSQ","t":"B738",
			 "lat":52.437,"lon":13.519,"alt_geom":18000,"gs":350,"true_heading":320,"geom_rate":-1500},
			{"hex":"ground","flight":"GND","r":"D-GND","t":"A320","lat":52.52,"lon":13.405,"alt_baro":"ground"},
			{"hex":"nopos","flight":"NOPOS","r":"D-NOP","t":"A320","alt_baro":10000},
			{"hex":"far","flight":"FAR","r":"D-FAR","t":"A320","lat":53.0,"lon":13.405,"alt_baro":10000}
		]}`)
	}))
	defer srv.Close()

	planes, err := fetch(context.Background(), srv.Client(), srv.URL+"/", 52.52, 13.405, 25)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v3/lat/52.52/lon/13.405/dist/14" {
		t.Errorf("path = %q", gotPath)
	}
	if !strings.Contains(gotAgent, "paperboy-flight") {
		t.Errorf("User-Agent = %q", gotAgent)
	}
	if len(planes) != 2 {
		t.Fatalf("planes = %d: %+v", len(planes), planes)
	}
	if planes[0].label() != "DLH123" || planes[0].typeLabel() != "A320" || planes[0].Category != "A3" {
		t.Errorf("first = %+v", planes[0])
	}
	if planes[1].label() != "SP-RSQ" {
		t.Errorf("second label = %q", planes[1].label())
	}
	if got := planes[0].AltM; math.Abs(got-10000) > 1 {
		t.Errorf("altitude = %.2f m, want about 10000", got)
	}
	if got := planes[0].SpeedKmh; math.Abs(got-777.84) > 0.1 {
		t.Errorf("speed = %.2f km/h", got)
	}
	if got := planes[0].VerticalMps; math.Abs(got-6.096) > 0.01 {
		t.Errorf("vertical = %.3f m/s", got)
	}
	if planes[0].TrackDeg != 220 {
		t.Errorf("track = %f", planes[0].TrackDeg)
	}
	if got := planes[1].AltM; math.Abs(got-5486.4) > 1 {
		t.Errorf("fallback altitude = %.2f m", got)
	}
	if got := planes[1].VerticalMps; math.Abs(got+7.62) > 0.01 {
		t.Errorf("fallback vertical = %.3f m/s", got)
	}
	if planes[1].TrackDeg != 320 {
		t.Errorf("fallback track = %f", planes[1].TrackDeg)
	}
	if !planes[0].HasAltitude || !planes[0].HasSpeed || !planes[0].HasVertical {
		t.Errorf("first lost a field: %+v", planes[0])
	}
}

func TestFetchRadiusRounding(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		fmt.Fprint(w, `{"ac":[]}`)
	}))
	defer srv.Close()
	for _, radius := range []float64{0.1, 3.03, 25, 463} {
		if _, err := fetch(context.Background(), srv.Client(), srv.URL, 52.52, 13.405, radius); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"/v3/lat/52.52/lon/13.405/dist/1", "/v3/lat/52.52/lon/13.405/dist/2", "/v3/lat/52.52/lon/13.405/dist/14", "/v3/lat/52.52/lon/13.405/dist/250"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Errorf("paths = %v, want %v", paths, want)
	}
}

func TestFetchErrors(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"status": func(w http.ResponseWriter, r *http.Request) { http.Error(w, "upstream down", http.StatusBadGateway) },
		"json":   func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"ac":`) },
		"alt":    func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"ac":[{"alt_baro":"weird"}]}`) },
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(handler)
			defer srv.Close()
			_, err := fetch(context.Background(), srv.Client(), srv.URL, 52.52, 13.405, 25)
			if err == nil || !strings.Contains(err.Error(), "adsb.fi") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestDistanceBearing(t *testing.T) {
	if d, b := distanceBearing(52.52, 13.405, 52.52, 13.405); d != 0 || b != 0 {
		t.Errorf("same point = %f km, %f°", d, b)
	}
	if d, b := distanceBearing(52.52, 13.405, 53.42, 13.405); math.Abs(d-100.08) > 0.2 || math.Abs(b) > 0.1 && math.Abs(b-360) > 0.1 {
		t.Errorf("north = %.2f km, %.2f°", d, b)
	}
	if d, b := distanceBearing(0, 0, 0, 1); math.Abs(d-111.195) > 0.1 || math.Abs(b-90) > 0.1 {
		t.Errorf("east = %.2f km, %.2f°", d, b)
	}
}

func TestConfigure(t *testing.T) {
	f := &flight{}
	cfg := plugin.Values{"lat": 52.5, "lon": 13.4}
	if err := f.Configure(cfg, testRequest("de")); err != nil {
		t.Fatal(err)
	}
	if f.radius != defaultRadius || f.rings != defaultRings || f.refresh != defaultRefresh || f.staleAfter != 3*defaultRefresh || f.base != defaultBase {
		t.Errorf("defaults = %+v", f)
	}

	f = &flight{}
	if err := f.Configure(plugin.Values{"lat": 52.5, "lon": 13.4, "radius": 100.0, "rings": 4, "refresh": "5m", "stale_after": "20m", "base": "http://example.test/api/"}, testRequest("en")); err != nil {
		t.Fatal(err)
	}
	if f.radius != 100 || f.rings != 4 || f.refresh != 5*time.Minute || f.staleAfter != 20*time.Minute || f.base != "http://example.test/api" {
		t.Errorf("custom = %+v", f)
	}

	bad := map[string]plugin.Values{
		"lat":            {"lon": 13.4},
		"lon":            {"lat": 52.5},
		"lat type":       {"lat": "52.5", "lon": 13.4},
		"lat range":      {"lat": 91.0, "lon": 13.4},
		"lon range":      {"lat": 52.5, "lon": -181.0},
		"radius":         {"lat": 52.5, "lon": 13.4, "radius": 0.0},
		"radius max":     {"lat": 52.5, "lon": 13.4, "radius": 500.0},
		"radius type":    {"lat": 52.5, "lon": 13.4, "radius": "5"},
		"rings":          {"lat": 52.5, "lon": 13.4, "rings": 0},
		"rings max":      {"lat": 52.5, "lon": 13.4, "rings": 11},
		"rings type":     {"lat": 52.5, "lon": 13.4, "rings": "3"},
		"rings fraction": {"lat": 52.5, "lon": 13.4, "rings": 2.5},
		"refresh":        {"lat": 52.5, "lon": 13.4, "refresh": "1m"},
		"refresh parse":  {"lat": 52.5, "lon": 13.4, "refresh": "m1"},
		"stale":          {"lat": 52.5, "lon": 13.4, "refresh": "5m", "stale_after": "2m"},
		"unknown":        {"lat": 52.5, "lon": 13.4, "airport": "EDDF"},
		"empty base":     {"lat": 52.5, "lon": 13.4, "base": " "},
		"bad base":       {"lat": 52.5, "lon": 13.4, "base": "ftp://example.test"},
	}
	for name, cfg := range bad {
		if err := (&flight{}).Configure(cfg, testRequest("de")); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	old := &plugin.Request{Version: 8}
	if err := (&flight{}).Configure(cfg, old); err == nil || !strings.Contains(err.Error(), "protocol") {
		t.Errorf("old protocol err = %v", err)
	}
}

func TestConfigureLocations(t *testing.T) {
	f := &flight{}
	cfg := plugin.Values{
		"lat": 52.52, "lon": 13.405, "radius": 25.0,
		"locations": []any{
			map[string]any{"label": " Berlin ", "lat": 52.5219, "lon": 13.4132},
			map[string]any{"label": "Far away", "lat": 53.0, "lon": 13.405},
		},
	}
	if err := f.Configure(cfg, testRequest("de")); err != nil {
		t.Fatal(err)
	}
	if len(f.locations) != 1 {
		t.Fatalf("locations = %+v, want only the one inside the radius", f.locations)
	}
	loc := f.locations[0]
	if loc.Label != "Berlin" || loc.DistKm <= 0 || loc.BearingDeg <= 0 {
		t.Errorf("location = %+v", loc)
	}

	bad := map[string]plugin.Values{
		"not list":    {"lat": 52.5, "lon": 13.4, "locations": "Berlin"},
		"entry type":  {"lat": 52.5, "lon": 13.4, "locations": []any{42}},
		"unknown key": {"lat": 52.5, "lon": 13.4, "locations": []any{map[string]any{"label": "X", "lat": 52.5, "lon": 13.4, "typo": true}}},
		"no label":    {"lat": 52.5, "lon": 13.4, "locations": []any{map[string]any{"lat": 52.5, "lon": 13.4}}},
		"label type":  {"lat": 52.5, "lon": 13.4, "locations": []any{map[string]any{"label": 3, "lat": 52.5, "lon": 13.4}}},
		"no lat":      {"lat": 52.5, "lon": 13.4, "locations": []any{map[string]any{"label": "X", "lon": 13.4}}},
		"lat type":    {"lat": 52.5, "lon": 13.4, "locations": []any{map[string]any{"label": "X", "lat": "52", "lon": 13.4}}},
		"lat range":   {"lat": 52.5, "lon": 13.4, "locations": []any{map[string]any{"label": "X", "lat": 91.0, "lon": 13.4}}},
		"lon range":   {"lat": 52.5, "lon": 13.4, "locations": []any{map[string]any{"label": "X", "lat": 52.5, "lon": -181.0}}},
		"nan":         {"lat": 52.5, "lon": 13.4, "locations": []any{map[string]any{"label": "X", "lat": math.NaN(), "lon": 13.4}}},
	}
	for name, cfg := range bad {
		if err := (&flight{}).Configure(cfg, testRequest("de")); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestDrawLocations(t *testing.T) {
	img := render.NewCanvas(240, 240, 4)
	b := img.Rect.Inset(5)
	places := []place{
		{Label: "BER", DistKm: 6, BearingDeg: 45},
		{Label: "Potsdam", DistKm: 12, BearingDeg: 225},
	}
	added := drawLocations(img, b, b, 120, 120, 100, 25, places, 8, 2, design.Muted(img), inkIndex(img, design.Muted(img)), nil)
	if drawnPixels(img) == 0 {
		t.Fatal("locations drew no ink")
	}
	if len(added) < len(places)*2 {
		t.Fatalf("obstacles = %d, want dots and labels", len(added))
	}
	for i, a := range added {
		if !a.In(b) {
			t.Errorf("obstacle %d at %v leaves the cell", i, a)
		}
		for j := i + 1; j < len(added); j++ {
			if a.Overlaps(added[j]) {
				t.Errorf("location obstacles %d and %d overlap: %v, %v", i, j, a, added[j])
			}
		}
	}
}

func TestRenderRadarWithLocations(t *testing.T) {
	req := testRequest("de")
	w := testWidget("radar", 240, 240)
	base := testFlight()
	base.locations = nil
	imgBase, err := renderFlight(t, base, req, w, 4)
	if err != nil {
		t.Fatal(err)
	}
	withPlaces := testFlight()
	withPlaces.locations = []place{{Label: "BER", DistKm: 6, BearingDeg: 45}}
	img, err := renderFlight(t, withPlaces, req, w, 4)
	if err != nil {
		t.Fatal(err)
	}
	if drawnPixels(img) <= drawnPixels(imgBase) {
		t.Error("radar with a location drew no extra ink")
	}
}

func TestPrepareReportsStaleData(t *testing.T) {
	f := testFlight()
	f.loadErr = errors.New("adsb.fi down")
	f.fetched = testNow.Add(-10 * time.Minute)
	if err := f.Prepare(testRequest("de")); err != nil {
		t.Fatalf("data within stale_after: %v", err)
	}
	if len(f.cur) != 2 || f.cur[0].label() != "DLH123" {
		t.Errorf("snapshot = %+v", f.cur)
	}
	f.fetched = testNow.Add(-time.Hour)
	if err := f.Prepare(testRequest("de")); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("err = %v, want a stale-data error", err)
	}
	f.loadErr = nil
	if err := f.Prepare(testRequest("de")); err != nil {
		t.Fatalf("idle data: %v", err)
	}

	empty := &flight{ready: make(chan struct{}), loaded: true}
	close(empty.ready)
	if err := empty.Prepare(testRequest("de")); err != nil {
		t.Errorf("empty valid answer: %v", err)
	}
	notLoaded := &flight{ready: make(chan struct{})}
	close(notLoaded.ready)
	if err := notLoaded.Prepare(testRequest("de")); err == nil {
		t.Error("not loaded: no error")
	}
}

func TestStartLoadsFirstFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ac":[{"hex":"abc123","flight":"TEST1","r":"D-TEST","t":"A320","lat":52.52,"lon":13.405,"alt_baro":1000}]}`)
	}))
	defer srv.Close()
	f := &flight{client: srv.Client()}
	if err := f.Configure(plugin.Values{"lat": 52.52, "lon": 13.405, "base": srv.URL}, testRequest("de")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.Start(ctx, func(...string) {})
	select {
	case <-f.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("flight did not finish its first load")
	}
	if err := f.Prepare(testRequest("de")); err != nil {
		t.Fatal(err)
	}
	if len(f.cur) != 1 || f.cur[0].label() != "TEST1" {
		t.Fatalf("planes = %+v", f.cur)
	}
}

func TestValues(t *testing.T) {
	f := testFlight()
	if err := f.Prepare(testRequest("de")); err != nil {
		t.Fatal(err)
	}
	req := testRequest("de")
	req.Values = []string{"count", "nearest", "altitude", "distance"}
	values, err := f.Values(req)
	if err != nil {
		t.Fatal(err)
	}
	if *values["count"].Number != 2 {
		t.Errorf("count = %v", *values["count"].Number)
	}
	if *values["nearest"].Text != "DLH123" {
		t.Errorf("nearest = %v", *values["nearest"].Text)
	}
	if *values["altitude"].Number != 10000 {
		t.Errorf("altitude = %v", *values["altitude"].Number)
	}
	if *values["distance"].Number != 6 {
		t.Errorf("distance = %v", *values["distance"].Number)
	}

	empty := testFlight()
	empty.planes = nil
	if err := empty.Prepare(testRequest("de")); err != nil {
		t.Fatal(err)
	}
	values, err = empty.Values(req)
	if err != nil {
		t.Fatal(err)
	}
	if *values["count"].Number != 0 {
		t.Errorf("empty count = %v", *values["count"].Number)
	}
	for _, name := range []string{"nearest", "altitude", "distance"} {
		if values[name].Text == nil || *values[name].Text != "–" {
			t.Errorf("%s empty = %+v, want dash", name, values[name])
		}
	}

	req = testRequest("de")
	req.Values = []string{"nope"}
	if _, err := f.Values(req); !errors.Is(err, plugin.ErrUnknownValue) {
		t.Errorf("unknown value err = %v", err)
	}
	req = testRequest("de")
	req.Values = []string{"count"}
	req.ValueArgs = plugin.Values{"x": 1}
	if _, err := f.Values(req); err == nil {
		t.Error("value args: no error")
	}
}

func testWidget(name string, width, height int) plugin.WidgetRequest {
	return plugin.WidgetRequest{
		Widget: name,
		Layout: plugin.Layout{
			Cell:   plugin.CellSize{Width: width, Height: height},
			BodyPx: 16, RowPx: 16, PaddingPx: 5, RulePx: 1,
		},
	}
}

func renderFlight(t *testing.T, f *flight, req *plugin.Request, w plugin.WidgetRequest, levels int) (*image.Paletted, error) {
	t.Helper()
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, levels)
	if err := f.Prepare(req); err != nil {
		return nil, err
	}
	err := f.Render(req, w, img)
	return img, err
}

func drawnPixels(img *image.Paletted) int {
	white := img.ColorIndexAt(0, 0)
	n := 0
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				n++
			}
		}
	}
	return n
}

func TestRenderOverhead(t *testing.T) {
	f := testFlight()
	req := testRequest("de")
	w := testWidget("overhead", 320, 160)
	img, err := renderFlight(t, f, req, w, 4)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 320 || img.Bounds().Dy() != 160 {
		t.Errorf("size = %v", img.Bounds())
	}
	if drawnPixels(img) == 0 {
		t.Error("empty overhead image")
	}

	one := w
	one.Args = map[string]any{"count": 1}
	imgOne, err := renderFlight(t, f, req, one, 4)
	if err != nil {
		t.Fatal(err)
	}
	if drawnPixels(imgOne) >= drawnPixels(img) {
		t.Error("count 1 drew at least as much as the default count 3")
	}

	bad := w
	bad.Args = map[string]any{"unknown": 1}
	if _, err := renderFlight(t, f, req, bad, 4); err == nil {
		t.Error("unknown argument: no error")
	}

	tiny := testWidget("overhead", 40, 20)
	if _, err := renderFlight(t, f, req, tiny, 4); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("tiny cell err = %v, want ErrTooSmall", err)
	}

	empty := testFlight()
	empty.planes = nil
	if _, err := renderFlight(t, empty, req, w, 4); err != nil {
		t.Errorf("empty overhead: %v", err)
	}
	if _, err := renderFlight(t, empty, req, tiny, 4); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("tiny empty cell err = %v, want ErrTooSmall", err)
	}
}

func TestRenderRadar(t *testing.T) {
	f := testFlight()
	req := testRequest("de")
	w := testWidget("radar", 240, 240)
	img, err := renderFlight(t, f, req, w, 4)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 240 || img.Bounds().Dy() != 240 {
		t.Errorf("size = %v", img.Bounds())
	}
	if drawnPixels(img) == 0 {
		t.Error("empty radar image")
	}

	tiny := testWidget("radar", 50, 50)
	if _, err := renderFlight(t, f, req, tiny, 4); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("tiny radar err = %v, want ErrTooSmall", err)
	}

	empty := testFlight()
	empty.planes = nil
	imgEmpty, err := renderFlight(t, empty, req, w, 4)
	if err != nil {
		t.Fatalf("empty radar: %v", err)
	}
	if drawnPixels(imgEmpty) == 0 {
		t.Error("empty radar drew no ink")
	}
	// The empty radar still shows the rings, crosshair and compass.
	const cx, cy, half = 120, 120, 115
	outer := float64(half) - radarMargin(design.NewScale(16, 230)) - 0.5
	if !hasInkNear(imgEmpty, cx, cy, 2) {
		t.Error("empty radar: cardinal lines missing at the centre")
	}
	if !hasInkNear(imgEmpty, cx, cy+int(math.Round(outer)), 2) {
		t.Error("empty radar: outer ring missing")
	}
	if !hasInkNear(imgEmpty, cx, int(math.Floor(float64(cy)-outer))-3, 4) {
		t.Error("empty radar: north label missing")
	}
	if _, err := renderFlight(t, empty, req, tiny, 4); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("tiny empty radar err = %v, want ErrTooSmall", err)
	}
}

func hasInkNear(img *image.Paletted, x, y, radius int) bool {
	bg := img.ColorIndexAt(0, 0)
	for yy := max(y-radius, img.Rect.Min.Y); yy <= min(y+radius, img.Rect.Max.Y-1); yy++ {
		for xx := max(x-radius, img.Rect.Min.X); xx <= min(x+radius, img.Rect.Max.X-1); xx++ {
			if img.ColorIndexAt(xx, yy) != bg {
				return true
			}
		}
	}
	return false
}

func TestRadarRingSubdivision(t *testing.T) {
	f := testFlight()
	w := testWidget("radar", 240, 240)
	img, err := renderFlight(t, f, testRequest("de"), w, 4)
	if err != nil {
		t.Fatal(err)
	}
	// The square is centred in the 230 x 230 inner cell: centre (120, 120).
	// South is free of test aircraft.
	const cx, cy, half = 120, 120, 115
	outer := float64(half) - radarMargin(design.NewScale(16, 230)) - 0.5
	shares := radarRingShares(f.rings)
	if len(shares) != 2 || math.Abs(shares[0]-1.0/3) > 1e-9 || math.Abs(shares[1]-2.0/3) > 1e-9 {
		t.Errorf("ring shares for 3 rings = %v", shares)
	}
	if got := radarRingShares(1); len(got) != 0 {
		t.Errorf("ring shares for 1 ring = %v, want none", got)
	}
	if got := radarRingShares(4); len(got) != 3 || got[0] != 0.25 || got[1] != 0.5 || got[2] != 0.75 {
		t.Errorf("ring shares for 4 rings = %v", got)
	}
	for _, share := range shares {
		y := cy + int(math.Round(outer*share))
		if !hasInkNear(img, cx, y, 2) {
			t.Errorf("ring at %.0f%% missing near (%d, %d)", share*100, cx, y)
		}
	}
	if !hasInkNear(img, cx, cy+int(math.Round(outer)), 2) {
		t.Error("outer ring missing")
	}
	if !hasInkNear(img, cx, cy, 2) {
		t.Error("cardinal lines missing at the centre")
	}
	if !hasInkNear(img, cx, int(math.Floor(float64(cy)-outer))-3, 4) {
		t.Error("north label missing")
	}
}

func TestRadarLineWidthsScaleWithCell(t *testing.T) {
	pen := design.NewPen(1)
	for _, tc := range []struct {
		cell        image.Rectangle
		line, outer int
	}{
		{image.Rect(0, 0, 230, 230), 1, 1},
		{image.Rect(0, 0, 440, 456), 1, 2},
		{image.Rect(0, 0, 1029, 1380), 3, 4},
	} {
		g := design.NewGraphic(tc.cell, design.Canvas{Width: 400, Height: 400})
		line, outer := radarLineWidths(g, pen)
		if line != tc.line || outer != tc.outer {
			t.Errorf("cell %v: widths = %d, %d, want %d, %d", tc.cell, line, outer, tc.line, tc.outer)
		}
	}
}

func TestIconKey(t *testing.T) {
	for _, tc := range []struct {
		typ, category, want string
	}{
		{"A320", "", "a320"},
		{" b738 ", "A3", "b737"},
		{"C172", "", "cessna"},
		{"H47", "", "a7"},
		{"", "A7", "a7"},
		{"", "B1", "b1"},
		{"UNKNOWN", "A3", "a3"},
		{"UNKNOWN", "ZZ", ""},
		{"", "", ""},
	} {
		if got := iconKey(tc.typ, tc.category); got != tc.want {
			t.Errorf("iconKey(%q, %q) = %q, want %q", tc.typ, tc.category, got, tc.want)
		}
	}
	if len(iconByType) < 500 {
		t.Errorf("iconByType has %d entries", len(iconByType))
	}
	for typ, key := range iconByType {
		if _, ok := flightIcons[key]; !ok {
			t.Errorf("type %s names missing icon %q", typ, key)
		}
	}
}

func TestFlightIconsDraw(t *testing.T) {
	for key, contours := range flightIcons {
		if len(contours) == 0 {
			t.Errorf("%s: no contours", key)
			continue
		}
		for i, c := range contours {
			if len(c) < 6 || len(c)%2 != 0 {
				t.Errorf("%s contour %d has %d values", key, i, len(c))
			}
		}
		img := render.NewCanvas(64, 64, 2)
		drawFlightIcon(img, img.Rect, 32, 32, 35, 48, contours, 0)
		if drawnPixels(img) == 0 {
			t.Errorf("%s: no ink", key)
		}
	}
}

func TestRadarPointNorthUp(t *testing.T) {
	const cx, cy, r = 100.0, 100.0, 50.0
	cases := []struct {
		bearing, share, x, y float64
	}{
		{0, 0.5, 100, 75},
		{90, 0.5, 125, 100},
		{180, 0.5, 100, 125},
		{270, 0.5, 75, 100},
		{0, 2, 100, 50},
		{90, -1, 100, 100},
	}
	for _, c := range cases {
		x, y := radarPoint(cx, cy, r, c.bearing, c.share)
		if math.Abs(x-c.x) > 1e-6 || math.Abs(y-c.y) > 1e-6 {
			t.Errorf("bearing %v share %v = (%.2f, %.2f), want (%.2f, %.2f)", c.bearing, c.share, x, y, c.x, c.y)
		}
	}
}

func TestFillAircraftFollowsTrack(t *testing.T) {
	for _, tc := range []struct {
		track   float64
		aheadX  int
		aheadY  int
		behindX int
		behindY int
	}{
		{0, 100, 94, 100, 125},
		{90, 106, 100, 75, 100},
		{180, 100, 106, 100, 75},
		{270, 94, 100, 125, 100},
	} {
		img := render.NewCanvas(200, 200, 2)
		bg := img.ColorIndexAt(0, 0)
		fillAircraft(img, img.Rect, 100, 100, tc.track, 20, 0)
		if img.ColorIndexAt(tc.aheadX, tc.aheadY) == bg {
			t.Errorf("track %v: pixel ahead is background", tc.track)
		}
		if img.ColorIndexAt(tc.behindX, tc.behindY) != bg {
			t.Errorf("track %v: pixel behind is ink", tc.track)
		}
	}
}

func TestRadarRangeText(t *testing.T) {
	for _, tc := range []struct {
		km   float64
		lang string
		want string
	}{
		{25, "de", "25 km"},
		{25.0 / 3, "de", "8,3 km"},
		{50.0 / 3, "en", "16.7 km"},
		{2.5, "en", "2.5 km"},
	} {
		if got := radarRangeText(tc.km, tc.lang); got != tc.want {
			t.Errorf("radarRangeText(%v, %q) = %q, want %q", tc.km, tc.lang, got, tc.want)
		}
	}
	if got := radarRangeValue(75, "de"); got != "75" {
		t.Errorf("radarRangeValue(75, de) = %q, want 75", got)
	}
	if got := radarRangeValue(25.0/3, "de"); got != "8,3" {
		t.Errorf("radarRangeValue(25/3, de) = %q, want 8,3", got)
	}
}

func TestRadarEdgeScale(t *testing.T) {
	b := image.Rect(5, 5, 235, 235)
	for _, side := range []string{"left", "right"} {
		img := render.NewCanvas(240, 240, 4)
		boxes := drawEdgeScale(img, b, 120, 120, 95, 75, 3, 8, "de", side, design.Muted(img))
		if len(boxes) != 7 {
			t.Fatalf("%s scale labels = %d, want 7", side, len(boxes))
		}
		for i, box := range boxes {
			if !box.In(b) {
				t.Errorf("%s label %d at %v leaves the cell", side, i, box)
			}
			if side == "left" && box.Min.X != b.Min.X {
				t.Errorf("%s label %d at %v not at the left edge", side, i, box)
			}
			if side == "right" && box.Max.X != b.Max.X {
				t.Errorf("%s label %d at %v not at the right edge", side, i, box)
			}
			for j := i + 1; j < len(boxes); j++ {
				if box.Overlaps(boxes[j]) {
					t.Errorf("%s labels %d and %d overlap", side, i, j)
				}
			}
		}
		if drawnPixels(img) == 0 {
			t.Errorf("%s scale drew no ink", side)
		}
	}
}

func TestRenderRadarScaleOptions(t *testing.T) {
	f := testFlight()
	req := testRequest("de")
	for _, mode := range []string{"inline", "left", "right"} {
		w := testWidget("radar", 240, 240)
		w.Args = map[string]any{"scale": mode}
		img, err := renderFlight(t, f, req, w, 4)
		if err != nil {
			t.Errorf("%s: %v", mode, err)
			continue
		}
		if drawnPixels(img) == 0 {
			t.Errorf("%s: empty radar image", mode)
		}
	}
	bad := testWidget("radar", 240, 240)
	bad.Args = map[string]any{"scale": "top"}
	if _, err := renderFlight(t, f, req, bad, 4); err == nil {
		t.Error("unknown scale: no error")
	}
}

func TestRadarRingLabels(t *testing.T) {
	img := render.NewCanvas(240, 240, 4)
	b := img.Rect.Inset(5)
	labels := drawRingLabels(img, b, 120, 120, 100, 25, 3, 8, "de", design.Muted(img), nil)
	if len(labels) != 3 {
		t.Fatalf("ring labels = %d, want 3", len(labels))
	}
	for i, box := range labels {
		if !box.In(b) {
			t.Errorf("ring label %d at %v leaves the cell %v", i, box, b)
		}
		for j := i + 1; j < len(labels); j++ {
			if box.Overlaps(labels[j]) {
				t.Errorf("ring labels %d and %d overlap: %v, %v", i, j, box, labels[j])
			}
		}
	}
	if drawnPixels(img) == 0 {
		t.Error("ring labels drew no ink")
	}
}

func TestAircraftLabelLeaderAndDistance(t *testing.T) {
	img := render.NewCanvas(240, 240, 4)
	b := img.Rect.Inset(5)
	size := 8.0
	plane := radarPlane{
		a: aircraft{Callsign: "DLH123"}, px: 120, py: 120, length: 20,
		bold: true, ink: color.Black, index: inkIndex(img, color.Black),
	}
	labels := placeAircraftLabels(b, 120, 120, 100, []radarPlane{plane}, size, nil)
	if len(labels) != 1 {
		t.Fatalf("labels = %d, want 1", len(labels))
	}
	l := labels[0]
	if l.from == l.to {
		t.Error("leader line has zero length")
	}
	if got := math.Hypot(l.from.x-plane.px, l.from.y-plane.py); math.Abs(got-plane.length*0.55) > 0.1 {
		t.Errorf("leader starts %.2f px from the aircraft, want %.2f", got, plane.length*0.55)
	}
	// The far slot is preferred: the label box keeps the far gap from the icon.
	dx := max(float64(l.box.Min.X)-plane.px, plane.px-float64(l.box.Max.X), 0)
	dy := max(float64(l.box.Min.Y)-plane.py, plane.py-float64(l.box.Max.Y), 0)
	if gap := math.Hypot(dx, dy) - plane.length*0.55; gap < 2.5*size-1.5 {
		t.Errorf("label gap = %.2f px, want the far slot at least %.2f", gap, 2.5*size)
	}
}

func TestAircraftLabelsSkipOverlaps(t *testing.T) {
	b := image.Rect(5, 5, 235, 235)
	size := 8.0
	planes := make([]radarPlane, 40)
	for i := range planes {
		planes[i] = radarPlane{
			a: aircraft{Callsign: fmt.Sprintf("PLANE%d", i)}, px: 120, py: 120, length: 20,
			bold: i == 0, ink: color.Black, index: 0,
		}
	}
	labels := placeAircraftLabels(b, 120, 120, 100, planes, size, nil)
	if len(labels) == 0 {
		t.Fatal("no labels placed")
	}
	if len(labels) >= len(planes) {
		t.Fatalf("labels = %d, want overlaps skipped", len(labels))
	}
	for i, l := range labels {
		if !l.box.In(b) {
			t.Errorf("label %d at %v leaves the cell", i, l.box)
		}
		for j := i + 1; j < len(labels); j++ {
			if l.box.Overlaps(labels[j].box) {
				t.Errorf("labels %d and %d overlap: %v, %v", i, j, l.box, labels[j].box)
			}
			if segmentsIntersect(l.from, l.to, labels[j].from, labels[j].to) {
				t.Errorf("leader lines %d and %d cross", i, j)
			}
			if segmentIntersectsRect(l.from, l.to, labels[j].box) {
				t.Errorf("leader line %d crosses label %d", i, j)
			}
		}
	}
}

func TestAircraftLabelsStayInSector(t *testing.T) {
	b := image.Rect(5, 5, 235, 235)
	cx, cy := 120.0, 120.0
	size := 8.0
	for _, tc := range []struct {
		name       string
		px, py     float64
		minX, minY bool // sector floor from the centre on each axis
	}{
		{"NE", 150, 90, true, false},
		{"NW", 90, 90, false, false},
		{"SE", 150, 150, true, true},
		{"SW", 90, 150, false, true},
	} {
		plane := radarPlane{
			a: aircraft{Callsign: "DLH123"}, px: tc.px, py: tc.py, length: 20,
			bold: true, ink: color.Black, index: 0,
		}
		labels := placeAircraftLabels(b, cx, cy, 100, []radarPlane{plane}, size, nil)
		if len(labels) != 1 {
			t.Fatalf("%s: labels = %d, want 1", tc.name, len(labels))
		}
		box := labels[0].box
		east := box.Min.X >= int(cx)+1
		west := box.Max.X <= int(cx)-1
		south := box.Min.Y >= int(cy)+1
		north := box.Max.Y <= int(cy)-1
		if tc.minX {
			if !east {
				t.Errorf("%s label %v not east of the centre", tc.name, box)
			}
		} else if !west {
			t.Errorf("%s label %v not west of the centre", tc.name, box)
		}
		if tc.minY {
			if !south {
				t.Errorf("%s label %v not south of the centre", tc.name, box)
			}
		} else if !north {
			t.Errorf("%s label %v not north of the centre", tc.name, box)
		}
	}
}

func TestDescribeAndMaxAge(t *testing.T) {
	f := testFlight()
	d := f.Describe()
	if d.Version != version() || len(d.Widgets) != 2 || len(d.Values) != 4 {
		t.Fatalf("description = %+v", d)
	}
	found := map[string]bool{}
	for _, w := range d.Widgets {
		found[w.Widget] = true
		if w.MinWidth <= 0 || w.MinHeight <= 0 {
			t.Errorf("%s minimum = %dx%d", w.Widget, w.MinWidth, w.MinHeight)
		}
		if w.Widget == "radar" {
			arg, ok := w.Args["scale"]
			if !ok || arg.Type != "string" || arg.Default != "inline" ||
				!arg.Allows("inline") || !arg.Allows("left") || !arg.Allows("right") {
				t.Errorf("radar scale arg = %+v", arg)
			}
		}
	}
	if !found["overhead"] || !found["radar"] {
		t.Errorf("widgets = %+v", found)
	}
	if f.MaxAge(testRequest("de")) != f.refresh {
		t.Errorf("MaxAge = %v", f.MaxAge(testRequest("de")))
	}
	w := testWidget("nope", 100, 100)
	if err := f.Render(testRequest("de"), w, render.NewCanvas(100, 100, 4)); !errors.Is(err, plugin.ErrUnknownWidget) {
		t.Errorf("unknown widget err = %v", err)
	}
}
