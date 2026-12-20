package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// stopRef is a snapshot of a configured stop with the EFA ids and display
// name it resolved to. It is safe to read without the state lock.
type stopRef struct {
	spec     stopSpec
	id       string // global stop id, e.g. "de:00000:2002"
	stopID   string // numeric stopId from the stop finder, e.g. "20002002"
	name     string // EFA's name, e.g. "City, Hauptbahnhof"
	only     string // the stop without its locality, e.g. "Hauptbahnhof"
	locality string // the locality of the stop, e.g. "City"
	coord    point
	hasCoord bool
}

// displayParts returns the stop name and its locality for display. A
// configured ID without a resolved name returns empty parts so the caller can
// use the onward stop name.
func (s stopRef) displayParts() (only, locality string) {
	if s.only != "" {
		return s.only, s.locality
	}
	if city, stop, ok := splitLocality(s.name); ok {
		return stop, city
	}
	return s.name, s.locality
}

// sameStop reports whether two configured stops refer to the same physical
// EFA stop.
func sameStop(a, b stopRef) bool {
	if a.spec.Name == b.spec.Name {
		return true
	}
	if a.id != "" && b.id != "" && matchStopID(a.id, b.id) && matchStopID(b.id, a.id) {
		return true
	}
	return a.stopID != "" && b.stopID != "" && a.stopID == b.stopID
}

// onwardStop is one onward stop of a departure's complete stop sequence, with
// the arrival times and the identifiers needed to match a configured stop.
type onwardStop struct {
	ID               string
	ParentID         string
	Name             string
	Locality         string
	StopID           string
	ParentStopID     string
	ArrivalPlanned   time.Time
	ArrivalEstimated time.Time
	Coord            point
	HasCoord         bool
}

// onwardStopFrom reduces EFA's raw sequence stop to the fields the plugin
// uses. The platform id and parent id are both global ids; EFA sometimes puts
// the numeric stopId on the platform and sometimes on the stop parent.
func onwardStopFrom(s sequenceStop) onwardStop {
	pt, hasCoord := pointFrom(s.Coord)
	if !hasCoord {
		pt, hasCoord = pointFrom(s.Parent.Coord)
	}
	return onwardStop{
		ID:               s.ID,
		ParentID:         s.Parent.ID,
		Name:             s.Name,
		Locality:         strings.TrimSpace(s.Parent.Parent.Name),
		StopID:           strings.TrimSpace(s.Properties.StopID),
		ParentStopID:     strings.TrimSpace(s.Parent.Properties.StopID),
		ArrivalPlanned:   s.ArrivalPlanned,
		ArrivalEstimated: s.ArrivalEstimated,
		Coord:            pt,
		HasCoord:         hasCoord,
	}
}

// arrival is the real arrival time at this onward stop: estimated when
// present, else planned.
func (s onwardStop) arrival() time.Time {
	if !s.ArrivalEstimated.IsZero() {
		return s.ArrivalEstimated
	}
	return s.ArrivalPlanned
}

// arrivalOn is the arrival shown for a departure: the planned arrival when the
// departure is cancelled, otherwise estimated when present, else planned.
func (s onwardStop) arrivalOn(cancelled bool) time.Time {
	if cancelled {
		return s.ArrivalPlanned
	}
	return s.arrival()
}

// arrivalDelay is the real-time arrival delay in whole minutes; zero without
// an estimated arrival.
func (s onwardStop) arrivalDelay() int {
	if s.ArrivalEstimated.IsZero() || s.ArrivalPlanned.IsZero() {
		return 0
	}
	return int(math.Round(s.ArrivalEstimated.Sub(s.ArrivalPlanned).Minutes()))
}

// matches reports whether this onward stop is the configured stop. It
// compares the global stop id (the stop id, a direct id, or a platform id
// below the stop id) and the numeric stopId.
func (s onwardStop) matches(t stopRef) bool {
	if t.id != "" {
		if matchStopID(s.ParentID, t.id) || matchStopID(s.ID, t.id) {
			return true
		}
	}
	if t.stopID != "" {
		if s.StopID == t.stopID || s.ParentStopID == t.stopID {
			return true
		}
	}
	return false
}

// matchStopID compares global stop ids. A platform id such as
// "de:00000:2002:0:1" belongs to the stop "de:00000:2002".
func matchStopID(id, target string) bool {
	if id == "" || target == "" {
		return false
	}
	id, target = strings.ToLower(strings.TrimSpace(id)), strings.ToLower(strings.TrimSpace(target))
	return id == target || strings.HasPrefix(id, target+":")
}

// viaMatch is one configured via stop that a departure passes, with the EFA
// onward stop that matched it.
type viaMatch struct {
	ref  stopRef
	stop onwardStop
}

// reaches reports whether the departure's route passes or ends at the
// configured stop.
func (d departure) reaches(t stopRef) bool {
	for _, o := range d.Onward {
		if o.matches(t) {
			return true
		}
	}
	return false
}

// viaStops returns the configured via stops that a departure passes before
// until, in route order. A stop after the destination or the destination
// itself is not a via stop.
func (d departure) viaStops(vias []stopRef, until int) []viaMatch {
	if len(vias) == 0 || until <= 0 {
		return nil
	}
	matched := make([]bool, len(vias))
	if until > len(d.Onward) {
		until = len(d.Onward)
	}
	var out []viaMatch
	for i := 0; i < until; i++ {
		o := d.Onward[i]
		for vi, via := range vias {
			if matched[vi] || !o.matches(via) {
				continue
			}
			matched[vi] = true
			out = append(out, viaMatch{ref: via, stop: o})
			break
		}
	}
	return out
}

// lookupStop returns a copy of the named configured stop with its resolved
// ids. The copy is safe to use without the lock.
func (p *departures) lookupStop(name string) (stopRef, bool) {
	name = strings.TrimSpace(name)
	for _, s := range p.stops {
		if s.spec.Name != name {
			continue
		}
		p.mu.Lock()
		ref := p.stopRefLocked(s)
		p.mu.Unlock()
		return ref, true
	}
	return stopRef{}, false
}

// stopRefLocked snapshots a configured stop; p.mu must be held.
func (p *departures) stopRefLocked(s *stop) stopRef {
	return stopRef{
		spec: s.spec, id: s.id, stopID: s.stopID, name: s.name,
		only: s.only, locality: s.locality, coord: s.coord, hasCoord: s.hasCoord,
	}
}

// stopRefsLocked snapshots all configured stops in config order; p.mu must be
// held.
func (p *departures) stopRefsLocked() []stopRef {
	out := make([]stopRef, len(p.stops))
	for i, s := range p.stops {
		out[i] = p.stopRefLocked(s)
	}
	return out
}

// selectedDirectionLabels reads the optional direction argument of a widget or
// value request as non-empty unique labels.
func selectedDirectionLabels(w plugin.WidgetRequest) []string {
	raw := w.Arg().Strings("direction")
	var out []string
	seen := map[string]bool{}
	for _, label := range raw {
		label = strings.TrimSpace(label)
		if label == "" || seen[label] {
			continue
		}
		seen[label] = true
		out = append(out, label)
	}
	return out
}

// checkDirectionLabels fails when a selected label is not one of the stop's
// directions. An empty selection means all directions.
func checkDirectionLabels(labels []string, known map[string]bool) error {
	for _, label := range labels {
		if known[label] {
			continue
		}
		names := make([]string, 0, len(known))
		for name := range known {
			names = append(names, name)
		}
		sort.Strings(names)
		if len(names) == 0 {
			return fmt.Errorf("direction: %q is not available at this stop", label)
		}
		return fmt.Errorf("direction: %q is not one of %s", label, strings.Join(names, ", "))
	}
	return nil
}

// selectionTo reads the optional destination stop. It filters to departures
// whose route reaches that configured stop. An unknown name fails loudly.
func (p *departures) selectionTo(w plugin.WidgetRequest) (stopRef, bool, error) {
	name := strings.TrimSpace(w.Arg().String("to", ""))
	if name == "" {
		return stopRef{}, false, nil
	}
	ref, ok := p.lookupStop(name)
	if !ok {
		return stopRef{}, false, fmt.Errorf("to: %q is not one of the configured stops", name)
	}
	return ref, true, nil
}

// selectionVias reads the optional list of configured via stops. They are an
// attribution, not a filter: an unknown name still fails loudly.
func (p *departures) selectionVias(w plugin.WidgetRequest) ([]stopRef, error) {
	raw := w.Arg().Strings("via")
	var out []stopRef
	seen := map[string]bool{}
	for _, name := range raw {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		ref, ok := p.lookupStop(name)
		if !ok {
			return nil, fmt.Errorf("via: %q is not one of the configured stops", name)
		}
		seen[name] = true
		out = append(out, ref)
	}
	return out, nil
}

// arrivalText formats the arrival shown for a departure as a clock time, such
// as "an 12:50".
func (p *departures) arrivalText(s onwardStop, cancelled bool) string {
	t := s.arrivalOn(cancelled)
	if t.IsZero() {
		return ""
	}
	return fmt.Sprintf(p.t("an %s", "at %s"), t.In(p.location).Format("15:04"))
}

// arrivalDetail appends the arrival delay when real-time data exists, showDelay
// is true and the departure is not cancelled.
func (p *departures) arrivalDetail(s onwardStop, cancelled, showDelay bool) string {
	text := p.arrivalText(s, cancelled)
	if text == "" || cancelled || !showDelay {
		return text
	}
	if n := s.arrivalDelay(); n != 0 {
		return text + fmt.Sprintf(" %+d", n)
	}
	return text
}

// viaLabel returns the "über ..." ("via ...") attribution of the passed via
// stops with their arrival times, and the index of the arrival stop in the
// route, which is the route terminus.
func (p *departures) viaLabel(v *stopView, d departure, mode string) (string, int) {
	if len(d.Onward) == 0 {
		return "", -1
	}
	arrivalIdx := len(d.Onward) - 1
	via := d.viaStops(v.vias, arrivalIdx)
	var parts []string
	for _, m := range via {
		name := v.stopName(m.ref, m.stop.Name, mode)
		if t := m.stop.arrivalOn(d.Cancelled); !t.IsZero() {
			name += " " + t.In(p.location).Format("15:04")
		}
		if name != "" {
			parts = append(parts, strings.TrimSpace(name))
		}
	}
	if len(parts) == 0 {
		return "", arrivalIdx
	}
	return p.t("über", "via") + " " + strings.Join(parts, ", "), arrivalIdx
}

// routeMeta is the second line of a departure row: the passed via stops with
// their arrival times, followed by the arrival at the route end. Without
// passed via stops it starts with "direkt" ("direct").
func (p *departures) routeMeta(v *stopView, d departure, mode string) string {
	viaText, arrivalIdx := p.viaLabel(v, d, mode)
	if arrivalIdx < 0 {
		return ""
	}
	arrival := p.arrivalDetail(d.Onward[arrivalIdx], d.Cancelled, true)
	meta := viaText
	if arrival != "" {
		if meta != "" {
			meta += " · " + arrival
		} else {
			meta = p.t("direkt", "direct") + " · " + arrival
		}
	}
	return meta
}

// formatPlace formats a stop with EFA's "City, Stop" naming under the chosen
// locality format.
func formatPlace(only, locality, mode string) string {
	only, locality = strings.TrimSpace(only), strings.TrimSpace(locality)
	if only == "" {
		return ""
	}
	if locality == "" || mode == localityStop {
		return only
	}
	if mode == localityCityStop {
		return locality + ", " + only
	}
	return only + ", " + locality
}

// formatPlaceShort drops the last element of the chosen format for a narrow
// row: "City" for city_stop, the stop for stop_city and stop.
func formatPlaceShort(only, locality, mode string) string {
	only, locality = strings.TrimSpace(only), strings.TrimSpace(locality)
	if only == "" {
		return ""
	}
	if locality == "" || mode == localityStop {
		return only
	}
	if mode == localityCityStop {
		return locality
	}
	return only
}

// stopName is the display name of a configured stop. It prefers EFA's
// resolved name and falls back to the onward stop name when the configured
// stop has no name yet.
func (v *stopView) stopName(ref stopRef, fallback, mode string) string {
	only, locality := ref.displayParts()
	if only == "" {
		if city, stop, ok := splitLocality(fallback); ok {
			only, locality = stop, city
		} else {
			only, locality = fallback, ref.locality
		}
	}
	return formatPlace(only, locality, mode)
}

// routeEnd is the last onward stop of the departure, if any.
func routeEnd(d departure) (onwardStop, bool) {
	if len(d.Onward) == 0 {
		return onwardStop{}, false
	}
	return d.Onward[len(d.Onward)-1], true
}
