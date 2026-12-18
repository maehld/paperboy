package main

import (
	"fmt"
	"image"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// nextSelection is the chosen next departure with the stop view it came from.
// Without a departure it still keeps the explicit stop, the destination and
// the via stops, so the header and empty state can use them.
type nextSelection struct {
	view        *stopView
	dep         departure
	ok          bool
	arrival     onwardStop
	destination *stopRef
	vias        []stopRef
}

// chooseNext picks the earliest departure of the selected stop, or across all
// configured stops when stop is empty. With a destination, only departures
// whose route reaches it are candidates. Via stops attribute the route and
// never filter.
func (p *departures) chooseNext(w plugin.WidgetRequest, now time.Time) (nextSelection, error) {
	destination, err := p.selectionDestination(w)
	if err != nil {
		return nextSelection{}, err
	}
	vias, err := p.selectionVias(w)
	if err != nil {
		return nextSelection{}, err
	}

	rawStop := strings.TrimSpace(w.Arg().String("stop", ""))
	var views []*stopView
	var explicit *stopView
	if rawStop != "" {
		v, ok := p.views[rawStop]
		if !ok {
			return nextSelection{}, fmt.Errorf("stop: %q is not one of the configured stops", rawStop)
		}
		if v.err != nil && !v.loaded {
			return nextSelection{}, v.err
		}
		explicit = v
		views = []*stopView{v}
	} else {
		var firstErr error
		for _, s := range p.stops {
			v := p.views[s.spec.Name]
			if v == nil {
				continue
			}
			if v.err != nil && !v.loaded {
				if firstErr == nil {
					firstErr = v.err
				}
				continue
			}
			views = append(views, v)
		}
		if len(views) == 0 {
			if firstErr != nil {
				return nextSelection{}, firstErr
			}
			return nextSelection{destination: destination, vias: vias}, nil
		}
	}

	best := nextSelection{view: explicit, destination: destination, vias: vias}
	for _, v := range views {
		vv := *v
		vv.dest = destination
		vv.vias = vias
		for _, d := range vv.all {
			if destination != nil {
				arrival, ok := d.routeStop(*destination)
				if !ok {
					continue
				}
				if !best.ok || d.when().Before(best.dep.when()) {
					best = nextSelection{view: &vv, dep: d, ok: true, arrival: arrival, destination: destination, vias: vias}
				}
				continue
			}
			if !best.ok || d.when().Before(best.dep.when()) {
				best = nextSelection{view: &vv, dep: d, ok: true, destination: nil, vias: vias}
			}
		}
	}
	return best, nil
}

// nextSlide is the resolved content of the next widget before drawing.
type nextSlide struct {
	header string
	hero   design.Hero
	found  bool
}

// makeNextSlide builds the header and hero of the next widget.
func (p *departures) makeNextSlide(w plugin.WidgetRequest, now time.Time) (nextSlide, error) {
	mode, err := timeMode(w)
	if err != nil {
		return nextSlide{}, err
	}
	locMode, err := localityMode(w)
	if err != nil {
		return nextSlide{}, err
	}
	order, err := localityOrder(w)
	if err != nil {
		return nextSlide{}, err
	}
	sel, err := p.chooseNext(w, now)
	if err != nil {
		return nextSlide{}, err
	}
	slide := nextSlide{}
	if w.Arg().Bool("header", false) && sel.view != nil {
		slide.header = sel.view.header(order)
	}
	if !sel.ok {
		return slide, nil
	}
	slide.found = true
	d := sel.dep
	v := sel.view
	hero := design.Hero{Align: render.Left}
	if d.Line != "" {
		hero.Label = p.t("Linie ", "Line ") + d.Line
	}
	destination := v.destination(d, locMode, order)
	var details []string
	if sel.destination != nil {
		destName := v.stopName(*sel.destination, sel.arrival.Name, locMode, order)
		if destName == "" {
			destName = destination
		}
		hero.Value = destName
		if !strings.EqualFold(strings.TrimSpace(destination), strings.TrimSpace(destName)) {
			details = append(details, p.t("Richtung ", "towards ")+destination)
		}
		hero.Caption = p.destinationCaption(d, sel.arrival.arrivalOn(d.Cancelled), now, mode)
	} else {
		hero.Value = destination
		hero.Caption = p.nextCaption(d, now, mode)
	}
	if viaText, _ := p.viaLabel(v, d, locMode, order); viaText != "" {
		details = append(details, viaText)
	}
	if d.Cancelled {
		hero.Note = p.t("Ausfall", "cancelled")
	}
	if delay := delayDetail(d); delay != "" && !d.Cancelled {
		details = append(details, delay)
	}
	if platform := p.platformText(d); platform != "" {
		details = append(details, platform)
	}
	hero.Details = details
	slide.hero = hero
	return slide, nil
}

// delayDetail is the delay in the hero details, empty when on time.
func delayDetail(d departure) string {
	if n := d.delay(); n != 0 {
		return fmt.Sprintf("%+d min", n)
	}
	return ""
}

// platformText is the platform as shown in the hero details, or empty.
func (p *departures) platformText(d departure) string {
	if name := strings.TrimSpace(d.PlatformName); name != "" {
		return name
	}
	if d.Platform != "" {
		return p.t("Gleis ", "Platform ") + d.Platform
	}
	return ""
}

// relativeIn is the relative minutes until t: "in 5 min", or "jetzt"/"now".
func (p *departures) relativeIn(t, now time.Time) string {
	mins := int(t.Sub(now) / time.Minute)
	if mins <= 0 {
		return p.t("jetzt", "now")
	}
	return fmt.Sprintf(p.t("in %d min", "in %d min"), mins)
}

// nextCaption is the hero caption without a destination. A cancelled departure
// shows its clock time and the note carries the cancellation.
func (p *departures) nextCaption(d departure, now time.Time, mode string) string {
	clock := d.when().In(p.location).Format("15:04")
	if d.Cancelled {
		return clock
	}
	switch mode {
	case "clock":
		return clock
	case "minutes":
		return p.relativeIn(d.when(), now)
	default:
		if d.when().Sub(now) >= time.Hour {
			return clock
		}
		return p.relativeIn(d.when(), now) + " · " + clock
	}
}

// destinationCaption is the hero caption with a destination: departure and
// arrival at the destination. The arrival is the real or planned onward stop
// time.
func (p *departures) destinationCaption(d departure, arrival, now time.Time, mode string) string {
	clock := func(t time.Time) string { return t.In(p.location).Format("15:04") }
	depClock, arrClock := clock(d.when()), clock(arrival)
	if d.Cancelled || mode == "clock" {
		return fmt.Sprintf(p.t("ab %s · an %s", "from %s · to %s"), depClock, arrClock)
	}
	depMins := int(d.when().Sub(now) / time.Minute)
	arrMins := int(arrival.Sub(now) / time.Minute)
	if mode == "minutes" {
		if depMins <= 0 {
			if arrMins <= 0 {
				return p.t("ab jetzt · an jetzt", "now")
			}
			return fmt.Sprintf(p.t("ab jetzt · an in %d min", "now · in %d min"), arrMins)
		}
		if arrMins <= 0 {
			return fmt.Sprintf(p.t("ab in %d min · an jetzt", "in %d min · now"), depMins)
		}
		return fmt.Sprintf(p.t("ab in %d min · an in %d min", "in %d min · in %d min"), depMins, arrMins)
	}
	// auto: relative departure below one hour, clock times otherwise.
	if depMins < 60 {
		if depMins <= 0 {
			return fmt.Sprintf(p.t("ab jetzt · an %s", "now · at %s"), arrClock)
		}
		return fmt.Sprintf(p.t("ab in %d min · an %s", "in %d min · at %s"), depMins, arrClock)
	}
	return fmt.Sprintf(p.t("ab %s · an %s", "from %s · to %s"), depClock, arrClock)
}

// renderNext draws the next widget: optional header, then the hero or the
// localized empty state.
func (p *departures) renderNext(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	slide, err := p.makeNextSlide(w, req.Now)
	if err != nil {
		return err
	}
	inner := img.Rect.Inset(w.Layout.PaddingPx)
	if inner.Empty() {
		return plugin.TooSmall(w)
	}
	scale := design.NewScale(req.TextPx(w), inner.Dy())
	rule := max(w.Layout.RulePx, 1)
	top := design.RowHeader(img, inner, slide.header, scale, rule)
	if top >= inner.Max.Y {
		return plugin.TooSmall(w)
	}
	area := image.Rect(inner.Min.X, top, inner.Max.X, inner.Max.Y)
	if area.Empty() {
		return plugin.TooSmall(w)
	}
	if !slide.found {
		if !design.Notice(img, area, p.t("Keine Abfahrten", "No departures"), scale) {
			return plugin.TooSmall(w)
		}
		return nil
	}
	slide.hero.Rule = rule
	if !design.DrawHero(img, area, slide.hero, scale) {
		return plugin.TooSmall(w)
	}
	return nil
}
