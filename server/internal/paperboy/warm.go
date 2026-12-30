package paperboy

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/server/internal/builtin"
	"github.com/maehld/paperboy/server/internal/page"
	"github.com/maehld/paperboy/server/internal/widget"
)

// The warm pass looks shortly before a device contact at the pages that the
// next timed sync can select (issue #711, ADR 0225). It requests only their
// plugin widgets, never the composed page or the status bar.
const (
	warmInterval = 5 * time.Second
	warmWindow   = 30 * time.Second // plan values and per-page demand start here
	warmAhead    = 25 * time.Second // widget cache entries are seeded here
)

type warmMark struct {
	contact time.Time
}

type warmPage struct {
	key     string
	profile string
	name    string
	pos     pagePosition
	dev     *Device
	text    bool
}

type warmDevice struct {
	dev     *Device
	contact time.Time
	pages   []warmPage
}

// warmPageKey names the cache entries of one page in a profile, position,
// environment and optional device. Components are length-prefixed so a free
// page title cannot collide with another field.
func warmPageKey(cfg *Config, profile, name string, info plugin.PageInfo, device *plugin.DeviceInfo) string {
	parts := []string{profile, name, info.Title, strconv.Itoa(info.Number), strconv.Itoa(info.Count),
		strconv.Itoa(info.Width), strconv.Itoa(info.Height), strconv.Itoa(cfg.Profiles[profile].Levels),
		cfg.Language, cfg.timezoneName()}
	if device != nil {
		parts = append(parts, device.ID)
	}
	var b strings.Builder
	for _, part := range parts {
		b.WriteString(strconv.Itoa(len(part)))
		b.WriteByte(':')
		b.WriteString(part)
	}
	return b.String()
}

// warmPurpose reports whether a render purpose writes and uses warm keys.
func warmPurpose(purpose string) bool {
	switch purpose {
	case "sync", "virtual", "poll":
		return true
	}
	return false
}

// warmLoop runs the warm pass every five seconds until ctx ends.
func (s *Server) warmLoop(ctx context.Context) {
	ticker := time.NewTicker(warmInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.warmCache(ctx)
		}
	}
}

// warmPageDemand returns the warm keys and their next contacts for the widget
// host. A missing key has no page demand and is never refreshed in the
// background; previews and unselected pages stay untouched.
func (s *Server) warmPageDemand() map[string]time.Time {
	s.warmMu.Lock()
	defer s.warmMu.Unlock()
	out := make(map[string]time.Time, len(s.warmPages))
	for k, at := range s.warmPages {
		out[k] = at
	}
	return out
}

// warmPageCells returns the demanded cache keys of each warm page for the
// widget host. A cell removed from the page leaves the map, so the background
// loop stops refreshing it (issue #852).
func (s *Server) warmPageCells() map[string]map[string]bool {
	s.warmMu.Lock()
	defer s.warmMu.Unlock()
	out := make(map[string]map[string]bool, len(s.warmCells))
	for k, cells := range s.warmCells {
		copied := make(map[string]bool, len(cells))
		for cell := range cells {
			copied[cell] = true
		}
		out[k] = copied
	}
	return out
}

// warmCache computes the warm pages of every on-schedule device near its next
// contact, publishes their per-page demand and seeds the widget cache for a
// device when it enters warmAhead. Plan values are read first, so a cold
// condition plugin starts before the contact (issue #711).
func (s *Server) warmCache(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	cfg := s.config()
	now := s.now()
	states := s.deviceStates()
	demand := map[string]time.Time{}
	demandCells := map[string]map[string]bool{}
	env := widget.Env{Language: cfg.Language, Timezone: cfg.timezoneName()}
	var devices []warmDevice

	for i := range cfg.Devices {
		if ctx.Err() != nil {
			return
		}
		d := &cfg.Devices[i]
		if d.Plan == "" {
			continue
		}
		st, ok := states[d.stateKey()]
		if !ok {
			continue
		}
		next, ok := deviceNextContact(now, d, st)
		if !ok || !next.After(now) || next.Sub(now) > warmWindow {
			continue
		}
		values := s.planValues(ctx, cfg, d.Plan, d.Profile, d)
		res := s.resolvePlan(cfg, d, next, values)
		if res.plan == nil {
			continue
		}
		wd := warmDevice{dev: d, contact: next}
		seen := map[string]bool{}
		addPage := func(name string, pos pagePosition) {
			if name == "" || res.fit[name] != "" {
				return
			}
			prof, ok := cfg.Profiles[d.Profile]
			if !ok {
				return
			}
			tmpl, err := s.pages.get(cfg.Pages, name, d.Profile)
			if err != nil || tmpl == nil {
				return
			}
			var devInfo *plugin.DeviceInfo
			if prof.text() {
				devInfo = pluginDevice(d)
			}
			display := s.displayFor(cfg, d.Profile, prof, d)
			pctx := page.Context{Page: pos.index + 1, Pages: pos.count}
			key := warmPageKey(cfg, d.Profile, name, tmpl.PageInfo(display, pctx), devInfo)
			if seen[key] {
				return
			}
			seen[key] = true
			wd.pages = append(wd.pages, warmPage{key: key, profile: d.Profile, name: name, pos: pos, dev: d, text: prof.text()})
			if old, ok := demand[key]; !ok || next.Before(old) {
				demand[key] = next
			}
			if _, ok := demandCells[key]; !ok {
				demandCells[key] = s.warmCellKeys(cfg, prof, tmpl, display, pos, key, d, env)
			}
		}

		// The next timed sync selects this page from a copy of the state.
		stCopy := st
		samples := s.readBatterySamples(d.stateKey())
		if len(samples) == 0 {
			samples = legacyBatterySamples(stCopy)
		}
		s.mu.Lock()
		choice := s.choosePlanPage(res, cfg, d, &stCopy, next, false, true, nil, false, true, false, samples)
		s.mu.Unlock()
		if choice.name != "" {
			addPage(choice.name, pagePosition{index: choice.page, count: choice.pages})
		}
		// A queued page replaces the cursor page once while it is valid.
		if q := st.PendingPage; q != nil && !next.After(q.Until) && res.fit[q.Name] == "" {
			trigger := res.trigger
			if trigger != "" && res.fit[trigger] != "" {
				trigger = ""
			}
			pages := res.effective(trigger, next)
			if idx := slices.Index(pages, q.Name); idx >= 0 {
				addPage(q.Name, pagePosition{index: idx, count: len(pages)})
			}
		}
		if len(wd.pages) > 0 {
			devices = append(devices, wd)
		}
	}

	seenDevices := map[string]bool{}
	for _, wd := range devices {
		seenDevices[wd.dev.ID] = true
	}

	var toWarm []warmDevice
	s.warmMu.Lock()
	s.warmPages = demand
	s.warmCells = demandCells
	for id := range s.warmed {
		if !seenDevices[id] {
			delete(s.warmed, id)
		}
	}
	for _, wd := range devices {
		if wd.contact.Sub(now) > warmAhead {
			continue
		}
		if mark, ok := s.warmed[wd.dev.ID]; ok && mark.contact.Equal(wd.contact) {
			continue
		}
		s.warmed[wd.dev.ID] = warmMark{contact: wd.contact}
		toWarm = append(toWarm, wd)
	}
	s.warmMu.Unlock()

	attempted := map[string]bool{}
	for _, wd := range toWarm {
		for _, pg := range wd.pages {
			if ctx.Err() != nil {
				return
			}
			if attempted[pg.key] {
				continue
			}
			attempted[pg.key] = true
			s.warmPage(ctx, cfg, pg)
		}
	}
}

// warmCellKeys computes the cache keys of the plugin cells or values of one
// warm page, as the widget host stores them. Built-in widgets are skipped
// because they are never cached.
func (s *Server) warmCellKeys(cfg *Config, prof Profile, tmpl *page.Template, display page.Display,
	pos pagePosition, key string, d *Device, env widget.Env) map[string]bool {
	cells := map[string]bool{}
	if prof.text() {
		devInfo := pluginDevice(d)
		pctx := page.Context{Page: pos.index + 1, Pages: pos.count, Device: devInfo, WarmKey: key}
		batch := tmpl.ValuesBatch(display, pctx)
		kept := batch.Values[:0]
		for _, v := range batch.Values {
			if v.Plugin != builtin.Name {
				kept = append(kept, v)
			}
		}
		batch.Values = kept
		for _, k := range widget.ValueBatchKeys(batch, env) {
			cells[k] = true
		}
		return cells
	}
	pctx := page.Context{Page: pos.index + 1, Pages: pos.count, WarmKey: key}
	batch := tmpl.WarmWidgets(display, pctx)
	kept := batch.Widgets[:0]
	for _, w := range batch.Widgets {
		if w.Plugin != builtin.Name {
			kept = append(kept, w)
		}
	}
	batch.Widgets = kept
	for _, k := range widget.BatchKeys(batch, env) {
		cells[k] = true
	}
	return cells
}

// warmPage requests the cached plugin cells or values of one page. Built-in
// widgets are skipped because they are never cached.
func (s *Server) warmPage(ctx context.Context, cfg *Config, pg warmPage) {
	prof, ok := cfg.Profiles[pg.profile]
	if !ok {
		return
	}
	tmpl, err := s.pages.get(cfg.Pages, pg.name, pg.profile)
	if err != nil || tmpl == nil {
		return
	}
	start := time.Now()
	if pg.text {
		display := s.display(cfg, pg.profile, prof)
		devInfo := pluginDevice(pg.dev)
		pctx := page.Context{Page: pg.pos.index + 1, Pages: pg.pos.count, Device: devInfo, WarmKey: pg.key}
		batch := tmpl.ValuesBatch(display, pctx)
		kept := batch.Values[:0]
		for _, v := range batch.Values {
			if v.Plugin != builtin.Name {
				kept = append(kept, v)
			}
		}
		batch.Values = kept
		if len(batch.Values) == 0 {
			return
		}
		_, counts := s.widgets.FetchValuesCounted(ctx, batch)
		slog.Debug("page warmed", "profile", pg.profile, "page", pg.name, "device", pg.dev.ID,
			"kind", "text", "hits", counts.Hits, "misses", counts.Misses, "took", time.Since(start))
		return
	}
	display := s.displayFor(cfg, pg.profile, prof, pg.dev)
	pctx := page.Context{Page: pg.pos.index + 1, Pages: pg.pos.count, WarmKey: pg.key}
	batch := tmpl.WarmWidgets(display, pctx)
	kept := batch.Widgets[:0]
	for _, w := range batch.Widgets {
		if w.Plugin != builtin.Name {
			kept = append(kept, w)
		}
	}
	batch.Widgets = kept
	if len(batch.Widgets) == 0 {
		return
	}
	_, counts := s.widgets.FetchCounted(ctx, batch)
	slog.Debug("page warmed", "profile", pg.profile, "page", pg.name, "device", pg.dev.ID,
		"kind", "image", "hits", counts.Hits, "misses", counts.Misses, "took", time.Since(start))
}
