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
	switch w.Widget {
	case "departures":
		return p.renderDepartures(req, w, img)
	case "next":
		return p.renderNext(req, w, img)
	}
	return fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
}

func (p *departures) renderDepartures(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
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
	groups := w.Arg().Bool("groups", false)
	header := ""
	if w.Arg().Bool("header", false) && v.name != "" {
		header = v.header(order)
		if !groups && len(v.dirs) == 1 {
			header += " · " + v.dirs[0]
		}
	}
	top := design.RowHeader(img, inner, header, scale, rule)
	area := image.Rect(inner.Min.X, top, inner.Max.X, inner.Max.Y)
	if area.Empty() {
		return plugin.TooSmall(w)
	}

	// limit caps the entries; the display type's row role and the cell decide
	// the count.
	limit := max(w.Arg().Int("limit", 0), 0)
	role := req.RowPx(w)
	pitch := design.RowPitch(role, rule)
	if area.Dy() < pitch {
		return plugin.TooSmall(w)
	}
	visible, size := area.Dy()/pitch, role

	// Only the rows that fit take part: a long name below the fold must not
	// drop the delay or the locality of the visible rows.
	items, used := p.layout(v, visible, limit, groups)
	if len(used) == 0 {
		rowH, blockTop := design.PlaceRows(area.Dy(), 1, size, rule)
		base := area.Min.Y + blockTop + rowH/2 + int(size*0.36)
		render.Text(img, p.t("Keine Abfahrten", "No departures"), area.Min.X, base,
			render.Style{Size: size, Shrink: true}, area.Dx(), color.Black, render.Left)
		return nil
	}

	times := make([]string, len(used))
	detailFull := make([]string, len(used))
	detailBase := make([]string, len(used))
	full := make([]string, len(used))
	short := make([]string, len(used))
	hasDelay := false
	for i, d := range used {
		times[i] = p.timeText(d, req.Now, mode)
		if v.target != nil {
			if arr, ok := d.targetStop(*v.target); ok {
				base := p.arrivalText(arr, d.Cancelled)
				detailBase[i] = base
				detailFull[i] = p.arrivalDetail(arr, d.Cancelled, true)
				if detailFull[i] != base {
					hasDelay = true
				}
			}
		} else if delay := delayText(d); delay != "" && !d.Cancelled {
			detailFull[i] = delay
			hasDelay = true
		}
		full[i] = v.destination(d, locMode, order)
		short[i] = v.destination(d, "always", order)
	}
	rows := func(names, details []string) []design.Row {
		out := make([]design.Row, len(items))
		for i, item := range items {
			if item.isHeading {
				out[i] = design.Row{Heading: true, Title: item.heading}
				continue
			}
			d := used[item.dep]
			row := design.Row{
				Lead:      d.Line,
				Title:     names[item.dep],
				Right:     times[item.dep],
				LeadBold:  true,
				RightBold: true,
				Strike:    d.Cancelled,
			}
			if detail := details[item.dep]; detail != "" {
				row.RightDetail = detail
				row.Alarm = v.target == nil
			}
			out[i] = row
		}
		return out
	}
	modeRule := design.RuleBetween
	if groups {
		modeRule = design.RuleHeadings
	}
	opts := design.RowOptions{Rule: rule, Role: size, Mode: modeRule, Fixed: true}
	withDelay, ok := design.MeasureRows(area, rows(full, detailFull), scale, opts)
	if !ok {
		return plugin.TooSmall(w)
	}
	withoutDelay, ok := design.MeasureRows(area, rows(full, detailBase), scale, opts)
	if !ok {
		return plugin.TooSmall(w)
	}
	names, useDelay := chooseDepartures(withDelay, withoutDelay, full, short, hasDelay, locMode != "never", area.Dx())
	details := detailBase
	if useDelay {
		details = detailFull
	}
	if drawTopRows(img, area, rows(names, details), scale, opts) == 0 {
		return plugin.TooSmall(w)
	}
	return nil
}

// drawTopRows draws the rows top-aligned at their natural pitch. A short block
// keeps its natural pitch and starts at the top of area.
func drawTopRows(dst *image.Paletted, area image.Rectangle, rows []design.Row, scale design.Scale, opts design.RowOptions) int {
	if area.Empty() || len(rows) == 0 {
		return 0
	}
	st, ok := design.MeasureRows(area, rows, scale, opts)
	if !ok {
		return 0
	}
	n := min(len(rows), max(area.Dy()/max(st.Pitch(), 1), 1))
	rowH := max(min(area.Dy()/n, st.Pitch()), 1)
	for i := range n {
		box := image.Rect(area.Min.X, area.Min.Y+i*rowH, area.Max.X, area.Min.Y+(i+1)*rowH)
		divider := (opts.Mode == design.RuleBetween && i > 0) ||
			(opts.Mode == design.RuleHeadings && i > 0 && rows[i].Heading)
		design.DrawRow(dst, box, rows[i], st, divider)
	}
	return n
}

type departureItem struct {
	heading   string
	isHeading bool
	dep       int
}

type directionSection struct {
	label string
	key   string
	deps  []departure
}

// layout selects what the widget draws from the stop's uncapped, direction-
// filtered list. It applies max together with the visible rows, the limit and
// the group headings.
func (p *departures) layout(v *stopView, rows, limit int, grouped bool) ([]departureItem, []departure) {
	return v.layoutItems(v.all, rows, limit, p.max, grouped)
}

// layoutItems selects the departures and headings the widget draws within the
// visible rows, the limit and the maximum. The selection is balanced across
// direction groups; grouped rendering adds one heading row for each shown
// group.
func (v *stopView) layoutItems(deps []departure, rows, limit, maxDeps int, grouped bool) ([]departureItem, []departure) {
	if rows <= 0 || len(deps) == 0 || maxDeps <= 0 {
		return nil, nil
	}
	sections := v.sections(deps)
	if !grouped {
		budget := min(rows, maxDeps)
		if limit > 0 && limit < budget {
			budget = limit
		}
		used := balancedDepartures(sections, budget)
		items := make([]departureItem, len(used))
		for i := range used {
			items[i] = departureItem{dep: i}
		}
		return items, used
	}
	nonEmpty := nonEmptySections(sections)
	if len(nonEmpty) == 0 {
		return nil, nil
	}
	if rows == 1 {
		// Only one row fits: show a departure instead of a bare heading.
		used := balancedDepartures(sections, 1)
		if len(used) == 0 {
			return nil, nil
		}
		return []departureItem{{dep: 0}}, used
	}
	groups := min(rows/2, maxDeps)
	if limit > 0 && limit < groups {
		groups = limit
	}
	if groups > len(nonEmpty) {
		groups = len(nonEmpty)
	}
	if groups < 1 {
		return nil, nil
	}
	chosen := earliestGroups(sections, groups)
	budget := min(rows-len(chosen), maxDeps)
	if limit > 0 && limit < budget {
		budget = limit
	}
	var items []departureItem
	var used []departure
	for _, sec := range balanceGroups(chosen, budget) {
		items = append(items, departureItem{heading: sec.label, isHeading: true})
		for _, d := range sec.deps {
			used = append(used, d)
			items = append(items, departureItem{dep: len(used) - 1})
		}
	}
	return items, used
}

// sections collects the departures of each selected direction in display
// order. Without an explicit direction selection, the derived order applies.
func (v *stopView) sections(deps []departure) []directionSection {
	order := v.dirs
	if len(order) == 0 {
		for _, d := range v.directions {
			order = append(order, d.Label)
		}
	}
	out := make([]directionSection, 0, len(order))
	known := make(map[string]bool, len(v.directions))
	for _, dir := range v.directions {
		known[dir.Key] = true
	}
	for _, label := range order {
		var sec directionSection
		sec.label = label
		for _, dir := range v.directions {
			if dir.Label == label {
				sec.key = dir.Key
				break
			}
		}
		for _, d := range deps {
			if d.PlatformKey == sec.key {
				sec.deps = append(sec.deps, d)
			}
		}
		out = append(out, sec)
	}
	extra := map[string]int{}
	for _, d := range deps {
		if known[d.PlatformKey] {
			continue
		}
		i, ok := extra[d.PlatformKey]
		if !ok {
			i = len(out)
			extra[d.PlatformKey] = i
			label := firstNonEmpty(d.PlatformName, v.name, d.PlatformKey)
			out = append(out, directionSection{label: label, key: d.PlatformKey})
		}
		out[i].deps = append(out[i].deps, d)
	}
	return out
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
