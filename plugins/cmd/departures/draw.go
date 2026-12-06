package main

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

func (p *departures) Render(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	if w.Widget != "departures" {
		return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
	}
	mode, err := timeMode(w)
	if err != nil {
		return err
	}
	locMode, err := localityMode(w)
	if err != nil {
		return err
	}
	order, err := localityOrder(w)
	if err != nil {
		return err
	}
	v, err := p.selected(w)
	if err != nil {
		return err
	}
	b := img.Bounds()
	pad := w.Style.Padding
	rule := max(w.Style.Rule, 1)
	scale := design.NewScale(req.TextPx(w), b.Dy()-2*pad)
	// The rows fill the cell at the page's base text. The count argument stays
	// as an advanced override and forces that many rows.
	headSize := scale.Detail
	top := b.Min.Y + pad
	left, right := b.Min.X+pad, b.Max.X-pad

	if w.Arg().Bool("header", false) && v.name != "" {
		render.Text(img, v.header(order), left, top+int(headSize), render.Style{Size: headSize, Bold: true, Shrink: true}, right-left, color.Black, render.Left)
		top += design.RowPitch(headSize, rule)
		render.HLine(img, left, top-rule-int(headSize*0.2), right, rule)
	}
	avail := b.Max.Y - pad - top
	if avail < design.RowPitch(render.MinSize, rule) {
		return plugin.TooSmall(w)
	}
	want := 0
	if n := w.Arg().Int("count", 0); n > 0 {
		want = min(n, p.max)
	}
	rows, size := rowLayout(avail, req.Page.PPI, scale, rule, want)
	deps := v.list
	if len(deps) > rows {
		deps = deps[:rows]
	}
	layoutRows := len(deps)
	if want > 0 {
		layoutRows = rows
	}
	if len(deps) == 0 {
		rowH, blockTop := design.PlaceRows(avail, 1, size, rule)
		base := top + blockTop + rowH/2 + int(size*0.36)
		render.Text(img, p.t("Keine Abfahrten", "No departures"), left, base, render.Style{Size: size, Shrink: true}, right-left, color.Black, render.Left)
		return nil
	}
	rowH, blockTop := design.PlaceRows(avail, layoutRows, size, rule)
	if len(deps) < layoutRows {
		// A forced count keeps its slots and centers the short block in them.
		blockTop += (layoutRows - len(deps)) * rowH / 2
	}
	small := max(min(scale.Tiny, size), req.PtPx(5.8), render.MinSize)

	// Column widths follow the content so that destinations get the rest.
	lineW, timeW, delayW := 0, 0, 0
	times := make([]string, len(deps))
	delays := make([]string, len(deps))
	full := make([]string, len(deps))
	short := make([]string, len(deps))
	hasDelay := false
	for i, d := range deps {
		times[i] = p.timeText(d, req.Now, mode)
		lineW = max(lineW, render.Measure(d.Line, size, true))
		timeW = max(timeW, render.Measure(times[i], size, true))
		delays[i] = delayText(d)
		if delays[i] != "" && !d.Cancelled {
			delayW = max(delayW, render.Measure(delays[i], small, true))
			hasDelay = true
		}
		full[i] = v.destination(d, locMode, order)
		short[i] = v.destination(d, "always", order)
	}
	gap := int(size * 0.5)
	lineW = min(lineW, (right-left)/3)
	timeW = min(timeW, (right-left)/2)
	destX := left + lineW + gap
	timeX := right
	destEnd := timeX - timeW
	withDelay := destEnd - gap - delayW - destX
	withoutDelay := destEnd - gap/2 - destX
	fit := fitDepartures(full, short, size, withDelay, withoutDelay, hasDelay && delayW > 0, locMode != "never")
	if !fit.delay {
		delayW = 0
	}
	destSize := fit.size
	names := fit.names
	delayX := timeX - timeW
	delayEnd := destEnd
	if delayW > 0 {
		delayEnd -= gap/2 + delayW
	}
	destW := delayEnd - gap/2 - destX
	for i, d := range deps {
		y := top + blockTop + i*rowH
		// The text sits in the middle of its row, so rows of different heights
		// read as one list.
		baseline := y + max(rowH-rule, 0)/2 + int(size*0.36)
		render.Text(img, d.Line, left, baseline, render.Style{Size: size, Bold: true, Shrink: true}, lineW, color.Black, render.Left)
		dest := render.Ellipsize(names[i], destSize, false, destW)
		render.TextAt(img, dest, destX, baseline, destSize, false, color.Black, render.Left)
		if d.Cancelled {
			tw := min(render.Measure(dest, destSize, false), destW)
			render.HLine(img, destX, baseline-int(size*0.3), destX+tw, rule)
		}
		if delayW > 0 && !d.Cancelled {
			render.Text(img, delays[i], delayX-gap/2, baseline, render.Style{Size: small, Bold: true}, delayW, color.Black, render.Right)
		}
		render.Text(img, times[i], timeX, baseline, render.Style{Size: size, Bold: true, Shrink: true}, timeW, color.Black, render.Right)
		if i < len(deps)-1 {
			render.HLine(img, left, y+rowH-rule, right, rule)
		}
	}
	return nil
}

func timeMode(w plugin.WidgetRequest) (string, error) {
	m := w.Arg().String("time", "auto")
	switch m {
	case "auto", "minutes", "clock":
		return m, nil
	}
	return "", fmt.Errorf("time: %q is not auto, minutes or clock", m)
}

func (p *departures) t(de, en string) string { return p.req.T(de, en) }

// delayText is the real-time delay in minutes with a sign, empty when on time.
func delayText(d departure) string {
	if n := d.delay(); n != 0 {
		return fmt.Sprintf("%+d", n)
	}
	return ""
}

// timeText is the minutes until departure, or the clock time from one hour on.
// A cancelled departure shows that instead.
func (p *departures) timeText(d departure, now time.Time, mode string) string {
	return p.timeIn(d, now, mode, false)
}

func (p *departures) timeIn(d departure, now time.Time, mode string, compact bool) string {
	if d.Cancelled {
		if compact {
			return p.t("Ausf.", "canc.")
		}
		return p.t("Ausfall", "cancelled")
	}
	mins := int(d.when().Sub(now) / time.Minute)
	if mode == "clock" || (mode == "auto" && mins >= 60) {
		return d.when().In(p.location).Format("15:04")
	}
	if mins <= 0 {
		return p.t("jetzt", "now")
	}
	if compact {
		return fmt.Sprintf("%d", mins)
	}
	return fmt.Sprintf("%d min", mins)
}

func localityMode(w plugin.WidgetRequest) (string, error) {
	m := w.Arg().String("locality", "auto")
	switch m {
	case "auto", "always", "never":
		return m, nil
	}
	return "", fmt.Errorf("locality: %q is not auto, always or never", m)
}

func localityOrder(w plugin.WidgetRequest) (string, error) {
	o := w.Arg().String("locality_order", "after")
	switch o {
	case "after", "before", "none":
		return o, nil
	}
	return "", fmt.Errorf("locality_order: %q is not after, before or none", o)
}

// header is the selected stop as shown above the departures.
func (v *stopView) header(order string) string {
	if v.only == "" {
		return v.name
	}
	if order == "none" || v.locality == "" {
		return v.only
	}
	if order == "before" {
		return v.locality + ", " + v.only
	}
	return v.only + ", " + v.locality
}

// destination is the name shown for a departure. EFA names destinations
// "City, Stop"; locality decides whether the city stays, locality_order where
// it sits.
func (v *stopView) destination(d departure, mode, order string) string {
	city, stop, ok := splitLocality(d.Destination)
	if !ok {
		return d.Destination
	}
	keep := mode == "never"
	if mode == "auto" {
		keep = v.locality == "" || !strings.EqualFold(city, v.locality)
	}
	if !keep || order == "none" {
		return stop
	}
	if order == "before" {
		return city + ", " + stop
	}
	return stop + ", " + city
}

const (
	// minDestScale is how far a destination may shrink before it is
	// ellipsized.
	minDestScale = 0.8
)

// rowLayout returns the rows and text size of a departures list of avail
// pixels. Without count the list fills the cell at the row role of the cell;
// count forces that many rows and shrinks the text until they fit.
func rowLayout(avail int, ppi float64, scale design.Scale, rule, count int) (rows int, size float64) {
	return design.FitRows(avail, count, design.RowSize(avail, ppi, scale), rule)
}

// departuresFit is the destination text and the delay column of a list.
type departuresFit struct {
	names []string
	size  float64
	delay bool
}

// fitDepartures chooses what the rows show. The delay drops first, then the
// locality of the destination, unless locality never asked to keep it. Only
// when both are gone does a name shrink and end in an ellipsis. withDelay and
// withoutDelay are the destination widths with and without the delay column.
func fitDepartures(full, short []string, size float64, withDelay, withoutDelay int, hasDelay, dropLocality bool) departuresFit {
	if hasDelay && destinationsFit(full, size, withDelay) {
		return departuresFit{names: full, size: size, delay: true}
	}
	if destinationsFit(full, size, withoutDelay) {
		return departuresFit{names: full, size: size}
	}
	names := full
	if dropLocality {
		if destinationsFit(short, size, withoutDelay) {
			return departuresFit{names: short, size: size}
		}
		names = short
	}
	return departuresFit{names: names, size: destinationSize(names, size, withoutDelay)}
}

// destinationsFit reports whether every name fits the width at size.
func destinationsFit(names []string, size float64, width int) bool {
	for _, n := range names {
		if render.Measure(n, size, false) > width {
			return false
		}
	}
	return true
}

// destinationSize is the one font size for all destinations of a widget: the
// smallest any of them needs to fit width, but not below minDestScale of
// size. Names still too long are ellipsized at that size. It runs after the
// delay and the locality have dropped.
func destinationSize(names []string, size float64, width int) float64 {
	floor := max(size*minDestScale, render.MinSize)
	s := size
	for _, n := range names {
		for s > floor && render.Measure(n, s, false) > width {
			s = max(s-0.5, floor)
		}
	}
	return s
}

// splitLocality splits EFA's "City, Stop" into its two parts. Without a
// comma the name is the stop and there is no city.
func splitLocality(name string) (city, stop string, ok bool) {
	city, stop, ok = strings.Cut(name, ", ")
	if !ok || city == "" || stop == "" {
		return "", name, false
	}
	return city, stop, true
}
