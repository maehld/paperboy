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
// Without a departure it still keeps the explicit stop and via stops, so the
// header and empty state can use them.
type nextSelection struct {
	view *stopView
	dep  departure
	ok   bool
}

// chooseNext picks the earliest departure of the selected stop, or across all
// configured stops when stop is empty. The direction argument keeps only the
// selected platform groups, and to keeps only departures whose route reaches
// the destination stop. Via stops attribute the route and never filter.
func (p *departures) chooseNext(w plugin.WidgetRequest, now time.Time) (nextSelection, error) {
	vias, err := p.selectionVias(w)
	if err != nil {
		return nextSelection{}, err
	}
	to, hasTo, err := p.selectionTo(w)
	if err != nil {
		return nextSelection{}, err
	}
	labels := selectedDirectionLabels(w)

	rawStop := strings.TrimSpace(w.Arg().String("stop", ""))
	if len(labels) > 0 && rawStop == "" {
		return nextSelection{}, fmt.Errorf("direction: select a stop first")
	}
	var views []*stopView
	var explicit *stopView
	if rawStop != "" {
		v, ok := p.views[rawStop]
		if !ok {
			return nextSelection{}, fmt.Errorf("stop: %q is not one of the configured stops", rawStop)
		}
		if v.failed() {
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
			if v.failed() {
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
			if err := checkDirectionLabels(labels, map[string]bool{}); err != nil {
				return nextSelection{}, err
			}
			return nextSelection{}, nil
		}
	}

	knownAll := map[string]bool{}
	best := nextSelection{view: explicit}
	for _, v := range views {
		keys, known := matchDirectionLabels(labels, v.directions)
		for label := range known {
			knownAll[label] = true
		}
		if len(labels) > 0 && len(keys) == 0 {
			continue
		}
		vv := *v
		vv.vias = vias
		for _, d := range vv.all {
			if len(keys) > 0 && !keys[d.PlatformKey] {
				continue
			}
			if hasTo && !d.reaches(to) {
				continue
			}
			if !best.ok || d.when().Before(best.dep.when()) {
				best = nextSelection{view: &vv, dep: d, ok: true}
			}
		}
	}
	if err := checkDirectionLabels(labels, knownAll); err != nil {
		return nextSelection{}, err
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
	platformMode, err := platformMode(w)
	if err != nil {
		return nextSlide{}, err
	}
	sel, err := p.chooseNext(w, now)
	if err != nil {
		return nextSlide{}, err
	}
	slide := nextSlide{}
	if w.Arg().Bool("header", false) && sel.view != nil {
		slide.header = sel.view.header(locMode)
	}
	if !sel.ok {
		return slide, nil
	}
	slide.found = true
	d := sel.dep
	v := sel.view
	hero := design.Hero{Align: render.Left, KeepCaption: true}
	if d.Line != "" {
		hero.Badge = d.Line
	}
	var details []string
	hero.Value = v.destination(d, locMode)
	hero.Caption = p.nextCaption(d, now, mode)
	if meta := p.routeMeta(v, d, locMode); meta != "" {
		details = append(details, meta)
	}
	if d.Cancelled {
		hero.Note = p.t("Ausfall", "cancelled")
	}
	if delay := delayDetail(d); delay != "" && !d.Cancelled {
		details = append(details, delay)
	}
	if platformMode != "never" && !(platformMode == "auto" && oneDirection(w)) {
		detail := p.directionText(v, d, locMode)
		if detail == "" {
			detail = p.platformText(d)
		}
		if detail != "" {
			details = append(details, detail)
		}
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

// directionText is the direction label of the departure's platform group,
// formatted with the locality mode. It is empty when the platform has no
// derived direction.
func (p *departures) directionText(v *stopView, d departure, mode string) string {
	if v == nil {
		return ""
	}
	for _, dir := range v.directions {
		if dir.Key == d.PlatformKey {
			return strings.TrimSpace(dir.labelFor(mode))
		}
	}
	return ""
}

// oneDirection reports whether the direction argument selects exactly one
// platform group, so the direction detail would only repeat the filter.
func oneDirection(w plugin.WidgetRequest) bool {
	seen := map[string]bool{}
	for _, label := range selectedDirectionLabels(w) {
		if label = strings.TrimSpace(label); label != "" {
			seen[label] = true
		}
	}
	return len(seen) == 1
}

// platformMode validates the platform detail argument.
func platformMode(w plugin.WidgetRequest) (string, error) {
	m := w.Arg().String("platform", "auto")
	switch m {
	case "auto", "always", "never":
		return m, nil
	}
	return "", fmt.Errorf("platform: %q is not auto, always or never", m)
}

// platformText is the fallback platform detail, localized and never a bare
// number when the platform id is known.
func (p *departures) platformText(d departure) string {
	if id := strings.TrimSpace(d.Platform); id != "" {
		return p.t("Gleis ", "Platform ") + id
	}
	name := strings.TrimSpace(d.PlatformName)
	if name != "" && name[0] >= '0' && name[0] <= '9' {
		return p.t("Gleis ", "Platform ") + name
	}
	return name
}

// relativeIn is the relative minutes until t: "in 5 min", or "jetzt"/"now".
func (p *departures) relativeIn(t, now time.Time) string {
	mins := int(t.Sub(now) / time.Minute)
	if mins <= 0 {
		return p.t("jetzt", "now")
	}
	return fmt.Sprintf(p.t("in %d min", "in %d min"), mins)
}

// nextCaption is the hero caption without a destination. A clock time uses the
// same "ab" label as the list so it cannot be read as an arrival. A relative
// caption already names the future and needs no label. A cancelled departure
// shows its clock time and the note carries the cancellation.
func (p *departures) nextCaption(d departure, now time.Time, mode string) string {
	clock := p.departureClock(d.when())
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

// fitNextCaption drops the departure label when the caption with it is wider
// than the cell at the detail role. The time stays without the label.
func (p *departures) fitNextCaption(caption string, width int, detail float64) string {
	if render.Measure(caption, detail, false) <= width {
		return caption
	}
	label := p.t("ab ", "from ")
	if strings.HasPrefix(caption, label) {
		return strings.TrimPrefix(caption, label)
	}
	if marker := " · " + label; strings.Contains(caption, marker) {
		return strings.Replace(caption, marker, " · ", 1)
	}
	return caption
}

// renderNext draws the next widget: optional header, then the hero or the
// localized empty state.
func (p *departures) renderNext(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	_, err := p.drawNext(req, w, img)
	return err
}

func (p *departures) drawNext(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) (bool, error) {
	slide, err := p.makeNextSlide(w, req.Now)
	if err != nil {
		return false, err
	}
	inner := img.Rect.Inset(w.Layout.PaddingPx)
	if inner.Empty() {
		return false, plugin.TooSmall(w)
	}
	scale := design.NewScale(req.TextPx(w), inner.Dy())
	rule := max(w.Layout.RulePx, 1)
	top := design.RowHeader(img, inner, slide.header, scale, rule)
	if top >= inner.Max.Y {
		return false, plugin.TooSmall(w)
	}
	area := image.Rect(inner.Min.X, top, inner.Max.X, inner.Max.Y)
	if area.Empty() {
		return false, plugin.TooSmall(w)
	}
	if !slide.found {
		if !design.Notice(img, area, p.t("Keine Abfahrten", "No departures"), scale) {
			return false, plugin.TooSmall(w)
		}
		return true, nil
	}
	slide.hero.Rule = rule
	slide.hero.Caption = p.fitNextCaption(slide.hero.Caption, area.Dx(), scale.Detail)
	drawn, complete := design.DrawHeroFit(img, area, slide.hero, scale)
	if !drawn {
		return false, plugin.TooSmall(w)
	}
	return complete, nil
}

// RenderFit reports whether next drew every hero line at this cell size
// (ADR 0280).
func (p *departures) RenderFit(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) (bool, bool, error) {
	if w.Widget != "next" {
		return false, false, p.Render(req, w, img)
	}
	complete, err := p.drawNext(req, w, img)
	if err != nil {
		return false, false, err
	}
	return complete, true, nil
}
