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
	inner := img.Rect.Inset(w.Layout.PaddingPx)
	if inner.Empty() {
		return plugin.TooSmall(w)
	}
	scale := design.NewScale(req.TextPx(w), inner.Dy())
	rule := max(w.Layout.RulePx, 1)
	header := ""
	if w.Arg().Bool("header", false) && v.name != "" {
		header = v.header(order)
	}
	top := design.RowHeader(img, inner, header, scale, rule)
	area := image.Rect(inner.Min.X, top, inner.Max.X, inner.Max.Y)
	if area.Empty() {
		return plugin.TooSmall(w)
	}

	// The count argument stays an advanced override: it forces the row size for
	// up to that many rows and caps the list.
	limit := 0
	if n := w.Arg().Int("count", 0); n > 0 {
		limit = min(n, p.max)
	}
	visible, size := rowLayout(area.Dy(), scale, rule, limit)
	if visible < 1 {
		return plugin.TooSmall(w)
	}
	role := 0.0
	if limit > 0 {
		role = size
	}
	// Only the rows that fit take part: a long name below the fold must not
	// drop the delay or the locality of the visible rows.
	deps := v.list
	if len(deps) > visible {
		deps = deps[:visible]
	}
	if len(deps) == 0 {
		rowH, blockTop := design.PlaceRows(area.Dy(), 1, size, rule)
		base := area.Min.Y + blockTop + rowH/2 + int(size*0.36)
		render.Text(img, p.t("Keine Abfahrten", "No departures"), area.Min.X, base,
			render.Style{Size: size, Shrink: true}, area.Dx(), color.Black, render.Left)
		return nil
	}

	times := make([]string, len(deps))
	delays := make([]string, len(deps))
	full := make([]string, len(deps))
	short := make([]string, len(deps))
	hasDelay := false
	for i, d := range deps {
		times[i] = p.timeText(d, req.Now, mode)
		if delay := delayText(d); delay != "" && !d.Cancelled {
			delays[i] = delay
			hasDelay = true
		}
		full[i] = v.destination(d, locMode, order)
		short[i] = v.destination(d, "always", order)
	}
	rows := func(names []string, withDelays bool) []design.Row {
		out := make([]design.Row, len(deps))
		for i, d := range deps {
			row := design.Row{
				Lead:      d.Line,
				Title:     names[i],
				Right:     times[i],
				LeadBold:  true,
				RightBold: true,
				Strike:    d.Cancelled,
			}
			if withDelays && delays[i] != "" {
				row.RightDetail = delays[i]
				row.Alarm = true
			}
			out[i] = row
		}
		return out
	}
	opts := design.RowOptions{Rule: rule, Role: role, Limit: limit, Fixed: true}
	withDelay, ok := design.MeasureRows(area, rows(full, true), scale, opts)
	if !ok {
		return plugin.TooSmall(w)
	}
	withoutDelay, ok := design.MeasureRows(area, rows(full, false), scale, opts)
	if !ok {
		return plugin.TooSmall(w)
	}
	names, useDelay := chooseDepartures(withDelay, withoutDelay, full, short, hasDelay, locMode != "never", area.Dx())
	if design.Rows(img, area, rows(names, useDelay), scale, opts) == 0 {
		return plugin.TooSmall(w)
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

// rowLayout returns the rows and text size of a departures list of avail
// pixels. Without count the list fills the cell at the row role of the cell;
// count forces that many rows and shrinks the text until they fit.
func rowLayout(avail int, scale design.Scale, rule, count int) (rows int, size float64) {
	return design.FitRows(avail, count, design.RowSize(avail, scale), rule)
}

// chooseDepartures picks the delay and the destination names. The delay drops
// first, then the locality of the destination, unless locality never asked to
// keep it. A name that still does not fit is shortened by the row.
func chooseDepartures(withDelay, withoutDelay design.RowStyle, full, short []string, hasDelay, dropLocality bool, width int) ([]string, bool) {
	if hasDelay && destinationsFit(full, withDelay.Role, withDelay.TitleWidth(width)) {
		return full, true
	}
	if destinationsFit(full, withoutDelay.Role, withoutDelay.TitleWidth(width)) {
		return full, false
	}
	if dropLocality {
		return short, false
	}
	return full, false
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

// splitLocality splits EFA's "City, Stop" into its two parts. Without a
// comma the name is the stop and there is no city.
func splitLocality(name string) (city, stop string, ok bool) {
	city, stop, ok = strings.Cut(name, ", ")
	if !ok || city == "" || stop == "" {
		return "", name, false
	}
	return city, stop, true
}
