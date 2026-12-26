// Command timetable is a Paperboy plugin (ADR 0049) that shows a school
// timetable from static configuration. A timetable is a repeating weekly
// pattern, not a list of appointments, so the subjects live in
// config/plugins/timetable.yaml instead of a calendar (ADR 0199):
//
//	config:
//	  children:
//	    anna:
//	      periods: ["08:00", "08:45", "09:45"]
//	      week:
//	        mon: [Mathe, Deutsch, Englisch]
//	        tue: [Bio, Chemie, Mathe]
//
// The plugin offers the widget "week" and the values "today" and "tomorrow".
package main

import (
	"errors"
	"fmt"
	"image"
	"sort"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

func main() {
	plugin.Serve(&timetable{})
}

// defaultDuration is the length of one period in minutes when the config does
// not name another one. It decides which period is current.
const defaultDuration = 45

// timetable implements plugin.Handler and plugin.Valuer.
type timetable struct {
	children map[string]*child
	names    []string

	loc  *time.Location
	lang string
	now  time.Time
}

// child is one timetable: the start times of the periods and the subjects of
// the week.
type child struct {
	periods  []string // start times "15:04", ascending
	minutes  []int    // the same as minutes since midnight
	duration int      // length of one period in minutes
	week     [7][]string
}

// dayKeys are the keys of the week map, Monday first.
var dayKeys = [7]string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

// dayIndex maps a day key to the index of the week, Monday = 0.
func dayIndex(s string) int {
	s = strings.ToLower(strings.TrimSpace(s))
	for i, key := range dayKeys {
		if s == key {
			return i
		}
	}
	return -1
}

// weekdayIndex is the index of t in the week, Monday = 0.
func weekdayIndex(t time.Time) int {
	return (int(t.Weekday()) + 6) % 7
}

// configKeys are the keys of the plugin's config section.
var configKeys = map[string]plugin.Arg{
	"children": {
		Order:       1,
		Type:        "map",
		Description: "one entry per child; each entry carries periods, duration and week, see the plugin page",
		Values: &plugin.Arg{Type: "object", Fields: map[string]plugin.Arg{
			"periods": {
				Type: "list", Required: true,
				Description: "start times of the lessons as HH:MM, ascending and without overlap",
				Items:       &plugin.Arg{Type: "string"},
			},
			"duration": {
				Type: "duration", Default: "45m",
				Description: "length of one lesson, 20m to 3h",
			},
			"week": {
				Type: "map", Required: true,
				Description: "days from mon to sun, each a list of subjects",
				Values:      &plugin.Arg{Type: "list", Items: &plugin.Arg{Type: "string"}},
			},
		}},
	},
}

// Describe reports the widgets, values and config keys.
func (p *timetable) Describe() plugin.Description {
	child := p.childArg()
	week := map[string]plugin.Arg{
		"child": child,
		"days":  {Type: "int", Default: 5, Description: "day columns from the start day, 1 to 7 (clamped)"},
		"start": {Type: "string", Default: "mon", Description: "first day: mon..sun or today",
			Enum: []any{"mon", "tue", "wed", "thu", "fri", "sat", "sun", "today"}},
		"end":   {Type: "bool", Default: true, Description: "show the end of the last lesson below the grid"},
		"times": {Type: "string", Default: "start", Description: "gutter: start time only, or start and end", Enum: []any{"start", "range"}},
		"breaks": {Type: "bool", Default: true,
			Description: "show breaks as gray bars; turn them off when the gutter shows the end times"},
	}
	values := map[string]plugin.Arg{"child": child}
	image := []string{plugin.KindImage}
	return plugin.Description{
		Title:   "Timetable",
		Version: version(),
		Config:  configKeys,
		Values: []plugin.ValueSpec{
			{Name: "today", Title: "Today's timetable", Type: plugin.ValueText, Args: values},
			{Name: "tomorrow", Title: "Tomorrow's timetable", Type: plugin.ValueText, Args: values},
		},
		Widgets: []plugin.WidgetInfo{
			{
				Widget: "week", Title: "Week grid", Kinds: image,
				MinWidth: 320, MinHeight: 160,
				Args: week,
			},
		},
	}
}

// childArg offers the configured children as a choice. Without a value the
// plugin uses the first child in name order, so a new cell renders before the
// operator picks one.
func (p *timetable) childArg() plugin.Arg {
	arg := plugin.Arg{Type: "string", Description: "the child, as configured; default the first child in name order"}
	if len(p.names) > 0 {
		names := make([]any, len(p.names))
		for i, name := range p.names {
			names[i] = name
		}
		arg.Enum = names
		arg.EnumLabels = map[string]string{"": "default (" + p.names[0] + ")"}
		arg.Default = p.names[0]
	}
	return arg
}

// Configure reads the config section. The timetables are static, so nothing
// loads in the background.
func (p *timetable) Configure(cfg plugin.Values, req *plugin.Request) error {
	if errs := validateTimetableConfig(cfg); len(errs) > 0 {
		return errs
	}
	children, _ := parseChildren(cfg["children"])
	p.children = children
	p.names = make([]string, 0, len(children))
	for name := range children {
		p.names = append(p.names, name)
	}
	sort.Strings(p.names)
	return nil
}

func parseChildren(v any) (map[string]*child, error) {
	raw, ok := v.(map[string]any)
	if !ok || len(raw) == 0 {
		return nil, errors.New(`children: expected a map of child names, e.g. "anna: {periods: [...], week: {...}}"`)
	}
	out := make(map[string]*child, len(raw))
	for name, entry := range raw {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, errors.New("children: an empty child name")
		}
		m, ok := entry.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("children.%s: expected a map with periods and week", name)
		}
		if _, exists := out[name]; exists {
			return nil, fmt.Errorf("children: duplicate child name %q", name)
		}
		if err := checkKeys(m, "periods", "duration", "week"); err != nil {
			return nil, fmt.Errorf("children.%s: %w", name, err)
		}
		c, err := parseChild(m)
		if err != nil {
			return nil, fmt.Errorf("children.%s: %w", name, err)
		}
		out[name] = c
	}
	return out, nil
}

func parseChild(m map[string]any) (*child, error) {
	periods, minutes, err := parsePeriods(m["periods"])
	if err != nil {
		return nil, err
	}
	c := &child{periods: periods, minutes: minutes, duration: defaultDuration}
	if v, ok := m["duration"]; ok {
		s, ok := v.(string)
		if !ok {
			return nil, errors.New(`duration: expected a duration such as "45m"`)
		}
		d, err := time.ParseDuration(s)
		if err != nil {
			return nil, fmt.Errorf("duration: %w", err)
		}
		if d < 20*time.Minute || d > 3*time.Hour {
			return nil, errors.New("duration: expected 20m to 3h")
		}
		c.duration = int(d / time.Minute)
	}
	for i := 1; i < len(minutes); i++ {
		if minutes[i] < minutes[i-1]+c.duration {
			return nil, fmt.Errorf("periods: %s starts before %s ends", periods[i], periods[i-1])
		}
	}
	raw, ok := m["week"].(map[string]any)
	if !ok || len(raw) == 0 {
		return nil, errors.New("week: expected a map from mon..sun to the subjects")
	}
	for key, v := range raw {
		day := dayIndex(key)
		if day < 0 {
			return nil, fmt.Errorf("week: unknown day %q; use %s", key, strings.Join(dayKeys[:], ", "))
		}
		list, ok := v.([]any)
		if !ok {
			return nil, fmt.Errorf("week.%s: expected a list of subjects", key)
		}
		if len(list) > len(periods) {
			return nil, fmt.Errorf("week.%s: %d subjects but only %d periods", key, len(list), len(periods))
		}
		subs := make([]string, len(list))
		for i, e := range list {
			if e == nil {
				continue
			}
			s, ok := e.(string)
			if !ok {
				return nil, fmt.Errorf("week.%s: subject %d: expected a string", key, i+1)
			}
			subs[i] = parseSubject(s)
		}
		c.week[day] = subs
	}
	return c, nil
}

// parseSubject reads a subject. A literal \n starts a new line, and leading
// and trailing empty lines go away.
func parseSubject(s string) string {
	s = strings.ReplaceAll(s, `\n`, "\n")
	parts := strings.Split(s, "\n")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	for len(parts) > 0 && parts[0] == "" {
		parts = parts[1:]
	}
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, "\n")
}

func parsePeriods(v any) ([]string, []int, error) {
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return nil, nil, errors.New(`periods: expected a non-empty list of times such as "08:00"`)
	}
	periods := make([]string, len(list))
	minutes := make([]int, len(list))
	for i, e := range list {
		s, ok := e.(string)
		if !ok {
			return nil, nil, fmt.Errorf("periods: entry %d: expected a time such as \"08:00\"", i+1)
		}
		t, err := time.Parse("15:04", strings.TrimSpace(s))
		if err != nil {
			return nil, nil, fmt.Errorf("periods: %q is not a time such as \"08:00\"", s)
		}
		m := t.Hour()*60 + t.Minute()
		if i > 0 && m <= minutes[i-1] {
			return nil, nil, errors.New("periods: times must be in ascending order")
		}
		periods[i], minutes[i] = t.Format("15:04"), m
	}
	return periods, minutes, nil
}

func checkKeys(m map[string]any, allowed ...string) error {
	known := make(map[string]bool, len(allowed))
	for _, key := range allowed {
		known[key] = true
	}
	var unknown []string
	for key := range m {
		if !known[key] {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)
	return fmt.Errorf("unknown keys: %s; allowed: %s", strings.Join(unknown, ", "), strings.Join(allowed, ", "))
}

// Prepare reads the request's language, timezone and time.
func (p *timetable) Prepare(req *plugin.Request) error {
	p.loc = req.Location()
	p.lang = req.Lang()
	p.now = req.Now
	if p.now.IsZero() {
		p.now = time.Now()
	}
	return nil
}

// Render draws one widget.
func (p *timetable) Render(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	switch w.Widget {
	case "week":
		return p.week(req, w, img)
	default:
		return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
	}
}

// childFor reads the widget's or value's child argument. An empty argument
// selects the first child in name order, so the editor's default renders.
func (p *timetable) childFor(v plugin.Values) (*child, error) {
	name := strings.TrimSpace(v.String("child", ""))
	if name == "" {
		if len(p.names) == 0 {
			return nil, errors.New("no children are configured")
		}
		name = p.names[0]
	}
	c, ok := p.children[name]
	if !ok {
		return nil, fmt.Errorf("child %q not found; configured: %s", name, strings.Join(p.names, ", "))
	}
	return c, nil
}

// valueArgs are the arguments the values read.
func (p *timetable) valueArgs() map[string]plugin.Arg {
	return map[string]plugin.Arg{"child": p.childArg()}
}

// Values answers the text page values with one line per period.
func (p *timetable) Values(req *plugin.Request) (map[string]plugin.Value, error) {
	if err := req.ValueArgs.Check(p.valueArgs()); err != nil {
		return nil, err
	}
	c, err := p.childFor(req.ValueArgs)
	if err != nil {
		return nil, err
	}
	now := p.now.In(p.loc)
	out := make(map[string]plugin.Value, len(req.Values))
	for _, name := range req.Values {
		switch name {
		case "today":
			out[name] = plugin.TextValue(strings.Join(p.dayLines(c, 0, now), "\n"))
		case "tomorrow":
			out[name] = plugin.TextValue(strings.Join(p.dayLines(c, 1, now), "\n"))
		default:
			return nil, fmt.Errorf("%w %q", plugin.ErrUnknownValue, name)
		}
	}
	return out, nil
}

// MaxAge ends at the next period boundary or at local midnight, when the
// current lesson and the day heading change.
func (p *timetable) MaxAge(req *plugin.Request) time.Duration {
	now, next := p.nextBoundary(req, nil)
	return max(next.Sub(now), time.Second)
}

// nextBoundary returns the request clock in loc and the next period start or
// end, or local midnight. With a non-nil child only its periods count.
func (p *timetable) nextBoundary(req *plugin.Request, only *child) (time.Time, time.Time) {
	loc := req.Location()
	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}
	now = now.In(loc)
	next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc)
	children := []*child{}
	if only != nil {
		children = append(children, only)
	} else {
		for _, c := range p.children {
			children = append(children, c)
		}
	}
	for _, c := range children {
		for _, start := range c.minutes {
			at := time.Date(now.Year(), now.Month(), now.Day(), 0, start, 0, 0, loc)
			for _, boundary := range []time.Time{at, at.Add(time.Duration(c.duration) * time.Minute)} {
				if boundary.After(now) && boundary.Before(next) {
					next = boundary
				}
			}
		}
	}
	return now, next
}

// NextChange reports the period boundary or local midnight the selected child
// changes at (ADR 0265). A device wakes then instead of waiting for the plan
// ceiling.
func (p *timetable) NextChange(req *plugin.Request, w plugin.WidgetRequest) time.Time {
	c, err := p.childFor(w.Arg())
	if err != nil {
		return time.Time{}
	}
	_, next := p.nextBoundary(req, c)
	return next
}

// text picks the German or the English wording.
func (p *timetable) text(de, en string) string {
	if p.lang == "de" {
		return de
	}
	return en
}
