package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/format"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

//go:embed icons/weathericons.ttf
var iconFont []byte

// iconPx is the size the glyphs are drawn at before render.NewMask trims them.
const iconPx = 128

// The sky widgets take their minimum glyphs, text columns, dot radius and gaps
// from the body text (ADR 0208). Each share reproduces the former absolute
// value at a body of 16 px, so the 100 % output stays the same. render.MinSize
// remains the readability floor of every text role; minInkPx keeps a mark or a
// gap visible.
//
// The sun gates on the chart it draws: the plot needs two body widths and
// three quarters of a body height. The header takes at most 18 % of the cell
// height and yields down to the readability floor. On one bit the two fills
// keep their order with row patterns, and a small fixed glyph floor keeps the
// pictogram visible.
const (
	minInkPx = 1
	inkPx    = 2 // the dot radius and a gap at a body of 16 px

	moonGlyphShare  = 8.0 / 16.0 // 8 px at body 16
	moonColumnShare = 8.0 / 16.0 // 8 px at body 16
	inkShare        = inkPx / 16.0

	sunChartWidthShare  = 2.0  // the plot holds two body widths
	sunChartHeightShare = 0.75 // the plot holds three quarters of a body height
	sunHorizonShare     = 0.55 // the horizon sits at 55 % of the plot height
	sunHeaderShare      = 0.18 // the header takes at most 18 % of the cell height
	sunGlyphBoxShare    = 1.2  // the glyph box height as a share of the header text size
	sunGlyphInkShare    = 0.8  // the glyph ink height as a share of the header text size
	sunBaselineShare    = 0.36 // the digit ink centre above the baseline
	sunDayStep          = 4    // the day fill inks one row in four on one bit
	sunNightStep        = 2    // the night fill inks every other row on one bit
	sunGlyphPx          = 8    // the smallest glyph that still has a shape
)

// bodyPx returns a minimum length as a share of the body text, rounded and at
// least one pixel.
func bodyPx(body, share float64) int {
	return max(minInkPx, int(math.Round(body*share)))
}

// gapPx returns the space between two parts of a widget. The text size and
// the 0.18 term count in logical pixels at a body of 16 px; the ink token is
// the floor there. The result scales with the body text, so the same logical
// cell keeps the same gap at 100 % and 200 %.
func gapPx(body, size float64) int {
	logicalSize := size * 16 / body
	logical := max(math.Floor(logicalSize*0.18), inkPx)
	return bodyPx(body, logical/16)
}

// iconRunes maps the pictogram names of the widgets to their code points in the
// Weather Icons font. The names and the points follow css/weather-icons.css in
// https://github.com/erikflowers/weather-icons.
var iconRunes = map[string]rune{
	"day-sunny":               0xf00d,
	"night-clear":             0xf02e,
	"day-cloudy":              0xf002,
	"night-alt-partly-cloudy": 0xf081,
	"cloudy":                  0xf013,
	"fog":                     0xf014,
	"sprinkle":                0xf01c,
	"sleet":                   0xf0b5,
	"rain":                    0xf019,
	"snow":                    0xf01b,
	"thunderstorm":            0xf01e,
	"sunrise":                 0xf051,
	"sunset":                  0xf052,
}

var (
	iconOnce  sync.Once
	iconMasks map[string]*render.Mask
)

// icon returns the mask of a glyph of the embedded Weather Icons font. Each
// glyph is drawn once at a large size, so a display scales the stored shape to
// its cell.
func icon(name string) *render.Mask {
	iconOnce.Do(loadIcons)
	return iconMasks[name]
}

// loadIcons parses the font once and caches the trimmed mask of every glyph the
// widgets use.
func loadIcons() {
	iconMasks = map[string]*render.Mask{}
	f, err := opentype.Parse(iconFont)
	if err != nil {
		fmt.Fprintln(os.Stderr, "weather: parse icons:", err)
		return
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: iconPx, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		fmt.Fprintln(os.Stderr, "weather: open icons:", err)
		return
	}
	defer face.Close()
	for name, r := range iconRunes {
		if m := glyphMask(face, r); m != nil {
			iconMasks[name] = m
		}
	}
}

// glyphMask draws one rune on a canvas with room around its ink and returns the
// trimmed mask. A generous canvas makes the glyph size inside the face
// irrelevant.
func glyphMask(face font.Face, r rune) *render.Mask {
	b, _ := font.BoundString(face, string(r))
	const pad = 8
	w, h := (b.Max.X-b.Min.X).Ceil()+2*pad, (b.Max.Y-b.Min.Y).Ceil()+2*pad
	if w <= 2*pad || h <= 2*pad {
		return nil
	}
	img := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	d := font.Drawer{
		Dst:  img,
		Src:  image.Black,
		Face: face,
		Dot:  fixed.Point26_6{X: fixed.I(pad) - b.Min.X, Y: fixed.I(pad) - b.Min.Y},
	}
	d.DrawString(string(r))
	return render.NewMask(img)
}

var configKeys = map[string]plugin.Arg{
	"lat":         {Type: "float", Required: true, Description: "latitude, e.g. 52.52"},
	"lon":         {Type: "float", Required: true, Description: "longitude, e.g. 13.40"},
	"base":        {Type: "string", Default: defaultBase, Description: "Open-Meteo base URL"},
	"refresh":     {Type: "duration", Default: "15m", Description: "how often the forecast is fetched"},
	"stale_after": {Type: "duration", Description: "maximum age of loaded data before it answers an error; default 3 x refresh"},
}

// weather is the plugin. The forecast is fetched with the configured
// language, so the condition texts follow the global language.
type weather struct {
	plugin.Demand

	lat, lon   float64
	base       string
	refresh    time.Duration
	staleAfter time.Duration
	language   string

	mu      sync.Mutex
	data    *branch
	at      time.Time
	loadErr error
	ready   chan struct{}

	cur  *branch // snapshot for the current request
	req  *plugin.Request
	loc  *time.Location
	lang string
}

// forecastArgs are the arguments the forecast value reads (ADR 0120).
var forecastArgs = map[string]plugin.Arg{
	"days": {Type: "int", Default: 5, Description: "number of days, 1 to 5"},
}

// markArg selects the extrema the chart labels.
var markArg = plugin.Arg{
	Type: "string", Default: "none", Enum: []any{"none", "min", "max", "both"},
	EnumLabels: map[string]string{
		"none": "None",
		"min":  "Lowest",
		"max":  "Highest",
		"both": "Both",
	},
	Description: "mark the lowest and the highest value",
}

// legendArg hides the fill legend of the hours widget.
var legendArg = plugin.Arg{
	Type: "bool", Default: true,
	Description: "show which fill means rain, snow or both",
}

// valueEntry is one value the values widget can show. Numeric marks a number,
// so the widget draws it in the title role; a text value uses the detail role.
type valueEntry struct {
	key, de, en string
	numeric     bool
}

// valueEntries are the values of the values widget, in editor order. The keys
// are also the names of the text-page values.
var valueEntries = []valueEntry{
	{"temperature", "Temperatur", "Temperature", true},
	{"apparent", "Gefühlt", "Feels like", true},
	{"humidity", "Luftfeuchte", "Humidity", true},
	{"precipitation", "Niederschlag", "Precipitation", true},
	{"precipitation-probability", "Regenchance", "Chance of rain", true},
	{"precipitation-today", "Niederschlag heute", "Precipitation today", true},
	{"precipitation-next", "Nächster Niederschlag", "Next precipitation", false},
	{"wind", "Wind", "Wind", true},
	{"beaufort", "Windstärke", "Wind force", true},
	{"condition", "Wetterlage", "Condition", false},
	{"min-today", "Tiefstwert heute", "Lowest today", true},
	{"max-today", "Höchstwert heute", "Highest today", true},
	{"sunrise", "Sonnenaufgang", "Sunrise", false},
	{"sunset", "Sonnenuntergang", "Sunset", false},
	{"daylight", "Tageslicht", "Daylight", false},
	{"moon-phase", "Mondphase", "Moon phase", false},
	{"moon-illumination", "Mondhelligkeit", "Moon illumination", true},
	{"updated", "Stand", "Forecast time", false},
}

// defaultValueKeys are the values of the widget without an explicit selection.
var defaultValueKeys = []string{"temperature", "condition", "humidity", "precipitation-probability"}

var valueByKey = func() map[string]valueEntry {
	m := make(map[string]valueEntry, len(valueEntries))
	for _, v := range valueEntries {
		m[v.key] = v
	}
	return m
}()

// valueEnum lists the keys for the arg schema, so the editor offers one check
// box per value.
func valueEnum() []any {
	out := make([]any, len(valueEntries))
	for i, v := range valueEntries {
		out[i] = v.key
	}
	return out
}

// valueLabels names the keys for the editor in the configured language. The
// page keeps the keys, so the labels are only display text.
func valueLabels(lang string) map[string]string {
	out := make(map[string]string, len(valueEntries))
	for _, v := range valueEntries {
		if lang == "de" {
			out[v.key] = v.de
		} else {
			out[v.key] = v.en
		}
	}
	return out
}

// valuesArgs declares the shared arguments of the values widget.
func valuesArgs(lang string) map[string]plugin.Arg {
	return map[string]plugin.Arg{
		"title": {Type: "string", Description: "heading, empty for none"},
		"values": {
			Type: "list", Default: valueDefaults(), Description: "the values to show, in order",
			Enum: valueEnum(), EnumLabels: valueLabels(lang),
		},
	}
}

func valueDefaults() []any {
	out := make([]any, len(defaultValueKeys))
	for i, key := range defaultValueKeys {
		out[i] = key
	}
	return out
}

// conditionKeys lists the stable enum keys of a weather condition.
func conditionKeys() []string {
	keys := make([]string, 0, len(conditions)+1)
	for _, c := range conditions {
		keys = append(keys, c.key)
	}
	keys = append(keys, "unknown")
	sort.Strings(keys)
	return keys
}

func (w *weather) Describe() plugin.Description {
	image := []string{plugin.KindImage}
	return plugin.Description{
		Title:   "Weather (Open-Meteo)",
		Version: version(),
		Config:  configKeys,
		// Values give a text page the forecast without a widget (ADR 0111).
		Values: []plugin.ValueSpec{
			{Name: "temperature", Title: "Temperature", Type: plugin.ValueNumber, Unit: "°C", Precision: 1},
			{Name: "apparent", Title: "Feels like", Type: plugin.ValueNumber, Unit: "°C", Precision: 1},
			{Name: "humidity", Title: "Humidity", Type: plugin.ValueNumber, Unit: "%", Precision: 0},
			{Name: "precipitation", Title: "Precipitation", Type: plugin.ValueNumber, Unit: "mm", Precision: 1},
			{Name: "precipitation-probability", Title: "Chance of rain", Type: plugin.ValueNumber, Unit: "%", Precision: 0},
			{Name: "precipitation-today", Title: "Precipitation today", Type: plugin.ValueNumber, Unit: "mm", Precision: 1},
			{Name: "precipitation-next", Title: "Next precipitation", Type: plugin.ValueText},
			{Name: "wind", Title: "Wind", Type: plugin.ValueNumber, Unit: "km/h", Precision: 1},
			{Name: "beaufort", Title: "Wind force", Type: plugin.ValueNumber, Unit: "Bft", Precision: 0},
			{Name: "condition", Title: "Condition", Type: plugin.ValueText},
			{Name: "condition-key", Title: "Condition key", Type: plugin.ValueEnum, Enum: conditionKeys()},
			{Name: "min-today", Title: "Lowest today", Type: plugin.ValueNumber, Unit: "°C", Precision: 1},
			{Name: "max-today", Title: "Highest today", Type: plugin.ValueNumber, Unit: "°C", Precision: 1},
			{Name: "sunrise", Title: "Sunrise", Type: plugin.ValueTimestamp},
			{Name: "sunset", Title: "Sunset", Type: plugin.ValueTimestamp},
			{Name: "daylight", Title: "Daylight", Type: plugin.ValueText},
			{Name: "moon-phase", Title: "Moon phase", Type: plugin.ValueText},
			{Name: "moon-illumination", Title: "Moon illumination", Type: plugin.ValueNumber, Unit: "%", Precision: 0},
			{Name: "updated", Title: "Forecast time", Type: plugin.ValueTimestamp},
			{Name: "forecast", Title: "Daily forecast", Type: plugin.ValueText, Args: forecastArgs},
		},
		Widgets: []plugin.WidgetInfo{
			{Widget: "current", Title: "Current weather", Kinds: image, MinWidth: 160, MinHeight: 80,
				Sizes: []plugin.Span{{Columns: 3, Rows: 3}, {Columns: 6, Rows: 3}}},
			{Widget: "days", Title: "Daily forecast", Kinds: image, MinWidth: 200, MinHeight: 80,
				Sizes: []plugin.Span{{Columns: 3, Rows: 4}, {Columns: 6, Rows: 2}},
				Args:  forecastArgs},
			{Widget: "hours", Title: "Temperature today", Kinds: image, MinWidth: 200, MinHeight: 80,
				Sizes: []plugin.Span{{Columns: 6, Rows: 2}, {Columns: 6, Rows: 3}},
				Args:  map[string]plugin.Arg{"mark": markArg, "legend": legendArg}},
			{Widget: "sun", Title: "Sunrise and sunset", Kinds: image, MinWidth: 200, MinHeight: 80,
				Sizes: []plugin.Span{{Columns: 6, Rows: 2}, {Columns: 3, Rows: 2}}},
			{Widget: "moon", Title: "Moon phase", Kinds: image, MinWidth: 160, MinHeight: 80,
				Sizes: []plugin.Span{{Columns: 3, Rows: 2}, {Columns: 6, Rows: 2}}},
			{Widget: "values", Title: "Values", Kinds: image, MinWidth: 160, MinHeight: 60,
				Sizes: []plugin.Span{{Columns: 3, Rows: 2}, {Columns: 6, Rows: 2},
					{Columns: 3, Rows: 3}, {Columns: 6, Rows: 3}},
				Args: valuesArgs(w.language)},
		},
	}
}

func (w *weather) Configure(cfg plugin.Values, req *plugin.Request) error {
	if req.Version != 0 && req.Version < 9 {
		return fmt.Errorf("weather needs Paperboy protocol 9 or newer; this Paperboy reports %d", req.Version)
	}
	if err := cfg.Check(configKeys); err != nil {
		return err
	}
	w.lat, w.lon = cfg.Float("lat", 0), cfg.Float("lon", 0)
	if w.lat < -90 || w.lat > 90 || w.lon < -180 || w.lon > 180 {
		return errors.New("lat must be within -90..90 and lon within -180..180")
	}
	w.base = cfg.String("base", defaultBase)
	refresh, err := cfg.Duration("refresh", 15*time.Minute)
	if err != nil {
		return err
	}
	if refresh < time.Minute {
		return errors.New("refresh must be at least 1m")
	}
	staleAfter, err := cfg.Duration("stale_after", 3*refresh)
	if err != nil {
		return err
	}
	if staleAfter < refresh {
		return errors.New("stale_after must be at least refresh")
	}
	w.refresh, w.staleAfter, w.language = refresh, staleAfter, req.Lang()
	return nil
}

// Start fetches the forecast now and then every refresh and reports a change
// when it differs.
func (w *weather) Start(ctx context.Context, notify func(widgets ...string)) {
	w.ready = make(chan struct{})
	go func() {
		first := true
		var last string
		var next time.Time
		for {
			if !next.IsZero() {
				if !w.Wait(ctx, 0) {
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
			b, err := w.load(ctx)
			w.mu.Lock()
			if err != nil {
				w.loadErr = err
				fmt.Fprintln(os.Stderr, "weather:", err)
			} else {
				w.data, w.at, w.loadErr = &b, time.Now(), nil
			}
			w.mu.Unlock()
			if err == nil {
				sum, _ := json.Marshal(b)
				if !first && string(sum) != last {
					notify()
				}
				last = string(sum)
			}
			if first {
				close(w.ready)
				first = false
			}
			next = time.Now().Add(w.refresh)
		}
	}()
}

func (w *weather) load(ctx context.Context) (branch, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	f, err := fetch(ctx, http.DefaultClient, w.base, w.lat, w.lon)
	if err != nil {
		return branch{}, err
	}
	return branchOf(f, w.language)
}

func (w *weather) Prepare(req *plugin.Request) error {
	select {
	case <-w.ready:
	case <-time.After(10 * time.Second):
		return errors.New("forecast is still loading")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.data == nil {
		return w.loadErr
	}
	if w.staleAfter > 0 && !w.at.IsZero() {
		if age := time.Since(w.at); age > w.staleAfter {
			if w.loadErr != nil {
				return fmt.Errorf("weather data is stale: last update %s ago: %w", age.Round(time.Second), w.loadErr)
			}
			return fmt.Errorf("weather data is stale: last update %s ago", age.Round(time.Second))
		}
	}
	w.cur, w.req, w.loc, w.lang = w.data, req, req.Location(), req.Lang()
	return nil
}

func (w *weather) MaxAge(*plugin.Request) time.Duration { return 15 * time.Minute }

func (w *weather) t(de, en string) string { return w.req.T(de, en) }

func (w *weather) num(v float64, decimals int) string {
	return format.Number(v, decimals, w.lang)
}

func (w *weather) temp(v float64) string { return w.num(math.Round(v)+0, 0) + "°" }

func (w *weather) Render(req *plugin.Request, wr plugin.WidgetRequest, img *image.Paletted) error {
	switch wr.Widget {
	case "current":
		return w.current(wr, img)
	case "days":
		return w.days(wr, img)
	case "hours":
		return w.hours(wr, img)
	case "sun":
		return w.sun(wr, img)
	case "moon":
		return w.moon(wr, img)
	case "values":
		return w.valuesWidget(wr, img)
	}
	return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, wr.Widget)
}

func (w *weather) current(wr plugin.WidgetRequest, img *image.Paletted) error {
	b := img.Rect.Inset(wr.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(wr)
	}
	if !design.DrawHero(img, b, w.currentHero(), design.NewScale(w.req.TextPx(wr), b.Dy())) {
		return plugin.TooSmall(wr)
	}
	return nil
}

// currentHero builds the hero of the current widget. The details are ranks:
// the hero drops the range before it shortens the apparent temperature and the
// wind. The next precipitation stays the emphasized note.
func (w *weather) currentHero() design.Hero {
	c := w.cur.Current
	return design.Hero{
		Value:   w.num(c.Temp, 1),
		Unit:    "°C",
		Caption: c.Text,
		Details: []string{
			fmt.Sprintf("%s %s · %s %d", w.t("gefühlt", "feels"), w.temp(c.Apparent),
				w.t("Wind", "wind"), c.Beaufort),
			fmt.Sprintf("%s/%s", w.temp(w.cur.Today.Max), w.temp(w.cur.Today.Min)),
		},
		Note:        w.eventText(),
		KeepCaption: true,
		Icon:        icon(c.Symbol),
	}
}

// nextEvent is the first event of today that is not over yet; the forecast may
// be older than the request, so the widget decides at render time.
func (w *weather) nextEvent() *precipEvent {
	for i := range w.cur.Events {
		e := &w.cur.Events[i]
		end, err := time.Parse(time.RFC3339, e.End)
		if err != nil || !end.After(w.req.Now) {
			continue
		}
		return e
	}
	return nil
}

// eventText names the next precipitation: when it starts and how long it
// lasts, or when the running one ends.
func (w *weather) eventText() string {
	e := w.nextEvent()
	if e == nil {
		return w.t("Kein Regen heute", "No rain today")
	}
	start, errS := time.Parse(time.RFC3339, e.Start)
	end, errE := time.Parse(time.RFC3339, e.End)
	if errS != nil || errE != nil {
		return w.t("Kein Regen heute", "No rain today")
	}
	kind := w.t("Regen", "Rain")
	switch e.Type {
	case precipSnow:
		kind = w.t("Schnee", "Snow")
	case precipMixed:
		kind = w.t("Regen+Schnee", "Rain+snow")
	}
	if w.req.Now.Before(start) {
		return fmt.Sprintf("%s %s %s, %s %d h", kind, w.t("ab", "from"),
			start.In(w.loc).Format("15:04"), w.t("ca.", "about"), int(end.Sub(start).Hours()))
	}
	return fmt.Sprintf("%s %s %s", kind, w.t("bis", "until"), end.In(w.loc).Format("15:04"))
}

func (w *weather) dayList(n int) []day {
	n = min(max(n, 1), 5)
	if len(w.cur.Days) < n {
		n = len(w.cur.Days)
	}
	return w.cur.Days[:n]
}

func (w *weather) days(wr plugin.WidgetRequest, img *image.Paletted) error {
	b := img.Rect.Inset(wr.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(wr)
	}
	list := w.dayList(wr.Arg().Int("days", 5))
	if len(list) == 0 {
		return nil
	}
	cw := b.Dx() / len(list)
	h := b.Dy()
	text := min(float64(h)*0.17, w.req.TextPx(wr)*0.9)
	for i, d := range list {
		col := image.Rect(b.Min.X+i*cw, b.Min.Y, b.Min.X+(i+1)*cw, b.Max.Y)
		cx := col.Min.X + cw/2
		label := d.Label
		if i == 0 {
			label = w.t("Heute", "Today")
		}
		render.Text(img, label, cx, col.Min.Y+h*18/100, render.Style{Size: text, Bold: true, Shrink: true}, cw-4, color.Black, render.Center)
		iconH := h * 45 / 100
		icon(symbol(d.Code, true)).Draw(img, image.Rect(col.Min.X, col.Min.Y+h*24/100, col.Max.X, col.Min.Y+h*24/100+iconH), iconH*85/100, render.Center)
		render.Text(img, w.temp(d.Max)+" / "+w.temp(d.Min), cx, col.Max.Y-h*4/100, render.Style{Size: text, Shrink: true}, cw-4, color.Black, render.Center)
		if i > 0 && wr.Layout.RulePx > 0 {
			render.VLine(img, col.Min.X, col.Min.Y+h/10, col.Max.Y-h/10, wr.Layout.RulePx)
		}
	}
	return nil
}

// hours draws today's temperature as a line over a time axis with the
// precipitation probability as bars. The fill of a bar names the type: rain is
// shaded, snow hatched and a mixed hour solid.
func (w *weather) hours(wr plugin.WidgetRequest, img *image.Paletted) error {
	b := img.Rect.Inset(wr.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(wr)
	}
	pts := w.cur.Hours
	if len(pts) < 2 {
		return nil
	}
	lo, hi := 1e9, -1e9
	type sample struct {
		t    time.Time
		temp float64
		prob float64
		fill string
	}
	var ss []sample
	for _, p := range pts {
		t, err := time.Parse(time.RFC3339, p.Time)
		if err != nil {
			continue
		}
		v := p.Values["temp"]
		lo, hi = min(lo, v), max(hi, v)
		fill := "shade"
		switch p.Type {
		case precipSnow:
			fill = "hatch"
		case precipMixed:
			fill = "solid"
		}
		ss = append(ss, sample{t.In(w.loc), v, p.Values["precip_prob"], fill})
	}
	if len(ss) < 2 {
		return nil
	}
	lo, hi = float64(int(lo)-1), float64(int(hi)+1)
	day := time.Date(ss[0].t.Year(), ss[0].t.Month(), ss[0].t.Day(), 0, 0, 0, 0, w.loc)
	temps := make([]design.Point, len(ss))
	rain := make([]design.Point, len(ss))
	for i, s := range ss {
		temps[i] = design.Point{At: s.t, Value: s.temp}
		rain[i] = design.Point{At: s.t, Value: s.prob, Fill: s.fill}
	}
	ticks := make([]time.Time, 0, 5)
	for h := 0; h <= 24; h += 6 {
		ticks = append(ticks, day.Add(time.Duration(h)*time.Hour))
	}
	var legend []design.LegendItem
	if wr.Arg().Bool("legend", true) {
		legend = []design.LegendItem{
			{Label: w.t("Regen %", "rain %"), Fill: "shade"},
			{Label: w.t("Schnee %", "snow %"), Fill: "hatch"},
			{Label: w.t("beides %", "mixed %"), Fill: "solid"},
		}
	}
	if !design.DrawTrend(img, b, design.Trend{
		From: day,
		To:   day.Add(24 * time.Hour),
		Series: []design.Series{
			{Points: rain, Style: design.Bars, Scale: &design.Range{Min: 0, Max: 100}, Fill: "shade"},
			{Points: temps, Style: design.Line, Width: 2, Halo: true},
		},
		Range: &design.Range{Min: lo, Max: hi},
		Axis:  true,
		Ticks: ticks,
		Marks: design.ExtremaMarks(wr.Arg().String("mark", "none"), temps, w.temp),
		TickFormat: func(t time.Time) string {
			return fmt.Sprintf("%02d", t.Hour())
		},
		Now:    w.req.Now.In(w.loc),
		Label:  w.t("Temperatur (°C)", "Temperature (°C)"),
		Legend: legend,
		Format: w.temp,
	}, design.NewScale(w.req.TextPx(wr), b.Dy())) {
		return plugin.TooSmall(wr)
	}
	return nil
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// valuesWidget draws the selected values with the shared values component.
// The order of the list is the priority; the component drops the last values
// when the cell runs out of room.
func (w *weather) valuesWidget(wr plugin.WidgetRequest, img *image.Paletted) error {
	keys := wr.Arg().Strings("values")
	if len(keys) == 0 {
		if _, set := wr.Arg()["values"]; set {
			return nil
		}
		keys = defaultValueKeys
	}
	b := img.Rect.Inset(wr.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(wr)
	}
	facts := make([]design.Fact, 0, len(keys))
	for _, key := range keys {
		f, ok := w.valueFact(key)
		if !ok {
			return fmt.Errorf("%w %q", plugin.ErrUnknownValue, key)
		}
		facts = append(facts, f)
	}
	if len(facts) == 0 {
		return nil
	}
	s := design.NewScale(w.req.TextPx(wr), b.Dy())
	if !design.Values(img, b, facts, s, design.ValuesOptions{
		Title: wr.Arg().String("title", ""),
		Rule:  max(wr.Layout.RulePx, 1),
	}) {
		return plugin.TooSmall(wr)
	}
	return nil
}

// valueFact formats one value of the values widget. A value with no data
// becomes a dash, so a page keeps its rows.
func (w *weather) valueFact(key string) (design.Fact, bool) {
	entry, ok := valueByKey[key]
	if !ok {
		return design.Fact{}, false
	}
	label := entry.en
	if w.lang == "de" {
		label = entry.de
	}
	c, t := w.cur.Current, w.cur.Today
	value := "–"
	switch key {
	case "temperature":
		value = w.num(c.Temp, 1) + " °C"
	case "apparent":
		value = w.num(c.Apparent, 1) + " °C"
	case "humidity":
		value = w.num(c.Humidity, 0) + " %"
	case "precipitation":
		value = w.num(c.Precip, 1) + " mm"
	case "precipitation-probability":
		if c.PrecipProb != nil {
			value = w.num(*c.PrecipProb, 0) + " %"
		}
	case "precipitation-today":
		value = w.num(t.Precip, 1) + " mm"
	case "precipitation-next":
		value = w.eventText()
	case "wind":
		value = w.num(c.Wind, 1) + " km/h"
	case "beaufort":
		value = fmt.Sprintf("%d Bft", c.Beaufort)
	case "condition":
		value = c.Text
	case "min-today":
		value = w.num(t.Min, 1) + " °C"
	case "max-today":
		value = w.num(t.Max, 1) + " °C"
	case "sunrise":
		value = w.clock(t.Sunrise)
	case "sunset":
		value = w.clock(t.Sunset)
	case "daylight":
		value = w.daylightText(w.daylight())
	case "moon-phase":
		phase, _ := moonPhase(w.req.Now)
		value = w.moonName(phase)
	case "moon-illumination":
		_, illumination := moonPhase(w.req.Now)
		value = w.num(illumination*100, 0) + " %"
	case "updated":
		value = w.clock(w.cur.Updated)
	}
	return design.Fact{Label: label, Value: value, Text: !entry.numeric}, true
}

// clock formats one RFC 3339 timestamp as the local time of the forecast.
func (w *weather) clock(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return "–"
	}
	if w.loc != nil {
		t = t.In(w.loc)
	}
	return t.Format("15:04")
}

// Values answers the declared values of a text page from the forecast the
// plugin loaded (ADR 0111). forecast carries one line per day.
func (w *weather) Values(req *plugin.Request) (map[string]plugin.Value, error) {
	if err := req.ValueArgs.Check(forecastArgs); err != nil {
		return nil, err
	}
	out := make(map[string]plugin.Value, len(req.Values))
	c, t := w.cur.Current, w.cur.Today
	at := func(s string) (plugin.Value, error) {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return plugin.Value{}, fmt.Errorf("time %q: %w", s, err)
		}
		return plugin.TimestampValue(v), nil
	}
	for _, name := range req.Values {
		switch name {
		case "temperature":
			out[name] = plugin.NumberValue(c.Temp)
		case "apparent":
			out[name] = plugin.NumberValue(c.Apparent)
		case "humidity":
			out[name] = plugin.NumberValue(c.Humidity)
		case "precipitation":
			out[name] = plugin.NumberValue(c.Precip)
		case "precipitation-probability":
			prob := 0.0
			if c.PrecipProb != nil {
				prob = *c.PrecipProb
			}
			out[name] = plugin.NumberValue(prob)
		case "precipitation-today":
			out[name] = plugin.NumberValue(t.Precip)
		case "precipitation-next":
			out[name] = plugin.TextValue(w.eventText())
		case "wind":
			out[name] = plugin.NumberValue(c.Wind)
		case "beaufort":
			out[name] = plugin.NumberValue(float64(c.Beaufort))
		case "condition":
			out[name] = plugin.TextValue(c.Text)
		case "condition-key":
			out[name] = plugin.EnumValue(conditionKey(c.Code))
		case "min-today":
			out[name] = plugin.NumberValue(t.Min)
		case "max-today":
			out[name] = plugin.NumberValue(t.Max)
		case "sunrise", "sunset":
			s := t.Sunrise
			if name == "sunset" {
				s = t.Sunset
			}
			v, err := at(s)
			if err != nil {
				return nil, err
			}
			out[name] = v
		case "daylight":
			out[name] = plugin.TextValue(w.daylightText(w.daylight()))
		case "moon-phase":
			phase, _ := moonPhase(w.req.Now)
			out[name] = plugin.TextValue(w.moonName(phase))
		case "moon-illumination":
			_, illumination := moonPhase(w.req.Now)
			out[name] = plugin.NumberValue(illumination * 100)
		case "updated":
			v, err := at(w.cur.Updated)
			if err != nil {
				return nil, err
			}
			out[name] = v
		case "forecast":
			out[name] = plugin.TextValue(w.forecastLines(req.ValueArgs.Int("days", 5)))
		default:
			return nil, fmt.Errorf("%w %q", plugin.ErrUnknownValue, name)
		}
	}
	return out, nil
}

// forecastLines is the daily forecast as one line per day: label, condition
// and the range.
func (w *weather) forecastLines(days int) string {
	var lines []string
	for i, d := range w.dayList(days) {
		label := d.Label
		if i == 0 {
			label = w.t("Heute", "Today")
		}
		lines = append(lines, fmt.Sprintf("%s %s %s/%s", label, d.Text, w.temp(d.Max), w.temp(d.Min)))
	}
	return strings.Join(lines, "\n")
}
