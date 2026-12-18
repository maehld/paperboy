package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// targetStop is one configured destination stop of the target argument. It is
// resolved once through the stop finder and keeps both the global stop id and
// the numeric EFA stopId for matching against an onward stop sequence.
type targetStop struct {
	spec    stopSpec
	id      string // global stop id, e.g. "de:00000:2002"
	stopID  string // numeric stopId from the stop finder, e.g. "20002002"
	err     error
	lastLog string
}

// onwardStop is one onward stop of a departure's complete stop sequence, with
// the arrival times and the identifiers needed to match a configured target.
// The next widget and the departure lists share this representation.
type onwardStop struct {
	ID               string
	ParentID         string
	Name             string
	StopID           string
	ParentStopID     string
	ArrivalPlanned   time.Time
	ArrivalEstimated time.Time
}

// onwardStopFrom reduces EFA's raw sequence stop to the fields the plugin
// uses. The platform id and parent id are both global ids; EFA sometimes puts
// the numeric stopId on the platform and sometimes on the stop parent.
func onwardStopFrom(s sequenceStop) onwardStop {
	return onwardStop{
		ID:               s.ID,
		ParentID:         s.Parent.ID,
		Name:             s.Name,
		StopID:           strings.TrimSpace(s.Properties.StopID),
		ParentStopID:     strings.TrimSpace(s.Parent.Properties.StopID),
		ArrivalPlanned:   s.ArrivalPlanned,
		ArrivalEstimated: s.ArrivalEstimated,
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

// matches reports whether this onward stop is the configured target. It
// compares the global stop id (the stop id, a direct id, or a platform id
// below the stop id) and the numeric stopId.
func (s onwardStop) matches(t targetStop) bool {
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

// targetStop returns the onward stop of this departure that matches the
// configured target.
func (d departure) targetStop(t targetStop) (onwardStop, bool) {
	for _, s := range d.Onward {
		if s.matches(t) {
			return s, true
		}
	}
	return onwardStop{}, false
}

// parseTargets reads the optional targets config: {name, stop} entries like
// the stops, or plain strings which use themselves as the name.
func parseTargets(raw any) ([]*targetStop, error) {
	if raw == nil {
		return nil, nil
	}
	specs, err := parseStopSpecs(raw, "targets", false)
	if err != nil {
		return nil, err
	}
	out := make([]*targetStop, len(specs))
	for i, spec := range specs {
		out[i] = &targetStop{spec: spec}
	}
	return out, nil
}

// pollTarget resolves one target and keeps its last error. A resolved target
// costs no further stop finder request.
func (p *departures) pollTarget(ctx context.Context, t *targetStop) {
	err := p.resolveTarget(ctx, t)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		if err.Error() != t.lastLog {
			fmt.Fprintln(os.Stderr, fmt.Sprintf("departures: %v", err))
			t.lastLog = err.Error()
		}
		t.err = err
		return
	}
	t.err, t.lastLog = nil, ""
}

// resolveTarget asks the stop finder once for a target query that is a name.
// A global or numeric stop ID needs no request.
func (p *departures) resolveTarget(ctx context.Context, t *targetStop) error {
	p.mu.Lock()
	if t.id != "" || t.stopID != "" {
		p.mu.Unlock()
		return nil
	}
	p.mu.Unlock()
	query := strings.TrimSpace(t.spec.Query)
	if stopIDPattern.MatchString(query) {
		p.mu.Lock()
		if strings.HasPrefix(strings.ToLower(query), "de:") {
			t.id = query
		} else {
			t.stopID = query
		}
		p.mu.Unlock()
		return nil
	}
	loc, err := p.findStop(ctx, query)
	if err != nil {
		return fmt.Errorf("target %q: %w", query, err)
	}
	p.mu.Lock()
	t.id = loc.ID
	t.stopID = loc.stopID()
	p.mu.Unlock()
	if t.id == "" && t.stopID == "" {
		return fmt.Errorf("target %q: stop finder returned no id", query)
	}
	return nil
}

// selectionTarget reads the optional target argument of a widget or value
// request. An empty value means no target.
func (p *departures) selectionTarget(w plugin.WidgetRequest) (*targetStop, error) {
	raw := strings.TrimSpace(w.Arg().String("target", ""))
	if raw == "" {
		return nil, nil
	}
	t, err := p.lookupTarget(raw)
	if err != nil {
		return nil, err
	}
	return &t, nil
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

// lookupTarget returns a copy of the named configured target with its
// resolved ids. The copy is safe to use without the lock.
func (p *departures) lookupTarget(name string) (targetStop, error) {
	name = strings.TrimSpace(name)
	for _, t := range p.targets {
		if t.spec.Name != name {
			continue
		}
		p.mu.Lock()
		c := targetStop{spec: t.spec, id: t.id, stopID: t.stopID, err: t.err}
		p.mu.Unlock()
		if c.err != nil {
			return c, c.err
		}
		if c.id == "" && c.stopID == "" {
			return c, errors.New("target: " + name + " is still loading")
		}
		return c, nil
	}
	return targetStop{}, fmt.Errorf("target: %q is not one of the configured targets", name)
}
