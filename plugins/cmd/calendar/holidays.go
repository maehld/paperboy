package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// germanStates are the ISO 3166-2 state codes of Germany, in the order the
// error message lists them.
var germanStates = []string{"BW", "BY", "BE", "BB", "HB", "HH", "HE", "MV", "NI", "NW", "RP", "SL", "SN", "ST", "SH", "TH"}

// holidayCalendarName is the calendar name the computed holidays appear under.
func holidayCalendarName(language string) string {
	if language == "de" {
		return "Feiertage"
	}
	return "Holidays"
}

// parseHolidayRegions reads the holidays option: DE for nationwide holidays, or
// one or more DE-<state> codes (ISO 3166-2) as a string or a list.
func parseHolidayRegions(raw any) ([]string, error) {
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
		return nil, fmt.Errorf("holidays: expected DE or a DE-<state> code, or a list of them")
	}
	var out []string
	for i, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("holidays[%d]: expected a string", i)
		}
		region := strings.ToUpper(strings.TrimSpace(s))
		if region == "" {
			return nil, fmt.Errorf("holidays[%d]: region is required", i)
		}
		if region != "DE" {
			state, ok := strings.CutPrefix(region, "DE-")
			if !ok || !slices.Contains(germanStates, state) {
				return nil, fmt.Errorf("holidays[%d]: %q is not DE or DE-<state> with one of %s", i, strings.TrimSpace(s), strings.Join(germanStates, ", "))
			}
		}
		if slices.Contains(out, region) {
			return nil, fmt.Errorf("holidays[%d]: the region %q is used twice", i, region)
		}
		out = append(out, region)
	}
	if len(out) > 1 && slices.Contains(out, "DE") {
		return nil, fmt.Errorf("holidays: DE cannot be combined with state codes")
	}
	return out, nil
}

// holidayRule is one holiday. states is empty for a nationwide holiday; from
// and to limit the years when the rule applies (0 = open).
type holidayRule struct {
	de, en string
	states []string
	from   int
	to     int
	date   func(year int, loc *time.Location) time.Time
}

var holidayRules = []holidayRule{
	{de: "Neujahr", en: "New Year's Day", date: fixedHoliday(time.January, 1)},
	{de: "Heilige Drei Könige", en: "Epiphany", states: []string{"BW", "BY", "ST"}, date: fixedHoliday(time.January, 6)},
	{de: "Internationaler Frauentag", en: "International Women's Day", states: []string{"BE"}, from: 2019, date: fixedHoliday(time.March, 8)},
	{de: "Internationaler Frauentag", en: "International Women's Day", states: []string{"MV"}, from: 2023, date: fixedHoliday(time.March, 8)},
	{de: "Karfreitag", en: "Good Friday", date: easterHoliday(-2)},
	{de: "Ostersonntag", en: "Easter Sunday", states: []string{"BB"}, date: easterHoliday(0)},
	{de: "Ostermontag", en: "Easter Monday", date: easterHoliday(1)},
	{de: "Tag der Arbeit", en: "Labour Day", date: fixedHoliday(time.May, 1)},
	{de: "Tag der Befreiung", en: "Liberation Day", states: []string{"BE"}, date: liberationDay},
	{de: "Christi Himmelfahrt", en: "Ascension Day", date: easterHoliday(39)},
	{de: "Pfingstsonntag", en: "Whit Sunday", states: []string{"BB"}, date: easterHoliday(49)},
	{de: "Pfingstmontag", en: "Whit Monday", date: easterHoliday(50)},
	{de: "Fronleichnam", en: "Corpus Christi", states: []string{"BW", "BY", "HE", "NW", "RP", "SL"}, date: easterHoliday(60)},
	{de: "Mariä Himmelfahrt", en: "Assumption of Mary", states: []string{"BY", "SL"}, date: fixedHoliday(time.August, 15)},
	{de: "Weltkindertag", en: "World Children's Day", states: []string{"TH"}, from: 2019, date: fixedHoliday(time.September, 20)},
	{de: "Tag der Deutschen Einheit", en: "German Unity Day", date: fixedHoliday(time.October, 3)},
	{de: "Reformationstag", en: "Reformation Day", states: []string{"BB", "MV", "SN", "ST", "TH"}, date: fixedHoliday(time.October, 31)},
	{de: "Reformationstag", en: "Reformation Day", states: []string{"HB", "HH", "NI", "SH"}, from: 2018, date: fixedHoliday(time.October, 31)},
	{de: "Allerheiligen", en: "All Saints' Day", states: []string{"BW", "BY", "NW", "RP", "SL"}, date: fixedHoliday(time.November, 1)},
	{de: "Buß- und Bettag", en: "Repentance and Prayer Day", states: []string{"SN"}, date: dayOfRepentanceAndPrayer},
	{de: "Heiligabend", en: "Christmas Eve", date: fixedHoliday(time.December, 24)},
	{de: "1. Weihnachtstag", en: "Christmas Day", date: fixedHoliday(time.December, 25)},
	{de: "2. Weihnachtstag", en: "Second Christmas Day", date: fixedHoliday(time.December, 26)},
	{de: "Silvester", en: "New Year's Eve", date: fixedHoliday(time.December, 31)},
}

func fixedHoliday(month time.Month, day int) func(int, *time.Location) time.Time {
	return func(year int, loc *time.Location) time.Time {
		return time.Date(year, month, day, 0, 0, 0, 0, loc)
	}
}

func easterHoliday(offset int) func(int, *time.Location) time.Time {
	return func(year int, loc *time.Location) time.Time {
		return easterSunday(year, loc).AddDate(0, 0, offset)
	}
}

// easterSunday is the anonymous Gregorian computus of Easter Sunday.
func easterSunday(year int, loc *time.Location) time.Time {
	a := year % 19
	b := year / 100
	c := year % 100
	d := b / 4
	e := b % 4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i := c / 4
	k := c % 4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := time.Month((h + l - 7*m + 114) / 31)
	day := (h+l-7*m+114)%31 + 1
	return time.Date(year, month, day, 0, 0, 0, 0, loc)
}

// dayOfRepentanceAndPrayer is the Wednesday before 23 November.
func dayOfRepentanceAndPrayer(year int, loc *time.Location) time.Time {
	d := time.Date(year, time.November, 23, 0, 0, 0, 0, loc)
	back := (int(d.Weekday()) - int(time.Wednesday) + 7) % 7
	if back == 0 {
		back = 7
	}
	return d.AddDate(0, 0, -back)
}

// liberationDay was a one-off holiday in Berlin on 8 May 2020 and 2025.
func liberationDay(year int, loc *time.Location) time.Time {
	if year != 2020 && year != 2025 {
		return time.Time{}
	}
	return time.Date(year, time.May, 8, 0, 0, 0, 0, loc)
}

func (r holidayRule) applies(state string, year int) bool {
	if (r.from != 0 && year < r.from) || (r.to != 0 && year > r.to) {
		return false
	}
	if len(r.states) == 0 {
		return true
	}
	return state != "" && slices.Contains(r.states, state)
}

// holidayOccurrences builds the all-day events of the configured regions in the
// window [from, to). With more than one region, a state-specific holiday names
// the states it applies to in its title, so the extra days stay recognisable.
func holidayOccurrences(regions []string, from, to time.Time, loc *time.Location, language string) []occurrence {
	if len(regions) == 0 {
		return nil
	}
	start, end := from.In(loc), to.In(loc)
	name := holidayCalendarName(language)
	type entry struct {
		rule   holidayRule
		day    time.Time
		states []string
	}
	entries := map[string]*entry{}
	var order []string
	for year := start.Year(); year <= end.Year(); year++ {
		for _, rule := range holidayRules {
			day := rule.date(year, loc)
			if day.IsZero() || day.Before(start) || !day.Before(end) {
				continue
			}
			key := day.Format("2006-01-02") + "|" + rule.de
			for _, region := range regions {
				state := ""
				if region != "DE" {
					state = strings.TrimPrefix(region, "DE-")
				}
				if !rule.applies(state, year) {
					continue
				}
				e := entries[key]
				if e == nil {
					e = &entry{rule: rule, day: day}
					entries[key] = e
					order = append(order, key)
				}
				if len(rule.states) > 0 && len(regions) > 1 && !slices.Contains(e.states, state) {
					e.states = append(e.states, state)
				}
			}
		}
	}
	out := make([]occurrence, 0, len(order))
	for _, key := range order {
		e := entries[key]
		title := e.rule.en
		if language == "de" {
			title = e.rule.de
		}
		if len(e.states) > 0 {
			title += " (" + strings.Join(e.states, ", ") + ")"
		}
		out = append(out, occurrence{
			Start:    e.day,
			End:      e.day.AddDate(0, 0, 1),
			AllDay:   true,
			Title:    title,
			Calendar: name,
			UID:      "holiday-" + e.day.Format("2006-01-02"),
			Holiday:  true,
		})
	}
	sortOccurrences(out)
	return out
}
