// Command calendar is a Paperboy plugin (ADR 0048, ADR 0049). It reads the
// calendars of a CalDAV account (iCloud, Nextcloud, Fastmail, ...) and
// optional iCalendar links or files in the background, keeps the events in
// memory and draws them as widgets: "agenda" lists the upcoming events,
// "month" is a month grid. Both have a text variant for character displays.
//
// The configuration comes from its section in paperboy.yaml:
//
//	plugins:
//	  calendar:
//	    command: [calendar]
//	    config:
//	      caldav: https://caldav.icloud.com
//	      user: me@icloud.com
//	      password: ${PAPERBOY_CALDAV_PASSWORD}
//	      calendars: [Privat]
//
// iCloud needs an app-specific password from account.apple.com.
package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// requestTimeout bounds one reading of all calendars.
const requestTimeout = 50 * time.Second

// icsSource is one configured iCalendar source: a link or a local file. An
// explicit name replaces the feed's X-WR-CALNAME and the fallback the source
// would get otherwise.
type icsSource struct {
	Name string
	URL  string
	File string
}

type options struct {
	caldav     string
	carddav    string
	user       string
	password   string
	calendars  []string
	birthdays  []string
	ics        []icsSource
	days       int
	maxEvents  int
	language   string
	location   *time.Location
	icsFiles   []icsSource
	holidays   []string
	refresh    time.Duration
	staleAfter time.Duration
}

func main() {
	plugin.Serve(&calendarPlugin{})
}

// configKeys are the keys of the plugin's config section.
var configKeys = map[string]plugin.Arg{
	"caldav":             {Order: 1, Type: "string", Description: "CalDAV server or calendar URL, e.g. https://caldav.icloud.com"},
	"carddav":            {Order: 2, Type: "string", Description: "CardDAV server for contact birthdays, e.g. https://contacts.icloud.com"},
	"user":               {Order: 3, Type: "string", Description: "CalDAV or CardDAV user name, for iCloud the Apple ID"},
	"password":           {Order: 4, Type: "string", Secret: true, Description: "CalDAV or CardDAV password; use ${VAR} to read it from the environment"},
	"calendars":          {Order: 5, Type: "list", Description: "CalDAV calendars to include by name; default all", Items: &plugin.Arg{Type: "string"}},
	"birthday_calendars": {Order: 6, Type: "list", Description: "calendars whose yearly events are birthdays; their titles carry the age", Items: &plugin.Arg{Type: "string"}},
	"ics": {Order: 7, Type: "list", Description: "iCalendar URLs (https:// or webcal://) as strings or {name, url} entries",
		Items: &plugin.Arg{Type: "one_of", OneOf: []plugin.Arg{
			{Type: "string", Title: "URL"},
			{Type: "object", Title: "Named entry", Fields: map[string]plugin.Arg{
				"name": {Type: "string", Description: "calendar name shown in widgets"},
				"url":  {Type: "string", Description: "iCalendar URL (https:// or webcal://)"},
			}},
		}}},
	"ics_files": {Order: 8, Type: "list", Description: "local iCalendar files as strings or {name, file} entries",
		Items: &plugin.Arg{Type: "one_of", OneOf: []plugin.Arg{
			{Type: "string", Title: "File"},
			{Type: "object", Title: "Named entry", Fields: map[string]plugin.Arg{
				"name": {Type: "string", Description: "calendar name shown in widgets"},
				"file": {Type: "string", Description: "path to a local iCalendar file"},
			}},
		}}},
	"holidays":    {Order: 9, Type: "list", Description: "German public holidays as DE or DE-<state> (ISO 3166-2), one code or a list", Items: &plugin.Arg{Type: "string"}},
	"days":        {Order: 10, Type: "int", Default: 14, Description: "days from today the agenda covers"},
	"max_events":  {Order: 11, Type: "int", Default: 200},
	"refresh":     {Order: 12, Type: "duration", Default: "15m", Description: "how often the calendars are read again"},
	"stale_after": {Order: 13, Type: "duration", Description: "maximum age of loaded data after a failed refresh before it answers an error; default 3 x refresh"},
}

// parseConfig turns the config section into options.
func parseConfig(cfg plugin.Values, language string, loc *time.Location) (options, plugin.ConfigErrors) {
	var o options
	if errs := plugin.CheckConfig(cfg, configKeys); len(errs) > 0 {
		return o, errs
	}
	var errs plugin.ConfigErrors
	o.caldav = cfg.String("caldav", "")
	o.carddav = cfg.String("carddav", "")
	o.user = cfg.String("user", "")
	o.password = cfg.String("password", "")
	o.calendars = cfg.Strings("calendars")
	o.birthdays = cfg.Strings("birthday_calendars")
	seen := map[string]bool{}
	ics, err := parseICSSources(cfg["ics"], "ics", "url", seen)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "ics", Message: err.Error()})
	}
	o.ics = ics
	icsFiles, err := parseICSSources(cfg["ics_files"], "ics_files", "file", seen)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "ics_files", Message: err.Error()})
	}
	o.icsFiles = icsFiles
	holidays, err := parseHolidayRegions(cfg["holidays"])
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "holidays", Message: err.Error()})
	}
	o.holidays = holidays
	o.days = cfg.Int("days", 14)
	o.maxEvents = cfg.Int("max_events", 200)
	refresh, refreshErr := cfg.Duration("refresh", 15*time.Minute)
	if refreshErr != nil {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: refreshErr.Error()})
	}
	staleDefault := 3 * refresh
	if refreshErr != nil {
		staleDefault = 45 * time.Minute
	}
	staleAfter, staleErr := cfg.Duration("stale_after", staleDefault)
	if staleErr != nil {
		errs = append(errs, plugin.ConfigError{Key: "stale_after", Message: staleErr.Error()})
	} else if refreshErr == nil && staleAfter < refresh {
		errs = append(errs, plugin.ConfigError{Key: "stale_after", Message: "must be at least refresh"})
	}
	o.refresh, o.staleAfter = refresh, staleAfter
	o.language, o.location = language, loc
	if len(errs) > 0 {
		return o, errs
	}
	if o.caldav == "" && o.carddav == "" && len(o.ics) == 0 && len(o.icsFiles) == 0 && len(o.holidays) == 0 {
		errs = append(errs, plugin.ConfigError{Message: "caldav, carddav, ics, ics_files or holidays is required"})
	}
	if o.caldav != "" || o.carddav != "" {
		if o.user == "" {
			errs = append(errs, plugin.ConfigError{Key: "user", Message: "is required for caldav or carddav"})
		}
		if o.password == "" {
			errs = append(errs, plugin.ConfigError{Key: "password", Message: "is required for caldav or carddav"})
		}
	}
	if o.caldav == "" && len(o.calendars) > 0 {
		errs = append(errs, plugin.ConfigError{Key: "calendars", Message: "calendars needs caldav"})
	}
	if o.days < 1 || o.days > 366 {
		errs = append(errs, plugin.ConfigError{Key: "days", Message: "must be within 1..366"})
	}
	if o.maxEvents < 1 {
		errs = append(errs, plugin.ConfigError{Key: "max_events", Message: "must be positive"})
	}
	if o.refresh < time.Minute {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: "must be at least 1m"})
	}
	return o, errs
}

// parseICSSources reads one iCalendar source list. An entry is a plain URL or
// file, or a {name, url}/{name, file} map with an explicit calendar name that
// wins over the feed's X-WR-CALNAME. The same name may appear only once across
// both lists, because the calendar filter matches it case-insensitively.
func parseICSSources(raw any, key, field string, seen map[string]bool) ([]icsSource, error) {
	if raw == nil {
		return nil, nil
	}
	var list []any
	switch v := raw.(type) {
	case string:
		list = []any{v}
	case []any:
		list = v
	default:
		return nil, fmt.Errorf("%s: expected a list of strings or {name, %s} entries", key, field)
	}
	out := make([]icsSource, 0, len(list))
	for i, item := range list {
		var value string
		var spec icsSource
		switch v := item.(type) {
		case string:
			value = strings.TrimSpace(v)
		case map[string]any:
			unknown := ""
			for k := range v {
				if k != "name" && k != field {
					unknown = k
					break
				}
			}
			if unknown != "" {
				return nil, fmt.Errorf("%s[%d]: unknown key %q", key, i, unknown)
			}
			spec.Name, _ = v["name"].(string)
			spec.Name = strings.TrimSpace(spec.Name)
			value, _ = v[field].(string)
			value = strings.TrimSpace(value)
		default:
			return nil, fmt.Errorf("%s[%d]: expected a string or {name, %s} entry", key, i, field)
		}
		if value == "" {
			return nil, fmt.Errorf("%s[%d]: %s is required", key, i, field)
		}
		if field == "url" {
			spec.URL = value
		} else {
			spec.File = value
		}
		if spec.Name != "" {
			name := strings.ToLower(spec.Name)
			if seen[name] {
				return nil, fmt.Errorf("%s[%d]: the name %q is used twice", key, i, spec.Name)
			}
			seen[name] = true
		}
		out = append(out, spec)
	}
	return out, nil
}

// collect reads all sources and builds the branch.
func collect(ctx context.Context, o options, c *client, now time.Time) (branch, []string, error) {
	local := now.In(o.location)
	from := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, o.location)
	to := from.AddDate(0, 0, o.days)
	z := newZones(o.location)

	var all []occurrence
	var warnings, names []string
	if o.caldav != "" {
		base, err := url.Parse(o.caldav)
		if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
			return branch{}, nil, fmt.Errorf("-caldav: invalid URL")
		}
		cals, err := c.discover(ctx, base)
		if err != nil {
			return branch{}, nil, err
		}
		cals, err = selectCalendars(cals, o.calendars)
		if err != nil {
			return branch{}, nil, err
		}
		for _, cal := range cals {
			raw, err := c.events(ctx, cal, from, to)
			if err != nil {
				return branch{}, nil, fmt.Errorf("calendar %q: %w", cal.Name, err)
			}
			names = append(names, cal.Name)
			if len(raw) == 0 {
				continue
			}
			roots, err := parseICS(raw)
			if err != nil {
				return branch{}, nil, fmt.Errorf("calendar %q: %w", cal.Name, err)
			}
			occ, warn := occurrences(roots, cal.Name, z, from, to)
			markBirthdays(occ, o.birthdays)
			markHolidays(occ, o.language)
			all = append(all, occ...)
			warnings = append(warnings, prefix(cal.Name, warn)...)
		}
	}
	if o.carddav != "" {
		base, err := url.Parse(o.carddav)
		if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
			return branch{}, nil, fmt.Errorf("-carddav: invalid URL")
		}
		books, err := c.discoverAddressbooks(ctx, base)
		if err != nil {
			return branch{}, nil, err
		}
		birthdays, warn, err := readBirthdays(ctx, c, books)
		if err != nil {
			return branch{}, nil, err
		}
		warnings = append(warnings, warn...)
		source := contactsCalendar(o.language)
		names = append(names, source)
		all = append(all, birthdayOccurrences(birthdays, source, from, to, o.location)...)
	}
	// ICS links are third-party feeds and never receive the CalDAV or CardDAV
	// app password, even when the link points at the same host. Keep the HTTP
	// transport of the supplied client so proxies and tests behave alike.
	plain := newClient("", "")
	plain.http = c.http
	for _, src := range o.ics {
		raw, err := plain.fetchICS(ctx, src.URL)
		if err != nil {
			return branch{}, nil, fmt.Errorf("iCalendar link: %w", err)
		}
		roots, err := parseICS(raw)
		if err != nil {
			return branch{}, nil, fmt.Errorf("iCalendar link: %w", err)
		}
		name := src.Name
		if name == "" {
			name = calendarName(roots, src.URL)
		}
		names = append(names, name)
		occ, warn := occurrences(roots, name, z, from, to)
		markBirthdays(occ, o.birthdays)
		markHolidays(occ, o.language)
		all = append(all, occ...)
		warnings = append(warnings, prefix(name, warn)...)
	}
	for _, src := range o.icsFiles {
		raw, err := os.ReadFile(src.File)
		if err != nil {
			return branch{}, nil, err
		}
		roots, err := parseICS(raw)
		if err != nil {
			return branch{}, nil, fmt.Errorf("%s: %w", src.File, err)
		}
		name := src.Name
		if name == "" {
			name = calendarName(roots, src.File)
		}
		names = append(names, name)
		occ, warn := occurrences(roots, name, z, from, to)
		markBirthdays(occ, o.birthdays)
		markHolidays(occ, o.language)
		all = append(all, occ...)
		warnings = append(warnings, prefix(name, warn)...)
	}
	if len(o.holidays) > 0 {
		names = append(names, holidayCalendarName(o.language))
		all = append(all, holidayOccurrences(o.holidays, from, to, o.location, o.language)...)
	}
	for tzid := range z.unknown {
		warnings = append(warnings, fmt.Sprintf("unknown timezone %q, using %s", tzid, o.location))
	}
	if err := checkBirthdayCalendars(o.birthdays, names); err != nil {
		return branch{}, nil, err
	}
	sort.Strings(warnings)
	sortOccurrences(all)
	if len(all) > o.maxEvents {
		all = all[:o.maxEvents]
	}
	return buildBranch(all, names, from, o.days, now, o.location, o.language), warnings, nil
}

func prefix(name string, list []string) []string {
	out := make([]string, len(list))
	for i, w := range list {
		out[i] = fmt.Sprintf("calendar %q: %s", name, w)
	}
	return out
}

// selectCalendars keeps the requested calendars by display name (case
// insensitive); a name that does not exist is an error, so a renamed
// calendar does not silently disappear from the display.
func selectCalendars(all []calendarRef, wanted []string) ([]calendarRef, error) {
	if len(wanted) == 0 {
		return all, nil
	}
	var out []calendarRef
	for _, w := range wanted {
		found := false
		for _, c := range all {
			if strings.EqualFold(c.Name, strings.TrimSpace(w)) {
				out = append(out, c)
				found = true
			}
		}
		if !found {
			var names []string
			for _, c := range all {
				names = append(names, c.Name)
			}
			return nil, fmt.Errorf("calendar %q not found; available: %s", w, strings.Join(names, ", "))
		}
	}
	return out, nil
}

// checkBirthdayCalendars verifies that every configured birthday calendar is
// among the loaded ones, so a renamed calendar does not silently drop the ages.
func checkBirthdayCalendars(wanted, names []string) error {
	for _, w := range wanted {
		found := false
		for _, n := range names {
			if strings.EqualFold(strings.TrimSpace(w), n) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("birthday calendar %q not found; available: %s", w, strings.Join(names, ", "))
		}
	}
	return nil
}

func calendarName(roots []*component, link string) string {
	for _, r := range roots {
		if p, ok := r.prop("X-WR-CALNAME"); ok && strings.TrimSpace(p.Value) != "" {
			return strings.TrimSpace(unescapeText(p.Value))
		}
	}
	if u, err := url.Parse(link); err == nil && u.Host != "" {
		return u.Host
	}
	return "calendar"
}

// ---- document branch ----

// branch is the value of the calendar branch. "updated" is the run time.
type branch struct {
	Updated   string   `json:"updated"`
	From      string   `json:"from"`
	To        string   `json:"to"`
	Calendars []string `json:"calendars"`
	Events    []event  `json:"events"`
	Days      []day    `json:"days"`
}

// event is one appointment. start and end are RFC 3339 in UTC like the other
// providers; date and end_date are local calendar days (end_date inclusive),
// so templates can group without timezone arithmetic.
type event struct {
	Start    string `json:"start"`
	End      string `json:"end"`
	First    string `json:"first,omitempty"`
	AllDay   bool   `json:"all_day"`
	Date     string `json:"date"`
	EndDate  string `json:"end_date"`
	Title    string `json:"title"`
	Location string `json:"location,omitempty"`
	Calendar string `json:"calendar"`
	Birthday bool   `json:"birthday,omitempty"`
	Holiday  bool   `json:"holiday,omitempty"`
}

type day struct {
	Date   string  `json:"date"`
	Label  string  `json:"label"`
	Events []event `json:"events"`
}

func buildBranch(list []occurrence, names []string, from time.Time, days int, now time.Time, loc *time.Location, language string) branch {
	if names == nil {
		names = []string{}
	}
	b := branch{
		Updated:   now.UTC().Format(time.RFC3339),
		From:      from.UTC().Format(time.RFC3339),
		To:        from.AddDate(0, 0, days).UTC().Format(time.RFC3339),
		Calendars: names,
		Events:    []event{},
	}
	for _, o := range list {
		b.Events = append(b.Events, toEvent(o, loc, language))
	}
	for i := range days {
		dayStart := from.AddDate(0, 0, i)
		dayEnd := from.AddDate(0, 0, i+1)
		d := day{Date: dayStart.Format("2006-01-02"), Label: weekday(dayStart, language), Events: []event{}}
		for j, o := range list {
			if o.Start.Before(dayEnd) && (o.End.After(dayStart) || (o.End.Equal(o.Start) && !o.Start.Before(dayStart))) {
				d.Events = append(d.Events, b.Events[j])
			}
		}
		b.Days = append(b.Days, d)
	}
	return b
}

func toEvent(o occurrence, loc *time.Location, language string) event {
	title := o.Title
	if title == "" {
		title = "(no title)"
		if language == "de" {
			title = "(ohne Titel)"
		}
	}
	first := o.First
	if first.IsZero() {
		first = o.Start
	}
	e := event{
		Start:    o.Start.UTC().Format(time.RFC3339),
		End:      o.End.UTC().Format(time.RFC3339),
		First:    first.UTC().Format(time.RFC3339),
		AllDay:   o.AllDay,
		Title:    title,
		Location: o.Location,
		Calendar: o.Calendar,
		Birthday: o.Birthday,
		Holiday:  o.Holiday,
	}
	if o.AllDay {
		// All-day events are dates, not instants: they start at local
		// midnight of the configured timezone.
		s := time.Date(o.Start.Year(), o.Start.Month(), o.Start.Day(), 0, 0, 0, 0, loc)
		end := time.Date(o.End.Year(), o.End.Month(), o.End.Day(), 0, 0, 0, 0, loc)
		e.Start = s.UTC().Format(time.RFC3339)
		e.End = end.UTC().Format(time.RFC3339)
		e.First = time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, loc).UTC().Format(time.RFC3339)
		e.Date = s.Format("2006-01-02")
		e.EndDate = end.AddDate(0, 0, -1).Format("2006-01-02")
		return e
	}
	start, end := o.Start.In(loc), o.End.In(loc)
	e.First = first.In(loc).Format(time.RFC3339)
	e.Date = start.Format("2006-01-02")
	last := end
	if end.After(start) {
		last = end.Add(-time.Nanosecond)
	}
	e.EndDate = last.Format("2006-01-02")
	return e
}

var weekdayNames = map[string][7]string{
	"de": {"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"},
	"en": {"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"},
}

func weekday(t time.Time, language string) string {
	names, ok := weekdayNames[language]
	if !ok {
		names = weekdayNames["en"]
	}
	return names[int(t.Weekday())]
}
