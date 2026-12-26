package main

import (
	"context"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

func holidayMap(regions []string, year int, language string) map[string]string {
	from := time.Date(year, time.January, 1, 0, 0, 0, 0, berlin)
	to := time.Date(year+1, time.January, 1, 0, 0, 0, 0, berlin)
	out := map[string]string{}
	for _, o := range holidayOccurrences(regions, from, to, berlin, language) {
		out[o.Title] = o.Start.Format("2006-01-02")
	}
	return out
}

func TestEasterSunday(t *testing.T) {
	for year, want := range map[int]string{
		2024: "2024-03-31",
		2025: "2025-04-20",
		2026: "2026-04-05",
		2027: "2027-03-28",
		2028: "2028-04-16",
		2038: "2038-04-25",
	} {
		if got := easterSunday(year, berlin).Format("2006-01-02"); got != want {
			t.Errorf("Easter %d = %s, want %s", year, got, want)
		}
	}
}

func TestHolidayDates(t *testing.T) {
	got := holidayMap([]string{"DE-BY"}, 2026, "de")
	want := map[string]string{
		"Neujahr":                   "2026-01-01",
		"Heilige Drei Könige":       "2026-01-06",
		"Karfreitag":                "2026-04-03",
		"Ostermontag":               "2026-04-06",
		"Tag der Arbeit":            "2026-05-01",
		"Christi Himmelfahrt":       "2026-05-14",
		"Pfingstmontag":             "2026-05-25",
		"Fronleichnam":              "2026-06-04",
		"Mariä Himmelfahrt":         "2026-08-15",
		"Tag der Deutschen Einheit": "2026-10-03",
		"Allerheiligen":             "2026-11-01",
		"Heiligabend":               "2026-12-24",
		"1. Weihnachtstag":          "2026-12-25",
		"2. Weihnachtstag":          "2026-12-26",
		"Silvester":                 "2026-12-31",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DE-BY 2026 = %v\nwant %v", got, want)
	}
	// A single state never appends the state code, even for its own holidays.
	for title := range want {
		if strings.Contains(title, "(") {
			t.Errorf("single state title %q has a suffix", title)
		}
	}
}

func TestHolidayStates(t *testing.T) {
	base := holidayMap([]string{"DE"}, 2026, "de")
	want := map[string][]string{
		"BW": {"Allerheiligen", "Fronleichnam", "Heilige Drei Könige"},
		"BY": {"Allerheiligen", "Fronleichnam", "Heilige Drei Könige", "Mariä Himmelfahrt"},
		"BE": {"Internationaler Frauentag"},
		"BB": {"Ostersonntag", "Pfingstsonntag", "Reformationstag"},
		"HB": {"Reformationstag"},
		"HH": {"Reformationstag"},
		"HE": {"Fronleichnam"},
		"MV": {"Internationaler Frauentag", "Reformationstag"},
		"NI": {"Reformationstag"},
		"NW": {"Allerheiligen", "Fronleichnam"},
		"RP": {"Allerheiligen", "Fronleichnam"},
		"SL": {"Allerheiligen", "Fronleichnam", "Mariä Himmelfahrt"},
		"SN": {"Buß- und Bettag", "Reformationstag"},
		"ST": {"Heilige Drei Könige", "Reformationstag"},
		"SH": {"Reformationstag"},
		"TH": {"Reformationstag", "Weltkindertag"},
	}
	for state, wantExtra := range want {
		got := holidayMap([]string{"DE-" + state}, 2026, "de")
		for title, date := range base {
			if got[title] != date {
				t.Errorf("%s misses %s on %s", state, title, date)
			}
			delete(got, title)
		}
		var extra []string
		for title := range got {
			extra = append(extra, title)
		}
		sort.Strings(extra)
		if !reflect.DeepEqual(extra, wantExtra) {
			t.Errorf("%s extra = %v, want %v", state, extra, wantExtra)
		}
	}
}

func TestHolidaySpecialDates(t *testing.T) {
	for _, c := range []struct {
		region, title, want string
	}{
		{"DE-BB", "Ostersonntag", "2026-04-05"},
		{"DE-BB", "Pfingstsonntag", "2026-05-24"},
		{"DE-SN", "Buß- und Bettag", "2026-11-18"},
	} {
		got := holidayMap([]string{c.region}, 2026, "de")
		if got[c.title] != c.want {
			t.Errorf("%s %s = %q, want %s", c.region, c.title, got[c.title], c.want)
		}
	}
}

func TestHolidayStartYears(t *testing.T) {
	for _, c := range []struct {
		region, title string
		year          int
		want          bool
	}{
		{"DE-BE", "Internationaler Frauentag", 2018, false},
		{"DE-BE", "Internationaler Frauentag", 2019, true},
		{"DE-BE", "Tag der Befreiung", 2020, true},
		{"DE-BE", "Tag der Befreiung", 2025, true},
		{"DE-BE", "Tag der Befreiung", 2026, false},
		{"DE-MV", "Internationaler Frauentag", 2022, false},
		{"DE-MV", "Internationaler Frauentag", 2023, true},
		{"DE-TH", "Weltkindertag", 2018, false},
		{"DE-TH", "Weltkindertag", 2019, true},
		{"DE-HB", "Reformationstag", 2017, false},
		{"DE-HB", "Reformationstag", 2018, true},
	} {
		_, ok := holidayMap([]string{c.region}, c.year, "de")[c.title]
		if ok != c.want {
			t.Errorf("%s %s in %d = %v, want %v", c.region, c.title, c.year, ok, c.want)
		}
	}
}

func TestHolidaysMultipleRegions(t *testing.T) {
	got := holidayMap([]string{"DE-BY", "DE-BE"}, 2026, "de")
	want := map[string]string{
		"Neujahr":                        "2026-01-01",
		"Heilige Drei Könige (BY)":       "2026-01-06",
		"Internationaler Frauentag (BE)": "2026-03-08",
		"Karfreitag":                     "2026-04-03",
		"Ostermontag":                    "2026-04-06",
		"Tag der Arbeit":                 "2026-05-01",
		"Christi Himmelfahrt":            "2026-05-14",
		"Pfingstmontag":                  "2026-05-25",
		"Fronleichnam (BY)":              "2026-06-04",
		"Mariä Himmelfahrt (BY)":         "2026-08-15",
		"Tag der Deutschen Einheit":      "2026-10-03",
		"Allerheiligen (BY)":             "2026-11-01",
		"Heiligabend":                    "2026-12-24",
		"1. Weihnachtstag":               "2026-12-25",
		"2. Weihnachtstag":               "2026-12-26",
		"Silvester":                      "2026-12-31",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DE-BY+DE-BE 2026 = %v\nwant %v", got, want)
	}
	// A holiday shared by both regions appears once with both codes.
	got = holidayMap([]string{"DE-BE", "DE-MV"}, 2026, "de")
	if _, ok := got["Internationaler Frauentag (BE, MV)"]; !ok {
		t.Errorf("shared holiday = %v", got)
	}
	got = holidayMap([]string{"DE-HB", "DE-HH"}, 2026, "de")
	if _, ok := got["Reformationstag (HB, HH)"]; !ok {
		t.Errorf("reformation day = %v", got)
	}
}

func TestHolidaysEnglish(t *testing.T) {
	got := holidayMap([]string{"DE-BY", "DE-BE"}, 2026, "en")
	if got["New Year's Day"] != "2026-01-01" || got["Christmas Eve"] != "2026-12-24" ||
		got["New Year's Eve"] != "2026-12-31" || got["International Women's Day (BE)"] != "2026-03-08" {
		t.Fatalf("English holidays = %v", got)
	}
	occ := holidayOccurrences([]string{"DE-BY"}, time.Date(2026, 1, 1, 0, 0, 0, 0, berlin),
		time.Date(2026, 1, 2, 0, 0, 0, 0, berlin), berlin, "en")
	if len(occ) != 1 || occ[0].Calendar != "Holidays" || occ[0].Title != "New Year's Day" {
		t.Fatalf("English occurrence = %+v", occ)
	}
}

func TestParseHolidaysConfig(t *testing.T) {
	for _, c := range []struct {
		name    string
		raw     any
		want    []string
		wantErr string
	}{
		{"single", "de-by", []string{"DE-BY"}, ""},
		{"list", []any{"DE-BY", "de-be"}, []string{"DE-BY", "DE-BE"}, ""},
		{"nationwide", "DE", []string{"DE"}, ""},
		{"empty list", []any{}, nil, ""},
		{"invalid state", "DE-XX", nil, "not DE or DE-<state>"},
		{"nationwide with state", []any{"DE", "DE-BY"}, nil, "cannot be combined"},
		{"duplicate", []any{"DE-BY", "de-by"}, nil, "used twice"},
		{"non-string item", []any{42}, nil, "expected a string"},
		{"wrong type", 42, nil, "expected DE"},
		{"empty code", []any{" "}, nil, "region is required"},
	} {
		got, err := parseHolidayRegions(c.raw)
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s: err = %v, want %q", c.name, err, c.wantErr)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, %v, want %v", c.name, got, err, c.want)
		}
	}
	o, err := parseConfig(plugin.Values{"holidays": []any{"DE-BY", "DE-BE"}}, "de", berlin)
	if err != nil || !reflect.DeepEqual(o.holidays, []string{"DE-BY", "DE-BE"}) {
		t.Fatalf("parseConfig holidays = %+v, %v", o, err)
	}
	if _, err := parseConfig(plugin.Values{"holidays": "DE-XX"}, "de", berlin); err == nil {
		t.Fatal("expected an error for an unknown state")
	}
}

func TestCollectHolidays(t *testing.T) {
	o := options{holidays: []string{"DE-BY"}, days: 365, maxEvents: 100, language: "de", location: berlin}
	now := time.Date(2026, 1, 1, 10, 0, 0, 0, berlin)
	b, warn, err := collect(context.Background(), o, newClient("", ""), now)
	if err != nil || len(warn) != 0 {
		t.Fatalf("collect: %v %v", err, warn)
	}
	if !reflect.DeepEqual(b.Calendars, []string{"Feiertage"}) {
		t.Fatalf("calendars = %v", b.Calendars)
	}
	if len(b.Events) != 15 {
		t.Fatalf("events = %d, want 15", len(b.Events))
	}
	var newYear, christmasEve, newYearsEve *event
	for i := range b.Events {
		switch b.Events[i].Title {
		case "Neujahr":
			newYear = &b.Events[i]
		case "Heiligabend":
			christmasEve = &b.Events[i]
		case "Silvester":
			newYearsEve = &b.Events[i]
		}
	}
	if newYear == nil || newYear.Date != "2026-01-01" || newYear.EndDate != "2026-01-01" ||
		newYear.Start != "2025-12-31T23:00:00Z" || newYear.End != "2026-01-01T23:00:00Z" ||
		!newYear.AllDay || newYear.Calendar != "Feiertage" || !newYear.Holiday {
		t.Fatalf("Neujahr = %+v", newYear)
	}
	if christmasEve == nil || christmasEve.Date != "2026-12-24" {
		t.Fatalf("Heiligabend = %+v", christmasEve)
	}
	if newYearsEve == nil || newYearsEve.Date != "2026-12-31" {
		t.Fatalf("Silvester = %+v", newYearsEve)
	}
	// The day grid carries the holiday on its date.
	found := false
	for _, d := range b.Days {
		if d.Date != "2026-01-01" {
			continue
		}
		for _, e := range d.Events {
			if e.Title == "Neujahr" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("Neujahr missing from the day grid")
	}

	o.language = "en"
	b, _, err = collect(context.Background(), o, newClient("", ""), now)
	if err != nil || !reflect.DeepEqual(b.Calendars, []string{"Holidays"}) || b.Events[0].Title != "New Year's Day" {
		t.Fatalf("English collect: %+v %v", b, err)
	}
}

func TestHolidayCalendarChoiceBeforeLoad(t *testing.T) {
	p := &calendarPlugin{opts: options{holidays: []string{"DE-BY"}, language: "de"}}
	arg := widgetArg(t, p.Describe(), "agenda", "calendars")
	if want := []any{"Feiertage"}; !reflect.DeepEqual(arg.Enum, want) {
		t.Errorf("German enum = %v, want %v", arg.Enum, want)
	}
	p.opts.language = "en"
	arg = widgetArg(t, p.Describe(), "agenda", "calendars")
	if want := []any{"Holidays"}; !reflect.DeepEqual(arg.Enum, want) {
		t.Errorf("English enum = %v, want %v", arg.Enum, want)
	}
}
