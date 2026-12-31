// Command countdown is a Paperboy plugin (ADR 0049) that shows how many days
// are left until a date and, when the widget names a reference date, a bar or
// a ring for the part of the span that has passed. A target with a time of day
// counts hours and minutes once less than a day is left. A style draws the
// value as tally marks, a ring, seven-segment digits or a launch countdown.
//
// Date, label and reference live in the widget's args, so one page may show
// several countdowns:
//
//	plugins:
//	  countdown: {}
//
//	pages/weihnachten.yaml:
//	  cells:
//	    - { at: [0, 0], span: [3, 2], widget: countdown/countdown,
//	        args: { label: Weihnachten, date: "12-24", since: "01-01" } }
package main

import (
	"fmt"
	"image"
	"math"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

func main() { plugin.Serve(countdown{}) }

// countdown implements plugin.Handler.
type countdown struct{}

var _ plugin.Handler = countdown{}

const (
	styleText    = "text"
	styleMarks   = "marks"
	styleRing    = "ring"
	styleDigital = "digital"
	styleLaunch  = "launch"
)

var widgetArgs = map[string]plugin.Arg{
	"date": {
		Type: "string", Required: true,
		Description: "target date: YYYY-MM-DD, YYYY-MM-DDTHH:MM, or MM-DD for a date that repeats every year",
	},
	"label": {
		Type:        "string",
		Description: "text above the number; optional",
	},
	"since": {
		Type:        "string",
		Description: "reference date for the progress bar or ring: YYYY-MM-DD, YYYY-MM-DDTHH:MM, or MM-DD for the occurrence before date; without it there is no bar and no ring",
	},
	"style": {
		Type: "string", Default: styleText,
		Description: "how the widget shows the countdown: text, marks as groups of five, ring with the passed share, digital as seven-segment digits, or launch as seven-segment console digits with T- minus; ring needs since",
		Enum:        []any{styleText, styleMarks, styleRing, styleDigital, styleLaunch},
	},
}

// valueArgs are the arguments the values read (ADR 0120). The label is not
// one of them: the page puts its own label in front of the value. A request
// carries one argument set, so the check allows both keys.
var valueArgs = map[string]plugin.Arg{
	"date":  widgetArgs["date"],
	"since": widgetArgs["since"],
}

func (countdown) Describe() plugin.Description {
	dateArg := map[string]plugin.Arg{"date": widgetArgs["date"]}
	percentArgs := valueArgs
	return plugin.Description{
		Title:   "Countdown",
		Version: version(),
		// A countdown is all arguments, so its values read the date and the
		// reference of the cell (ADR 0111, 0120).
		Values: []plugin.ValueSpec{
			{Name: "value", Title: "Days left", Type: plugin.ValueText, Args: dateArg},
			{Name: "target", Title: "Target date", Type: plugin.ValueTimestamp, Args: dateArg},
			{Name: "days", Title: "Calendar days left", Type: plugin.ValueNumber, Args: dateArg},
			{Name: "percent", Title: "Passed share", Type: plugin.ValueNumber, Unit: "%", Precision: 0, Args: percentArgs},
		},
		Widgets: []plugin.WidgetInfo{{
			Widget: "countdown",
			Title:  "Days to a date",
			Kinds:  []string{plugin.KindImage},
			Args:   widgetArgs,
		}},
	}
}

// Configure accepts an empty config section: everything a countdown needs is
// a widget argument.
func (countdown) Configure(plugin.Values, *plugin.Request) error { return nil }

// ValidateConfig accepts an empty config section (ADR 0267).
func (countdown) ValidateConfig(plugin.Values, *plugin.Request) error { return nil }

// args is one widget's arguments with the dates resolved for the request.
type args struct {
	label  string
	style  string
	target time.Time
	yearly bool // the target repeats every year
	timed  bool // the target names a time of day
	since  time.Time
	bar    bool // a reference date is set, so the widget draws a bar or ring
	now    time.Time
	loc    *time.Location
}

// state is what one widget shows at the request time.
type state struct {
	passed   bool
	today    bool
	days     int           // calendar days to a date-only target, negative after it
	timed    bool          // less than a day is left to a target with a time
	remain   time.Duration // to a target with a time
	fraction float64       // passed part of the span, 0..1; only with a reference
	bar      bool
}

func parseArgs(req *plugin.Request, w plugin.WidgetRequest) (*args, error) {
	a := w.Arg()
	if err := a.Check(widgetArgs); err != nil {
		return nil, err
	}
	loc := req.Location()
	out := &args{
		label: strings.TrimSpace(a.String("label", "")),
		style: a.String("style", styleText),
		now:   req.Now.In(loc),
		loc:   loc,
	}
	target, yearly, timed, err := parseDate(strings.TrimSpace(a.String("date", "")), out.now, loc)
	if err != nil {
		return nil, err
	}
	out.target, out.yearly, out.timed = target, yearly, timed
	if s := strings.TrimSpace(a.String("since", "")); s != "" {
		since, err := parseSince(s, target, loc)
		if err != nil {
			return nil, err
		}
		if !since.Before(target) {
			return nil, fmt.Errorf("since must be before date")
		}
		out.since, out.bar = since, true
	}
	if out.style == styleRing && !out.bar {
		return nil, fmt.Errorf("style: %q needs since", styleRing)
	}
	return out, nil
}

// parseDate resolves the date argument in loc. A date without a year repeats
// every year: the result is its next occurrence, today included.
func parseDate(s string, now time.Time, loc *time.Location) (t time.Time, yearly, timed bool, err error) {
	if s != "" {
		if v, err := time.ParseInLocation("2006-01-02T15:04", s, loc); err == nil {
			return v, false, true, nil
		}
		if v, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
			return v, false, false, nil
		}
		if md, err := time.Parse("01-02", s); err == nil {
			y, _, _ := now.Date()
			v := time.Date(y, md.Month(), md.Day(), 0, 0, 0, 0, loc)
			if daysBetween(now, v) < 0 {
				v = v.AddDate(1, 0, 0)
			}
			return v, true, false, nil
		}
	}
	return time.Time{}, false, false, fmt.Errorf("date: expected YYYY-MM-DD, YYYY-MM-DDTHH:MM or MM-DD, got %q", s)
}

// parseSince resolves the since argument. A date without a year is the
// occurrence before the target, so a yearly "01-01" measures the current
// cycle of a yearly target.
func parseSince(s string, target time.Time, loc *time.Location) (time.Time, error) {
	if v, err := time.ParseInLocation("2006-01-02T15:04", s, loc); err == nil {
		return v, nil
	}
	if v, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
		return v, nil
	}
	if md, err := time.Parse("01-02", s); err == nil {
		v := time.Date(target.Year(), md.Month(), md.Day(), 0, 0, 0, 0, loc)
		if !v.Before(target) {
			v = v.AddDate(-1, 0, 0)
		}
		return v, nil
	}
	return time.Time{}, fmt.Errorf("since: expected YYYY-MM-DD, YYYY-MM-DDTHH:MM or MM-DD, got %q", s)
}

// daysBetween counts calendar days from a to b, so a DST change does not
// shift a count.
func daysBetween(a, b time.Time) int {
	return int((dayStart(b) - dayStart(a)) / 86400)
}

// dayStart is the midnight of t's calendar day as a Unix time in UTC; the
// zone is irrelevant because only the difference of two of them is used.
func dayStart(t time.Time) int64 {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix()
}

func (a *args) evaluate() state {
	st := state{bar: a.bar}
	if a.timed {
		st.remain = a.target.Sub(a.now)
		st.passed = st.remain <= 0
		st.timed = !st.passed && st.remain < 24*time.Hour
		if !st.passed && !st.timed {
			st.days = daysBetween(a.now, a.target)
		}
	} else {
		st.days = daysBetween(a.now, a.target)
		st.today = st.days == 0
		st.passed = st.days < 0
	}
	if a.bar {
		span := a.target.Sub(a.since)
		st.fraction = math.Min(math.Max(float64(a.now.Sub(a.since))/float64(span), 0), 1)
	}
	return st
}

// Values answers the declared values of a text page (ADR 0111, 0120). The
// page names the date and the reference in the value arguments; without a
// date a countdown has no target. The label is the cell's.
func (countdown) Values(req *plugin.Request) (map[string]plugin.Value, error) {
	if err := req.ValueArgs.Check(valueArgs); err != nil {
		return nil, err
	}
	a, err := parseArgs(req, plugin.WidgetRequest{Widget: "countdown", Args: req.ValueArgs})
	if err != nil {
		return nil, err
	}
	st := a.evaluate()
	dash := plugin.TextValue("\u2013")
	out := make(map[string]plugin.Value, len(req.Values))
	for _, name := range req.Values {
		switch name {
		case "value":
			out[name] = plugin.TextValue(a.value(req, st))
		case "target":
			out[name] = plugin.TimestampValue(a.target)
		case "days":
			out[name] = plugin.NumberValue(float64(st.days))
		case "percent":
			if !st.bar {
				out[name] = dash
				continue
			}
			out[name] = plugin.NumberValue(math.Round(st.fraction * 100))
		default:
			return nil, fmt.Errorf("%w %q", plugin.ErrUnknownValue, name)
		}
	}
	return out, nil
}

// MaxAge ends at the next change of the shown value: the next local midnight,
// the next 24-hour day boundary of a launch countdown, or 30 seconds while
// minutes count down.
func (countdown) MaxAge(req *plugin.Request) time.Duration {
	loc := req.Location()
	now := req.Now.In(loc)
	midnight := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc).Sub(now)
	var asks []plugin.WidgetRequest
	for _, w := range req.Widgets {
		if w.Widget == "countdown" {
			asks = append(asks, w)
		}
	}
	if len(req.Values) > 0 {
		asks = append(asks, plugin.WidgetRequest{Widget: "countdown", Args: req.ValueArgs})
	}
	d, found := time.Duration(0), false
	for _, w := range asks {
		a, err := parseArgs(req, w)
		if err != nil {
			continue
		}
		st := a.evaluate()
		next := midnight
		switch {
		case st.timed || a.launchCountsUp(st):
			next = 30 * time.Second
		case a.style == styleLaunch && st.passed && a.timed:
			next = a.nextLaunchDayBoundary().Sub(now)
		}
		if next <= 0 {
			continue
		}
		if !found || next < d {
			d, found = next, true
		}
	}
	if !found {
		d = midnight
	}
	return max(d, time.Second)
}

// nextLaunchDayBoundary is when a launch countdown that counts full 24-hour
// days after a timed target advances to the next day number.
func (a *args) nextLaunchDayBoundary() time.Time {
	elapsed := max(a.now.Sub(a.target), 0)
	days := int(elapsed / (24 * time.Hour))
	return a.target.Add(time.Duration(days+1) * 24 * time.Hour)
}

// launchCountsUp reports whether a launch style shows T+HH:MM after a timed
// target. Those minutes stay current, so the widget refreshes like a timed
// countdown.
func (a *args) launchCountsUp(st state) bool {
	return a.style == styleLaunch && st.passed && a.timed && a.now.Sub(a.target) < 24*time.Hour
}

func (countdown) Render(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	if w.Widget != "countdown" {
		return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
	}
	a, err := parseArgs(req, w)
	if err != nil {
		return err
	}
	return draw(a, req, w, img)
}

// dateText is the target date below the bar; a date without a year repeats,
// so it shows no year.
func (a *args) dateText(req *plugin.Request) string {
	t := a.target.In(a.loc)
	if req.Lang() == "en" {
		switch {
		case a.yearly && a.timed:
			return t.Format("Jan 2, 15:04")
		case a.yearly:
			return t.Format("Jan 2")
		case a.timed:
			return t.Format("Jan 2, 2006 15:04")
		}
		return t.Format("Jan 2, 2006")
	}
	switch {
	case a.yearly && a.timed:
		return t.Format("2.1. 15:04")
	case a.yearly:
		return t.Format("2.1.")
	case a.timed:
		return t.Format("2.1.2006 15:04")
	}
	return t.Format("2.1.2006")
}
