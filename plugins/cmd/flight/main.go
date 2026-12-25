// Command flight is a Paperboy plugin (ADR 0049) that shows live aircraft
// around a location from the adsb.fi open data API. It fetches aircraft within
// a radius, draws the nearest ones as a list and as a radar, and answers text
// pages with the count, nearest aircraft, altitude and distance.
//
//	plugins:
//	  flight:
//	    config: {lat: 52.52, lon: 13.40, radius: 25}
//
// The API needs no key. Its terms allow personal, non-commercial use and ask
// for a citation with a link to https://adsb.fi. Paperboy names the source on
// the About page and in docs/plugins/flight.md (ADR 0263).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

const (
	// defaultBase is the public adsb.fi open data endpoint; base points tests
	// and mirrors at another address.
	defaultBase = "https://opendata.adsb.fi/api"
	// requestTimeout bounds the HTTP call.
	requestTimeout = 20 * time.Second
	// defaultRefresh is the normal poll interval.
	defaultRefresh = 10 * time.Minute
	// minRefresh keeps the plugin well below the API limit of one request per
	// second and avoids pointless traffic for a display that rarely updates.
	minRefresh = 2 * time.Minute
	// defaultRadius is the search radius in km.
	defaultRadius = 25.0
	// maxRadiusKM is the API limit of 250 nautical miles.
	maxRadiusKM = 250 * 1.852
	// kmPerNM is the length of one nautical mile in km.
	kmPerNM = 1.852
	// maxBody bounds one API answer.
	maxBody = 4 << 20
	// maxOverhead is the largest aircraft list a widget draws.
	maxOverhead = 5
	// defaultOverhead is the default len of the overhead list.
	defaultOverhead = 3
	// defaultRings is the default number of radar rings including the outer
	// ring.
	defaultRings = 3
	// maxRings bounds the radar rings.
	maxRings = 10
	// earthRadiusKM is the mean Earth radius for great-circle distances.
	earthRadiusKM = 6371.0088
)

func main() {
	plugin.Serve(&flight{})
}

var configKeys = map[string]plugin.Arg{
	"lat":         {Type: "float", Required: true, Description: "latitude of the centre, e.g. 52.52"},
	"lon":         {Type: "float", Required: true, Description: "longitude of the centre, e.g. 13.40"},
	"radius":      {Type: "float", Default: defaultRadius, Description: "search radius in km, at most 463"},
	"rings":       {Type: "int", Default: defaultRings, Description: "number of radar rings including the outer ring, 1 to 10"},
	"locations":   {Type: "list", Description: "places to mark on the radar, as {label, lat, lon} entries"},
	"refresh":     {Type: "duration", Default: "10m", Description: "how often aircraft are fetched, at least 2m"},
	"base":        {Type: "string", Default: defaultBase, Description: "adsb.fi API base URL"},
	"stale_after": {Type: "duration", Description: "maximum age of loaded data after a failed refresh before it turns stale; default 3 x refresh"},
}

var overheadArgs = map[string]plugin.Arg{
	"count": {
		Type:        "int",
		Default:     defaultOverhead,
		Description: "number of aircraft to show, 1 to 5",
	},
}

var radarArgs = map[string]plugin.Arg{
	"scale": {
		Type:        "string",
		Default:     "inline",
		Enum:        []any{"inline", "left", "right"},
		Description: "range scale: inline ring labels, or a vertical scale on the left or right edge",
	},
}

// flight is the plugin.
type flight struct {
	plugin.Demand

	lat        float64
	lon        float64
	radius     float64
	rings      int
	locations  []place
	refresh    time.Duration
	staleAfter time.Duration
	base       string
	client     *http.Client
	clock      func() time.Time
	lastLogged string
	mu         sync.Mutex
	planes     []aircraft
	fetched    time.Time
	loaded     bool
	loadErr    error
	ready      chan struct{}
	cur        []aircraft
}

var (
	_ plugin.Handler  = (*flight)(nil)
	_ plugin.Valuer   = (*flight)(nil)
	_ plugin.Preparer = (*flight)(nil)
	_ plugin.Starter  = (*flight)(nil)
	_ plugin.Ager     = (*flight)(nil)
)

// stderr receives the log lines; tests replace it to inspect them.
var stderr io.Writer = os.Stderr

// place is one configured location on the radar.
type place struct {
	Label      string
	Lat, Lon   float64
	DistKm     float64
	BearingDeg float64
}

// aircraft is one aircraft in the configured radius with values prepared for
// drawing and for the values of text pages.
type aircraft struct {
	Hex          string
	Callsign     string
	Registration string
	Type         string
	Category     string
	Desc         string
	Lat          float64
	Lon          float64
	AltM         float64
	HasAltitude  bool
	SpeedKmh     float64
	HasSpeed     bool
	TrackDeg     float64
	HasTrack     bool
	VerticalMps  float64
	HasVertical  bool
	DistKm       float64
	BearingDeg   float64
}

// label is what the widgets show first: the callsign, else the registration,
// else the transponder address.
func (a aircraft) label() string {
	if a.Callsign != "" {
		return a.Callsign
	}
	if a.Registration != "" {
		return a.Registration
	}
	if a.Hex != "" {
		return strings.ToUpper(a.Hex)
	}
	return "?"
}

// typeLabel names the aircraft type when the API reports it.
func (a aircraft) typeLabel() string {
	if a.Type != "" {
		return a.Type
	}
	return a.Desc
}

// rawAltitude accepts a number of feet, null or the string "ground". The
// feeds report on-ground aircraft with alt_baro: "ground".
type rawAltitude struct {
	Feet   float64
	Set    bool
	Ground bool
}

func (a *rawAltitude) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	switch raw {
	case "", "null":
		*a = rawAltitude{}
		return nil
	case `"ground"`:
		*a = rawAltitude{Ground: true}
		return nil
	}
	var v float64
	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("altitude: %w", err)
	}
	*a = rawAltitude{Feet: v, Set: true}
	return nil
}

// rawAircraft is one entry of the ac array of the adsb.fi answer.
type rawAircraft struct {
	Hex          string      `json:"hex"`
	Flight       string      `json:"flight"`
	Registration string      `json:"r"`
	Type         string      `json:"t"`
	Category     string      `json:"category"`
	Desc         string      `json:"desc"`
	Lat          *float64    `json:"lat"`
	Lon          *float64    `json:"lon"`
	AltBaro      rawAltitude `json:"alt_baro"`
	AltGeom      *float64    `json:"alt_geom"`
	GroundSpeed  *float64    `json:"gs"`
	Track        *float64    `json:"track"`
	TrueHeading  *float64    `json:"true_heading"`
	BaroRate     *float64    `json:"baro_rate"`
	GeomRate     *float64    `json:"geom_rate"`
	OnGround     bool        `json:"on_ground"`
}

type answer struct {
	Aircraft []rawAircraft `json:"ac"`
}

// fetch reads the aircraft in the configured radius. The API takes a radius
// in nautical miles, so the km radius rounds up to the next nautical mile and
// the result is filtered by the exact km radius afterwards.
func fetch(ctx context.Context, client *http.Client, base string, lat, lon, radius float64) ([]aircraft, error) {
	nm := int(math.Ceil(radius / kmPerNM))
	if nm < 1 {
		nm = 1
	}
	if nm > 250 {
		nm = 250
	}
	u := fmt.Sprintf("%s/v3/lat/%s/lon/%s/dist/%d",
		strings.TrimRight(base, "/"),
		strconv.FormatFloat(lat, 'f', -1, 64),
		strconv.FormatFloat(lon, 'f', -1, 64),
		nm)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "paperboy-flight (+https://github.com/maehld/paperboy)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("adsb.fi: answer larger than %d bytes", maxBody)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("adsb.fi: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var ans answer
	if err := json.Unmarshal(body, &ans); err != nil {
		return nil, fmt.Errorf("adsb.fi: invalid answer: %w", err)
	}
	out := make([]aircraft, 0, len(ans.Aircraft))
	for _, raw := range ans.Aircraft {
		if raw.OnGround || raw.AltBaro.Ground {
			continue
		}
		if raw.Lat == nil || raw.Lon == nil {
			continue
		}
		alat, alon := *raw.Lat, *raw.Lon
		if math.IsNaN(alat) || math.IsInf(alat, 0) || math.IsNaN(alon) || math.IsInf(alon, 0) {
			continue
		}
		if alat < -90 || alat > 90 || alon < -180 || alon > 180 {
			continue
		}
		dist, bearing := distanceBearing(lat, lon, alat, alon)
		if dist > radius {
			continue
		}
		a := aircraft{
			Hex:          strings.ToLower(strings.TrimSpace(raw.Hex)),
			Callsign:     strings.TrimSpace(raw.Flight),
			Registration: strings.TrimSpace(raw.Registration),
			Type:         strings.ToUpper(strings.TrimSpace(raw.Type)),
			Category:     strings.ToUpper(strings.TrimSpace(raw.Category)),
			Desc:         strings.TrimSpace(raw.Desc),
			Lat:          alat,
			Lon:          alon,
			DistKm:       dist,
			BearingDeg:   bearing,
		}
		switch {
		case raw.AltBaro.Set:
			a.AltM, a.HasAltitude = raw.AltBaro.Feet*0.3048, true
		case raw.AltGeom != nil:
			a.AltM, a.HasAltitude = *raw.AltGeom*0.3048, true
		}
		if raw.GroundSpeed != nil {
			a.SpeedKmh, a.HasSpeed = *raw.GroundSpeed*kmPerNM, true
		}
		switch {
		case raw.Track != nil:
			a.TrackDeg, a.HasTrack = *raw.Track, true
		case raw.TrueHeading != nil:
			a.TrackDeg, a.HasTrack = *raw.TrueHeading, true
		}
		switch {
		case raw.BaroRate != nil:
			a.VerticalMps, a.HasVertical = *raw.BaroRate*0.00508, true
		case raw.GeomRate != nil:
			a.VerticalMps, a.HasVertical = *raw.GeomRate*0.00508, true
		}
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].DistKm != out[j].DistKm {
			return out[i].DistKm < out[j].DistKm
		}
		if out[i].label() != out[j].label() {
			return out[i].label() < out[j].label()
		}
		return out[i].Hex < out[j].Hex
	})
	return out, nil
}

// distanceBearing returns the great-circle distance in km and the initial
// bearing in degrees clockwise from north.
func distanceBearing(lat1, lon1, lat2, lon2 float64) (distKm, bearingDeg float64) {
	const halfTurn = math.Pi / 180
	p1, p2 := lat1*halfTurn, lat2*halfTurn
	dp, dl := (lat2-lat1)*halfTurn, (lon2-lon1)*halfTurn
	a := math.Sin(dp/2)*math.Sin(dp/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	a = min(max(a, 0), 1)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	distKm = earthRadiusKM * c
	y := math.Sin(dl) * math.Cos(p2)
	x := math.Cos(p1)*math.Sin(p2) - math.Sin(p1)*math.Cos(p2)*math.Cos(dl)
	bearingDeg = math.Atan2(y, x) / halfTurn
	if bearingDeg < 0 {
		bearingDeg += 360
	}
	return distKm, bearingDeg
}

// signature covers what the widgets and values show, so a new fetch only
// notifies Paperboy when something changed.
func signature(planes []aircraft) string {
	if len(planes) == 0 {
		return "empty"
	}
	var b strings.Builder
	for _, a := range planes {
		fmt.Fprintf(&b, "%s|%s|%s|%s|%s|%s|%t|%.1f|%t|%.1f|%t|%.1f|%t|%.1f|%.1f|%.1f;",
			a.Hex, a.Callsign, a.Registration, a.Type, a.Category, a.Desc,
			a.HasAltitude, a.AltM, a.HasSpeed, a.SpeedKmh,
			a.HasTrack, a.TrackDeg, a.HasVertical, a.VerticalMps,
			a.DistKm, a.BearingDeg)
	}
	return b.String()
}

func (f *flight) now() time.Time {
	if f.clock != nil {
		return f.clock()
	}
	return time.Now()
}

func number(cfg plugin.Values, name string) (float64, bool, error) {
	v, ok := cfg[name]
	if !ok {
		return 0, false, nil
	}
	switch n := v.(type) {
	case float64:
		return n, true, nil
	case int:
		return float64(n), true, nil
	}
	return 0, true, fmt.Errorf("%s must be a number", name)
}

func integer(cfg plugin.Values, name string) (int, bool, error) {
	v, ok := cfg[name]
	if !ok {
		return 0, false, nil
	}
	switch n := v.(type) {
	case int:
		return n, true, nil
	case float64:
		if n != math.Trunc(n) {
			return 0, true, fmt.Errorf("%s must be an integer", name)
		}
		return int(n), true, nil
	}
	return 0, true, fmt.Errorf("%s must be an integer", name)
}

func locationCoordinate(m map[string]any, key, path string) (float64, error) {
	v, ok := m[key]
	if !ok {
		return 0, fmt.Errorf("%s: %s is required", path, key)
	}
	var n float64
	switch x := v.(type) {
	case float64:
		n = x
	case int:
		n = float64(x)
	default:
		return 0, fmt.Errorf("%s: %s must be a number", path, key)
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, fmt.Errorf("%s: %s must be a finite number", path, key)
	}
	return n, nil
}

func parseLocations(raw any) ([]place, error) {
	if raw == nil {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, errors.New("locations: expected a list of {label, lat, lon} entries")
	}
	out := make([]place, 0, len(list))
	for i, item := range list {
		path := fmt.Sprintf("locations[%d]", i)
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: expected a {label, lat, lon} entry", path)
		}
		for k := range m {
			if k != "label" && k != "lat" && k != "lon" {
				return nil, fmt.Errorf("%s: unknown key %q", path, k)
			}
		}
		label, _ := m["label"].(string)
		label = strings.TrimSpace(label)
		if label == "" {
			return nil, fmt.Errorf("%s: label is required", path)
		}
		lat, err := locationCoordinate(m, "lat", path)
		if err != nil {
			return nil, err
		}
		lon, err := locationCoordinate(m, "lon", path)
		if err != nil {
			return nil, err
		}
		if lat < -90 || lat > 90 {
			return nil, fmt.Errorf("%s: lat must be within -90..90", path)
		}
		if lon < -180 || lon > 180 {
			return nil, fmt.Errorf("%s: lon must be within -180..180", path)
		}
		out = append(out, place{Label: label, Lat: lat, Lon: lon})
	}
	return out, nil
}

func (f *flight) Configure(cfg plugin.Values, req *plugin.Request) error {
	if req.Version != 0 && req.Version < 9 {
		return fmt.Errorf("flight needs Paperboy protocol 9 or newer; this Paperboy reports %d", req.Version)
	}
	if err := cfg.Check(configKeys); err != nil {
		return err
	}
	lat, _, err := number(cfg, "lat")
	if err != nil {
		return err
	}
	lon, _, err := number(cfg, "lon")
	if err != nil {
		return err
	}
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return errors.New("lat must be within -90..90 and lon within -180..180")
	}
	f.lat, f.lon = lat, lon
	radius := defaultRadius
	if v, ok, err := number(cfg, "radius"); err != nil {
		return err
	} else if ok {
		radius = v
	}
	if radius <= 0 || radius > maxRadiusKM {
		return fmt.Errorf("radius must be within 0..%g km", maxRadiusKM)
	}
	f.radius = radius
	locations, err := parseLocations(cfg["locations"])
	if err != nil {
		return err
	}
	kept := make([]place, 0, len(locations))
	for _, loc := range locations {
		dist, bearing := distanceBearing(lat, lon, loc.Lat, loc.Lon)
		if dist > radius {
			continue
		}
		loc.DistKm, loc.BearingDeg = dist, bearing
		kept = append(kept, loc)
	}
	f.locations = kept
	rings := defaultRings
	if v, ok, err := integer(cfg, "rings"); err != nil {
		return err
	} else if ok {
		rings = v
	}
	if rings < 1 || rings > maxRings {
		return fmt.Errorf("rings must be within 1..%d", maxRings)
	}
	f.rings = rings
	refresh, err := cfg.Duration("refresh", defaultRefresh)
	if err != nil {
		return err
	}
	if refresh < minRefresh {
		return fmt.Errorf("refresh must be at least %s", minRefresh)
	}
	staleAfter, err := cfg.Duration("stale_after", 3*refresh)
	if err != nil {
		return err
	}
	if staleAfter < refresh {
		return errors.New("stale_after must be at least refresh")
	}
	f.refresh, f.staleAfter = refresh, staleAfter
	rawBase := strings.TrimSpace(cfg.String("base", defaultBase))
	if rawBase == "" {
		return errors.New("base must not be empty")
	}
	u, err := url.Parse(rawBase)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("base: expected an http or https address, got %q", rawBase)
	}
	f.base = strings.TrimRight(rawBase, "/")
	return nil
}

// Start fetches now and then when Paperboy needs the data (ADR 0126), never
// more often than refresh, and reports a change when what the widgets show
// differs.
func (f *flight) Start(ctx context.Context, notify func(widgets ...string)) {
	f.ready = make(chan struct{})
	go func() {
		first := true
		var last string
		for {
			if !first {
				if !f.Wait(ctx, f.refresh) {
					return
				}
			}
			planes, err := f.load(ctx)
			now := f.now()
			f.mu.Lock()
			if err != nil {
				if f.lastLogged != err.Error() {
					fmt.Fprintln(stderr, "flight:", err)
					f.lastLogged = err.Error()
				}
				f.loadErr = err
			} else {
				f.planes, f.fetched, f.loaded = planes, now, true
				f.loadErr, f.lastLogged = nil, ""
			}
			f.mu.Unlock()
			if err == nil {
				sum := signature(planes)
				if !first && sum != last {
					notify()
				}
				last = sum
			}
			if first {
				close(f.ready)
				first = false
			}
		}
	}()
}

func (f *flight) load(ctx context.Context) ([]aircraft, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	client := f.client
	if client == nil {
		client = http.DefaultClient
	}
	return fetch(ctx, client, f.base, f.lat, f.lon, f.radius)
}

// Prepare takes the snapshot every widget and value of the request reads.
func (f *flight) Prepare(req *plugin.Request) error {
	if f.ready != nil {
		select {
		case <-f.ready:
		case <-time.After(10 * time.Second):
			return errors.New("flight data is still loading")
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.loaded {
		if f.loadErr != nil {
			return f.loadErr
		}
		return errors.New("flight data is still loading")
	}
	if f.loadErr != nil && f.staleAfter > 0 && !f.fetched.IsZero() {
		if age := f.now().Sub(f.fetched); age > f.staleAfter {
			return fmt.Errorf("flight data is stale: last update %s ago: %w", age.Round(time.Second), f.loadErr)
		}
	}
	f.cur = append([]aircraft(nil), f.planes...)
	return nil
}

// MaxAge lets Paperboy reuse answers for one refresh interval.
func (f *flight) MaxAge(*plugin.Request) time.Duration { return f.refresh }

func (f *flight) Describe() plugin.Description {
	imageKinds := []string{plugin.KindImage}
	return plugin.Description{
		Title:   "Flight tracker",
		Version: version(),
		Config:  configKeys,
		Values: []plugin.ValueSpec{
			{Name: "count", Title: "Aircraft in range", Type: plugin.ValueNumber},
			{Name: "nearest", Title: "Nearest aircraft", Type: plugin.ValueText},
			{Name: "altitude", Title: "Altitude of the nearest aircraft", Type: plugin.ValueNumber, Unit: "m"},
			{Name: "distance", Title: "Distance to the nearest aircraft", Type: plugin.ValueNumber, Unit: "km", Precision: 1},
		},
		Widgets: []plugin.WidgetInfo{
			{
				Widget: "overhead", Title: "Aircraft overhead", Kinds: imageKinds,
				MinWidth: 200, MinHeight: 80,
				Args: overheadArgs,
			},
			{
				Widget: "radar", Title: "Aircraft radar", Kinds: imageKinds,
				MinWidth: 120, MinHeight: 120,
				Args: radarArgs,
			},
		},
	}
}

// Values answers the declared values of a text page (ADR 0111). Without
// aircraft the text and number values answer a dash; count stays zero.
func (f *flight) Values(req *plugin.Request) (map[string]plugin.Value, error) {
	if err := req.ValueArgs.Check(map[string]plugin.Arg{}); err != nil {
		return nil, err
	}
	f.mu.Lock()
	cur := append([]aircraft(nil), f.cur...)
	f.mu.Unlock()
	dash := plugin.TextValue("–")
	out := make(map[string]plugin.Value, len(req.Values))
	for _, name := range req.Values {
		switch name {
		case "count":
			out[name] = plugin.NumberValue(float64(len(cur)))
		case "nearest":
			if len(cur) == 0 {
				out[name] = dash
			} else {
				out[name] = plugin.TextValue(cur[0].label())
			}
		case "altitude":
			if len(cur) == 0 || !cur[0].HasAltitude {
				out[name] = dash
			} else {
				out[name] = plugin.NumberValue(math.Round(cur[0].AltM))
			}
		case "distance":
			if len(cur) == 0 {
				out[name] = dash
			} else {
				out[name] = plugin.NumberValue(cur[0].DistKm)
			}
		default:
			return nil, fmt.Errorf("%w %q", plugin.ErrUnknownValue, name)
		}
	}
	return out, nil
}

// Render draws one widget.
func (f *flight) Render(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	switch w.Widget {
	case "overhead":
		return f.drawOverhead(req, w, img)
	case "radar":
		return f.drawRadar(req, w, img)
	}
	return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
}
