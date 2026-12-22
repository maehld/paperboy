// Command departures is a Paperboy plugin (ADR 0053) for real-time public
// transport departures. The backend "efa" talks to the rapidJSON interface of
// an EFA installation (XML_STOPFINDER_REQUEST and XML_DM_REQUEST); by default
// that is the Westfalenfahrplan (NWL) with Lippe Mobil. It polls in the
// background and draws:
//
//   - "departures": line, destination, minutes or time, delay, cancellations.
//
// One plugin serves several stops; the widget picks one of them by name
// (ADR 0100). The widget is for image displays; its values give a text page
// the departures of the first stop.
//
//	plugins:
//	  departures:
//	    command: [departures]
//	    config:
//	      stops:
//	        - { name: Marktplatz, stop: "City, Marktplatz" }
//	        - { name: Hauptbahnhof, stop: "City, Hauptbahnhof" }
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

func main() {
	plugin.Serve(&departures{client: &http.Client{Timeout: 20 * time.Second}})
}

const (
	defaultBase = "https://www.westfalenfahrplan.de/nwl-efa"
	userAgent   = "paperboy-departures (+https://github.com/maehld/paperboy)"
)

var configKeys = map[string]plugin.Arg{
	"backend":      {Type: "string", Default: "efa", Description: "data source; only efa (rapidJSON interface of an EFA installation) exists", Enum: []any{"efa"}},
	"base":         {Type: "string", Default: defaultBase, Description: "EFA base URL, without /XML_DM_REQUEST"},
	"stops":        {Type: "list", Required: true, Description: "the stop pool for widgets and values, as {name, stop} entries; name is the enum key, not the display name, and stop is a name or ID resolved once"},
	"lines":        {Type: "list", Description: "only these lines (e.g. [355, R82]); default all"},
	"max":          {Type: "int", Default: 8, Description: "most departures the plugin keeps per stop, 1 to 20"},
	"refresh":      {Type: "duration", Default: "60s", Description: "how often every stop is polled, at least 30s"},
	"stale_after":  {Type: "duration", Description: "maximum age of loaded data before it answers an error; default 3 x refresh"},
	"walk_minutes": {Type: "int", Default: 0, Description: "hide departures leaving sooner than this many minutes"},
}

// stopSpec is one configured stop: the name a widget picks and the stop it
// stands for.
type stopSpec struct {
	Name  string
	Query string
}

// stop is a configured stop with what the stop finder and the departure
// monitor said about it.
type stop struct {
	spec stopSpec

	id       string // resolved once
	stopID   string // numeric EFA stopId, resolved once
	name     string // EFA's name, e.g. "City, Marktplatz"
	only     string // the stop without its locality, e.g. "Marktplatz"
	locality string // the locality of the stop, e.g. "City"

	data     []departure
	at       time.Time
	coord    point
	hasCoord bool
	err      error
	lastLog  string // last error written to stderr
}

// stopView is one stop as a request shows it.
type stopView struct {
	list       []departure // filtered and capped by max
	all        []departure // filtered, without the max cap
	directions []direction
	vias       []stopRef
	err        error
	loaded     bool // data arrived at least once
	stale      bool // the last data is older than stale_after
	name       string
	only       string
	locality   string
}

// departure is one stop event, already reduced to what the widget shows.
type departure struct {
	Line                string
	Destination         string
	DestinationLocality string
	DestinationCoord    point
	HasDestinationCoord bool
	Planned             time.Time
	Expected            time.Time // zero without real-time data
	Cancelled           bool
	Platform            string
	PlatformKey         string
	PlatformName        string
	Onward              []onwardStop
}

// when is the time the vehicle really leaves.
func (d departure) when() time.Time {
	if d.Expected.IsZero() {
		return d.Planned
	}
	return d.Expected
}

// delay is the real-time delay in whole minutes; negative means early.
func (d departure) delay() int {
	if d.Expected.IsZero() {
		return 0
	}
	return int(math.Round(d.Expected.Sub(d.Planned).Minutes()))
}

type departures struct {
	plugin.Demand

	client  *http.Client
	base    string
	stops   []*stop
	lines   []string
	max     int
	refresh time.Duration
	stale   time.Duration
	walk    time.Duration

	mu    sync.Mutex
	views map[string]*stopView // of the current request, by configured name
	ready chan struct{}

	req      *plugin.Request
	lang     string
	location *time.Location
}

func (p *departures) Describe() plugin.Description {
	valueArgs := p.valueArgs()
	stopArg := valueArgs["stop"]
	timeArg := valueArgs["time"]
	localityArg := valueArgs["locality"]
	dirArg := valueArgs["direction"]
	toArg := valueArgs["to"]
	viaArg := valueArgs["via"]
	nextStopArg := p.nextStopArg()
	nextArgs := map[string]plugin.Arg{"stop": stopArg, "direction": dirArg, "to": toArg}
	return plugin.Description{
		Title:   "Departures",
		Version: version(),
		Config:  configKeys,
		Values: []plugin.ValueSpec{
			{Name: "stop", Title: "Stop", Type: plugin.ValueText, Args: map[string]plugin.Arg{"stop": stopArg}},
			{Name: "departures", Title: "Departures", Type: plugin.ValueText, Args: valueArgs},
			{Name: "next", Title: "Next departure", Type: plugin.ValueText, Args: valueArgs},
			{Name: "next-at", Title: "Next departure at", Type: plugin.ValueTimestamp, Args: nextArgs},
			{Name: "next-in", Title: "Next departure in", Type: plugin.ValueDuration, Args: nextArgs},
			{Name: "arrival-at", Title: "Arrival at route end", Type: plugin.ValueTimestamp, Args: nextArgs},
			{Name: "arrival-in", Title: "Arrival in", Type: plugin.ValueDuration, Args: nextArgs},
		},
		Widgets: []plugin.WidgetInfo{
			{Widget: "departures", Title: "Real-time departures", Kinds: []string{plugin.KindImage}, MinWidth: 200, MinHeight: 60,
				Sizes: []plugin.Span{{Columns: 3, Rows: 3}, {Columns: 3, Rows: 4}, {Columns: 6, Rows: 3}, {Columns: 6, Rows: 4}},
				Args: map[string]plugin.Arg{
					"stop":      stopArg,
					"header":    {Type: "bool", Default: false, Description: "show the stop name above the departures"},
					"limit":     {Type: "int", Default: 0, Description: "most departures to show; 0 shows all that fit"},
					"time":      timeArg,
					"locality":  localityArg,
					"groups":    {Type: "bool", Default: false, Description: "group the departures by platform with the direction labels as headings"},
					"direction": dirArg,
					"to":        toArg,
					"via":       viaArg,
				}},
			{Widget: "next", Title: "Next departure", Kinds: []string{plugin.KindImage}, MinWidth: 160, MinHeight: 80,
				Sizes: []plugin.Span{{Columns: 3, Rows: 2}, {Columns: 6, Rows: 2}, {Columns: 3, Rows: 3}, {Columns: 6, Rows: 3}},
				Args: map[string]plugin.Arg{
					"stop":      nextStopArg,
					"header":    {Type: "bool", Default: false, Description: "show the stop name above the departure"},
					"time":      timeArg,
					"locality":  localityArg,
					"direction": dirArg,
					"to":        toArg,
					"via":       viaArg,
				}},
		},
	}
}

// nextStopArg is the optional origin of the next widget. Unlike the
// departures list, an empty value searches all configured stops.
func (p *departures) nextStopArg() plugin.Arg {
	a := plugin.Arg{Type: "string", Default: "", Description: "origin stop by name; empty takes the next departure across all configured stops"}
	if len(p.stops) > 0 {
		choices := make([]any, 0, len(p.stops)+1)
		choices = append(choices, "")
		for _, s := range p.stops {
			choices = append(choices, s.spec.Name)
		}
		a.Enum = choices
		a.EnumLabels = map[string]string{"": "all stops"}
	}
	return a
}

// directionArg is the shared multi-select argument for the direction labels
// of the platform groups. The choices depend on the selected stop; EnumBy
// holds one list per configured stop. Before the first load it has no choices,
// so editors keep a text field; loaded labels fill the choices.
func (p *departures) directionArg() plugin.Arg {
	a := plugin.Arg{
		Type:        "list",
		DependsOn:   "stop",
		Description: "only these directions for the selected stop (platform groups); default all",
	}
	byStop, all := p.directionChoices()
	if len(all) == 0 {
		return a
	}
	a.Enum = all
	a.EnumBy = byStop
	return a
}

// directionChoices maps every configured stop to its direction labels and
// collects the union in stop order for older hosts. It waits for the first
// load when no direction is known yet.
func (p *departures) directionChoices() (map[string][]any, []any) {
	p.mu.Lock()
	ready := p.ready
	byStop, all := p.directionChoicesLocked()
	p.mu.Unlock()
	if len(all) == 0 && ready != nil {
		select {
		case <-ready:
		case <-time.After(10 * time.Second):
		}
		p.mu.Lock()
		byStop, all = p.directionChoicesLocked()
		p.mu.Unlock()
	}
	if len(all) == 0 {
		return nil, nil
	}
	return byStop, all
}

// directionChoicesLocked collects the canonical direction labels of every
// configured stop; p.mu must be held.
func (p *departures) directionChoicesLocked() (map[string][]any, []any) {
	pool := p.stopRefsLocked()
	byStop := make(map[string][]any, len(p.stops))
	var all []any
	seenAll := map[string]bool{}
	for _, s := range p.stops {
		var labels []string
		seen := map[string]bool{}
		for _, dir := range deriveDirections(s.data, p.stopRefLocked(s), pool) {
			if dir.Label != "" && !seen[dir.Label] {
				seen[dir.Label] = true
				labels = append(labels, dir.Label)
			}
		}
		choices := make([]any, len(labels))
		for i, label := range labels {
			choices[i] = label
			if !seenAll[label] {
				seenAll[label] = true
				all = append(all, label)
			}
		}
		byStop[s.spec.Name] = choices
	}
	return byStop, all
}

// toArg is the optional destination stop. It filters to departures whose
// route reaches that configured stop. Empty takes all destinations.
func (p *departures) toArg() plugin.Arg {
	a := plugin.Arg{Type: "string", Default: "", Description: "destination stop by name; only departures whose route reaches it; empty takes all destinations"}
	if len(p.stops) > 0 {
		choices := make([]any, 0, len(p.stops)+1)
		choices = append(choices, "")
		for _, s := range p.stops {
			choices = append(choices, s.spec.Name)
		}
		a.Enum = choices
		a.EnumLabels = map[string]string{"": "all destinations"}
	}
	return a
}

// viaArg is the optional list of configured via stops named in the route
// detail when a departure passes them.
func (p *departures) viaArg() plugin.Arg {
	a := plugin.Arg{Type: "list", Description: "configured stops named in the route detail when the departure passes them"}
	if len(p.stops) > 0 {
		choices := make([]any, 0, len(p.stops))
		for _, s := range p.stops {
			choices = append(choices, s.spec.Name)
		}
		a.Enum = choices
	}
	return a
}

// valueArgs is the union of the arguments the values read: a values request
// carries one argument set for several values, and the stop is shared by all
// of them (ADR 0120).
func (p *departures) valueArgs() map[string]plugin.Arg {
	names := make([]any, 0, len(p.stops))
	for _, s := range p.stops {
		names = append(names, s.spec.Name)
	}
	first := ""
	if len(p.stops) > 0 {
		first = p.stops[0].spec.Name
	}
	return map[string]plugin.Arg{
		"stop": {Type: "string", Default: first, Enum: names, Description: "one of the configured stops by name; default the first"},
		"time": {Type: "string", Default: "auto", Description: "auto: minutes, a clock time from one hour on; minutes; clock", Enum: []any{"auto", "minutes", "clock"}},
		"locality": {Type: "string", Default: defaultLocality,
			Description: "place format: City, Stop; Stop, City; or Stop; a narrow row drops the last part first",
			Enum:        []any{localityCityStop, localityStopCity, localityStop},
			EnumLabels:  map[string]string{localityCityStop: "City, Stop", localityStopCity: "Stop, City", localityStop: "Stop"}},
		"direction": p.directionArg(),
		"to":        p.toArg(),
		"via":       p.viaArg(),
	}
}

func (p *departures) Configure(cfg plugin.Values, req *plugin.Request) error {
	if req.Version != 0 && req.Version < 9 {
		return fmt.Errorf("departures needs Paperboy protocol 9 or newer; this Paperboy reports %d", req.Version)
	}
	if _, ok := cfg["stop"]; ok {
		return errors.New("stop is no longer a config key, list it under stops: stops: [{name: \"<name>\", stop: \"<stop>\"}]")
	}
	if _, ok := cfg["targets"]; ok {
		return errors.New("targets is no longer a config key, list those stops under stops: stops: [{name: \"<name>\", stop: \"<stop>\"}]")
	}
	if _, ok := cfg["directions"]; ok {
		return errors.New("directions is no longer a config key, select a direction on the widget instead")
	}
	if err := cfg.Check(configKeys); err != nil {
		return err
	}
	if b := cfg.String("backend", "efa"); b != "efa" {
		return fmt.Errorf("backend: %q is not supported, only efa", b)
	}
	u, err := url.Parse(strings.TrimRight(cfg.String("base", defaultBase), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("base: expected http(s)://host/path of the EFA installation")
	}
	refresh, err := cfg.Duration("refresh", 60*time.Second)
	if err != nil {
		return err
	}
	if refresh < 30*time.Second {
		return errors.New("refresh must be at least 30s")
	}
	staleAfter, err := cfg.Duration("stale_after", 3*refresh)
	if err != nil {
		return err
	}
	if staleAfter < refresh {
		return errors.New("stale_after must be at least refresh")
	}
	max := cfg.Int("max", 8)
	if max < 1 || max > 20 {
		return errors.New("max must be between 1 and 20")
	}
	walk := cfg.Int("walk_minutes", 0)
	if walk < 0 || walk > 120 {
		return errors.New("walk_minutes must be between 0 and 120")
	}
	stops, err := parseStops(cfg["stops"])
	if err != nil {
		return err
	}
	p.base, p.stops, p.max, p.refresh, p.stale, p.walk = u.String(), stops, max, refresh, staleAfter, time.Duration(walk)*time.Minute
	p.lines = cfg.Strings("lines")
	return nil
}

// parseStops reads the configured stops: {name, stop} entries or a plain
// string, which uses itself as the name.
func parseStops(raw any) ([]*stop, error) {
	specs, err := parseStopSpecs(raw, "stops", true)
	if err != nil {
		return nil, err
	}
	out := make([]*stop, len(specs))
	for i, spec := range specs {
		out[i] = &stop{spec: spec}
	}
	return out, nil
}

// parseStopSpecs reads {name, stop} entries or plain strings for the stop
// pool. Plain strings use themselves as the name.
func parseStopSpecs(raw any, key string, required bool) ([]stopSpec, error) {
	list, ok := raw.([]any)
	if !ok || (required && len(list) == 0) {
		return nil, fmt.Errorf("%s: expected a list of {name, stop} entries", key)
	}
	var out []stopSpec
	seen := map[string]bool{}
	for i, item := range list {
		var spec stopSpec
		switch v := item.(type) {
		case string:
			spec.Query = strings.TrimSpace(v)
		case map[string]any:
			for k := range v {
				if k != "name" && k != "stop" {
					return nil, fmt.Errorf("%s[%d]: unknown key %q", key, i, k)
				}
			}
			name, _ := v["name"].(string)
			query, _ := v["stop"].(string)
			spec = stopSpec{Name: strings.TrimSpace(name), Query: strings.TrimSpace(query)}
		default:
			return nil, fmt.Errorf("%s[%d]: expected a {name, stop} entry", key, i)
		}
		if spec.Query == "" {
			return nil, fmt.Errorf("%s[%d]: stop is required: a stop name or ID", key, i)
		}
		if spec.Name == "" {
			spec.Name = spec.Query
		}
		if seen[spec.Name] {
			return nil, fmt.Errorf("%s[%d]: the name %q is used twice", key, i, spec.Name)
		}
		seen[spec.Name] = true
		out = append(out, spec)
	}
	return out, nil
}

// Start polls every stop and reports a change when the shown departures move.
func (p *departures) Start(ctx context.Context, notify func(widgets ...string)) {
	p.ready = make(chan struct{})
	go func() {
		first := true
		last := make(map[string]string, len(p.stops))
		var next time.Time
		for {
			if !next.IsZero() {
				if !p.Wait(ctx, 0) {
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
			var wg sync.WaitGroup
			for _, s := range p.stops {
				wg.Add(1)
				go func(s *stop) {
					defer wg.Done()
					p.poll(ctx, s)
				}(s)
			}
			wg.Wait()
			now := time.Now()
			moved := false
			for _, s := range p.stops {
				sum := fingerprint(p.shown(s, now))
				if !first && sum != last[s.spec.Name] {
					moved = true
				}
				last[s.spec.Name] = sum
			}
			if moved {
				notify()
			}
			if first {
				close(p.ready)
				first = false
			}
			next = time.Now().Add(p.refresh)
		}
	}()
}

// poll reads one stop and keeps its last data and the other stops untouched
// when it fails.
func (p *departures) poll(ctx context.Context, s *stop) {
	deps, err := p.fetch(ctx, s)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		if err.Error() != s.lastLog {
			fmt.Fprintln(os.Stderr, p.errorText(s, err))
			s.lastLog = err.Error()
		}
		s.err = err
		return
	}
	s.data, s.at, s.err, s.lastLog = deps, time.Now(), nil, ""
}

// errorText names the stop when there is more than one.
func (p *departures) errorText(s *stop, err error) string {
	if len(p.stops) == 1 {
		return fmt.Sprintf("departures: %v", err)
	}
	return fmt.Sprintf("departures: %s: %v", s.spec.Name, err)
}

// loaded is the stop's last data.
func (p *departures) loaded(s *stop) []departure {
	p.mu.Lock()
	defer p.mu.Unlock()
	return s.data
}

// shown is the filtered, balanced list capped by max that the widget and
// values show for a stop.
func (p *departures) shown(s *stop, now time.Time) []departure {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.view(s, now).list
}

// fingerprint covers what the widget shows, but not the countdown, which
// moves every minute anyway.
func fingerprint(deps []departure) string {
	var b strings.Builder
	for _, d := range deps {
		fmt.Fprintf(&b, "%s|%s|%d|%d|%t;", d.Line, d.Destination, d.Planned.Unix(), d.when().Unix(), d.Cancelled)
		for _, o := range d.Onward {
			fmt.Fprintf(&b, ">%s|%s|%d|%d;", o.ParentID, o.StopID, o.ArrivalPlanned.Unix(), o.ArrivalEstimated.Unix())
		}
	}
	return b.String()
}

// filtered applies the line and walking-time filters. Departures that already
// left are dropped.
func (p *departures) filtered(all []departure, now time.Time) []departure {
	var out []departure
	for _, d := range all {
		if d.when().Before(now.Add(-30 * time.Second)) {
			continue
		}
		if p.walk > 0 && d.when().Before(now.Add(p.walk)) {
			continue
		}
		if len(p.lines) > 0 && !containsFold(p.lines, d.Line) {
			continue
		}
		out = append(out, d)
	}
	return out
}

// visible applies the filters and the maximum.
func (p *departures) visible(all []departure, now time.Time) []departure {
	out := p.filtered(all, now)
	if len(out) > p.max {
		out = out[:p.max]
	}
	return out
}

func containsFold(list []string, s string) bool {
	return slices.ContainsFunc(list, func(v string) bool {
		return strings.EqualFold(strings.TrimSpace(v), s)
	})
}

var stopIDPattern = regexp.MustCompile(`^(de:\d+:\d+|\d{5,})`)

// resolve returns the stop's EFA id, asking the stop finder only once for a
// stop name. It also keeps the numeric stopId for matching onward stops.
func (p *departures) resolve(ctx context.Context, s *stop) (string, error) {
	p.mu.Lock()
	id := s.id
	p.mu.Unlock()
	if id != "" {
		return id, nil
	}
	query := strings.TrimSpace(s.spec.Query)
	if stopIDPattern.MatchString(query) {
		p.mu.Lock()
		if strings.HasPrefix(strings.ToLower(query), "de:") {
			s.id = query
		} else {
			s.id = query
			s.stopID = query
		}
		p.mu.Unlock()
		return query, nil
	}
	loc, err := p.findStop(ctx, query)
	if err != nil {
		return "", fmt.Errorf("stop %q: %w", query, err)
	}
	p.mu.Lock()
	s.id = loc.ID
	if sid := loc.stopID(); sid != "" {
		s.stopID = sid
	}
	s.name = loc.Name
	s.only = loc.stopNameOnly()
	if loc.Parent.Type == "locality" {
		s.locality = loc.Parent.Name
	}
	p.mu.Unlock()
	return loc.ID, nil
}

// findStop asks the stop finder for one stop query.
func (p *departures) findStop(ctx context.Context, query string) (*location, error) {
	q := url.Values{
		"outputFormat": {"rapidJSON"}, "type_sf": {"any"}, "name_sf": {query},
		"locationServerActive": {"1"}, "language": {"de"},
	}
	body, err := p.get(ctx, "/XML_STOPFINDER_REQUEST", q)
	if err != nil {
		return nil, err
	}
	return parseStopFinder(body)
}

type location struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	DisassembledName string    `json:"disassembledName"` // name without the locality, e.g. "Marktplatz"
	Coord            []float64 `json:"coord"`
	Type             string    `json:"type"`
	Best             bool      `json:"isBest"`
	// Parent is the locality of a stop: {"name":"Bielefeld","type":"locality"}.
	Parent struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"parent"`
	Properties struct {
		StopID string `json:"stopId"`
	} `json:"properties"`
	AssignedStops []struct {
		ID         string `json:"id"`
		Properties struct {
			StopID string `json:"stopId"`
		} `json:"properties"`
	} `json:"assignedStops"`
}

// stopID is EFA's numeric stopId of the stop finder location. It sits on the
// location itself or on its assigned stop.
func (l location) stopID() string {
	if id := strings.TrimSpace(l.Properties.StopID); id != "" {
		return id
	}
	for _, a := range l.AssignedStops {
		if id := strings.TrimSpace(a.Properties.StopID); id != "" {
			return id
		}
	}
	return ""
}

// stopNameOnly is the stop name without its locality: EFA's disassembledName
// ("Marktplatz") when present, else the part after "City, ".
func (l location) stopNameOnly() string {
	if l.DisassembledName != "" {
		return l.DisassembledName
	}
	if _, after, ok := strings.Cut(l.Name, ", "); ok && after != "" {
		return after
	}
	return l.Name
}

// parseStopFinder picks the best stop of an XML_STOPFINDER_REQUEST answer.
func parseStopFinder(body []byte) (*location, error) {
	var r struct {
		Locations []location `json:"locations"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("invalid stop finder answer: %w", err)
	}
	var first *location
	for i, l := range r.Locations {
		if l.Type != "stop" || l.ID == "" {
			continue
		}
		if l.Best {
			return &r.Locations[i], nil
		}
		if first == nil {
			first = &r.Locations[i]
		}
	}
	if first == nil {
		return nil, errors.New("no stop found")
	}
	return first, nil
}

func (p *departures) get(ctx context.Context, path string, q url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s%s", resp.StatusCode, p.base, path)
	}
	return body, nil
}

// fetch reads the departure monitor of one stop. More events than shown are
// requested, because the filters remove some.
func (p *departures) fetch(ctx context.Context, s *stop) ([]departure, error) {
	id, err := p.resolve(ctx, s)
	if err != nil {
		return nil, err
	}
	q := url.Values{
		"outputFormat": {"rapidJSON"}, "coordOutputFormat": {"WGS84[dd.ddddd]"},
		"type_dm": {"stop"}, "name_dm": {id}, "mode": {"direct"},
		"useRealtime": {"1"}, "useProxFootSearch": {"0"}, "language": {"de"},
		"depType": {"stopEvents"}, "includeCompleteStopSeq": {"1"},
		// More events than shown are requested because the line, destination
		// and via filters remove some.
		"limit": {strconv.Itoa(min(max(p.max*10, 80), 120))},
	}
	body, err := p.get(ctx, "/XML_DM_REQUEST", q)
	if err != nil {
		return nil, err
	}
	deps, loc, err := parseDepartures(body)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	if s.id == "" && loc.ID != "" {
		s.id = loc.ID
	}
	if s.stopID == "" {
		if sid := loc.stopID(); sid != "" {
			s.stopID = sid
		}
	}
	if loc.Name != "" {
		s.name = loc.Name
		s.only = loc.stopNameOnly()
	}
	if loc.Parent.Type == "locality" && loc.Parent.Name != "" {
		s.locality = loc.Parent.Name
	}
	if pt, ok := pointFrom(loc.Coord); ok {
		s.coord, s.hasCoord = pt, true
	}
	p.mu.Unlock()
	return deps, nil
}

// sequenceStop is one entry of the complete stop sequence EFA returns with
// includeCompleteStopSeq=1. The platform coordinate and the stop's locality
// (parent.parent) name the destination.
type sequenceStop struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Coord            []float64 `json:"coord"`
	ArrivalPlanned   time.Time `json:"arrivalTimePlanned"`
	ArrivalEstimated time.Time `json:"arrivalTimeEstimated"`
	Properties       struct {
		StopID string `json:"stopId"`
	} `json:"properties"`
	Parent struct {
		ID         string    `json:"id"`
		Name       string    `json:"name"`
		Coord      []float64 `json:"coord"`
		Properties struct {
			StopID string `json:"stopId"`
		} `json:"properties"`
		Parent struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"parent"`
	} `json:"parent"`
}

// stopEvent is the part of an XML_DM_REQUEST event the widget uses.
type stopEvent struct {
	RealtimeStatus []string  `json:"realtimeStatus"`
	Planned        time.Time `json:"departureTimePlanned"`
	Estimated      time.Time `json:"departureTimeEstimated"`
	Location       struct {
		ID     string    `json:"id"`
		Coord  []float64 `json:"coord"`
		Parent struct {
			Name string `json:"name"`
		} `json:"parent"`
		Properties struct {
			Platform     string `json:"platform"`
			PlatformName string `json:"platformName"`
		} `json:"properties"`
	} `json:"location"`
	OnwardLocations []sequenceStop `json:"onwardLocations"`
	Transportation  struct {
		Number           string `json:"number"`
		DisassembledName string `json:"disassembledName"`
		Name             string `json:"name"`
		Destination      struct {
			Name string `json:"name"`
		} `json:"destination"`
	} `json:"transportation"`
}

// parseDepartures decodes an XML_DM_REQUEST answer, sorted by the real
// departure time, and returns the monitored stop with its locality.
func parseDepartures(body []byte) ([]departure, location, error) {
	var r struct {
		SystemMessages []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"systemMessages"`
		Locations  []location  `json:"locations"`
		StopEvents []stopEvent `json:"stopEvents"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, location{}, fmt.Errorf("invalid departure monitor answer: %w", err)
	}
	if len(r.StopEvents) == 0 {
		for _, m := range r.SystemMessages {
			if m.Type == "error" {
				return nil, location{}, fmt.Errorf("EFA: %s", m.Text)
			}
		}
	}
	var out []departure
	for _, e := range r.StopEvents {
		if e.Planned.IsZero() {
			continue
		}
		t := e.Transportation
		line := firstNonEmpty(t.Number, t.DisassembledName, t.Name)
		platform := firstNonEmpty(e.Location.Properties.PlatformName, e.Location.Properties.Platform)
		key := e.Location.ID
		if key == "" && e.Location.Properties.Platform != "" {
			key = "platform:" + e.Location.Properties.Platform
		}
		destName := t.Destination.Name
		destLocality := ""
		var destCoord point
		hasDestCoord := false
		if n := len(e.OnwardLocations); n > 0 {
			last := e.OnwardLocations[n-1]
			if destName == "" {
				destName = last.Name
			}
			if pt, ok := pointFrom(last.Coord); ok {
				destCoord, hasDestCoord = pt, true
			} else if pt, ok := pointFrom(last.Parent.Coord); ok {
				destCoord, hasDestCoord = pt, true
			}
			destLocality = strings.TrimSpace(last.Parent.Parent.Name)
		}
		if destLocality == "" {
			destLocality = localityFromName(destName)
		}
		d := departure{Line: line, Destination: destName, DestinationLocality: destLocality,
			DestinationCoord: destCoord, HasDestinationCoord: hasDestCoord,
			Planned: e.Planned, Expected: e.Estimated, Platform: e.Location.Properties.Platform,
			PlatformKey: key, PlatformName: platform, Onward: make([]onwardStop, 0, len(e.OnwardLocations))}
		for _, s := range e.OnwardLocations {
			d.Onward = append(d.Onward, onwardStopFrom(s))
		}
		for _, s := range e.RealtimeStatus {
			if strings.Contains(strings.ToUpper(s), "CANCEL") {
				d.Cancelled = true
			}
		}
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].when().Before(out[j].when()) })
	var loc location
	if len(r.Locations) > 0 {
		loc = r.Locations[0]
	}
	return out, loc, nil
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// localityFromName falls back to EFA's "Town, Stop" spelling when the stop
// sequence has no locality.
func localityFromName(name string) string {
	name = strings.TrimSpace(name)
	if city, _, ok := strings.Cut(name, ", "); ok && city != "" {
		return city
	}
	return name
}

func (p *departures) Prepare(req *plugin.Request) error {
	select {
	case <-p.ready:
	case <-time.After(10 * time.Second):
		return errors.New("departures are still loading")
	}
	p.mu.Lock()
	p.views = make(map[string]*stopView, len(p.stops))
	for _, s := range p.stops {
		p.views[s.spec.Name] = p.view(s, req.Now)
	}
	p.mu.Unlock()
	p.req, p.lang, p.location = req, req.Lang(), req.Location()
	return nil
}

// view builds what one request shows of a stop; p.mu must be held.
func (p *departures) view(s *stop, now time.Time) *stopView {
	all := p.filtered(s.data, now)
	dirs := deriveDirections(s.data, p.stopRefLocked(s), p.stopRefsLocked())
	v := &stopView{
		all:        all,
		directions: dirs,
		err:        s.err,
		loaded:     s.data != nil,
		name:       s.name,
		only:       s.only,
		locality:   s.locality,
	}
	if v.loaded && p.stale > 0 && !s.at.IsZero() {
		if age := time.Since(s.at); age > p.stale {
			v.stale = true
			if s.err != nil {
				v.err = fmt.Errorf("departures are stale: last update %s ago: %w", age.Round(time.Second), s.err)
			} else {
				v.err = fmt.Errorf("departures are stale: last update %s ago", age.Round(time.Second))
			}
		}
	}
	v.fill(s.spec)
	v.list = balancedDepartures(v.sections(v.all), p.max)
	return v
}

// selected is the stop the widget picks, the first configured one by default.
// It applies the direction and via arguments to a request-local copy of the
// view. A direction filter keeps only the selected platform groups before max
// caps the list. Via stops attribute the route and never filter.
func (p *departures) selected(w plugin.WidgetRequest) (*stopView, error) {
	name := w.Arg().String("stop", "")
	if name == "" && len(p.stops) > 0 {
		name = p.stops[0].spec.Name
	}
	v, ok := p.views[name]
	if !ok {
		return nil, fmt.Errorf("stop: %q is not one of the configured stops", name)
	}
	if v.failed() {
		return nil, v.err
	}
	vias, err := p.selectionVias(w)
	if err != nil {
		return nil, err
	}
	to, hasTo, err := p.selectionTo(w)
	if err != nil {
		return nil, err
	}
	out := *v
	out.directions = append([]direction(nil), v.directions...)
	out.vias = vias
	labels := selectedDirectionLabels(w)
	keys, known := matchDirectionLabels(labels, v.directions)
	if err := checkDirectionLabels(labels, known); err != nil {
		return nil, err
	}
	if len(keys) > 0 || hasTo {
		list := make([]departure, 0, len(v.all))
		for _, d := range v.all {
			if len(keys) > 0 && !keys[d.PlatformKey] {
				continue
			}
			if hasTo && !d.reaches(to) {
				continue
			}
			list = append(list, d)
		}
		out.all = list
		out.list = balancedDepartures(out.sections(list), p.max)
	}
	return &out, nil
}

// fill completes what EFA did not say: the name itself, the stop without its
// locality and, from "City, Stop", the locality.
func (v *stopView) fill(spec stopSpec) {
	if v.name == "" {
		v.name = spec.Query
	}
	if v.locality == "" {
		if city, _, ok := strings.Cut(v.name, ", "); ok && city != v.name {
			v.locality = city
		}
	}
	if v.only == "" {
		if _, after, ok := strings.Cut(v.name, ", "); ok && after != "" {
			v.only = after
		} else {
			v.only = v.name
		}
	}
}

// failed reports whether a stop has no usable view: either no data loaded or
// data older than stale_after.
func (v *stopView) failed() bool {
	return v.err != nil && (!v.loaded || v.stale)
}

// MaxAge: the countdown moves every minute, so results live half of it.
func (p *departures) MaxAge(*plugin.Request) time.Duration { return 30 * time.Second }
