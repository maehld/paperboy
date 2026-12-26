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
	v, err := p.selected(w)
	if err != nil {
		return err
	}
	v.applyDirectionLocality(locMode)
	inner := img.Rect.Inset(w.Layout.PaddingPx)
	if inner.Empty() {
		return plugin.TooSmall(w)
	}
	scale := design.NewScale(req.TextPx(w), inner.Dy())
	rule := max(w.Layout.RulePx, 1)
	groups := w.Arg().Bool("groups", false)
	header := ""
	if w.Arg().Bool("header", false) && v.name != "" {
		header = v.header(locMode)
	}
	top := design.RowHeader(img, inner, header, scale, rule)
	area := image.Rect(inner.Min.X, top, inner.Max.X, inner.Max.Y)
	if area.Empty() {
		return plugin.TooSmall(w)
	}

	// limit caps the entries; the display type's row role and the cell decide
	// the count. A route detail adds the meta line and its larger pitch.
	limit := max(w.Arg().Int("limit", 0), 0)
	role := req.RowPx(w)
	pitch := design.RowPitch(role, rule)
	opts := design.RowOptions{Rule: rule, Role: role, Mode: design.RuleBetween, Fixed: true}
	if groups {
		opts.Mode = design.RuleHeadings
	}
	if p.anyMeta(v, locMode) {
		probe := design.RowOptions{Rule: rule, Role: role, Mode: opts.Mode, Fixed: true}
		if st, ok := design.MeasureRows(image.Rect(0, 0, max(area.Dx(), 1), 1<<20),
			[]design.Row{{Lead: "1", Title: "x", Right: "5 min", RightDetail: "+1", Meta: "x"}}, scale, probe); ok {
			pitch = st.Pitch()
		}
	}
	if area.Dy() < pitch {
		return plugin.TooSmall(w)
	}
	visible := area.Dy() / pitch
	if visible < 1 {
		return plugin.TooSmall(w)
	}

	// Only the rows that fit take part: a long name below the fold must not
	// drop the delay or the locality of the visible rows.
	items, used := p.layout(v, visible, limit, groups)
	if len(used) == 0 {
		rowH, blockTop := design.PlaceRows(area.Dy(), 1, role, rule)
		base := area.Min.Y + blockTop + rowH/2 + int(role*0.36)
		render.Text(img, p.t("Keine Abfahrten", "No departures"), area.Min.X, base,
			render.Style{Size: role, Shrink: true}, area.Dx(), color.Black, render.Left)
		return nil
	}

	times := make([]string, len(used))
	delays := make([]string, len(used))
	meta := make([]string, len(used))
	full := make([]string, len(used))
	short := make([]string, len(used))
	hasDelay := false
	for i, d := range used {
		times[i] = p.timeText(d, req.Now, mode)
		if delay := delayText(d); delay != "" && !d.Cancelled {
			delays[i] = delay
			hasDelay = true
		}
		meta[i] = p.routeMeta(v, d, locMode)
		full[i] = v.destination(d, locMode)
		short[i] = v.destinationShort(d, locMode)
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
				Meta:      meta[item.dep],
				Right:     times[item.dep],
				LeadBadge: d.Line != "",
				RightBold: true,
				Strike:    d.Cancelled,
			}
			if detail := details[item.dep]; detail != "" {
				row.RightDetail = detail
				row.Alarm = true
			}
			out[i] = row
		}
		return out
	}
	withDelay, ok := design.MeasureRows(area, rows(full, delays), scale, opts)
	if !ok {
		return plugin.TooSmall(w)
	}
	empty := make([]string, len(used))
	withoutDelay, ok := design.MeasureRows(area, rows(full, empty), scale, opts)
	if !ok {
		return plugin.TooSmall(w)
	}
	names, useDelay := chooseDepartures(withDelay, withoutDelay, full, short, hasDelay, area.Dx())
	details := empty
	if useDelay {
		details = delays
	}
	if drawTopRows(img, area, rows(names, details), scale, opts) == 0 {
		return plugin.TooSmall(w)
	}
	return nil
}

// anyMeta reports whether any departure has a second route line.
func (p *departures) anyMeta(v *stopView, mode string) bool {
	for _, d := range v.all {
		if p.routeMeta(v, d, mode) != "" {
			return true
		}
	}
	return false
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

// sections collects the departures of each direction in display order.
func (v *stopView) sections(deps []departure) []directionSection {
	out := make([]directionSection, 0, len(v.directions))
	known := make(map[string]bool, len(v.directions))
	for _, dir := range v.directions {
		known[dir.Key] = true
		sec := directionSection{label: dir.Label, key: dir.Key}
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

// departureClock formats a departure clock time as "ab 12:50" ("from 12:50"),
// matching the arrival in the route detail.
func (p *departures) departureClock(t time.Time) string {
	return fmt.Sprintf(p.t("ab %s", "from %s"), t.In(p.location).Format("15:04"))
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
		return p.departureClock(d.when())
	}
	if mins <= 0 {
		return p.t("jetzt", "now")
	}
	if compact {
		return fmt.Sprintf("%d", mins)
	}
	return fmt.Sprintf("%d min", mins)
}

const (
	defaultLocality  = "city_stop"
	localityCityStop = "city_stop"
	localityStopCity = "stop_city"
	localityStop     = "stop"
)

func localityMode(w plugin.WidgetRequest) (string, error) {
	m := w.Arg().String("locality", defaultLocality)
	switch m {
	case localityCityStop, localityStopCity, localityStop:
		return m, nil
	}
	return "", fmt.Errorf("locality: %q is not city_stop, stop_city or stop", m)
}

// header is the selected stop as shown above the departures.
func (v *stopView) header(mode string) string {
	if v.only == "" {
		return v.name
	}
	return formatPlace(v.only, v.locality, mode)
}

// destination is the name shown for a departure. EFA names destinations
// "City, Stop"; the locality format decides which part comes first and whether
// the city stays.
func (v *stopView) destination(d departure, mode string) string {
	city, stop, ok := splitLocality(d.Destination)
	if !ok {
		return d.Destination
	}
	return formatPlace(stop, city, mode)
}

// destinationShort is the narrow-cell form: the last element of the chosen
// format is dropped first.
func (v *stopView) destinationShort(d departure, mode string) string {
	city, stop, ok := splitLocality(d.Destination)
	if !ok {
		return d.Destination
	}
	return formatPlaceShort(stop, city, mode)
}

// chooseDepartures picks the delay and the destination names. The delay drops
// first; then the last element of the locality format. A name that still does
// not fit is shortened by the row.
func chooseDepartures(withDelay, withoutDelay design.RowStyle, full, short []string, hasDelay bool, width int) ([]string, bool) {
	if hasDelay && destinationsFit(full, withDelay.Role, withDelay.TitleWidth(width)) {
		return full, true
	}
	if destinationsFit(full, withoutDelay.Role, withoutDelay.TitleWidth(width)) {
		return full, false
	}
	return short, false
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
