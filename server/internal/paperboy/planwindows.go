package paperboy

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/maehld/paperboy/server/internal/plan"
)

// planWindowBand is one shaded plan window inside a chart lane.
type planWindowBand struct {
	X, Y, Width, Height float64
	Title               string
}

// devicePlan returns the current plan of a device, or nil without one.
func (s *Server) devicePlan(cfg *Config, d *Device, loc *time.Location) *plan.Plan {
	if d == nil || d.Plan == "" {
		return nil
	}
	p, _ := s.plans.get(cfg.Plans, d.Plan, loc)
	return p
}

// planWindowBands lays every named window of a plan into the time window as a
// set of shaded intervals. Weekdays belong to the day the window starts, also
// for a span across midnight. Overlapping windows stay separate with their
// own tooltip.
func planWindowBands(p *plan.Plan, start, end time.Time, loc *time.Location, xAt func(time.Time) float64, y, height float64) []planWindowBand {
	if p == nil || len(p.Windows) == 0 || !end.After(start) {
		return nil
	}
	if loc == nil {
		loc = time.UTC
	}
	names := make([]string, 0, len(p.Windows))
	for name := range p.Windows {
		names = append(names, name)
	}
	sort.Strings(names)
	day := start.In(loc)
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -1)
	last := end.In(loc)
	var bands []planWindowBand
	for !day.After(last) {
		for _, name := range names {
			span := p.Windows[name]
			if span.From == nil || span.To == nil {
				continue
			}
			if len(span.Weekdays) > 0 {
				key := plan.WeekdayKey(day)
				found := false
				for _, wd := range span.Weekdays {
					if wd == key {
						found = true
						break
					}
				}
				if !found {
					continue
				}
			}
			from, to := int(*span.From), int(*span.To)
			if from == to {
				continue
			}
			a := day.Add(time.Duration(from) * time.Minute)
			b := day.Add(time.Duration(to) * time.Minute)
			if to < from {
				b = b.AddDate(0, 0, 1)
			}
			if !b.After(start) || !a.Before(end) {
				continue
			}
			if a.Before(start) {
				a = start
			}
			if b.After(end) {
				b = end
			}
			if !b.After(a) {
				continue
			}
			title := fmt.Sprintf("%s · %02d:%02d–%02d:%02d", name, from/60, from%60, to/60, to%60)
			if len(span.Weekdays) > 0 {
				title += " · " + strings.Join(span.Weekdays, ", ")
			}
			bands = append(bands, planWindowBand{
				X: xAt(a), Y: y, Width: xAt(b) - xAt(a), Height: height, Title: title,
			})
		}
		day = day.AddDate(0, 0, 1)
	}
	return bands
}
