// Package plan parses display plans and answers which pages a device shows
// (ADR 0158, 0192). A plan is an ordered list of pages, named windows, a
// refresh schedule and ordered triggers. Plans know nothing about display
// types: they only name pages, and the server picks the file per device. The
// timezone comes from the service configuration (ADR 0033).
package plan

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/maehld/paperboy/server/internal/duration"
	"github.com/maehld/paperboy/server/internal/ident"
	"github.com/maehld/paperboy/server/internal/strictyaml"
)

// Duration accepts duration strings such as "5m" in YAML.
type Duration = duration.Duration

// Clock is a local time of day written as "HH:MM".
type Clock int // minutes since midnight

func parseClock(s string) (Clock, error) {
	if len(s) != 5 || s[2] != ':' {
		return 0, fmt.Errorf("expected a time of day as \"HH:MM\", got %q", s)
	}
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("expected a time of day as \"HH:MM\", got %q", s)
	}
	return Clock(t.Hour()*60 + t.Minute()), nil
}

func (c *Clock) UnmarshalYAML(v *yaml.Node) error {
	var s string
	if err := v.Decode(&s); err != nil {
		return fmt.Errorf("expected a time of day as \"HH:MM\"")
	}
	clock, err := parseClock(s)
	if err != nil {
		return err
	}
	*c = clock
	return nil
}

func (c Clock) MarshalYAML() (any, error) { return clockString(c), nil }

func clockString(c Clock) string { return fmt.Sprintf("%02d:%02d", int(c)/60, int(c)%60) }

// Date is a local calendar day written as YYYY-MM-DD. A trigger with dates
// matches the whole day (ADR 0158).
type Date string

func (d Date) check() error {
	if _, err := time.Parse("2006-01-02", string(d)); err != nil {
		return fmt.Errorf("expected a date as \"YYYY-MM-DD\", got %q", string(d))
	}
	return nil
}

func (d *Date) UnmarshalYAML(v *yaml.Node) error {
	if v.Kind != yaml.ScalarNode {
		return fmt.Errorf("line %d: expected a date as \"YYYY-MM-DD\"", v.Line)
	}
	date := Date(v.Value)
	if err := date.check(); err != nil {
		return fmt.Errorf("line %d: %w", v.Line, err)
	}
	*d = date
	return nil
}

func (d Date) MarshalYAML() (any, error) { return string(d), nil }

func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("expected a date as \"YYYY-MM-DD\"")
	}
	date := Date(s)
	if err := date.check(); err != nil {
		return err
	}
	*d = date
	return nil
}

func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(string(d)) }

// matches reports whether the local day of at is the date.
func (d Date) matches(at time.Time) bool { return at.Format("2006-01-02") == string(d) }

// Plan is one file under plans/. The JSON tags carry the same model to the
// editor API (ADR 0066).
type Plan struct {
	// Windows are the named parts of the day. Pages and the refresh schedule
	// refer to them by name (ADR 0192).
	Windows map[string]Span `yaml:"windows" json:"windows,omitempty"`
	// Pages is the rotation, in order. A page that is never visible and a page
	// outside its windows are not in it and only a trigger can show them.
	Pages []Page `yaml:"pages" json:"pages"`
	// OnRefresh decides what a timed refresh does and how a cursor resolves
	// when its page leaves the list (ADR 0158).
	OnRefresh RefreshMode `yaml:"on_refresh" json:"on_refresh,omitempty"`
	// Refresh is the default interval and its time windows.
	Refresh Refresh `yaml:"refresh" json:"refresh,omitempty"`
	// Triggers bring a page to the front while their condition holds; the
	// first matching one wins.
	Triggers []Trigger `yaml:"triggers" json:"triggers,omitempty"`
	// Actions existed for the device menu (ADR 0057). The key stays to reject
	// it with a hint (ADR 0161).
	Actions any `yaml:"actions" json:"-"`

	// The rule model of ADR 0025 is gone. These fields exist only to reject
	// the old keys with a hint.
	Rules    []any  `yaml:"rules" json:"-"`
	Fallback string `yaml:"fallback" json:"-"`

	// Warnings names a key of an older plan file that still works, so the
	// loader can log it once and the editor can show it (ADR 0192). Parse
	// fills it.
	Warnings []string `yaml:"-" json:"-"`

	loc *time.Location
}

// Visibility says when a page belongs to the rotation (ADR 0192). The zero
// value is always; never leaves the page to a trigger; a list of windows keeps
// the page in the rotation while one of them contains the local moment.
type Visibility struct {
	Never   bool
	Windows []string
}

// Always reports whether the page is in the rotation at every moment.
func (v Visibility) Always() bool { return !v.Never && len(v.Windows) == 0 }

// Label names the visibility for the operator UI.
func (v Visibility) Label() string {
	switch {
	case v.Never:
		return "never"
	case len(v.Windows) == 0:
		return "always"
	}
	return strings.Join(v.Windows, ", ")
}

// set reads the written form: always, never, one window or a list of windows.
// A line of 0 names no place, which is the case of the editor API.
func (v *Visibility) set(line int, names []string) error {
	at := ""
	if line > 0 {
		at = fmt.Sprintf("line %d: ", line)
	}
	*v = Visibility{}
	if len(names) == 0 {
		return fmt.Errorf("%svisible takes always, never or a window", at)
	}
	seen := map[string]bool{}
	for _, name := range names {
		if name == "always" || name == "never" {
			if len(names) > 1 {
				return fmt.Errorf("%s%s cannot stand in a list of windows", at, name)
			}
			v.Never = name == "never"
			return nil
		}
		if !validName(name) {
			return fmt.Errorf("%swindow %q: only a-z, 0-9 and -", at, name)
		}
		if seen[name] {
			return fmt.Errorf("%swindow %q is listed twice", at, name)
		}
		seen[name] = true
	}
	v.Windows = names
	return nil
}

func (v *Visibility) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag == "!!null" {
			return nil
		}
		var name string
		if err := n.Decode(&name); err != nil {
			return fmt.Errorf("line %d: visible: expected always, never or a window", n.Line)
		}
		return v.set(n.Line, []string{name})
	case yaml.SequenceNode:
		var names []string
		if err := n.Decode(&names); err != nil {
			return fmt.Errorf("line %d: visible: expected a window or a list of windows", n.Line)
		}
		return v.set(n.Line, names)
	}
	return fmt.Errorf("line %d: visible: expected always, never or a window", n.Line)
}

func (v Visibility) MarshalYAML() (any, error) {
	switch {
	case v.Never:
		return "never", nil
	case len(v.Windows) == 0:
		return "always", nil
	case len(v.Windows) == 1:
		return v.Windows[0], nil
	}
	return v.Windows, nil
}

func (v *Visibility) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*v = Visibility{}
		return nil
	}
	var one string
	if len(b) > 0 && b[0] == '"' {
		if err := json.Unmarshal(b, &one); err != nil {
			return fmt.Errorf("visible: expected always, never or a window")
		}
		return v.set(0, []string{one})
	}
	var names []string
	if err := json.Unmarshal(b, &names); err != nil {
		return fmt.Errorf("visible: expected a window or a list of windows")
	}
	return v.set(0, names)
}

func (v Visibility) MarshalJSON() ([]byte, error) {
	node, err := v.MarshalYAML()
	if err != nil {
		return nil, err
	}
	return json.Marshal(node)
}

// Page is one entry of the rotation. A page that is never visible and a page
// outside its windows have no place in it, but a trigger may still name them.
type Page struct {
	Name    string     `yaml:"page" json:"page"`
	Visible Visibility `yaml:"visible" json:"visible"`
	// Hidden is the key that visible replaces. A plan file may still write it
	// for one release; the parser warns and Encode never writes it (ADR 0192).
	// A pointer tells a written false from an absent key, so both warn.
	Hidden *bool `yaml:"hidden" json:"hidden,omitempty"`
}

// UnmarshalYAML reads a page entry as a name or as {page: <name>, visible: …}.
func (p *Page) UnmarshalYAML(v *yaml.Node) error {
	p.Name, p.Visible, p.Hidden = "", Visibility{}, nil
	switch v.Kind {
	case yaml.ScalarNode:
		return v.Decode(&p.Name)
	case yaml.MappingNode:
		if err := checkKeys(v, "page", "visible", "hidden"); err != nil {
			return err
		}
		if hasKey(v, "visible") && hasKey(v, "hidden") {
			return fmt.Errorf("line %d: hidden and visible name the same thing; write visible: never", v.Line)
		}
		type plain Page
		if err := v.Decode((*plain)(p)); err != nil {
			return err
		}
		if p.Hidden != nil && *p.Hidden {
			p.Visible = Visibility{Never: true}
		}
		return nil
	}
	return fmt.Errorf("line %d: expected a page name or {page: <name>, visible: never}", v.Line)
}

// MarshalYAML writes a page that is always visible as its name and the others
// as a mapping.
func (p Page) MarshalYAML() (any, error) {
	if p.Visible.Always() {
		return p.Name, nil
	}
	return struct {
		Page    string     `yaml:"page"`
		Visible Visibility `yaml:"visible"`
	}{p.Name, p.Visible}, nil
}

// UnmarshalJSON reads the two forms the editor API uses.
func (p *Page) UnmarshalJSON(b []byte) error {
	p.Name, p.Visible, p.Hidden = "", Visibility{}, nil
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &p.Name)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return fmt.Errorf("expected a page name or {\"page\": \"name\", \"visible\": null}")
	}
	for key := range raw {
		switch key {
		case "page", "visible", "hidden":
		default:
			return fmt.Errorf("field %s not found in type plan.Page", key)
		}
	}
	if len(raw["visible"]) > 0 && len(raw["hidden"]) > 0 {
		return fmt.Errorf("hidden and visible name the same thing; write visible: never")
	}
	if v, ok := raw["page"]; ok {
		if err := json.Unmarshal(v, &p.Name); err != nil {
			return fmt.Errorf("page: expected a name")
		}
	}
	if v, ok := raw["visible"]; ok {
		if err := p.Visible.UnmarshalJSON(v); err != nil {
			return err
		}
	}
	if v, ok := raw["hidden"]; ok {
		if err := json.Unmarshal(v, &p.Hidden); err != nil {
			return fmt.Errorf("hidden: expected true or false")
		}
		if p.Hidden != nil && *p.Hidden {
			p.Visible = Visibility{Never: true}
		}
	}
	return nil
}

// MarshalJSON keeps both forms of the file in the editor API.
func (p Page) MarshalJSON() ([]byte, error) {
	if p.Visible.Always() {
		return json.Marshal(p.Name)
	}
	return json.Marshal(struct {
		Page    string     `json:"page"`
		Visible Visibility `json:"visible"`
	}{p.Name, p.Visible})
}

// RefreshMode decides what a timed refresh does with the page cursor and how a
// lost cursor resolves (ADR 0158).
type RefreshMode string

const (
	// RefreshCurrent keeps the page.
	RefreshCurrent RefreshMode = "current"
	// RefreshFirst shows the first page.
	RefreshFirst RefreshMode = "first"
	// RefreshCycle advances to the next page.
	RefreshCycle RefreshMode = "cycle"
)

// ShowMode says when a trigger brings its page to the front (ADR 0200). The
// empty mode means always: the page pins on every sync without a button role.
// A once trigger pins only on the sync that starts it.
type ShowMode string

const (
	// ShowAlways pins the page on every sync without a button role.
	ShowAlways ShowMode = ""
	// ShowOnce pins the page on the sync that starts the trigger and leaves it
	// again on the next sync without a button role.
	ShowOnce ShowMode = "once"
)

// UnmarshalYAML accepts always and once, and the missing key as always.
func (m *ShowMode) UnmarshalYAML(v *yaml.Node) error {
	var s string
	if err := v.Decode(&s); err != nil {
		return fmt.Errorf("expected always or once")
	}
	return m.set(s)
}

// UnmarshalJSON accepts the same values as the YAML parser.
func (m *ShowMode) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("expected always or once")
	}
	return m.set(s)
}

func (m *ShowMode) set(s string) error {
	switch mode := ShowMode(s); mode {
	case "always", ShowAlways:
		*m = ShowAlways
		return nil
	case ShowOnce:
		*m = mode
		return nil
	}
	return fmt.Errorf("expected always or once, got %q", s)
}

// AlertMode says when a trigger asks the device to alert (ADR 0131). The device
// decides what an alert is: a beep, a blink or both. The empty mode means
// never; a trigger without the key stays quiet.
type AlertMode string

const (
	// AlertNever keeps the device quiet.
	AlertNever AlertMode = ""
	// AlertOnce alerts when the trigger starts.
	AlertOnce AlertMode = "once"
	// AlertRefresh alerts when the trigger starts and on every timed sync while
	// it holds, so a low glucose value reminds each time.
	AlertRefresh AlertMode = "refresh"
)

// UnmarshalYAML accepts once and refresh, and never as the explicit way to
// stay quiet.
func (a *AlertMode) UnmarshalYAML(v *yaml.Node) error {
	var s string
	if err := v.Decode(&s); err != nil {
		return fmt.Errorf("expected never, once or refresh")
	}
	mode := AlertMode(s)
	switch mode {
	case "never", AlertNever:
		*a = AlertNever
		return nil
	case AlertOnce, AlertRefresh:
		*a = mode
		return nil
	}
	return fmt.Errorf("expected never, once or refresh, got %q", s)
}

// Refresh is the plan's schedule: a default interval and the windows that
// override it. The zero value leaves the device's own refresh in place.
type Refresh struct {
	Default Duration        `yaml:"default" json:"default,omitempty"`
	Windows []RefreshWindow `yaml:"windows" json:"windows,omitempty"`
}

// Span is a named part of the day. from is inclusive and to is exclusive; a
// later to than from crosses midnight. Weekdays name the weekday of the
// moment, so a span that crosses midnight ends at the local midnight of a
// named day (ADR 0158, 0192).
type Span struct {
	From     *Clock   `yaml:"from" json:"from"`
	To       *Clock   `yaml:"to" json:"to"`
	Weekdays []string `yaml:"weekdays,omitempty" json:"weekdays,omitempty"`
}

// contains reports whether the local moment belongs to the span.
func (s Span) contains(at time.Time) bool {
	return s.containsMinute(at.Hour()*60+at.Minute(), WeekdayKey(at))
}

// Contains reports whether the local moment belongs to the span.
func (s Span) Contains(at time.Time) bool { return s.contains(at) }

// UnmarshalJSON rejects a key the span does not know, like the YAML parser.
func (s *Span) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return fmt.Errorf("expected {from: \"06:00\", to: \"22:00\"}")
	}
	*s = Span{}
	for key, val := range raw {
		switch key {
		case "from", "to":
			var text string
			if err := json.Unmarshal(val, &text); err != nil {
				return fmt.Errorf("%s: expected a time of day as \"HH:MM\"", key)
			}
			clock, err := parseClock(text)
			if err != nil {
				return err
			}
			if key == "from" {
				s.From = &clock
			} else {
				s.To = &clock
			}
		case "weekdays":
			if err := json.Unmarshal(val, &s.Weekdays); err != nil {
				return fmt.Errorf("weekdays: expected a list of keys")
			}
		default:
			return fmt.Errorf("field %s not found in type plan.Span", key)
		}
	}
	return nil
}

// containsMinute reports whether a minute of the day belongs to the span on a
// weekday.
func (s Span) containsMinute(minute int, weekday string) bool {
	if s.From == nil || s.To == nil {
		return false
	}
	if len(s.Weekdays) > 0 && !slices.Contains(s.Weekdays, weekday) {
		return false
	}
	from, to := int(*s.From), int(*s.To)
	if from < to {
		return minute >= from && minute < to
	}
	return minute >= from || minute < to
}

// RefreshWindow is one entry of the refresh schedule: a named span and its
// interval. Its OnRefresh overrides the plan's mode inside the span; the empty
// mode inherits the plan value (ADR 0193). The inline form {from, to,
// interval} stays readable for one release; Encode writes the named form
// (ADR 0192).
type RefreshWindow struct {
	Window    string
	From      *Clock
	To        *Clock
	Interval  Duration
	OnRefresh RefreshMode
}

// span resolves the entry to a span of the plan.
func (p *Plan) span(w RefreshWindow) (Span, bool) {
	if w.Window == "" {
		return Span{From: w.From, To: w.To}, w.From != nil && w.To != nil
	}
	s, ok := p.Windows[w.Window]
	return s, ok
}

// UnmarshalYAML reads {window: <name>, interval: …} or the old inline form.
func (w *RefreshWindow) UnmarshalYAML(v *yaml.Node) error {
	*w = RefreshWindow{}
	if v.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: expected {window: <name>, interval: …}", v.Line)
	}
	if err := checkKeys(v, "window", "from", "to", "interval", "on_refresh"); err != nil {
		return err
	}
	var from, to string
	for i := 0; i+1 < len(v.Content); i += 2 {
		key, val := v.Content[i], v.Content[i+1]
		switch key.Value {
		case "window":
			if err := val.Decode(&w.Window); err != nil {
				return fmt.Errorf("line %d: window: expected a name", val.Line)
			}
		case "from":
			from = val.Value
		case "to":
			to = val.Value
		case "interval":
			if err := val.Decode(&w.Interval); err != nil {
				return fmt.Errorf("line %d: interval: expected a duration such as 10m", val.Line)
			}
		case "on_refresh":
			if err := val.Decode(&w.OnRefresh); err != nil {
				return fmt.Errorf("line %d: on_refresh: expected cycle, first or current", val.Line)
			}
		}
	}
	if w.Window != "" && (from != "" || to != "") {
		return fmt.Errorf("window %q takes no from and to; the window carries them", w.Window)
	}
	var err error
	if w.From, err = optionalClock(from); err != nil {
		return err
	}
	if w.To, err = optionalClock(to); err != nil {
		return err
	}
	return nil
}

// optionalClock parses a written clock; an empty text stays nil.
func optionalClock(s string) (*Clock, error) {
	if s == "" {
		return nil, nil
	}
	c, err := parseClock(s)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// MarshalYAML writes the named form and keeps the inline form when the entry
// still carries it.
func (w RefreshWindow) MarshalYAML() (any, error) {
	n := newMap()
	n.Style = yaml.FlowStyle
	switch {
	case w.Window != "":
		add(n, "window", str(w.Window))
	case w.From != nil && w.To != nil:
		add(n, "from", quoted(clockString(*w.From)))
		add(n, "to", quoted(clockString(*w.To)))
	}
	add(n, "interval", str(duration.Text(time.Duration(w.Interval))))
	if w.OnRefresh != "" {
		add(n, "on_refresh", str(string(w.OnRefresh)))
	}
	return n, nil
}

// UnmarshalJSON reads the same two forms.
func (w *RefreshWindow) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return fmt.Errorf("expected {window: \"name\", \"interval\": \"10m\"}")
	}
	*w = RefreshWindow{}
	var from, to string
	for key, val := range raw {
		switch key {
		case "window":
			if err := json.Unmarshal(val, &w.Window); err != nil {
				return fmt.Errorf("window: expected a name")
			}
		case "from":
			if err := json.Unmarshal(val, &from); err != nil {
				return fmt.Errorf("from: expected a time of day as \"HH:MM\"")
			}
		case "to":
			if err := json.Unmarshal(val, &to); err != nil {
				return fmt.Errorf("to: expected a time of day as \"HH:MM\"")
			}
		case "interval":
			if err := json.Unmarshal(val, &w.Interval); err != nil {
				return fmt.Errorf("interval: expected a duration such as 10m")
			}
		case "on_refresh":
			if err := json.Unmarshal(val, &w.OnRefresh); err != nil {
				return fmt.Errorf("on_refresh: expected cycle, first or current")
			}
		default:
			return fmt.Errorf("field %s not found in type plan.RefreshWindow", key)
		}
	}
	if w.Window != "" && (from != "" || to != "") {
		return fmt.Errorf("window %q takes no from and to; the window carries them", w.Window)
	}
	var err error
	if w.From, err = optionalClock(from); err != nil {
		return err
	}
	if w.To, err = optionalClock(to); err != nil {
		return err
	}
	return nil
}

// MarshalJSON writes the named form and keeps the inline form when the entry
// still carries it.
func (w RefreshWindow) MarshalJSON() ([]byte, error) {
	if w.Window != "" || w.From == nil || w.To == nil {
		return json.Marshal(struct {
			Window    string      `json:"window,omitempty"`
			Interval  Duration    `json:"interval"`
			OnRefresh RefreshMode `json:"on_refresh,omitempty"`
		}{w.Window, w.Interval, w.OnRefresh})
	}
	return json.Marshal(struct {
		From      string      `json:"from"`
		To        string      `json:"to"`
		Interval  Duration    `json:"interval"`
		OnRefresh RefreshMode `json:"on_refresh,omitempty"`
	}{clockString(*w.From), clockString(*w.To), w.Interval, w.OnRefresh})
}

// UnmarshalYAML reads `refresh: 10m` or `refresh: {default: …, windows: […]}`.
func (r *Refresh) UnmarshalYAML(v *yaml.Node) error {
	*r = Refresh{}
	switch v.Kind {
	case yaml.ScalarNode:
		if v.Tag == "!!null" {
			return nil
		}
		return v.Decode(&r.Default)
	case yaml.MappingNode:
		if err := checkKeys(v, "default", "windows"); err != nil {
			return err
		}
		for i := 0; i+1 < len(v.Content); i += 2 {
			switch v.Content[i].Value {
			case "default":
				if err := v.Content[i+1].Decode(&r.Default); err != nil {
					return fmt.Errorf("line %d: default: %w", v.Content[i].Line, err)
				}
			case "windows":
				if err := v.Content[i+1].Decode(&r.Windows); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return fmt.Errorf("line %d: expected a duration or {default: …, windows: […]}, got %s", v.Line, v.ShortTag())
}

// UnmarshalJSON reads the same two forms.
func (r *Refresh) UnmarshalJSON(b []byte) error {
	*r = Refresh{}
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &r.Default)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return fmt.Errorf("expected a duration or {\"default\": …, \"windows\": […]}")
	}
	for key := range raw {
		switch key {
		case "default", "windows":
		default:
			return fmt.Errorf("field %s not found in type plan.Refresh", key)
		}
	}
	if v, ok := raw["default"]; ok {
		if err := json.Unmarshal(v, &r.Default); err != nil {
			return err
		}
	}
	if v, ok := raw["windows"]; ok {
		if err := json.Unmarshal(v, &r.Windows); err != nil {
			return err
		}
	}
	return nil
}

// MarshalJSON writes a duration when it is the only value, else the map.
func (r Refresh) MarshalJSON() ([]byte, error) {
	if len(r.Windows) == 0 {
		return json.Marshal(r.Default)
	}
	return json.Marshal(struct {
		Default Duration        `json:"default,omitempty"`
		Windows []RefreshWindow `json:"windows"`
	}{r.Default, r.Windows})
}

// MarshalYAML writes a duration when it is the only value, else the map.
func (r Refresh) MarshalYAML() (any, error) {
	if len(r.Windows) == 0 {
		return r.Default, nil
	}
	return struct {
		Default Duration        `yaml:"default,omitempty"`
		Windows []RefreshWindow `yaml:"windows"`
	}{r.Default, r.Windows}, nil
}

// Trigger brings a page to the front while every condition holds (ADR 0158).
// Triggers are tried in order; the first matching one wins.
type Trigger struct {
	When  Conditions `yaml:"when" json:"when"`
	Page  string     `yaml:"page" json:"page"`
	Show  ShowMode   `yaml:"show" json:"show,omitempty"`
	Alert AlertMode  `yaml:"alert" json:"alert,omitempty"`
}

// matches reports whether every condition holds at the local moment.
func (t *Trigger) matches(at time.Time, values Values) bool {
	if len(t.When) == 0 {
		return false
	}
	for i := range t.When {
		if !t.When[i].matches(at, values) {
			return false
		}
	}
	return true
}

// Conditions is the condition list of a trigger: `when` accepts one condition
// or a list.
type Conditions []Condition

// UnmarshalYAML accepts one condition map or a list of them.
func (c *Conditions) UnmarshalYAML(v *yaml.Node) error {
	switch v.Kind {
	case yaml.MappingNode:
		var one Condition
		if err := one.UnmarshalYAML(v); err != nil {
			return err
		}
		*c = Conditions{one}
		return nil
	case yaml.SequenceNode:
		return v.Decode((*[]Condition)(c))
	}
	return fmt.Errorf("line %d: expected a condition or a list of conditions", v.Line)
}

// UnmarshalJSON accepts one condition object or a list of them.
func (c *Conditions) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '{' {
		var one Condition
		if err := one.UnmarshalJSON(b); err != nil {
			return err
		}
		*c = Conditions{one}
		return nil
	}
	var list []Condition
	if err := json.Unmarshal(b, &list); err != nil {
		return fmt.Errorf("expected a condition or a list of conditions")
	}
	*c = list
	return nil
}

// The built-in values of a plan. They need no plugin: the plan reads them from
// the moment. weekday takes keys, time and date take from and to (ADR 0158).
const (
	// BuiltinWeekday is the local weekday with the keys mon … sun.
	BuiltinWeekday = "weekday"
	// BuiltinTime is the local time of day.
	BuiltinTime = "time"
	// BuiltinDate is the local calendar day.
	BuiltinDate = "date"
)

// ConditionKind names what a condition tests.
type ConditionKind string

const (
	// ConditionValue asks an enum value for one of its keys.
	ConditionValue ConditionKind = "value"
	// ConditionTime matches a window of the day.
	ConditionTime ConditionKind = "time"
	// ConditionDates matches a range of local days.
	ConditionDates ConditionKind = "dates"
)

// Condition is one thing that must be true at a moment (ADR 0158). Its value
// names what it tests: an enum value answers one of the keys in is,
// paperboy/time takes a window of the day in from and to, and paperboy/date
// takes local days in from and to.
type Condition struct {
	Value    string   `yaml:"value" json:"value"`
	Is       []string `yaml:"is,omitempty" json:"is,omitempty"`
	From     *Clock   `yaml:"-" json:"-"`
	To       *Clock   `yaml:"-" json:"-"`
	DateFrom *Date    `yaml:"-" json:"-"`
	DateTo   *Date    `yaml:"-" json:"-"`
}

// Kind reports what the condition tests, from its value.
func (c Condition) Kind() ConditionKind {
	switch c.Value {
	case BuiltinTime:
		return ConditionTime
	case BuiltinDate:
		return ConditionDates
	}
	return ConditionValue
}

// Matches reports whether the condition holds at the local moment and the
// current plan values.
func (c Condition) Matches(at time.Time, values Values) bool { return c.matches(at, values) }

func (c Condition) matches(at time.Time, values Values) bool {
	switch c.Kind() {
	case ConditionDates:
		return c.dateMatches(at)
	case ConditionTime:
		return c.timeMatches(at)
	}
	key := values[c.Value]
	if c.Value == BuiltinWeekday {
		key = WeekdayKey(at)
	}
	for _, want := range c.Is {
		if key == want {
			return true
		}
	}
	return false
}

// timeMatches reports whether the local moment belongs to the window. from is
// inclusive and to exclusive; a later to than from crosses midnight and
// belongs to its start day.
func (c Condition) timeMatches(at time.Time) bool {
	if c.From == nil || c.To == nil {
		return false
	}
	minute := at.Hour()*60 + at.Minute()
	from, to := int(*c.From), int(*c.To)
	if from < to {
		return minute >= from && minute < to
	}
	return minute >= from || minute < to
}

// dateMatches reports whether the local day is inside [from, to). Without to
// the window is the single day of from.
func (c Condition) dateMatches(at time.Time) bool {
	if c.DateFrom == nil {
		return false
	}
	from, err := time.ParseInLocation("2006-01-02", string(*c.DateFrom), at.Location())
	if err != nil {
		return false
	}
	today := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
	if today.Before(from) {
		return false
	}
	if c.DateTo == nil {
		return today.Equal(from)
	}
	to, err := time.ParseInLocation("2006-01-02", string(*c.DateTo), at.Location())
	if err != nil {
		return false
	}
	return today.Before(to)
}

// validate rejects a condition whose value does not match its fields.
func (c Condition) validate() error {
	if c.Value != BuiltinWeekday && c.Value != BuiltinTime && c.Value != BuiltinDate && !validRef(c.Value) {
		return fmt.Errorf("value %q: expected plugin/value, weekday, time or date", c.Value)
	}
	switch c.Kind() {
	case ConditionTime:
		if len(c.Is) > 0 || c.DateFrom != nil || c.DateTo != nil {
			return fmt.Errorf("%s takes from and to, not is", BuiltinTime)
		}
		if (c.From == nil) != (c.To == nil) {
			return fmt.Errorf("from and to must be given together")
		}
		if c.From == nil {
			return fmt.Errorf("from and to are missing")
		}
		if *c.From == *c.To {
			return fmt.Errorf("from and to must differ")
		}
	case ConditionDates:
		if len(c.Is) > 0 || c.From != nil || c.To != nil {
			return fmt.Errorf("%s takes from and to, not is", BuiltinDate)
		}
		if c.DateFrom == nil {
			return fmt.Errorf("from is missing")
		}
		if err := c.DateFrom.check(); err != nil {
			return err
		}
		if c.DateTo != nil {
			if err := c.DateTo.check(); err != nil {
				return err
			}
			if string(*c.DateTo) <= string(*c.DateFrom) {
				return fmt.Errorf("from and to must be in order")
			}
		}
	default:
		if len(c.Is) == 0 {
			return fmt.Errorf("%s: is missing", c.Value)
		}
		if c.From != nil || c.To != nil || c.DateFrom != nil || c.DateTo != nil {
			return fmt.Errorf("%s is a value and takes is, not from or to", c.Value)
		}
		if c.Value == BuiltinWeekday {
			for _, key := range c.Is {
				if !weekdayKey(key) {
					return fmt.Errorf("%s: unknown weekday %q; expected mon … sun", BuiltinWeekday, key)
				}
			}
		}
	}
	return nil
}

// UnmarshalYAML reads a condition. The value decides whether from and to are
// times of day or dates, so they are read after the loop.
func (c *Condition) UnmarshalYAML(v *yaml.Node) error {
	if v.Kind == yaml.ScalarNode {
		var ref string
		if err := v.Decode(&ref); err == nil {
			return fmt.Errorf("line %d: %q is no longer a condition; write { value: plugin/value, is: [key] }, { value: time, from: \"06:00\", to: \"09:00\" } or { value: date, from: \"2026-12-24\" } (ADR 0158)",
				v.Line, ref)
		}
	}
	if v.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: expected a condition as a mapping", v.Line)
	}
	*c = Condition{}
	var from, to string
	for i := 0; i+1 < len(v.Content); i += 2 {
		key, val := v.Content[i], v.Content[i+1]
		switch key.Value {
		case "value":
			if err := val.Decode(&c.Value); err != nil {
				return fmt.Errorf("line %d: value: expected a name", val.Line)
			}
		case "is":
			switch val.Kind {
			case yaml.ScalarNode:
				var one string
				if err := val.Decode(&one); err != nil {
					return fmt.Errorf("line %d: is: expected a key or a list of keys", val.Line)
				}
				c.Is = []string{one}
			case yaml.SequenceNode:
				if err := val.Decode(&c.Is); err != nil {
					return fmt.Errorf("line %d: is: expected a key or a list of keys", val.Line)
				}
			default:
				return fmt.Errorf("line %d: is: expected a key or a list of keys", val.Line)
			}
		case "from":
			if val.Kind != yaml.ScalarNode {
				return fmt.Errorf("line %d: from: expected a time or a date", val.Line)
			}
			from = val.Value
		case "to":
			if val.Kind != yaml.ScalarNode {
				return fmt.Errorf("line %d: to: expected a time or a date", val.Line)
			}
			to = val.Value
		default:
			return fmt.Errorf("line %d: field %s not found in type plan.Condition", key.Line, key.Value)
		}
	}
	return c.parseRange(from, to)
}

// parseRange turns the written from and to into times of day or dates.
func (c *Condition) parseRange(from, to string) error {
	switch c.Kind() {
	case ConditionTime:
		if from != "" {
			clock, err := parseClock(from)
			if err != nil {
				return err
			}
			c.From = &clock
		}
		if to != "" {
			clock, err := parseClock(to)
			if err != nil {
				return err
			}
			c.To = &clock
		}
	case ConditionDates:
		if from != "" {
			d := Date(from)
			if err := d.check(); err != nil {
				return err
			}
			c.DateFrom = &d
		}
		if to != "" {
			d := Date(to)
			if err := d.check(); err != nil {
				return err
			}
			c.DateTo = &d
		}
	default:
		if from != "" || to != "" {
			return fmt.Errorf("%s is a value and takes is, not from or to", c.Value)
		}
	}
	return nil
}

// MarshalYAML writes the fields of the condition's form.
func (c Condition) MarshalYAML() (any, error) {
	n := newMap()
	n.Style = yaml.FlowStyle
	add(n, "value", str(c.Value))
	switch c.Kind() {
	case ConditionTime:
		add(n, "from", quoted(clockString(*c.From)))
		add(n, "to", quoted(clockString(*c.To)))
	case ConditionDates:
		add(n, "from", quoted(string(*c.DateFrom)))
		if c.DateTo != nil {
			add(n, "to", quoted(string(*c.DateTo)))
		}
	default:
		if len(c.Is) == 1 {
			add(n, "is", str(c.Is[0]))
		} else {
			is := newSeq(true)
			for _, key := range c.Is {
				is.Content = append(is.Content, str(key))
			}
			add(n, "is", is)
		}
	}
	return n, nil
}

// UnmarshalJSON accepts the same shape as the YAML decoder, rejects unknown
// fields and rejects the old string form with the same hint.
func (c *Condition) UnmarshalJSON(b []byte) error {
	if len(bytes.TrimSpace(b)) > 0 && bytes.TrimSpace(b)[0] == '"' {
		var ref string
		_ = json.Unmarshal(b, &ref)
		return fmt.Errorf("%q is no longer a condition; write a value, a time window or dates (ADR 0158)", ref)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*c = Condition{}
	for key := range raw {
		switch key {
		case "value", "is", "from", "to":
		default:
			return fmt.Errorf("field %s not found in type plan.Condition", key)
		}
	}
	if v, ok := raw["value"]; ok {
		if err := json.Unmarshal(v, &c.Value); err != nil {
			return fmt.Errorf("value: expected a name")
		}
	}
	if is, ok := raw["is"]; ok && len(is) > 0 {
		var one string
		if err := json.Unmarshal(is, &one); err == nil {
			c.Is = []string{one}
		} else if err := json.Unmarshal(is, &c.Is); err != nil {
			return fmt.Errorf("is: expected a key or a list of keys")
		}
	}
	var from, to string
	if v, ok := raw["from"]; ok {
		if err := json.Unmarshal(v, &from); err != nil {
			return fmt.Errorf("from: expected a time or a date")
		}
	}
	if v, ok := raw["to"]; ok {
		if err := json.Unmarshal(v, &to); err != nil {
			return fmt.Errorf("to: expected a time or a date")
		}
	}
	return c.parseRange(from, to)
}

// MarshalJSON writes the fields of the condition's form.
func (c Condition) MarshalJSON() ([]byte, error) {
	switch c.Kind() {
	case ConditionTime:
		return json.Marshal(struct {
			Value string `json:"value"`
			From  string `json:"from"`
			To    string `json:"to"`
		}{c.Value, clockString(*c.From), clockString(*c.To)})
	case ConditionDates:
		out := struct {
			Value string `json:"value"`
			From  string `json:"from"`
			To    string `json:"to,omitempty"`
		}{Value: c.Value, From: string(*c.DateFrom)}
		if c.DateTo != nil {
			out.To = string(*c.DateTo)
		}
		return json.Marshal(out)
	}
	return json.Marshal(struct {
		Value string `json:"value"`
		Is    any    `json:"is"`
	}{c.Value, c.isValue()})
}

func (c Condition) isValue() any {
	if len(c.Is) == 1 {
		return c.Is[0]
	}
	return c.Is
}

// WeekdayKey is the key of a weekday as weekday answers it.
func WeekdayKey(at time.Time) string { return weekdays[int(at.Weekday())%7] }

var weekdays = [...]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// weekdayKey reports whether key is one of the weekday keys.
func weekdayKey(key string) bool {
	for _, k := range weekdays {
		if k == key {
			return true
		}
	}
	return false
}

// Values is the evaluated plan values keyed by "plugin/value" (ADR 0127). A
// missing key means the value answered nothing or failed, so its condition
// does not match.
type Values map[string]string

// Parse reads a plan and validates it. Time windows refer to loc; nil means
// the system timezone.
func Parse(r io.Reader, loc *time.Location) (*Plan, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var p Plan
	if err := strictyaml.Decode(raw, &p); err != nil {
		return nil, err
	}
	if loc == nil {
		loc = time.Local
	}
	p.loc = loc
	warnings := p.adoptLegacyRefreshWindows()
	if err := p.validate(); err != nil {
		return nil, err
	}
	p.Warnings = append(warnings, p.legacyPageWarnings()...)
	for i := range p.Pages {
		p.Pages[i].Hidden = nil
	}
	return &p, nil
}

// adoptLegacyRefreshWindows turns an inline refresh window into a named one,
// so the runtime has a single form and the next save writes it. The name comes
// from the edges, such as 0730-2200 (ADR 0192).
func (p *Plan) adoptLegacyRefreshWindows() []string {
	var warnings []string
	used := map[string]bool{}
	for name := range p.Windows {
		used[name] = true
	}
	for i := range p.Refresh.Windows {
		w := &p.Refresh.Windows[i]
		if w.Window != "" || w.From == nil || w.To == nil {
			continue
		}
		base := fmt.Sprintf("%02d%02d-%02d%02d",
			int(*w.From)/60, int(*w.From)%60, int(*w.To)/60, int(*w.To)%60)
		name := base
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		used[name] = true
		if p.Windows == nil {
			p.Windows = map[string]Span{}
		}
		p.Windows[name] = Span{From: w.From, To: w.To}
		warnings = append(warnings, fmt.Sprintf("refresh window %s-%s uses from and to; the next save names it %s",
			clockString(*w.From), clockString(*w.To), name))
		w.Window, w.From, w.To = name, nil, nil
	}
	return warnings
}

// legacyPageWarnings names the page entries that still write hidden. The
// loader logs them once and the editor shows them (ADR 0192).
func (p *Plan) legacyPageWarnings() []string {
	var out []string
	for _, pg := range p.Pages {
		if pg.Hidden == nil {
			continue
		}
		switch {
		case *pg.Hidden:
			out = append(out, fmt.Sprintf("page %s writes hidden: true; write visible: never", pg.Name))
		default:
			out = append(out, fmt.Sprintf("page %s writes hidden: false; write no visible key", pg.Name))
		}
	}
	return out
}

// Mode is the refresh mode with its default.
func (p *Plan) Mode() RefreshMode {
	if p.OnRefresh == "" {
		return RefreshCurrent
	}
	return p.OnRefresh
}

// ModeAt returns the refresh mode at a moment: the mode of the refresh window
// that contains the moment, else the plan's on_refresh (ADR 0193).
func (p *Plan) ModeAt(now time.Time) RefreshMode {
	at := now.In(p.zone())
	for _, w := range p.Refresh.Windows {
		if w.OnRefresh == "" {
			continue
		}
		if span, ok := p.span(w); ok && span.contains(at) {
			return w.OnRefresh
		}
	}
	return p.Mode()
}

// Effective returns the page order a device sees at the moment while
// triggerPage is active: the pages in the rotation, plus the trigger page at
// its declared place. An empty triggerPage gives the plain rotation.
func (p *Plan) Effective(triggerPage string, at time.Time) []string {
	at = at.In(p.zone())
	out := make([]string, 0, len(p.Pages))
	for _, pg := range p.Pages {
		if !p.inRotation(pg, at) && pg.Name != triggerPage {
			continue
		}
		out = append(out, pg.Name)
	}
	return out
}

// InRotation reports whether a page of the plan belongs to the rotation at the
// moment. A page the plan does not name is never in it.
func (p *Plan) InRotation(name string, at time.Time) bool {
	at = at.In(p.zone())
	for _, pg := range p.Pages {
		if pg.Name == name {
			return p.inRotation(pg, at)
		}
	}
	return false
}

// inRotation reports whether one page entry belongs to the rotation at the
// moment: always, never, or inside one of its windows.
func (p *Plan) inRotation(pg Page, at time.Time) bool {
	if pg.Visible.Never {
		return false
	}
	if len(pg.Visible.Windows) == 0 {
		return true
	}
	for _, name := range pg.Visible.Windows {
		if span, ok := p.Windows[name]; ok && span.contains(at) {
			return true
		}
	}
	return false
}

// Interval returns the refresh interval at now, or 0 when the device's own
// refresh applies.
func (p *Plan) Interval(now time.Time) time.Duration {
	at := now.In(p.zone())
	for _, w := range p.Refresh.Windows {
		if span, ok := p.span(w); ok && span.contains(at) {
			return time.Duration(w.Interval)
		}
	}
	return time.Duration(p.Refresh.Default)
}

// UntilNextChange returns the time until the next change that the device must
// see: an interval or mode change at a refresh window edge, a trigger edge, or
// an edge that removes the shown page from the rotation. An edge that only
// adds a page does not wake the device. first names the page the device would
// show under on_refresh: first at a moment, because that page depends on the
// display type; nil leaves it out. 0 means no edge exists within eight days.
func (p *Plan) UntilNextChange(now time.Time, shown string, first func(at time.Time) string) time.Duration {
	now = now.In(p.zone())
	baseFirst := ""
	if first != nil {
		baseFirst = first(now)
	}
	return p.nextEdge(now, func(at time.Time) bool {
		if first != nil && baseFirst != "" && first(at) != baseFirst {
			return true
		}
		return shown != "" && p.InRotation(shown, now) && !p.InRotation(shown, at)
	})
}

// NextChange returns the time until the next edge that changes the plan: the
// interval, the mode, the trigger or the rotation. The plan preview follows no
// page cursor, so it names every such change. 0 means no edge exists within
// eight days.
func (p *Plan) NextChange(now time.Time) time.Duration {
	now = now.In(p.zone())
	before := p.Effective("", now)
	return p.nextEdge(now, func(at time.Time) bool {
		return !slices.Equal(before, p.Effective("", at))
	})
}

// nextEdge finds the next moment that changes the plan's behaviour at the
// earliest. A refresh edge counts when the interval or the mode changes and a
// trigger edge always counts. watch decides whether the edge of a visibility
// window counts.
func (p *Plan) nextEdge(now time.Time, watch func(at time.Time) bool) time.Duration {
	loc := p.zone()
	local := now.In(loc)
	base := local.Truncate(time.Minute)
	var best time.Duration
	consider := func(at time.Time) {
		if !at.After(base) {
			return
		}
		if dur := at.Sub(local); dur > 0 && (best == 0 || dur < best) {
			best = dur
		}
	}
	days := 2
	if p.weekly() {
		days = 8
	}
	// A refresh edge wakes when the interval or the mode changes: a window
	// that ends on a day without the window keeps both.
	interval := p.Interval(now)
	mode := p.ModeAt(now)
	for _, w := range p.Refresh.Windows {
		span, ok := p.span(w)
		if !ok {
			continue
		}
		for day := 0; day < days; day++ {
			d := local.AddDate(0, 0, day)
			for _, edge := range []Clock{*span.From, *span.To} {
				if at := atClock(d, edge); p.Interval(at) != interval || p.ModeAt(at) != mode {
					consider(at)
				}
			}
		}
	}
	for _, span := range p.Windows {
		for day := 0; day < days; day++ {
			d := local.AddDate(0, 0, day)
			for _, edge := range []Clock{*span.From, *span.To} {
				if at := atClock(d, edge); watch(at) {
					consider(at)
				}
			}
		}
	}
	for _, tr := range p.Triggers {
		for _, c := range tr.When {
			switch c.Kind() {
			case ConditionTime:
				for day := 0; day <= 1; day++ {
					consider(atClock(local.AddDate(0, 0, day), *c.From))
					consider(atClock(local.AddDate(0, 0, day), *c.To))
				}
			case ConditionDates:
				// A date range wakes the device at its start and its end.
				if c.DateFrom == nil {
					continue
				}
				start, err := time.ParseInLocation("2006-01-02", string(*c.DateFrom), loc)
				if err != nil {
					continue
				}
				consider(start)
				end := start.AddDate(0, 0, 1)
				if c.DateTo != nil {
					if to, err := time.ParseInLocation("2006-01-02", string(*c.DateTo), loc); err == nil {
						end = to
					}
				}
				consider(end)
			case ConditionValue:
				if c.Value == BuiltinWeekday {
					// The weekday changes at local midnight (issue #460).
					consider(atClock(local.AddDate(0, 0, 1), 0))
				}
			}
		}
	}
	// A refresh window with weekdays changes at local midnight, because the
	// weekday of the moment changes there.
	if p.weeklyRefresh() {
		for day := 1; day <= 8; day++ {
			if at := atClock(local.AddDate(0, 0, day), 0); p.Interval(at) != interval || p.ModeAt(at) != mode {
				consider(at)
			}
		}
	}
	// A visibility window with weekdays changes there too, but only counts
	// when it changes the page the device shows.
	if p.weeklyVisibility() {
		for day := 1; day <= 8; day++ {
			if at := atClock(local.AddDate(0, 0, day), 0); watch(at) {
				consider(at)
			}
		}
	}
	if best > 8*24*time.Hour {
		return 0
	}
	return best
}

// weekly reports whether any span carries weekdays, so the edges of a week
// matter instead of the edges of a day.
func (p *Plan) weekly() bool {
	return p.weeklyVisibility() || p.weeklyRefresh()
}

// weeklyVisibility reports whether a window that pages name carries weekdays.
func (p *Plan) weeklyVisibility() bool {
	for _, span := range p.Windows {
		if len(span.Weekdays) > 0 {
			return true
		}
	}
	return false
}

// weeklyRefresh reports whether a refresh window carries weekdays, so the
// interval changes at local midnight.
func (p *Plan) weeklyRefresh() bool {
	for _, w := range p.Refresh.Windows {
		if span, ok := p.span(w); ok && len(span.Weekdays) > 0 {
			return true
		}
	}
	return false
}

func atClock(day time.Time, c Clock) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), int(c)/60, int(c)%60, 0, 0, day.Location())
}

// Matching returns the triggers that match at and the current values, in file
// order. The first one whose page fits the display type wins.
func (p *Plan) Matching(at time.Time, values Values) []Trigger {
	local := at.In(p.zone())
	var out []Trigger
	for i := range p.Triggers {
		if p.Triggers[i].matches(local, values) {
			out = append(out, p.Triggers[i])
		}
	}
	return out
}

func (p *Plan) zone() *time.Location {
	if p.loc == nil {
		return time.Local
	}
	return p.loc
}

func (p *Plan) validate() error {
	if len(p.Rules) > 0 || p.Fallback != "" {
		return fmt.Errorf("rules and fallback are gone: write an ordered pages list, a refresh schedule and triggers with when, page and alert (ADR 0158)")
	}
	if len(p.Pages) == 0 {
		return fmt.Errorf("pages missing")
	}
	if err := p.validateWindows(); err != nil {
		return err
	}
	names := map[string]bool{}
	for i, pg := range p.Pages {
		if !validName(pg.Name) {
			return fmt.Errorf("page %d: name %q: only a-z, 0-9 and -", i+1, pg.Name)
		}
		if names[pg.Name] {
			return fmt.Errorf("duplicate page %q", pg.Name)
		}
		names[pg.Name] = true
		if pg.Visible.Never && len(pg.Visible.Windows) > 0 {
			return fmt.Errorf("page %s: never and a window exclude each other", pg.Name)
		}
		for _, name := range pg.Visible.Windows {
			if _, ok := p.Windows[name]; !ok {
				return fmt.Errorf("page %s: window %q is not declared under windows", pg.Name, name)
			}
		}
	}
	if err := p.validateCoverage(); err != nil {
		return err
	}
	switch p.Mode() {
	case RefreshCurrent, RefreshFirst, RefreshCycle:
	default:
		return fmt.Errorf("on_refresh %q: expected cycle, first or current", p.OnRefresh)
	}
	if d := time.Duration(p.Refresh.Default); d != 0 && d < time.Second {
		return fmt.Errorf("refresh.default must be at least 1s")
	}
	for i, w := range p.Refresh.Windows {
		if d := time.Duration(w.Interval); d < time.Second {
			return fmt.Errorf("refresh.windows[%d]: interval must be at least 1s", i+1)
		}
		switch w.OnRefresh {
		case "", RefreshCurrent, RefreshFirst, RefreshCycle:
		default:
			return fmt.Errorf("refresh.windows[%d]: on_refresh %q: expected cycle, first or current", i+1, w.OnRefresh)
		}
		switch {
		case w.Window != "":
			if _, ok := p.Windows[w.Window]; !ok {
				return fmt.Errorf("refresh.windows[%d]: window %q is not declared under windows", i+1, w.Window)
			}
		case w.From != nil || w.To != nil:
			if w.From == nil || w.To == nil {
				return fmt.Errorf("refresh.windows[%d]: from and to must be given together", i+1)
			}
			if *w.From == *w.To {
				return fmt.Errorf("refresh.windows[%d]: from and to must differ", i+1)
			}
		default:
			return fmt.Errorf("refresh.windows[%d]: expected a window name or from and to", i+1)
		}
	}
	if err := p.validateRefreshSpans(); err != nil {
		return err
	}
	for i := range p.Triggers {
		if err := p.Triggers[i].validate(names); err != nil {
			return fmt.Errorf("trigger %d: %w", i+1, err)
		}
	}
	if p.Actions != nil {
		return fmt.Errorf("actions was removed: widget actions are gone (ADR 0224); remove it")
	}
	return nil
}

// validateWindows checks the named spans: their names, their edges and their
// weekdays.
func (p *Plan) validateWindows() error {
	for _, name := range slices.Sorted(maps.Keys(p.Windows)) {
		if !validName(name) {
			return fmt.Errorf("window %q: only a-z, 0-9 and -", name)
		}
		if name == "always" || name == "never" {
			return fmt.Errorf("window %q is a visibility, not a window; choose another name", name)
		}
		span := p.Windows[name]
		if span.From == nil || span.To == nil {
			return fmt.Errorf("window %s: from and to are required", name)
		}
		if *span.From == *span.To {
			return fmt.Errorf("window %s: from and to must differ", name)
		}
		for _, key := range span.Weekdays {
			if !weekdayKey(key) {
				return fmt.Errorf("window %s: unknown weekday %q; expected mon … sun", name, key)
			}
		}
	}
	return nil
}

// validateCoverage requires a visible page at every moment of the week. The
// parser proves it with a minute grid, because a plan without one would leave
// the device without a page (ADR 0192).
func (p *Plan) validateCoverage() error {
	optional := 0
	for _, pg := range p.Pages {
		if pg.Visible.Always() {
			return nil
		}
		if !pg.Visible.Never {
			optional++
		}
	}
	if optional == 0 {
		return fmt.Errorf("no page is ever visible; at least one page must be in the rotation")
	}
	var covered [7][24 * 60]bool
	for _, pg := range p.Pages {
		for _, name := range pg.Visible.Windows {
			span, ok := p.Windows[name]
			if !ok {
				continue // reported above
			}
			for day, key := range weekdays {
				for minute := range covered[day] {
					if span.containsMinute(minute, key) {
						covered[day][minute] = true
					}
				}
			}
		}
	}
	for day, key := range weekdays {
		for minute, ok := range covered[day] {
			if !ok {
				return fmt.Errorf("no page is visible at %s on %s; a window must cover it", clockString(Clock(minute)), key)
			}
		}
	}
	return nil
}

// validateRefreshSpans rejects two refresh windows that share a moment: the
// schedule must be unambiguous. Two visibility windows may overlap.
func (p *Plan) validateRefreshSpans() error {
	for i := range p.Refresh.Windows {
		for j := i + 1; j < len(p.Refresh.Windows); j++ {
			a, aok := p.span(p.Refresh.Windows[i])
			b, bok := p.span(p.Refresh.Windows[j])
			if !aok || !bok {
				continue
			}
			if spansOverlap(a, b) {
				return fmt.Errorf("refresh.windows[%d] and refresh.windows[%d] overlap", i+1, j+1)
			}
		}
	}
	return nil
}

// spansOverlap reports whether two spans share a minute of the week.
func spansOverlap(a, b Span) bool {
	if len(a.Weekdays) == 0 && len(b.Weekdays) == 0 {
		for minute := 0; minute < 24*60; minute++ {
			if a.containsMinute(minute, "") && b.containsMinute(minute, "") {
				return true
			}
		}
		return false
	}
	for _, key := range weekdays {
		for minute := 0; minute < 24*60; minute++ {
			if a.containsMinute(minute, key) && b.containsMinute(minute, key) {
				return true
			}
		}
	}
	return false
}

func (t *Trigger) validate(pages map[string]bool) error {
	if t.Page == "" {
		return fmt.Errorf("page missing")
	}
	if !pages[t.Page] {
		return fmt.Errorf("page %q is not in pages; a trigger only shows a page of the plan", t.Page)
	}
	if len(t.When) == 0 {
		return fmt.Errorf("when missing: a trigger needs at least one condition")
	}
	switch t.Show {
	case ShowAlways, ShowOnce:
	default:
		return fmt.Errorf("show %q: expected always or once", t.Show)
	}
	switch t.Alert {
	case AlertNever, AlertOnce, AlertRefresh:
	default:
		return fmt.Errorf("alert %q: expected never, once or refresh", t.Alert)
	}
	refs := map[string]bool{}
	for i := range t.When {
		cond := &t.When[i]
		if err := cond.validate(); err != nil {
			return fmt.Errorf("condition %d: %w", i+1, err)
		}
		if cond.Kind() != ConditionValue {
			continue
		}
		if refs[cond.Value] {
			return fmt.Errorf("duplicate condition %q", cond.Value)
		}
		refs[cond.Value] = true
	}
	return nil
}

func validName(s string) bool { return ident.Valid(s) }

// validRef reports whether s is "plugin/name" with valid names, as used by an
// action or a condition.
func validRef(s string) bool {
	plugin, name, ok := strings.Cut(s, "/")
	return ok && validName(plugin) && validName(name)
}

// checkKeys rejects a mapping key that the type does not know. A custom
// unmarshaler does not inherit the strict decoding of the file parser.
func checkKeys(v *yaml.Node, want ...string) error {
	for i := 0; i+1 < len(v.Content); i += 2 {
		key := v.Content[i].Value
		known := false
		for _, w := range want {
			if key == w {
				known = true
				break
			}
		}
		if !known {
			return fmt.Errorf("line %d: field %s not found in type plan", v.Content[i].Line, key)
		}
	}
	return nil
}

// hasKey reports whether a mapping node carries the key.
func hasKey(v *yaml.Node, key string) bool {
	for i := 0; i+1 < len(v.Content); i += 2 {
		if v.Content[i].Value == key {
			return true
		}
	}
	return false
}
