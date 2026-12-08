package main

import (
	"fmt"
	"image"
	"math"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// minCellWidthShare and minCellHeightShare are the smallest inner cell that a
// widget draws in, as multiples of the body text. At a body of 16 px they are
// the former 40 × 24 px, so the 100 % output is unchanged; at 200 % the same
// logical cell is twice as large (ADR 0208).
const (
	minCellWidthShare  = 2.5 // 40 px at body 16
	minCellHeightShare = 1.5 // 24 px at body 16
)

// minCell returns the smallest inner cell for the body text. It rounds up, so
// a cell that meets the share at 100 % also meets it at 200 %.
func minCell(body float64) (width, height int) {
	return int(math.Ceil(body * minCellWidthShare)), int(math.Ceil(body * minCellHeightShare))
}

// wideWidthShare and factsWidthShare are the smallest widths for two columns,
// as multiples of the body text: 500 and 560 px at a body of 16 px. A doubled
// cell at 200 % therefore keeps the same two-column branch (ADR 0208).
const (
	wideWidthShare  = 500.0 / 16.0
	factsWidthShare = 560.0 / 16.0
)

// wideWidth reports whether a cell is wide enough for two columns.
func wideWidth(b image.Rectangle, s design.Scale) bool {
	return float64(b.Dx()) >= s.Body*wideWidthShare
}

// Render draws one widget on an image display.
func (v *vicare) Render(_ *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	body := v.req.TextPx(w)
	b := img.Rect.Inset(w.Layout.PaddingPx)
	if minW, minH := minCell(body); b.Dx() < minW || b.Dy() < minH {
		return plugin.TooSmall(w)
	}
	s := design.NewScale(body, b.Dy())
	rule := max(w.Layout.RulePx, 1)
	switch w.Widget {
	case "heating":
		return v.drawHeating(w, img, b, s)
	case "values":
		return v.drawValues(w, img, b, s)
	case "dhw":
		return v.drawDHW(w, img, b, s, rule)
	case "burner":
		return v.drawBurner(w, img, b, s)
	case "overview":
		return v.drawOverview(w, img, b, s)
	case "curve":
		return v.drawCurve(w, img, b, s)
	}
	return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
}

// fact is one list line: the muted label on the left and the value on the
// right.
type fact struct{ label, value string }

// drawHeating shows the flow target with outside and room temperature, the
// program and what the heat generator does. A wide cell puts the value left
// and the facts right.
func (v *vicare) drawHeating(w plugin.WidgetRequest, img *image.Paletted, b image.Rectangle, s design.Scale) error {
	c := v.circuit(w.Arg().Int("circuit", 0))
	if c == nil {
		return v.notice(img, b, s, v.t("Keine Heizkreise", "No heating circuits"), w)
	}
	label, value := v.t("Vorlauf-Soll", "Flow target"), "–"
	target := v.autoFlowTarget(c)
	switch {
	case target != nil:
		value = v.num(*target, 1)
	case c.Supply != nil:
		label, value = v.t("Vorlauf", "Flow"), v.num(*c.Supply, 1)
	case c.RoomTarget != nil:
		label, value = v.t("Raumsoll", "Room setpoint"), v.num(*c.RoomTarget, 1)
	}
	hero := design.Hero{Label: label, Value: value, Unit: "°C"}

	facts := []fact{{v.t("Außen", "Outside"), v.tempText(v.cur.Outside)}}
	if w.Arg().Bool("room", true) {
		facts = append(facts, fact{v.t("Raum", "room"), v.tempText(c.Room)})
		// The hero already shows the setpoint when no flow value exists.
		if c.RoomTarget != nil && (target != nil || c.Supply != nil) {
			facts = append(facts, fact{v.t("Raumsoll", "room setpoint"), v.tempText(c.RoomTarget)})
		}
	}
	if c.Program != "" {
		facts = append(facts, fact{v.t("Programm", "program"), v.programName(c.Program)})
	}
	facts = keepKnown(facts)

	if wide(b, s) {
		left := image.Rect(b.Min.X, b.Min.Y, b.Min.X+b.Dx()*40/100, b.Max.Y)
		if !design.DrawHero(img, left, hero, s) {
			return plugin.TooSmall(w)
		}
		gap := max(int(s.Body*0.6), 4)
		v.factsSize(img, image.Rect(left.Max.X+gap, b.Min.Y, b.Max.X, b.Max.Y), facts, s, s.Detail)
		return nil
	}
	hero.Details = v.detailLines(facts)
	if !design.DrawHero(img, b, hero, s) {
		return plugin.TooSmall(w)
	}
	return nil
}

// drawValues lists the selected values with the shared values component. A
// missing value leaves its row out. The order of the list is the priority; the
// component drops the last values when the cell runs out of room.
func (v *vicare) drawValues(w plugin.WidgetRequest, img *image.Paletted, b image.Rectangle, s design.Scale) error {
	keys := v.valueKeys(w)
	facts := make([]design.Fact, 0, len(keys))
	for _, key := range keys {
		if _, ok := valueByKey[key]; !ok {
			return fmt.Errorf("unknown value %q", key)
		}
		if f, ok := v.valueFact(key, w.Arg().Int("circuit", 0)); ok {
			facts = append(facts, design.Fact{
				Label: f.label, Value: f.value, Text: textValueKeys[key],
			})
		}
	}
	if len(facts) == 0 {
		return v.notice(img, b, s, v.t("Keine Werte", "No values"), w)
	}
	if !design.Values(img, b, facts, s, design.ValuesOptions{
		Title: w.Arg().String("title", ""),
		Rule:  max(w.Layout.RulePx, 1),
	}) {
		return plugin.TooSmall(w)
	}
	return nil
}

// drawDHW shows the hot water storage with its target and charging state.
func (v *vicare) drawDHW(w plugin.WidgetRequest, img *image.Paletted, b image.Rectangle, s design.Scale, rule int) error {
	d := v.cur.DHW
	if d == nil || d.Temp == nil {
		return v.notice(img, b, s, v.t("Kein Warmwasser", "No DHW"), w)
	}
	caption := ""
	if d.Target != nil {
		caption = v.t("Soll ", "target ") + v.num(*d.Target, 0) + "°"
	}
	switch {
	case d.Mode == "off":
		caption = v.join(caption, v.t("aus", "off"))
	case d.Charging:
		caption = v.join(caption, v.t("lädt", "charging"))
	case d.Target != nil:
		caption = v.join(caption, v.t("bereit", "ready"))
	}
	hero := design.Hero{
		Label: v.t("Warmwasser", "DHW"), Value: v.num(*d.Temp, 1), Unit: "°C", Caption: caption,
	}
	if w.Arg().Bool("meter", true) {
		max := 60.0
		if d.Target != nil && *d.Target > 0 {
			max = *d.Target
		}
		hero.Meter = &design.Meter{Fraction: *d.Temp / max}
	}
	if !design.DrawHero(img, b, hero, s) {
		return plugin.TooSmall(w)
	}
	return nil
}

// drawBurner shows the burner of a boiler or the compressor of a heat pump.
func (v *vicare) drawBurner(w plugin.WidgetRequest, img *image.Paletted, b image.Rectangle, s design.Scale) error {
	label, active := "", false
	modulation, hours, starts := (*float64)(nil), (*float64)(nil), (*float64)(nil)
	other := ""
	switch {
	case v.cur.Burner != nil:
		label, active = v.t("Brenner", "Burner"), v.cur.Burner.Active
		modulation, hours, starts = v.cur.Burner.Modulation, v.cur.Burner.Hours, v.cur.Burner.Starts
		if name, state := v.compressorName(); name != "" {
			other = name + " " + state
		}
	case v.cur.Compressor != nil:
		label, active = v.t("Kompressor", "Compressor"), v.cur.Compressor.Active
		hours, starts = v.cur.Compressor.Hours, v.cur.Compressor.Starts
	default:
		return v.notice(img, b, s, v.t("Kein Brenner", "No burner"), w)
	}

	state := v.t("Aus", "Off")
	if active {
		state = v.t("An", "On")
	}
	y := b.Min.Y
	render.TextAt(img, label, b.Min.X, y+int(s.Detail*0.95), s.Detail, false, design.Muted(img), render.Left)
	y += int(s.Detail * 1.15)
	render.TextAt(img, state, b.Min.X, y+int(s.Title), s.Title, true, render.Black, render.Left)
	y += int(s.Title * 1.2)

	if w.Arg().Bool("stats", true) {
		lineH := int(s.Body * 1.25)
		add := func(label, value string) {
			if value == "" || y+lineH > b.Max.Y {
				return
			}
			v.row(img, image.Rect(b.Min.X, y, b.Max.X, y+lineH), label, value, s)
			y += lineH
		}
		if modulation != nil {
			add(v.t("Modulation", "Modulation"), v.num(*modulation, 0)+" %")
		}
		if hours != nil {
			add(v.t("Stunden", "Hours"), v.num(*hours, 0)+" h")
		}
		if starts != nil {
			add(v.t("Starts", "Starts"), v.num(*starts, 0))
		}
		if other != "" && y+lineH <= b.Max.Y {
			render.TextAt(img, render.Ellipsize(other, s.Detail, false, b.Dx()), b.Min.X, y+int(s.Detail*0.95),
				s.Detail, false, design.Muted(img), render.Left)
		}
	}
	return nil
}

// drawOverview packs outside, room, DHW and the heat generator into a small
// cell.
func (v *vicare) drawOverview(w plugin.WidgetRequest, img *image.Paletted, b image.Rectangle, s design.Scale) error {
	c := v.circuit(w.Arg().Int("circuit", 0))
	value := "–"
	if v.cur.Outside != nil {
		value = v.num(*v.cur.Outside, 1)
	}
	facts := []fact{}
	if c != nil {
		facts = append(facts, fact{v.t("Raum", "room"), v.tempText(c.Room)})
	}
	if v.cur.DHW != nil {
		facts = append(facts, fact{v.t("Wasser", "water"), v.tempText(v.cur.DHW.Temp)})
	}
	if name, state := v.burnerName(); name != "" {
		facts = append(facts, fact{name, state})
	}
	facts = keepKnown(facts)
	hero := design.Hero{Label: v.t("Außen", "Outside"), Value: value, Unit: "°C"}

	if wide(b, s) && len(facts) > 0 {
		left := image.Rect(b.Min.X, b.Min.Y, b.Min.X+b.Dx()*40/100, b.Max.Y)
		if !design.DrawHero(img, left, hero, s) {
			return plugin.TooSmall(w)
		}
		gap := max(int(s.Body*0.6), 4)
		v.factsSize(img, image.Rect(left.Max.X+gap, b.Min.Y, b.Max.X, b.Max.Y), facts, s, s.Detail)
		return nil
	}
	hero.Details = v.detailLines(facts)
	if !design.DrawHero(img, b, hero, s) {
		return plugin.TooSmall(w)
	}
	return nil
}

// ---- helpers ----

// wide reports whether a cell is better used in two columns.
func wide(b image.Rectangle, s design.Scale) bool { return wideWidth(b, s) && b.Dx() >= b.Dy()*2 }

// factsSize draws facts at a given type size. A side column beside a hero uses
// the detail role, so a label and its value share the column.
func (v *vicare) factsSize(img *image.Paletted, b image.Rectangle, facts []fact, s design.Scale, size float64) {
	if len(facts) == 0 || b.Empty() {
		return
	}
	lineH := int(size * 1.3)
	if lineH < 1 {
		return
	}
	fit := max(b.Dy()/lineH, 1)
	gap := max(int(size*0.6), 4)
	cols := 1
	// Two columns need room beside each other: the longest label and its
	// value have to fit in one column.
	if float64(b.Dx()) >= s.Body*factsWidthShare && len(facts) > 2 && fit >= 2 {
		need := 0
		for _, f := range facts {
			need = max(need, render.Measure(f.label, size, false)+gap+render.Measure(f.value, size, true))
		}
		if (b.Dx()-gap)/2 >= need {
			cols = 2
		}
	}
	per := (len(facts) + cols - 1) / cols
	if per > fit {
		per = fit
	}
	colW := (b.Dx() - gap*(cols-1)) / cols
	for i := 0; i < len(facts) && i < per*cols; i++ {
		col, row := i/per, i%per
		x := b.Min.X + col*(colW+gap)
		v.rowSize(img, image.Rect(x, b.Min.Y+row*lineH, x+colW, b.Min.Y+(row+1)*lineH), facts[i].label, facts[i].value, size)
	}
}

// detailLines joins the facts into the hero's detail lines, two per line.
func (v *vicare) detailLines(facts []fact) []string {
	var lines []string
	for i := 0; i < len(facts); i += 2 {
		part := func(f fact) string {
			if f.value == "" {
				return f.label
			}
			return f.label + " " + f.value
		}
		line := part(facts[i])
		if i+1 < len(facts) {
			line = v.join(line, part(facts[i+1]))
		}
		lines = append(lines, line)
	}
	return lines
}

// row draws one list line: the label muted on the left, the value bold on the
// right.
func (v *vicare) row(img *image.Paletted, r image.Rectangle, label, value string, s design.Scale) {
	v.rowSize(img, r, label, value, min(s.Body, float64(r.Dy())*0.75))
}

// rowSize draws one list line at a given type size.
func (v *vicare) rowSize(img *image.Paletted, r image.Rectangle, label, value string, size float64) {
	if r.Empty() || (label == "" && value == "") {
		return
	}
	if size < render.MinSize {
		return
	}
	gap := max(int(size*0.6), 2)
	valueW := render.Measure(value, size, true)
	label = render.Ellipsize(label, size, false, max(r.Dx()-valueW-gap, 0))
	base := r.Min.Y + int(size*0.95)
	render.TextAt(img, label, r.Min.X, base, size, false, design.Muted(img), render.Left)
	render.TextAt(img, value, r.Max.X, base, size, true, render.Black, render.Right)
}

// notice draws a short centered text and answers ErrTooSmall when even that
// does not fit.
func (v *vicare) notice(img *image.Paletted, b image.Rectangle, s design.Scale, text string, w plugin.WidgetRequest) error {
	if !design.Notice(img, b, text, s) {
		return plugin.TooSmall(w)
	}
	return nil
}

// tempText formats a temperature for a row, a dash when it is unknown.
func (v *vicare) tempText(f *float64) string {
	if f == nil {
		return "–"
	}
	return v.num(*f, 1) + "°"
}

// keepKnown drops the facts without a value.
func keepKnown(facts []fact) []fact {
	out := facts[:0]
	for _, f := range facts {
		if f.value != "" && f.value != "–" {
			out = append(out, f)
		}
	}
	return out
}

// join appends a part with the separator of the line.
func (v *vicare) join(parts ...string) string {
	out := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		if out != "" {
			out += " · "
		}
		out += p
	}
	return out
}

// ---- heating curve ----

// curveTarget is the flow target of the heating curve. PyViCare found two
// shapes in the firmware: 1 for a boiler or a heat pump with several
// circuits, 2 for a heat pump with one circuit, which is 5 K higher.
func curveTarget(slope, shift, inside, outside float64, variant int) float64 {
	d := outside - inside
	target := inside + shift - slope*d*(1.4347+0.021*d+247.9e-6*d*d)
	if variant == 2 {
		target += 5
	}
	return target
}

// curveInside is the room setpoint the heating curve starts from. The formula
// needs it; a device without a setpoint keeps 20 °C.
func curveInside(c *circuit) float64 {
	if c != nil && c.RoomTarget != nil {
		return *c.RoomTarget
	}
	return 20
}

// clampSupply keeps a computed flow target inside the temperature levels the
// circuit reports.
func clampSupply(target float64, c *circuit) float64 {
	if c == nil || c.TempMin == nil || c.TempMax == nil {
		return target
	}
	return max(*c.TempMin, min(target, *c.TempMax))
}

// flowTarget is the flow target of a circuit: the reported value, or the one
// the heating curve computes. nil when the device reports neither.
func (v *vicare) flowTarget(c *circuit, variant int) *float64 {
	if c == nil {
		return nil
	}
	if c.Target != nil {
		return c.Target
	}
	if c.Curve == nil || v.cur.Outside == nil {
		return nil
	}
	target := clampSupply(curveTarget(c.Curve.Slope, c.Curve.Shift, curveInside(c), *v.cur.Outside, variant), c)
	return &target
}

// autoFlowTarget uses the curve shape that follows the device roles.
func (v *vicare) autoFlowTarget(c *circuit) *float64 {
	return v.flowTarget(c, curveVariant("auto", v.curRoles, len(v.cur.Circuits)))
}

// drawCurve draws the heating curve from slope and shift and marks the target
// at the current outside temperature.
func (v *vicare) drawCurve(w plugin.WidgetRequest, img *image.Paletted, b image.Rectangle, s design.Scale) error {
	c := v.circuit(w.Arg().Int("circuit", 0))
	if c == nil || c.Curve == nil {
		return v.notice(img, b, s, v.t("Keine Heizkurve", "No heating curve"), w)
	}
	args := w.Arg()
	low := float64(args.Int("outside_min", -20))
	high := float64(args.Int("outside_max", 20))
	if low > high {
		low, high = high, low
	}
	low = math.Max(low, -40)
	high = math.Min(high, 40)
	if high-low < 10 {
		low, high = -20, 20
	}
	variant := curveVariant(args.String("formula", "auto"), v.curRoles, len(v.cur.Circuits))

	ymin, ymax := 20.0, 70.0
	if c.TempMin != nil && c.TempMax != nil && *c.TempMax-*c.TempMin >= 10 {
		ymin, ymax = *c.TempMin, *c.TempMax
	}
	inside := curveInside(c)
	nowFlow := v.flowTarget(c, variant)

	label := v.t("Heizkurve", "Heating curve")
	slope := c.Curve.Slope
	shift := c.Curve.Shift
	curveText := v.num(slope, 1) + " · " + signed(shift, v.num(shift, 0)+" K")
	outsideText := v.t("außen ", "outside ") + "–"
	if v.cur.Outside != nil {
		outsideText = v.t("außen ", "outside ") + v.num(*v.cur.Outside, 1) + "°"
	}
	soll := ""
	if nowFlow != nil {
		soll = v.t("Soll ", "target ") + v.num(*nowFlow, 1) + "°"
	}

	// A wide cell names the slope and the shift before the outside
	// temperature; a short one keeps the title, the outside temperature and
	// the target, because a label at the mark would fall below the type floor.
	head := int(s.Detail * 0.95)
	y := b.Min.Y + head
	gap := int(s.Detail * 0.8)
	isWide := wideWidth(b, s)
	mid, right, rightBold := outsideText, soll, true
	if isWide {
		mid, right, rightBold = curveText, outsideText, false
	}
	lw := render.Measure(label, s.Detail, true)
	rw := render.Measure(right, s.Detail, rightBold)
	if right != "" && lw+rw+gap > b.Dx() {
		right = render.Ellipsize(right, s.Detail, rightBold, max(b.Dx()-lw-gap, 0))
		rw = render.Measure(right, s.Detail, rightBold)
	}
	cx := 0
	if mid != "" {
		mw := render.Measure(mid, s.Detail, false)
		cx = (b.Dx() - mw) / 2
		if cx < lw+gap || cx+mw > b.Dx()-rw-gap {
			mid = ""
		}
	}
	render.TextAt(img, label, b.Min.X, y, s.Detail, true, render.Black, render.Left)
	if mid != "" {
		render.TextAt(img, mid, b.Min.X+cx, y, s.Detail, false, design.Muted(img), render.Left)
	}
	if right != "" {
		render.TextAt(img, right, b.Max.X, y, s.Detail, rightBold, render.Black, render.Right)
	}

	top := b.Min.Y + int(s.Detail*1.35)
	plot := image.Rect(b.Min.X, top, b.Max.X, b.Max.Y)

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(o float64) time.Time {
		return base.Add(time.Duration((o - low) * float64(time.Minute)))
	}
	var points []design.Point
	for o := low; o <= high; o += 0.5 {
		points = append(points, design.Point{At: at(o), Value: clampSupply(curveTarget(slope, shift, inside, o, variant), c)})
	}
	var ticks []time.Time
	const ticksCount = 4
	for i := 0; i <= ticksCount; i++ {
		o := low + (high-low)*float64(i)/ticksCount
		ticks = append(ticks, at(o))
	}
	trend := design.Trend{
		From: at(low), To: at(high),
		Range:      &design.Range{Min: ymin, Max: ymax},
		Axis:       true,
		Grid:       true,
		Series:     []design.Series{{Points: points, Style: design.Line, Width: 2}},
		Ticks:      ticks,
		TickFormat: func(t time.Time) string { return v.num(low+t.Sub(base).Minutes(), 0) + "°" },
		Format:     func(f float64) string { return v.num(f, 0) + "°" },
	}
	if v.cur.Outside != nil {
		trend.Now = at(*v.cur.Outside)
		if nowFlow != nil {
			mark := design.Mark{At: at(*v.cur.Outside), Value: *nowFlow}
			if isWide {
				mark.Label = v.num(*nowFlow, 0) + "°"
			}
			trend.Marks = []design.Mark{mark}
		}
	}
	if !design.DrawTrend(img, plot, trend, s) {
		return plugin.TooSmall(w)
	}
	return nil
}

// curveVariant picks the formula: variant 2 is the heat pump with one circuit,
// unless the widget names one.
func curveVariant(want string, roles []string, circuits int) int {
	switch want {
	case "heatpump":
		return 2
	case "boiler":
		return 1
	}
	if hasRole(roles, "type:heatpump") && circuits == 1 {
		return 2
	}
	return 1
}

// signed writes a number with an explicit plus, as a curve shift reads.
func signed(f float64, text string) string {
	if f > 0 {
		return "+" + text
	}
	return text
}

func hasRole(roles []string, want string) bool {
	for _, r := range roles {
		if r == want {
			return true
		}
	}
	return false
}
