package paperboy

import (
	"strings"
	"time"

	"github.com/maehld/paperboy/server/internal/builtin"
	"github.com/maehld/paperboy/server/internal/plan"
)

// demandGrace is how long after the expected contact a device still counts as
// on schedule. It covers a fetch that starts before the contact and a slightly
// late sync. After that the demand clears until the device contacts again
// (ADR 0126).
const demandGrace = time.Minute

// minDemandGrace keeps a text display, which polls every second, from clearing
// and resending its schedule on one missed poll.
const minDemandGrace = 30 * time.Second

// deviceStates returns a deep copy of the device state map, so plan and demand
// calculations never read it under the state lock.
func (s *Server) deviceStates() map[string]deviceState {
	s.mu.Lock()
	defer s.mu.Unlock()
	states := make(map[string]deviceState, len(s.state))
	for key, st := range s.state {
		if st != nil {
			states[key] = st.clone()
		}
	}
	return states
}

// deviceNextContact returns the expected next sync of d and whether it is on
// schedule (inside the demand grace period). A late or never-seen device adds
// nothing, so a powered-off device cannot keep a plugin polling (ADR 0126).
func deviceNextContact(now time.Time, d *Device, st deviceState) (time.Time, bool) {
	if d.Problem != "" || st.LastSeen.IsZero() {
		return time.Time{}, false
	}
	refresh := time.Duration(st.LastRefresh) * time.Second
	if refresh <= 0 {
		refresh = time.Duration(d.Refresh)
	}
	if refresh <= 0 {
		return time.Time{}, false
	}
	next := st.LastSeen.Add(refresh)
	grace := min(refresh, demandGrace)
	if grace < minDemandGrace {
		grace = minDemandGrace
	}
	if now.After(next.Add(grace)) {
		return time.Time{}, false
	}
	return next, true
}

// pluginDemand names, per plugin, the next moment Paperboy needs its data
// (ADR 0126). It is the earliest expected contact around the trigger each
// device is on, for the pages the next sync can select and the plugins of the
// trigger conditions. A page outside the rotation and outside every trigger
// adds no demand (issue #711).
func (s *Server) pluginDemand() map[string]time.Time {
	cfg := s.config()
	now := s.now()
	states := s.deviceStates()

	out := map[string]time.Time{}
	for i := range cfg.Devices {
		d := &cfg.Devices[i]
		if d.Plan == "" {
			continue
		}
		st, ok := states[d.stateKey()]
		if !ok {
			continue
		}
		next, ok := deviceNextContact(now, d, st)
		if !ok {
			continue
		}
		p, _ := s.plans.get(cfg.Plans, d.Plan, cfg.Timezone)
		if p == nil {
			continue
		}
		res := s.resolvePlan(cfg, d, next, nil)
		needed := map[string]bool{}
		for _, name := range s.candidatePages(cfg, d, res, st, next) {
			t, err := s.pages.get(cfg.Pages, name, d.Profile)
			if err != nil || t == nil {
				continue
			}
			for _, c := range t.AllCells() {
				if plugin := c.Plugin(); plugin != "" && plugin != builtin.Name {
					needed[plugin] = true
				}
				if plugin := c.ValuePlugin(); plugin != "" && plugin != builtin.Name {
					needed[plugin] = true
				}
			}
		}
		// A trigger decides on every sync, so its values must answer even
		// while the device shows another page.
		for _, tr := range p.Triggers {
			for _, cond := range tr.When {
				plugin, _, ok := strings.Cut(cond.Value, "/")
				if ok && plugin != "" && plugin != builtin.Name {
					needed[plugin] = true
				}
			}
		}
		for plugin := range needed {
			if old, ok := out[plugin]; !ok || next.Before(old) {
				out[plugin] = next
			}
		}
	}
	return out
}

// candidatePages names the pages that can be selected around the next contact
// without asking plugin values: the cursor page under on_refresh, the first
// page for first, the successor for cycle, trigger targets and a queued page.
// Trigger targets include those whose plugin value could change before the
// contact; the warm loop narrows the widget set with the current values.
func (s *Server) candidatePages(cfg *Config, d *Device, res planResolution, st deviceState, at time.Time) []string {
	base := res.effective("", at)
	if len(base) == 0 {
		return nil
	}
	set := map[string]bool{}
	add := func(name string) {
		if name != "" && res.fit[name] == "" {
			set[name] = true
		}
	}
	mode := res.plan.ModeAt(at)
	current := res.resolve(st.PageName, base, mode, st.PageBeforeTrigger)
	add(current)
	switch mode {
	case plan.RefreshCycle:
		add(nextPage(base, current))
	case plan.RefreshFirst:
		add(base[0])
	}
	add(st.Trigger)
	add(res.trigger)
	for _, tr := range res.plan.Triggers {
		add(tr.Page)
	}
	if st.PendingPage != nil && !at.After(st.PendingPage.Until) {
		add(st.PendingPage.Name)
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	return out
}
