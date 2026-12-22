// Package builtin is Paperboy's own plugin "paperboy" (ADR 0049). It runs in
// the Paperboy process and offers the widgets that need no data source: free
// text, a banner, a clock, the Paperboy logo, readings, the device status of
// ADR 0115 and the fixed status bar of ADR 0168 and ADR 0195.
package builtin

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/format"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
	"github.com/maehld/paperboy/sdk/shopicons"
	"github.com/maehld/paperboy/server/internal/reading"
)

// Name is the plugin name pages use, e.g. paperboy/text.
const Name = "paperboy"

// The status bar and the battery icon take their minimum lengths from the
// body text (ADR 0208). Each share reproduces the former absolute value at a
// body of 16 px, so the 100 % output stays the same. Only the one-pixel floor
// is a deliberate fixed token: a gap or an icon never vanishes.
const (
	minInkPx = 1

	minBarInnerShare = 4.0 / 16.0  // 4 px at body 16
	minGapShare      = 2.0 / 16.0  // 2 px at body 16
	chipPaddingShare = 3.0 / 16.0  // 3 px at body 16
	minTitleShare    = 24.0 / 16.0 // 24 px at body 16
	chipInsetShare   = 2.0 / 16.0  // 2 px at body 16
	iconWidthShare   = 4.0 / 16.0  // 4 px at body 16
	iconHeightShare  = 3.0 / 16.0  // 3 px at body 16
	statusRowShare   = 12.0 / 16.0 // 12 px at body 16
)

// statusBarTextShare is the bar text size as a share of the rendered bar
// height. The default bar is 1.5 × Body, so the bar text role BarText is
// 0.75 × Body: 12 px at 100 % and 24 px at 200 %.
const statusBarTextShare = 0.5

// bodyPx returns a minimum length as a share of the body text, rounded and at
// least one pixel.
func bodyPx(body, share float64) int {
	return max(minInkPx, int(math.Round(body*share)))
}

// Plugin implements plugin.Handler and plugin.Valuer.
type Plugin struct{}

var (
	_ plugin.Handler = Plugin{}
	_ plugin.Valuer  = Plugin{}
)

func (Plugin) Describe() plugin.Description {
	image := []string{plugin.KindImage}
	return plugin.Description{
		Title: "Paperboy",
		// Values need no data source: a text page can show its title and the
		// time without another plugin (ADR 0111).
		Values: []plugin.ValueSpec{
			{Name: "title", Title: "Page title", Type: plugin.ValueText},
			{Name: "time", Title: "Current time", Type: plugin.ValueTimestamp},
			{Name: "date", Title: "Current date", Type: plugin.ValueTimestamp},
			{Name: "now", Title: "Current date and time", Type: plugin.ValueTimestamp},
			{Name: "long", Title: "Long line", Type: plugin.ValueText},
			{Name: "block", Title: "Text block", Type: plugin.ValueText},
			// The room the device hangs in, not the weather outside: the
			// plugin prefix keeps it apart from weather/temperature.
			{Name: reading.Temperature, Title: "Room temperature", Type: plugin.ValueNumber, Unit: "°C", Precision: 1},
			{Name: reading.Humidity, Title: "Room humidity", Type: plugin.ValueNumber, Unit: "%", Precision: 0},
		},
		Widgets: []plugin.WidgetInfo{
			{Widget: "battery", Title: "Battery", Kinds: image, Sizes: []plugin.Span{{Columns: 1, Rows: 1}, {Columns: 2, Rows: 1}, {Columns: 3, Rows: 1}, {Columns: 2, Rows: 2}},
				Args: map[string]plugin.Arg{
					"device": {Type: "string", Description: "device id; default the device that shows the page"},
					"label":  {Type: "string", Default: "auto", Description: "auto, percent, volts or none", Enum: []any{"auto", "percent", "volts", "none"}},
					"align":  {Type: "string", Default: "center", Description: "left, center or right", Enum: []any{"left", "center", "right"}},
				}},
			{Widget: "device-status", Title: "Device status", Kinds: image, Sizes: []plugin.Span{{Columns: 2, Rows: 2}, {Columns: 3, Rows: 2}, {Columns: 6, Rows: 1}, {Columns: 6, Rows: 2}, {Columns: 6, Rows: 3}},
				Args: map[string]plugin.Arg{
					"devices": {Type: "list", Description: "device ids; default the device that shows the page"},
					"battery": {Type: "bool", Default: true, Description: "battery charge"},
					"runtime": {Type: "bool", Default: true, Description: "estimated battery runtime"},
					"seen":    {Type: "bool", Default: true, Description: "time since the last contact"},
				}},
			{Widget: "reading", Title: "Reading", Kinds: image, Sizes: []plugin.Span{{Columns: 1, Rows: 1}, {Columns: 2, Rows: 1}, {Columns: 3, Rows: 1}, {Columns: 3, Rows: 2}},
				Args: map[string]plugin.Arg{
					"name":   {Type: "string", Default: reading.Temperature, Description: "reading of the catalog", Enum: readingNames()},
					"device": {Type: "string", Description: "device id; default the device that shows the page"},
					"label":  {Type: "bool", Default: false, Description: "the catalog title above the value"},
					"unit":   {Type: "bool", Default: true, Description: "unit after the value"},
					"age":    {Type: "bool", Default: true, Description: "age in the caption once the value is older than an hour"},
					"align":  {Type: "string", Default: "center", Description: "left, center or right", Enum: []any{"left", "center", "right"}},
				}},
			{Widget: "text", Title: "Text", Kinds: image, Sizes: []plugin.Span{{Columns: 2, Rows: 1}, {Columns: 6, Rows: 1}},
				Args: map[string]plugin.Arg{
					"text":  {Type: "string", Required: true, Description: "lines separated by \\n"},
					"align": {Type: "string", Default: "center", Enum: []any{"left", "center", "right"}},
					"size":  {Type: "float", Default: 0.5, Description: "text height as a fraction of the line height"},
					"bold":  {Type: "bool", Default: false},
				}},
			{Widget: "banner", Title: "Banner", Kinds: image, Sizes: []plugin.Span{{Columns: 3, Rows: 4}, {Columns: 6, Rows: 2}, {Columns: 6, Rows: 4}, {Columns: 6, Rows: 8}},
				Args: map[string]plugin.Arg{
					"emoji":    {Type: "string", Description: "large emoji above the title; unsupported sequences are removed"},
					"title":    {Type: "string", Required: true, Description: "lines separated by \\n"},
					"subtitle": {Type: "string", Description: "lines separated by \\n"},
					"invert":   {Type: "bool", Default: false, Description: "white ink on a black cell"},
				}},
			{Widget: "clock", Title: "Clock", Kinds: image, Sizes: []plugin.Span{{Columns: 2, Rows: 1}, {Columns: 3, Rows: 2}, {Columns: 6, Rows: 2}},
				Args: map[string]plugin.Arg{
					"format": {Type: "string", Default: "time", Description: "time, date, datetime or auto: the longest date form that fits plus the time", Enum: []any{"time", "date", "datetime", "auto"}},
					"align":  {Type: "string", Default: "center", Description: "left, center or right", Enum: []any{"left", "center", "right"}},
				}},
			{Widget: "logo", Title: "Paperboy logo", Kinds: []string{plugin.KindImage}, Sizes: []plugin.Span{{Columns: 2, Rows: 1}, {Columns: 3, Rows: 2}, {Columns: 4, Rows: 3}, {Columns: 6, Rows: 3}},
				Args: map[string]plugin.Arg{
					"wordmark": {Type: "bool", Default: false, Description: "with the wordmark, as in the lockup"},
				}},
		},
	}
}

func (Plugin) Configure(plugin.Values, *plugin.Request) error { return nil }

// Values answers the declared values of a text page: the page title and the
// page's moment. date is midnight, so Paperboy shows its date; time and now
// are the current moment and show their time (ADR 0111).
func (Plugin) Values(req *plugin.Request) (map[string]plugin.Value, error) {
	out := make(map[string]plugin.Value, len(req.Values))
	now := req.Now.In(req.Location())
	for _, name := range req.Values {
		switch name {
		case "title":
			out[name] = plugin.TextValue(req.Page.Title)
		case "time", "now":
			out[name] = plugin.TimestampValue(now)
		case "date":
			out[name] = plugin.TimestampValue(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()))
		case "long":
			out[name] = plugin.TextValue("Diese Zeile ist absichtlich zu lang für das Display.")
		case "block":
			out[name] = plugin.TextValue("Zeile eins mit einem sehrlangenWort\nZeile zwei\nZeile drei\nZeile vier")
		case reading.Temperature, reading.Humidity:
			// A device without the reading omits that name, so only its cell
			// shows the notice and the other values still resolve (ADR 0163).
			if v, err := readingValue(req, name); err == nil {
				out[name] = v
			}
		default:
			return nil, fmt.Errorf("%w %q", plugin.ErrUnknownValue, name)
		}
	}
	return out, nil
}

func align(s string, def render.Align) render.Align {
	switch s {
	case "left":
		return render.Left
	case "center":
		return render.Center
	case "right":
		return render.Right
	}
	return def
}

func (p Plugin) Render(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	switch w.Widget {
	case "status-bar":
		return p.statusBar(req, w, img)
	case "text":
		return p.text(w, img)
	case "banner":
		return p.banner(req, w, img)
	case "clock":
		return p.clock(req, w, img)
	case "logo":
		return p.logo(w, img)
	case "battery":
		return p.battery(req, w, img)
	case "device-status":
		return p.deviceStatus(req, w, img)
	case "reading":
		return p.readingWidget(req, w, img)
	}
	return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
}

// statusBar draws the fixed status bar of a display type: the page title
// and its page indicator on the left, then temperature, humidity, clock and
// battery right-aligned (ADR 0168). All text uses one size; the title is bold
// and the battery icon takes the text size. A message replaces the chrome:
// inline after the title, else the whole bar (ADR 0196).
func (Plugin) statusBar(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	a := w.Arg()
	b := img.Rect
	pad := w.Layout.PaddingPx
	body := req.TextPx(w)
	innerH := b.Dy() - 2*pad
	minInner := bodyPx(body, minBarInnerShare)
	if innerH < minInner || b.Dx()-2*pad < minInner {
		return plugin.TooSmall(w)
	}
	title, items, battery := statusBarContent(req, a)
	if message := a.String("message", ""); message != "" {
		return drawStatusBarMessage(w, img, title, items, battery, message, body)
	}
	left := b.Min.X + pad
	right := b.Max.X - pad
	available := right - left
	size := fitStatusBarSize(title, items, battery, available, b.Dy(), innerH, body)
	gap := statusBarGap(body, size)
	baseline := b.Min.Y + b.Dy()/2 + int(size*0.36)
	drawStatusBarRight(img, b, &right, baseline, size, gap, items, battery, left, innerH, body)
	render.Text(img, title, left, baseline, render.Style{Size: size, Bold: true, Shrink: true},
		max(right-left, 1), color.Black, render.Left)
	return nil
}

// fitStatusBarSize returns the one text size of the bar. All text shares one
// size; a crowded status bar steps it down, so the title and the right group
// stay equal and readable. The gap follows the body text, so the bar keeps the
// same branch at 100 % and 200 % (ADR 0208).
func fitStatusBarSize(title string, items []string, battery *plugin.BatteryStatus, available, barHeight, innerHeight int, body float64) float64 {
	size := float64(barHeight) * statusBarTextShare
	for {
		gap := statusBarGap(body, size)
		total := render.Measure(title, size, true) + statusBarRightWidth(items, battery, size, gap, innerHeight)
		if len(items) == 0 && battery == nil || total <= available || size <= render.MinSize {
			break
		}
		size--
	}
	return size
}

// statusBarGap is the space between the parts of the bar: half the text size,
// with a floor that follows the body text (2 px at body 16).
func statusBarGap(body, size float64) int {
	return max(bodyPx(body, minGapShare), int(size*0.5))
}

// statusBarContent builds the title, the right group and the battery reading.
func statusBarContent(req *plugin.Request, a plugin.Values) (string, []string, *plugin.BatteryStatus) {
	title := req.Page.Title
	if a.Bool("page_indicator", true) && req.Page.Count > 1 {
		title += fmt.Sprintf(" %d/%d", req.Page.Number, req.Page.Count)
	}
	// The right group, from left to right. A pipe separates the readings and
	// the clock; it belongs between two shown values, not after the last one.
	var leftToRight []string
	if a.Bool("temperature", false) {
		leftToRight = append(leftToRight, statusBarReading(req, reading.Temperature))
	}
	if a.Bool("humidity", false) {
		leftToRight = append(leftToRight, statusBarReading(req, reading.Humidity))
	}
	if clock := a.String("clock", "time"); clock != "none" {
		if s := clockText(req, clock); s != "" {
			leftToRight = append(leftToRight, s)
		}
	}
	var items []string
	for i, s := range leftToRight {
		if i > 0 {
			items = append(items, "|")
		}
		items = append(items, s)
	}
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	var battery *plugin.BatteryStatus
	if a.Bool("battery", false) {
		if dev := statusDevice(req, ""); dev != nil {
			battery = dev.Battery
		}
	}
	return title, items, battery
}

// statusBarRightWidth is the width of the right group at one text size.
func statusBarRightWidth(items []string, battery *plugin.BatteryStatus, size float64, gap, innerHeight int) int {
	width := 0
	if batteryIcon(battery) != "" {
		iconH := min(size, float64(innerHeight))
		width += int(iconH*2) + gap
	}
	for _, s := range items {
		width += render.Measure(s, size, false) + gap
	}
	return width
}

// drawStatusBarRight draws the battery icon and the right group. The icon
// follows the text size and centres on the text middle (ADR 0219).
func drawStatusBarRight(img *image.Paletted, b image.Rectangle, right *int, baseline int, size float64, gap int, items []string, battery *plugin.BatteryStatus, minX, innerHeight int, body float64) {
	if icon := batteryIcon(battery); icon != "" {
		iconH := min(size, float64(innerHeight))
		iconW := int(iconH * 2)
		if iconW >= bodyPx(body, iconWidthShare) && int(iconH) >= bodyPx(body, iconHeightShare) && *right-iconW-gap > minX {
			mid := baseline - int(capHeight(size)/2)
			top := mid - int(iconH)/2
			r := image.Rect(*right-iconW, top, *right, top+int(iconH))
			shopicons.DrawRotated(img, icon, r, color.Black)
			*right -= iconW + gap
		}
	}
	for _, s := range items {
		statusBarText(img, s, size, baseline, right, gap, minX)
	}
}

// drawStatusBarMessage lays the message inline after the title when it fits.
// Otherwise the whole bar turns into the message (ADR 0196).
func drawStatusBarMessage(w plugin.WidgetRequest, img *image.Paletted, title string, items []string, battery *plugin.BatteryStatus, message string, body float64) error {
	b := img.Rect
	pad := w.Layout.PaddingPx
	left := b.Min.X + pad
	right := b.Max.X - pad
	available := right - left
	size := float64(b.Dy()) * statusBarTextShare
	gap := statusBarGap(body, size)
	chipPad := max(bodyPx(body, chipPaddingShare), int(size*0.3))
	messageWidth := render.Measure(message, size, false) + 2*chipPad
	rightWidth := statusBarRightWidth(items, battery, size, gap, b.Dy()-2*pad)
	titleWidth := render.Measure(title, size, true)
	minTitle := min(titleWidth, max(bodyPx(body, minTitleShare), render.Measure("…", size, true)))
	// The message keeps its full text. It never shrinks or truncates to keep
	// the title or the right group. When the full message does not fit, the
	// whole bar becomes the message.
	if messageWidth+rightWidth+2*gap+minTitle <= available {
		baseline := b.Min.Y + b.Dy()/2 + int(size*0.36)
		titleMax := available - messageWidth - rightWidth - 2*gap
		chipX := left + min(titleWidth, titleMax) + gap
		drawStatusBarRight(img, b, &right, baseline, size, gap, items, battery, left, b.Dy()-2*pad, body)
		render.Text(img, title, left, baseline, render.Style{Size: size, Bold: true, Shrink: true}, titleMax, color.Black, render.Left)
		inset := max(bodyPx(body, chipInsetShare), b.Dy()/10)
		chip := image.Rect(chipX, b.Min.Y+inset, chipX+messageWidth, b.Max.Y-inset)
		if chip.Empty() {
			chip = b
		}
		fillRoundedChip(img, chip, max(bodyPx(body, chipInsetShare), min(chip.Dy()/3, int(size*0.4))))
		render.Text(img, message, chip.Min.X+chipPad, baseline, render.Style{Size: size, Bold: false}, chip.Dx()-2*chipPad, color.White, render.Left)
		return nil
	}
	render.FillColor(img, b, color.Black)
	baseline := b.Min.Y + b.Dy()/2 + int(size*0.36)
	render.Text(img, message, b.Min.X+b.Dx()/2, baseline, render.Style{Size: size, Bold: true, Shrink: true}, b.Dx()-2*pad, color.White, render.Center)
	return nil
}

// fillRoundedChip fills r black and clears the four rounded corners. The full
// bar keeps square corners; only an inline message is a chip.
func fillRoundedChip(img *image.Paletted, r image.Rectangle, radius int) {
	render.FillColor(img, r, color.Black)
	if radius < 1 {
		return
	}
	rr := radius * radius
	for dy := 0; dy < radius; dy++ {
		for dx := 0; dx < radius; dx++ {
			// The corner circle has its center at (radius, radius).
			if (dx-radius)*(dx-radius)+(dy-radius)*(dy-radius) < rr {
				continue
			}
			for _, p := range []image.Point{
				{X: r.Min.X + dx, Y: r.Min.Y + dy},
				{X: r.Max.X - 1 - dx, Y: r.Min.Y + dy},
				{X: r.Min.X + dx, Y: r.Max.Y - 1 - dy},
				{X: r.Max.X - 1 - dx, Y: r.Max.Y - 1 - dy},
			} {
				render.FillColor(img, image.Rect(p.X, p.Y, p.X+1, p.Y+1), color.White)
			}
		}
	}
}

// statusBarText draws one right-aligned item of the status bar and moves the right edge
// left for the next item.
func statusBarText(img *image.Paletted, s string, size float64, baseline int, right *int, gap, minX int) {
	if s == "" {
		return
	}
	w := render.Measure(s, size, false)
	if w < 1 || *right-w < minX {
		return
	}
	render.Text(img, s, *right, baseline, render.Style{Size: size, Shrink: true}, w+2, color.Black, render.Right)
	*right -= w + gap
}

// statusBarReading is one reading of the device as a single status bar text, e.g.
// "21,5 °C". A missing reading says so in the page language.
func statusBarReading(req *plugin.Request, name string) string {
	spec, ok := reading.Lookup(name)
	if !ok {
		return ""
	}
	r, ok := deviceReading(statusDevice(req, ""), name)
	if !ok {
		return req.T("keine Messung", "no reading")
	}
	text := format.Number(r.Value, spec.Precision, req.Lang())
	if spec.Unit != "" {
		text += " " + spec.Unit
	}
	return text
}

// textLines splits the text argument into lines. A literal \n and a real line
// break are the same, and one trailing line break adds no empty line.
func textLines(s string) []string {
	s = strings.ReplaceAll(s, `\n`, "\n")
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}

func (Plugin) text(w plugin.WidgetRequest, img *image.Paletted) error {
	a := w.Arg()
	lines := textLines(a.String("text", ""))
	pad := w.Layout.PaddingPx
	b := img.Rect.Inset(pad)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	lineH := b.Dy() / len(lines)
	al := align(a.String("align", "center"), render.Center)
	x := b.Min.X + b.Dx()/2
	switch al {
	case render.Left:
		x = b.Min.X
	case render.Right:
		x = b.Max.X
	}
	for i, l := range lines {
		base := b.Min.Y + i*lineH + lineH*3/5
		render.Text(img, l, x, base, render.Style{Size: float64(lineH) * a.Float("size", 0.5), Bold: a.Bool("bold", false), Shrink: true},
			b.Dx(), color.Black, al)
	}
	return nil
}

var (
	daysDE   = [7]string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"}
	monthsDE = [12]string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}
)

// dateForms returns the date of now from the longest to the shortest form.
func dateForms(req *plugin.Request) []string {
	now := req.Now.In(req.Location())
	if req.Lang() == "en" {
		return []string{
			now.Format("Monday, January 2, 2006"),
			now.Format("Mon, Jan 2, 2006"),
			now.Format("Mon, Jan 2"),
			now.Format("Jan 2"),
		}
	}
	day := daysDE[now.Weekday()]
	return []string{
		fmt.Sprintf("%s, %d. %s %d", day, now.Day(), monthsDE[now.Month()-1], now.Year()),
		fmt.Sprintf("%s, %d.%d.%d", day[:2], now.Day(), int(now.Month()), now.Year()),
		fmt.Sprintf("%s, %d.%d.", day[:2], now.Day(), int(now.Month())),
		fmt.Sprintf("%d.%d.", now.Day(), int(now.Month())),
	}
}

// dateClockText builds the right side of the status bar: the date (arg date, in
// the longest form that fits) and the time (arg clock). When even the shortest
// date does not fit, the date is left out.
func dateClockText(req *plugin.Request, a plugin.Values, fits func(string) bool) string {
	clock := ""
	if a.Bool("clock", true) {
		clock = req.Now.In(req.Location()).Format("15:04")
	}
	if !a.Bool("date", false) {
		return clock
	}
	for _, d := range dateForms(req) {
		s := d
		if clock != "" {
			s += "  " + clock
		}
		if fits(s) {
			return s
		}
	}
	return clock
}

func clockText(req *plugin.Request, format string) string {
	now := req.Now.In(req.Location())
	date := now.Format("2.1.2006")
	day := [7]string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}[now.Weekday()]
	if req.Lang() == "en" {
		date = now.Format("Jan 2, 2006")
		day = now.Weekday().String()[:3]
	}
	switch format {
	case "date":
		return day + ", " + date
	case "datetime":
		return day + ", " + date + " " + now.Format("15:04")
	}
	return now.Format("15:04")
}

func (Plugin) clock(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	a := w.Arg()
	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	size := float64(b.Dy()) * 0.7
	s := clockText(req, a.String("format", "time"))
	if a.String("format", "time") == "auto" {
		// The status bar uses the longest date form that fits and keeps the time
		// when even the shortest date does not fit.
		s = dateClockText(req, plugin.Values{"date": true, "clock": true}, func(candidate string) bool {
			return render.Measure(candidate, size, false) <= b.Dx()
		})
	}
	if s == "" {
		return nil
	}
	al := align(a.String("align", "center"), render.Center)
	x := b.Min.X + b.Dx()/2
	switch al {
	case render.Left:
		x = b.Min.X
	case render.Right:
		x = b.Max.X
	}
	render.Text(img, s, x, b.Min.Y+b.Dy()/2+int(size*0.36), render.Style{Size: size, Bold: true, Shrink: true},
		b.Dx(), color.Black, al)
	return nil
}
