package main

import (
	"context"
	"errors"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

const stateJSON = `{"version":"0.322.0","siteTitle":"Home","pvPower":4200,"homePower":800,"pvEnergy":26009.5,
"grid":{"power":-2100,"energy":9697.5,"returnEnergy":11141.6},
"battery":{"power":-1300,"soc":81,"capacity":9.6,"energy":6013.7,"returnEnergy":6362.4},
"tariffGrid":0.27,"currency":"EUR",
"statistics":{"thisYear":{"avgPrice":0.1639,"chargedKWh":145.3,"solarPercentage":55.1},
"total":{"avgPrice":0.1705,"chargedKWh":1234.5,"solarPercentage":54.8}},
"loadpoints":[{"title":"Garage","mode":"pv","vehicleTitle":"Octavia","vehicleSoc":64,"vehicleRange":180,
"effectiveLimitSoc":80,"chargePower":3700,"sessionEnergy":5400,"sessionSolarPercentage":90,"charging":true,
"connected":true,"phasesActive":1,"chargeRemainingDuration":2400}],
"forecast":{"grid":[[1794002400,1794006000,0.25],[1794006000,1794009600,0.31]],
"solar":[[1794002400,1000],[1794006000,3000],[1794009600,0]],
"solarDetails":{"scale":1,"days":[{"ts":1794002400,"energy":12000,"complete":true},{"ts":1794088800,"energy":8600,"complete":true}]}}}`

// After the first success, failures keep the old data only within stale_after.
func TestPrepareReportsStaleData(t *testing.T) {
	e, req := newTestPlugin(t)
	e.mu.Lock()
	e.at = time.Now().Add(-e.staleAfter - time.Second)
	e.loadErr = errors.New("evcc unreachable")
	e.mu.Unlock()
	if err := e.Prepare(req); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("err = %v, want a stale-data error", err)
	}
	e.mu.Lock()
	e.at = time.Now().Add(-e.staleAfter / 2)
	e.mu.Unlock()
	if err := e.Prepare(req); err != nil {
		t.Fatalf("data within stale_after: %v", err)
	}
	// Data that is old only because no display needed the plugin stays usable.
	e.mu.Lock()
	e.at = time.Now().Add(-e.staleAfter - time.Second)
	e.loadErr = nil
	e.mu.Unlock()
	if err := e.Prepare(req); err != nil {
		t.Fatalf("idle data: %v", err)
	}
}

func TestParseState(t *testing.T) {
	for _, body := range []string{stateJSON, `{"result":` + stateJSON + `}`} {
		s, err := parseState([]byte(body))
		if err != nil || s.gridPower() != -2100 || len(s.Loadpoints) != 1 || s.Battery.SoC != 81 {
			t.Fatalf("%+v %v", s, err)
		}
		if len(s.Forecast.Solar) != 3 || s.Forecast.Solar[1][1] != 3000 {
			t.Errorf("solar forecast: %+v", s.Forecast.Solar)
		}
		if today, ok := s.Forecast.day(0); !ok || today != 12000 {
			t.Errorf("today = %v, %t", today, ok)
		}
		if tomorrow, ok := s.Forecast.day(1); !ok || tomorrow != 8600 {
			t.Errorf("tomorrow = %v, %t", tomorrow, ok)
		}
		if _, ok := s.Forecast.day(2); ok {
			t.Error("missing forecast day reported a value")
		}
	}
	legacy, err := parseState([]byte(`{"version":"0.322.0","gridPower": 300}`))
	if err != nil || legacy.gridPower() != 300 {
		t.Fatalf("legacy grid power: %+v %v", legacy, err)
	}
}

func TestParseStateReportsOldEvcc(t *testing.T) {
	body := strings.Replace(stateJSON, `"0.322.0"`, `"0.321.9"`, 1)
	_, err := parseState([]byte(body))
	if err == nil || !strings.Contains(err.Error(), "evcc 0.321.9 is older than 0.322.0") || !strings.Contains(err.Error(), "update evcc") {
		t.Errorf("old evcc error = %v", err)
	}
	if _, err := parseState([]byte(`{"siteTitle":"Home"}`)); err == nil || !strings.Contains(err.Error(), "did not report its version") {
		t.Errorf("missing version error = %v", err)
	}
}

func TestCheckEvccVersion(t *testing.T) {
	for _, ok := range []string{"0.322.0", "v0.322.0", "0.322.1", "0.323", "0.322.0-rc1", "1.0.0"} {
		if err := checkEvccVersion(ok); err != nil {
			t.Errorf("%s rejected: %v", ok, err)
		}
	}
	for _, old := range []string{"0.127.0", "0.321.9", "0.322.0.1", "nonsense"} {
		if err := checkEvccVersion(old); err == nil {
			t.Errorf("%s accepted", old)
		}
	}
}

func newTestPlugin(t *testing.T) (*evcc, *plugin.Request) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/state":
			w.Write([]byte(stateJSON))
		case "/api/history/energy":
			writeHistoryFixture(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e := &evcc{client: srv.Client()}
	req := &plugin.Request{Language: "de", Timezone: "UTC", Now: time.Unix(1794002400, 0), Page: plugin.PageInfo{Height: 480}}
	if err := e.Configure(plugin.Values{"url": srv.URL}, req); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	e.Start(ctx, func(...string) {})
	if err := e.Prepare(req); err != nil {
		t.Fatal(err)
	}
	return e, req
}

func TestWidgets(t *testing.T) {
	e, req := newTestPlugin(t)
	for _, levels := range []int{4, 16} {
		for _, name := range []string{"site", "loadpoint", "forecast", "values"} {
			img := render.NewCanvas(400, 200, levels)
			w := plugin.WidgetRequest{Widget: name, Layout: plugin.Layout{
				Cell: plugin.CellSize{Width: 400, Height: 200}, PaddingPx: 8, RulePx: 1, BodyPx: 28.8}}
			if err := e.Render(req, w, img); err != nil {
				t.Fatalf("%s with %d levels: %v", name, levels, err)
			}
			if !hasInk(img) {
				t.Errorf("%s with %d levels: empty widget", name, levels)
			}
		}
	}
	if err := e.Render(req, plugin.WidgetRequest{Widget: "loadpoint",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 10, Height: 10}},
		Args:   map[string]any{"index": 3.0}},
		render.NewCanvas(10, 10, 2)); err == nil {
		t.Error("unknown loadpoint accepted")
	}
	values, err := e.Values(&plugin.Request{Values: []string{"loadpoint", "loadpoint-soc", "loadpoint-power",
		"session-energy", "session-solar", "loadpoint-mode", "grid", "pv", "battery", "battery-power", "remaining"}})
	if err != nil {
		t.Fatal(err)
	}
	if v := values["loadpoint"]; v.Text == nil || *v.Text != "Octavia" {
		t.Errorf("loadpoint = %+v", v)
	}
	for key, want := range map[string]float64{"loadpoint-soc": 64, "loadpoint-power": 3700,
		"session-energy": 5400, "session-solar": 90, "grid": -2100, "pv": 4200, "battery": 81, "battery-power": -1300} {
		if v := values[key]; v.Number == nil || *v.Number != want {
			t.Errorf("%s = %+v, want %v", key, v, want)
		}
	}
	if v := values["loadpoint-mode"]; v.Text == nil || *v.Text != "PV" {
		t.Errorf("loadpoint-mode = %+v", v)
	}
	if v := values["remaining"]; v.Duration == nil || *v.Duration != 2400 {
		t.Errorf("remaining = %+v", v)
	}
}

// inkBands returns the vertical runs of ink in r, so a test can tell a label
// above a value from a single centered value.
func inkBands(img *image.Paletted, r image.Rectangle) [][2]int {
	var bands [][2]int
	top := -1
	white := uint8(len(img.Palette) - 1)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := false
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				row = true
				break
			}
		}
		if row && top < 0 {
			top = y
		}
		if !row && top >= 0 {
			bands = append(bands, [2]int{top, y})
			top = -1
		}
	}
	if top >= 0 {
		bands = append(bands, [2]int{top, r.Max.Y})
	}
	return bands
}

// The Sticky Übersicht gives each site tile 190 x 75 px. The reduced internal
// gap keeps a Tiny label above a larger value in every tile.
func TestSiteStickyOverviewKeepsLabels(t *testing.T) {
	e, req := newTestPlugin(t)
	img := render.NewCanvas(400, 171, 4)
	w := plugin.WidgetRequest{Widget: "site",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 171}, PaddingPx: 15, RulePx: 2, BodyPx: 16 * 3.28},
		Args:   map[string]any{"columns": 2}}
	if err := e.Render(req, w, img); err != nil {
		t.Fatal(err)
	}
	const cw, ch, gap = 200, 85, 5
	for i := 0; i < 4; i++ {
		cell := image.Rect(i%2*cw, i/2*ch, (i%2+1)*cw, (i/2+1)*ch).Inset(gap)
		bands := inkBands(img, cell)
		if len(bands) < 2 {
			t.Fatalf("tile %d: %d ink bands, want a label and a value", i, len(bands))
		}
		label := bands[0][1] - bands[0][0]
		value := bands[1][1] - bands[1][0]
		if label >= value {
			t.Errorf("tile %d: label band %d px, value band %d px; want a smaller label", i, label, value)
		}
	}
}

func TestConfigure(t *testing.T) {
	e := &evcc{}
	for _, bad := range []plugin.Values{{}, {"url": "evcc:7070"}, {"url": "http://evcc", "refresh": "1s"}, {"url": "http://evcc", "token": "x"}} {
		if err := e.Configure(bad, &plugin.Request{}); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func hasInk(img *image.Paletted) bool {
	for _, p := range img.Pix {
		if p != uint8(len(img.Palette)-1) {
			return true
		}
	}
	return false
}

// A cell without room is reported, so Paperboy draws its notice.
func TestTooSmallCell(t *testing.T) {
	e, req := newTestPlugin(t)
	for _, name := range []string{"site", "flow", "balance", "loadpoint", "forecast", "history", "chart", "values"} {
		img := render.NewCanvas(10, 10, 2)
		w := plugin.WidgetRequest{Widget: name, Layout: plugin.Layout{
			Cell: plugin.CellSize{Width: 10, Height: 10}, PaddingPx: 8, RulePx: 1, BodyPx: 28.8}}
		err := e.Render(req, w, img)
		if !errors.Is(err, plugin.ErrTooSmall) {
			t.Errorf("%s in a 10x10 cell: error = %v, want ErrTooSmall", name, err)
		}
	}
}
