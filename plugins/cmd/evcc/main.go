// Command evcc is a Paperboy plugin (ADR 0049) for evcc (https://evcc.io). It
// polls the evcc REST API (/api/state and /api/history/energy) in the
// background and draws:
//
//   - "site": PV, home, grid and home battery as tiles,
//   - "flow": an energy flow diagram, boxes for PV, grid, home and battery
//     joined to the hub by arrows, with the chargers as text below the home;
//     "balance": the same energies as a T-account with fixed rows and totals,
//     for now or a period,
//   - "loadpoint": one charging point with vehicle, mode, state of charge,
//     charge power and session energy,
//   - "forecast": the solar forecast and the grid price of the coming hours,
//   - "history": the energy of today, yesterday, this and last week, this and
//     last month and this year for PV, the battery, the grid, the home or one
//     charging point,
//   - "chart": one of those series as bars over a day, week, month or year,
//   - "values": the values of /api/state, such as meter readings, prices and
//     evcc's charging statistics, and the energy of today.
//
// All widgets are for image displays; the values below give a text page the
// same numbers.
//
//	plugins:
//	  evcc:
//	    command: [evcc]
//	    config: { url: "http://evcc:7070" }
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

func main() {
	plugin.Serve(&evcc{client: &http.Client{Timeout: 15 * time.Second}})
}

var configKeys = map[string]plugin.Arg{
	"url":             {Order: 1, Type: "string", Required: true, Description: "evcc base URL, e.g. http://evcc:7070"},
	"refresh":         {Order: 2, Type: "duration", Default: "30s", Description: "how often /api/state is read"},
	"history_refresh": {Order: 3, Type: "duration", Default: "15m", Description: "how often the energy history (/api/history/energy) is read"},
	"stale_after":     {Order: 4, Type: "duration", Description: "maximum age of loaded state or history data after a failed refresh before it answers an error; default 3 x refresh"},
}

// minEvccVersion is the oldest evcc that publishes the state layout the
// plugin reads. evcc 0.322.0 moved the solar timeseries into forecast.solar
// and the daily energies into forecast.solarDetails.days.
const minEvccVersion = "0.322.0"

// state is the part of /api/state the widgets use. Newer evcc versions answer
// with the object directly, older ones wrap it in "result".
type state struct {
	Version         string                `json:"version"`
	SiteTitle       string                `json:"siteTitle"`
	PVPower         float64               `json:"pvPower"`
	PVEnergy        float64               `json:"pvEnergy"`
	HomePower       float64               `json:"homePower"`
	Grid            *gridMeter            `json:"grid"`
	GridPowerLegacy *float64              `json:"gridPower"`
	Battery         *battery              `json:"battery"`
	TariffGrid      *float64              `json:"tariffGrid"`
	TariffFeedIn    *float64              `json:"tariffFeedIn"`
	Currency        string                `json:"currency"`
	Loadpoints      []loadpoint           `json:"loadpoints"`
	Forecast        *forecast             `json:"forecast"`
	Statistics      map[string]statistics `json:"statistics"`
}

// statistics is evcc's summary of the charging sessions of a period: "30d",
// "365d", "thisYear" and "total".
type statistics struct {
	AvgPrice        float64 `json:"avgPrice"` // per kWh
	ChargedKWh      float64 `json:"chargedKWh"`
	SolarPercentage float64 `json:"solarPercentage"`
}

type gridMeter struct {
	Power        float64 `json:"power"`
	Energy       float64 `json:"energy"`       // kWh imported since the installation
	ReturnEnergy float64 `json:"returnEnergy"` // kWh exported
}

type battery struct {
	Power        float64 `json:"power"`
	SoC          float64 `json:"soc"`
	Capacity     float64 `json:"capacity"`
	Energy       float64 `json:"energy"`       // kWh charged since the installation
	ReturnEnergy float64 `json:"returnEnergy"` // kWh discharged
}

type loadpoint struct {
	Title                   string  `json:"title"`
	Mode                    string  `json:"mode"`
	VehicleTitle            string  `json:"vehicleTitle"`
	VehicleSoC              float64 `json:"vehicleSoc"`
	VehicleRange            float64 `json:"vehicleRange"`
	EffectiveLimitSoC       float64 `json:"effectiveLimitSoc"`
	ChargePower             float64 `json:"chargePower"`
	SessionEnergy           float64 `json:"sessionEnergy"`
	SessionSolarPercentage  float64 `json:"sessionSolarPercentage"`
	Charging                bool    `json:"charging"`
	Connected               bool    `json:"connected"`
	ChargeRemainingDuration float64 `json:"chargeRemainingDuration"` // seconds since evcc 0.127.0
	PhasesActive            int     `json:"phasesActive"`
}

// seconds converts evcc's duration fields. They are seconds since evcc 0.127.0
// and were nanoseconds before, so a value of 12159 is about 3 h 23 min.
func seconds(v float64) time.Duration { return time.Duration(v * float64(time.Second)) }

type forecast struct {
	Grid         [][3]float64  `json:"grid"`         // [from, to, price] in unix seconds
	Solar        [][2]float64  `json:"solar"`        // [time, watts] since evcc 0.322.0
	SolarDetails *solarDetails `json:"solarDetails"` // daily values since evcc 0.322.0
}

// solarDetails carries the daily solar energy. Scaled by evcc before it is
// published, so the plugin does not apply the scale to the values.
type solarDetails struct {
	Days []solarDay `json:"days"` // today is the first entry
}

type solarDay struct {
	Energy float64 `json:"energy"` // Wh
}

// day returns the energy of the forecast day at index i, 0 being today.
func (f *forecast) day(i int) (float64, bool) {
	if f == nil || f.SolarDetails == nil || i < 0 || i >= len(f.SolarDetails.Days) {
		return 0, false
	}
	return f.SolarDetails.Days[i].Energy, true
}

// gridPower returns the grid power; positive is import.
func (s *state) gridPower() float64 {
	if s.Grid != nil {
		return s.Grid.Power
	}
	if s.GridPowerLegacy != nil {
		return *s.GridPowerLegacy
	}
	return 0
}

type evcc struct {
	plugin.Demand
	histDemand plugin.Demand

	client  *http.Client
	base    string
	refresh time.Duration

	historyRefresh time.Duration
	staleAfter     time.Duration

	mu      sync.Mutex
	data    *state
	at      time.Time
	loadErr error
	ready   chan struct{}

	hist      map[string][]energyPoint
	hours     map[string][]energyPoint
	histErr   error
	histAt    time.Time
	histReady chan struct{}

	cur  *state
	req  *plugin.Request
	lang string
}

func (e *evcc) Describe() plugin.Description {
	image := []string{plugin.KindImage}
	return plugin.Description{
		Title:   "evcc",
		Version: version(),
		Config:  configKeys,
		Values:  valueSpecs(),
		Widgets: []plugin.WidgetInfo{
			{Widget: "site", Title: "Energy flow", Kinds: image,
				Args: map[string]plugin.Arg{
					"columns": {Type: "int", Default: 2, Description: "tiles per row: 2 or 4", Enum: []any{2, 4}},
				}},
			{Widget: "flow", Title: "Energy flow diagram", Kinds: image,
				Args: map[string]plugin.Arg{
					"period": {Type: "string", Default: "now", Description: "now, today, yesterday, week, last_week, month, last_month, year or last_year", Enum: periods},
				}},
			{Widget: "balance", Title: "Energy balance", Kinds: image,
				Args: map[string]plugin.Arg{
					"period": {Type: "string", Default: "now", Description: "now, today, yesterday, week, last_week, month, last_month, year or last_year", Enum: periods},
				}},
			{Widget: "loadpoint", Title: "Charging point", Kinds: image,
				Args: map[string]plugin.Arg{
					"index": {Type: "int", Default: 0, Description: "loadpoint, counted from 0"},
				}},
			{Widget: "history", Title: "Energy history", Kinds: image,
				Args: map[string]plugin.Arg{
					"source": {Type: "string", Default: "pv", Description: "pv, battery, loadpoint, grid or home", Enum: []any{"pv", "battery", "loadpoint", "grid", "home"}},
					"metric": {Type: "string", Default: "energy", Description: "energy, or return for battery discharge and grid export", Enum: []any{"energy", "return"}},
					"index":  {Type: "int", Default: 0, Description: "loadpoint, counted from 0 (source loadpoint)"},
				}},
			{Widget: "values", Title: "Values", Kinds: image,
				Args: map[string]plugin.Arg{
					"title":   {Type: "string", Description: "heading, empty for none"},
					"values":  {Type: "list", Default: []any{"pv", "home", "grid", "battery"}, Description: "the values to show", Enum: valueEnum(), EnumLabels: valueLabels(e.lang)},
					"columns": {Type: "int", Default: 1, Description: "kept for older pages; the cell decides the layout", Enum: []any{1, 2, 3, 4}},
				}},
			{Widget: "chart", Title: "Energy chart", Kinds: []string{plugin.KindImage},
				Args: map[string]plugin.Arg{
					"source": {Type: "string", Default: "pv", Description: "pv, battery, loadpoint, grid or home", Enum: []any{"pv", "battery", "loadpoint", "grid", "home"}},
					"metric": {Type: "string", Default: "energy", Description: "energy, or return for battery discharge and grid export", Enum: []any{"energy", "return"}},
					"index":  {Type: "int", Default: 0, Description: "loadpoint, counted from 0 (source loadpoint)"},
					"period": {Type: "string", Default: "year", Description: "today, yesterday, week, last_week, month, last_month, year or last_year", Enum: []any{"today", "yesterday", "week", "last_week", "month", "last_month", "year", "last_year"}},
				}},
			{Widget: "forecast", Title: "Solar forecast and grid price", Kinds: []string{plugin.KindImage},
				Args: map[string]plugin.Arg{
					"hours": {Type: "int", Default: 24, Description: "hours ahead, 6 to 48"},
				}},
		},
	}
}

func (e *evcc) Configure(cfg plugin.Values, req *plugin.Request) error {
	if req.Version != 0 && req.Version < 9 {
		return fmt.Errorf("evcc needs Paperboy protocol 9 or newer; this Paperboy reports %d", req.Version)
	}
	if errs := validateEvccConfig(cfg); len(errs) > 0 {
		return errs
	}
	u, _ := url.Parse(strings.TrimRight(cfg.String("url", ""), "/"))
	refresh, _ := cfg.Duration("refresh", 30*time.Second)
	historyRefresh, _ := cfg.Duration("history_refresh", 15*time.Minute)
	staleAfter, _ := cfg.Duration("stale_after", 3*refresh)
	// Describe has no language of its own; the configure request is where the
	// plugin learns it, so the arg labels match the widgets.
	e.lang = req.Lang()
	e.base, e.refresh, e.historyRefresh, e.staleAfter = u.String(), refresh, historyRefresh, staleAfter
	return nil
}

// Start polls evcc and reports a change when a displayed value moved. The
// energy history has its own loop: a year of day buckets must not delay the
// state poll.
// Event forwards a schedule to both loops: the state poll and the history.
func (e *evcc) Event(ev plugin.Event) {
	e.Demand.Event(ev)
	e.histDemand.Event(ev)
}

func (e *evcc) Start(ctx context.Context, notify func(widgets ...string)) {
	e.ready = make(chan struct{})
	e.histReady = make(chan struct{})
	go e.watchHistory(ctx, notify)
	go func() {
		first := true
		var last string
		var next time.Time
		for {
			if !next.IsZero() {
				if !e.Wait(ctx, 0) {
					return
				}
				if wait := time.Until(next); wait > 0 {
					select {
					case <-ctx.Done():
						return
					case <-time.After(wait):
					}
					continue
				}
			}
			s, err := e.fetch(ctx)
			e.mu.Lock()
			if err != nil {
				if e.loadErr == nil || err.Error() != e.loadErr.Error() {
					fmt.Fprintln(os.Stderr, "evcc:", err)
				}
				e.loadErr = err
			} else {
				e.data, e.at, e.loadErr = s, time.Now(), nil
			}
			e.mu.Unlock()
			if err == nil {
				sum := fingerprint(s)
				if !first && sum != last {
					notify()
				}
				last = sum
			}
			if first {
				close(e.ready)
				first = false
			}
			next = time.Now().Add(e.refresh)
		}
	}()
}

// fingerprint covers the values the widgets show, rounded so that noise does
// not redraw the panels.
func fingerprint(s *state) string {
	r := func(w float64) int { return int(w / 50) } // 50 W steps
	var b strings.Builder
	fmt.Fprintf(&b, "%d %d %d", r(s.PVPower), r(s.HomePower), r(s.gridPower()))
	if s.Battery != nil {
		fmt.Fprintf(&b, " %d %d", r(s.Battery.Power), int(s.Battery.SoC))
	}
	for _, lp := range s.Loadpoints {
		fmt.Fprintf(&b, " %s %s %d %d %t %t %d", lp.Mode, lp.VehicleTitle, int(lp.VehicleSoC), r(lp.ChargePower),
			lp.Charging, lp.Connected, int(lp.SessionEnergy/100))
	}
	if s.TariffGrid != nil {
		fmt.Fprintf(&b, " %.3f", *s.TariffGrid)
	}
	return b.String()
}

func (e *evcc) fetch(ctx context.Context) (*state, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.base+"/api/state", nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s/api/state", resp.StatusCode, e.base)
	}
	return parseState(body)
}

func parseState(body []byte) (*state, error) {
	var wrapped struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(body, &wrapped); err == nil && len(wrapped.Result) > 0 && wrapped.Result[0] == '{' {
		body = wrapped.Result
	}
	var head struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &head); err != nil {
		return nil, fmt.Errorf("invalid /api/state: %w", err)
	}
	if err := checkEvccVersion(head.Version); err != nil {
		return nil, err
	}
	var s state
	if err := json.Unmarshal(body, &s); err != nil {
		return nil, fmt.Errorf("invalid /api/state: %w", err)
	}
	return &s, nil
}

// checkEvccVersion tells the user when the running evcc is older than the
// state layout this plugin reads.
func checkEvccVersion(v string) error {
	if v == "" {
		return fmt.Errorf("evcc did not report its version; evcc %s or newer is required", minEvccVersion)
	}
	got, ok := parseEvccVersion(v)
	if !ok {
		return fmt.Errorf("cannot parse evcc version %q; evcc %s or newer is required", v, minEvccVersion)
	}
	want, _ := parseEvccVersion(minEvccVersion)
	for i := range got {
		if got[i] < want[i] {
			return fmt.Errorf("evcc %s is older than %s; update evcc to %s or newer", v, minEvccVersion, minEvccVersion)
		}
		if got[i] > want[i] {
			return nil
		}
	}
	return nil
}

// parseEvccVersion splits "0.322.0", "v0.322.0" or "0.322.0-rc1" into major,
// minor and patch; a missing patch counts as zero.
func parseEvccVersion(s string) ([3]int, bool) {
	var v [3]int
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

func (e *evcc) Prepare(req *plugin.Request) error {
	select {
	case <-e.ready:
	case <-time.After(10 * time.Second):
		return errors.New("evcc state is still loading")
	}
	// The history may be missing (an evcc without the energy database); its
	// widgets then show the reason and the others keep working.
	select {
	case <-e.histReady:
	case <-time.After(10 * time.Second):
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.data == nil {
		return e.loadErr
	}
	if e.loadErr != nil && e.staleAfter > 0 && !e.at.IsZero() {
		if age := time.Since(e.at); age > e.staleAfter {
			return fmt.Errorf("evcc data is stale: last update %s ago: %w", age.Round(time.Second), e.loadErr)
		}
	}
	e.cur, e.req, e.lang = e.data, req, req.Lang()
	return nil
}

// MaxAge: values move all the time; changes are also reported as events.
func (e *evcc) MaxAge(*plugin.Request) time.Duration { return 2 * time.Minute }

func (e *evcc) loadpoint(w plugin.WidgetRequest) (*loadpoint, error) {
	i := w.Arg().Int("index", 0)
	if i < 0 || i >= len(e.cur.Loadpoints) {
		return nil, fmt.Errorf("loadpoint %d: evcc has %d", i, len(e.cur.Loadpoints))
	}
	return &e.cur.Loadpoints[i], nil
}
