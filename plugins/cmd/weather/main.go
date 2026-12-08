// Command weather is a Paperboy plugin (ADR 0049) with Open-Meteo data. It
// fetches the forecast in the background, keeps it in memory and draws the
// widgets "current" (pictogram, temperature, condition, next
// precipitation), "days" (daily forecast) and "hours" (today's
// temperature curve with the precipitation type). "current" and "days" have
// text variants for character displays.
//
//	plugins:
//	  weather:
//	    command: [weather]
//	    config: { lat: 52.52, lon: 13.40 }
//
// Open-Meteo needs no API key. The pictograms come from the embedded Weather
// Icons font (icons/).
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
	"strconv"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

const (
	// defaultBase is the public Open-Meteo endpoint; -base points tests and
	// self-hosted installations at another server.
	defaultBase = "https://api.open-meteo.com"
	// hoursPerDay is the number of hourly entries of the local day.
	hoursPerDay = 24
	// forecastDays is the length of the daily list.
	forecastDays = 5
	// requestTimeout bounds the HTTP call.
	requestTimeout = 20 * time.Second
)

func main() {
	plugin.Serve(&weather{})
}

// ---- Open-Meteo response ----

// openMeteo is the part of the Open-Meteo forecast response that the weather
// branch uses. Times are unix seconds (timeformat=unixtime); the daily
// aggregation follows the local day of the location (timezone=auto).
type openMeteo struct {
	Current struct {
		Time     int64   `json:"time"`
		Temp     float64 `json:"temperature_2m"`
		Apparent float64 `json:"apparent_temperature"`
		Humidity float64 `json:"relative_humidity_2m"`
		Precip   float64 `json:"precipitation"`
		Wind     float64 `json:"wind_speed_10m"`
		Code     int     `json:"weather_code"`
		IsDay    int     `json:"is_day"`
	} `json:"current"`
	Hourly struct {
		Time       []int64    `json:"time"`
		Temp       []float64  `json:"temperature_2m"`
		Precip     []float64  `json:"precipitation"`
		PrecipProb []*float64 `json:"precipitation_probability"`
		Rain       []float64  `json:"rain"`
		Showers    []float64  `json:"showers"`
		Snowfall   []float64  `json:"snowfall"`
		Code       []int      `json:"weather_code"`
	} `json:"hourly"`
	Daily struct {
		Time       []int64    `json:"time"`
		Code       []int      `json:"weather_code"`
		Max        []float64  `json:"temperature_2m_max"`
		Min        []float64  `json:"temperature_2m_min"`
		PrecipProb []*float64 `json:"precipitation_probability_max"`
		PrecipSum  []float64  `json:"precipitation_sum"`
		Sunrise    []int64    `json:"sunrise"`
		Sunset     []int64    `json:"sunset"`
	} `json:"daily"`
	UTCOffsetSeconds int `json:"utc_offset_seconds"`
}

// fetch requests the current values, the next hours and the daily forecast.
func fetch(ctx context.Context, client *http.Client, base string, lat, lon float64) (*openMeteo, error) {
	u, err := url.Parse(strings.TrimRight(base, "/") + "/v1/forecast")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("latitude", strconv.FormatFloat(lat, 'f', -1, 64))
	q.Set("longitude", strconv.FormatFloat(lon, 'f', -1, 64))
	q.Set("current", "temperature_2m,apparent_temperature,relative_humidity_2m,precipitation,weather_code,wind_speed_10m,is_day")
	q.Set("hourly", "temperature_2m,precipitation,precipitation_probability,rain,showers,snowfall,weather_code")
	q.Set("daily", "weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max,precipitation_sum,sunrise,sunset")
	q.Set("timezone", "auto")
	q.Set("timeformat", "unixtime")
	q.Set("forecast_days", strconv.Itoa(forecastDays))
	q.Set("wind_speed_unit", "kmh")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("open-meteo: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var f openMeteo
	if err := json.Unmarshal(body, &f); err != nil {
		return nil, fmt.Errorf("open-meteo: invalid response: %w", err)
	}
	if f.Current.Time == 0 || len(f.Hourly.Time) == 0 || len(f.Daily.Time) == 0 {
		return nil, errors.New("open-meteo: incomplete response")
	}
	return &f, nil
}

// ---- document branch ----

// branch is the forecast the widgets draw from.
type branch struct {
	Updated string        `json:"updated"`
	Current current       `json:"current"`
	Today   today         `json:"today"`
	Days    []day         `json:"days"`
	Hours   []point       `json:"hours"`
	Events  []precipEvent `json:"events,omitempty"`
}

type current struct {
	Time       string   `json:"time"`
	Temp       float64  `json:"temp"`
	Apparent   float64  `json:"apparent"`
	Humidity   float64  `json:"humidity"`
	Precip     float64  `json:"precip"`
	PrecipProb *float64 `json:"precip_prob,omitempty"`
	Wind       float64  `json:"wind"`
	Beaufort   int      `json:"beaufort"`
	Code       int      `json:"code"`
	IsDay      bool     `json:"is_day"`
	Symbol     string   `json:"symbol"`
	Text       string   `json:"text"`
}

type today struct {
	Min        float64  `json:"min"`
	Max        float64  `json:"max"`
	PrecipProb *float64 `json:"precip_prob,omitempty"`
	Precip     float64  `json:"precip"`
	Sunrise    string   `json:"sunrise"`
	Sunset     string   `json:"sunset"`
	Code       int      `json:"code"`
	Text       string   `json:"text"`
}

type day struct {
	Date       string   `json:"date"`
	Label      string   `json:"label"`
	Min        float64  `json:"min"`
	Max        float64  `json:"max"`
	PrecipProb *float64 `json:"precip_prob,omitempty"`
	Code       int      `json:"code"`
	Text       string   `json:"text"`
}

// point is one hour of today.
type point struct {
	Time   string             `json:"time"`
	Values map[string]float64 `json:"values"`
	// Type is the precipitation of the hour: rain, snow, mixed or "" for a
	// dry hour. The chart uses it as the fill of the bar.
	Type string `json:"type,omitempty"`
}

// The precipitation types of an hour and of an event.
const (
	precipRain  = "rain"
	precipSnow  = "snow"
	precipMixed = "mixed"
)

// eventAmount is the hourly amount in mm from which an hour counts as an
// event. Open-Meteo reports precipitation as water equivalent, snow included.
const eventAmount = 0.1

// precipEvent is one contiguous run of wet hours of today.
type precipEvent struct {
	Type  string `json:"type"`
	Start string `json:"start"`
	End   string `json:"end"`
}

// branchOf maps the response to the weather branch. The times are RFC 3339 in
// UTC; templates and the chart convert them to the configured timezone.
func branchOf(f *openMeteo, language string) (branch, error) {
	if len(f.Daily.Time) == 0 || len(f.Daily.Max) == 0 || len(f.Daily.Min) == 0 {
		return branch{}, errors.New("open-meteo: no daily data")
	}
	loc := time.FixedZone("location", f.UTCOffsetSeconds)
	hour := hourIndex(f.Hourly.Time, f.Current.Time)

	b := branch{Updated: stamp(f.Current.Time)}
	b.Current = current{
		Time:     stamp(f.Current.Time),
		Temp:     round1(f.Current.Temp),
		Apparent: round1(f.Current.Apparent),
		Humidity: round1(f.Current.Humidity),
		Precip:   round2(f.Current.Precip),
		Wind:     round1(f.Current.Wind),
		Beaufort: beaufort(f.Current.Wind),
		Code:     f.Current.Code,
		IsDay:    f.Current.IsDay != 0,
		Symbol:   symbol(f.Current.Code, f.Current.IsDay != 0),
		Text:     conditionText(f.Current.Code, language),
	}
	b.Current.PrecipProb = at(f.Hourly.PrecipProb, hour)

	b.Today = today{
		Min:        round1(f.Daily.Min[0]),
		Max:        round1(f.Daily.Max[0]),
		PrecipProb: at(f.Daily.PrecipProb, 0),
		Precip:     round2(atF(f.Daily.PrecipSum, 0)),
		Sunrise:    stamp(atInt(f.Daily.Sunrise, 0)),
		Sunset:     stamp(atInt(f.Daily.Sunset, 0)),
		Code:       atInt(f.Daily.Code, 0),
		Text:       conditionText(atInt(f.Daily.Code, 0), language),
	}

	for i, t := range f.Daily.Time {
		if i >= len(f.Daily.Max) || i >= len(f.Daily.Min) {
			break
		}
		local := time.Unix(t, 0).In(loc)
		code := atInt(f.Daily.Code, i)
		b.Days = append(b.Days, day{
			Date:       local.Format("2006-01-02"),
			Label:      weekday(local, language),
			Min:        round1(f.Daily.Min[i]),
			Max:        round1(f.Daily.Max[i]),
			PrecipProb: at(f.Daily.PrecipProb, i),
			Code:       code,
			Text:       conditionText(code, language),
		})
	}

	// The hours cover the local day of the location, so the time chart runs from
	// midnight to midnight like the solar history page.
	local := time.Unix(f.Current.Time, 0).In(loc)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	first := -1
	for i, t := range f.Hourly.Time {
		if t >= start.Unix() {
			first = i
			break
		}
	}
	for i := first; i >= 0 && i < len(f.Hourly.Time) && len(b.Hours) < hoursPerDay; i++ {
		if f.Hourly.Time[i] >= start.Add(24*time.Hour).Unix() {
			break
		}
		if i >= len(f.Hourly.Temp) {
			break
		}
		p := point{Time: stamp(f.Hourly.Time[i]), Values: map[string]float64{
			"temp":   round1(f.Hourly.Temp[i]),
			"precip": round2(atF(f.Hourly.Precip, i)),
		}}
		if prob := at(f.Hourly.PrecipProb, i); prob != nil {
			p.Values["precip_prob"] = *prob
		}
		p.Type = precipType(atInt(f.Hourly.Code, i), atF(f.Hourly.Rain, i), atF(f.Hourly.Showers, i), atF(f.Hourly.Snowfall, i), p.Values["precip_prob"])
		b.Hours = append(b.Hours, p)
	}
	b.Events = eventsOf(b.Hours)
	return b, nil
}

// precipType names the precipitation of an hour: the amounts decide, and where
// the forecast gives only a probability the weather code does. "" is dry.
func precipType(code int, rain, showers, snow, prob float64) string {
	switch {
	case rain+showers > 0 && snow > 0:
		return precipMixed
	case snow > 0:
		return precipSnow
	case rain+showers > 0:
		return precipRain
	}
	if prob <= 0 {
		return ""
	}
	switch code {
	case 71, 73, 75, 77, 85, 86:
		return precipSnow
	case 51, 53, 55, 56, 57, 61, 63, 65, 66, 67, 80, 81, 82, 95, 96, 99:
		return precipRain
	}
	return ""
}

// eventsOf groups contiguous hours above eventAmount into events. A run that
// mixes rain and snow is a mixed event.
func eventsOf(points []point) []precipEvent {
	var out []precipEvent
	start := -1
	for i := range points {
		if points[i].Values["precip"] >= eventAmount {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			if e, ok := eventOf(points[start:i]); ok {
				out = append(out, e)
			}
			start = -1
		}
	}
	if start >= 0 {
		if e, ok := eventOf(points[start:]); ok {
			out = append(out, e)
		}
	}
	return out
}

// eventOf turns a run of wet hours into an event that ends one hour after its
// last hour.
func eventOf(run []point) (precipEvent, bool) {
	end, err := time.Parse(time.RFC3339, run[len(run)-1].Time)
	if err != nil {
		return precipEvent{}, false
	}
	rain, snow := false, false
	for _, p := range run {
		switch p.Type {
		case precipRain:
			rain = true
		case precipSnow:
			snow = true
		case precipMixed:
			rain, snow = true, true
		}
	}
	t := precipRain
	switch {
	case rain && snow:
		t = precipMixed
	case snow:
		t = precipSnow
	}
	return precipEvent{Type: t, Start: run[0].Time, End: stamp(end.Add(time.Hour).Unix())}, true
}

// hourIndex returns the index of the last hourly entry that is not after t, so
// the current precipitation probability matches the current hour. -1 means
// "before the first entry".
func hourIndex(times []int64, t int64) int {
	idx := -1
	for i, v := range times {
		if v > t {
			break
		}
		idx = i
	}
	return idx
}

func at[T any](list []*T, i int) *T {
	if i < 0 || i >= len(list) {
		return nil
	}
	return list[i]
}

func atInt[T int | int64](list []T, i int) T {
	var zero T
	if i < 0 || i >= len(list) {
		return zero
	}
	return list[i]
}

// atF reads one entry of a float list, or zero when the list is short.
func atF(list []float64, i int) float64 {
	if i < 0 || i >= len(list) {
		return 0
	}
	return list[i]
}

func stamp(seconds int64) string {
	if seconds == 0 {
		return ""
	}
	return time.Unix(seconds, 0).UTC().Format(time.RFC3339)
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// beaufortBands are the upper limits of wind force 0 to 11 in km/h; everything
// above belongs to force 12.
var beaufortBands = []float64{1, 6, 12, 20, 29, 39, 50, 62, 75, 89, 103, 118}

// beaufort converts a wind speed in km/h to the Beaufort scale.
func beaufort(kmh float64) int {
	for i, limit := range beaufortBands {
		if kmh < limit {
			return i
		}
	}
	return 12
}

// symbol names the pictogram of a WMO weather code, the names in iconRunes.
// Only a clear or partly cloudy sky has a glyph of its own at night; every
// precipitation glyph is neutral.
func symbol(code int, isDay bool) string {
	switch code {
	case 0, 1:
		if !isDay {
			return "night-clear"
		}
		return "day-sunny"
	case 2:
		if !isDay {
			return "night-alt-partly-cloudy"
		}
		return "day-cloudy"
	case 3:
		return "cloudy"
	case 45, 48:
		return "fog"
	case 51, 53, 55:
		return "sprinkle"
	case 56, 57, 66, 67:
		return "sleet"
	case 61, 63, 65, 80, 81, 82:
		return "rain"
	case 71, 73, 75, 77, 85, 86:
		return "snow"
	case 95, 96, 99:
		return "thunderstorm"
	}
	return "cloudy"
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

// conditionName names a WMO weather code: a stable key for plan conditions and
// the text of the page in German and English.
type conditionName struct{ key, de, en string }

// conditions maps the WMO weather codes to their stable key and their text.
var conditions = map[int]conditionName{
	0:  {"clear", "Klar", "Clear"},
	1:  {"mainly-clear", "Überwiegend klar", "Mainly clear"},
	2:  {"partly-cloudy", "Teilweise bewölkt", "Partly cloudy"},
	3:  {"overcast", "Bedeckt", "Overcast"},
	45: {"fog", "Nebel", "Fog"},
	48: {"rime-fog", "Reifnebel", "Depositing rime fog"},
	51: {"light-drizzle", "Leichter Nieselregen", "Light drizzle"},
	53: {"drizzle", "Nieselregen", "Moderate drizzle"},
	55: {"dense-drizzle", "Starker Nieselregen", "Dense drizzle"},
	56: {"light-freezing-drizzle", "Leichter gefrierender Nieselregen", "Light freezing drizzle"},
	57: {"dense-freezing-drizzle", "Starker gefrierender Nieselregen", "Dense freezing drizzle"},
	61: {"light-rain", "Leichter Regen", "Slight rain"},
	63: {"rain", "Regen", "Moderate rain"},
	65: {"heavy-rain", "Starker Regen", "Heavy rain"},
	66: {"light-freezing-rain", "Leichter gefrierender Regen", "Light freezing rain"},
	67: {"heavy-freezing-rain", "Starker gefrierender Regen", "Heavy freezing rain"},
	71: {"light-snow", "Leichter Schneefall", "Slight snow"},
	73: {"snow", "Schneefall", "Moderate snow"},
	75: {"heavy-snow", "Starker Schneefall", "Heavy snow"},
	77: {"snow-grains", "Schneegriesel", "Snow grains"},
	80: {"light-rain-showers", "Leichte Regenschauer", "Slight rain showers"},
	81: {"rain-showers", "Regenschauer", "Moderate rain showers"},
	82: {"violent-rain-showers", "Starke Regenschauer", "Violent rain showers"},
	85: {"light-snow-showers", "Leichte Schneeschauer", "Slight snow showers"},
	86: {"heavy-snow-showers", "Starke Schneeschauer", "Heavy snow showers"},
	95: {"thunderstorm", "Gewitter", "Thunderstorm"},
	96: {"thunderstorm-light-hail", "Gewitter mit leichtem Hagel", "Thunderstorm with slight hail"},
	99: {"thunderstorm-heavy-hail", "Gewitter mit starkem Hagel", "Thunderstorm with heavy hail"},
}

func conditionText(code int, language string) string {
	entry, ok := conditions[code]
	if !ok {
		if language == "de" {
			return "Unbekannt"
		}
		return "Unknown"
	}
	if language == "de" {
		return entry.de
	}
	return entry.en
}

// conditionKey answers the stable key of a WMO weather code for a plan
// condition. An unknown code is "unknown", so a plan can name it too.
func conditionKey(code int) string {
	if entry, ok := conditions[code]; ok {
		return entry.key
	}
	return "unknown"
}
