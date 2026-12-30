// Package widget runs Paperboy's plugins and caches their widgets
// (ADR 0049).
//
// A plugin is a long-running process (pkg/plugin). The host starts it on
// first use, configures it with its section of paperboy.yaml, sends requests
// as JSON lines and keeps the results until the plugin's max_age runs out or
// it reports a change. A background loop renders widgets that are still in
// use again before they expire, so a device never waits for a plugin. A plugin
// that exits or hangs is restarted; meanwhile its last results are served as
// stale, and a failing plugin is not asked again for a minute.
//
// Built-in plugins run in the Paperboy process and are not cached.
package widget

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/server/internal/page"
	"github.com/maehld/paperboy/server/internal/stats"
)

const (
	// DefaultTimeout bounds one request.
	DefaultTimeout = 30 * time.Second
	// DefaultMaxAge applies when a plugin does not send max_age.
	DefaultMaxAge = 5 * time.Minute
	// retryAfter is the pause after a failed request.
	retryAfter = time.Minute
	// idleAfter drops results nobody asked for in this time.
	idleAfter = time.Hour
	// maxEntries bounds the cache; the least recently used results go first.
	maxEntries = 1000
	// refreshAhead renders a result again this long before it expires.
	refreshAhead = 30 * time.Second
	// describeTTL keeps a describe answer for the value declarations of a
	// text page, so a poll every second does not ask the plugin every time.
	describeTTL = 5 * time.Minute
	// tick is the interval of the background loop.
	tick = 5 * time.Second

	maxOutput = 16 << 20
	maxStderr = 4 << 10
)

// Spec describes one plugin from paperboy.yaml.
type Spec struct {
	Name    string
	Command []string
	Version string // downloaded plugin version, e.g. v2.1.0; empty for a hand-built or PATH program
	Timeout time.Duration
	Env     map[string]string
	Dir     string         // plugins directory: lookup root and working directory
	Config  map[string]any // sent with configure; variables already expanded
	// StateDir is the plugin's directory under state/plugins/, created before
	// the start. Paperboy keeps state.json and blobs/ in it and the plugin
	// cannot write there (ADR 0081). Empty means the plugin runs without one.
	StateDir string
}

// Env is what every request carries besides the widgets.
type Env struct {
	Language string
	Timezone string
}

// Host runs plugins and caches their widgets.
type Host struct {
	// Builtin are plugins that run in the Paperboy process.
	Builtin map[string]plugin.Handler
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Demand names the next moment each plugin is needed (ADR 0126). Nil means
	// Paperboy does not know: the background loop then refreshes every due
	// entry as before and sends no schedule.
	Demand func() map[string]time.Time
	// PageDemand names the next moment each warm page is needed, keyed by the
	// page's warm key (issue #711). With it the background loop refreshes only
	// entries of those pages; previews and unselected pages stay untouched.
	PageDemand func() map[string]time.Time
	// PageCells names the cache keys still in demand for each warm page, keyed
	// by the page's warm key. With it the background loop also skips entries
	// whose cell left the page. Nil keeps the page-level rule.
	PageCells func() map[string]map[string]bool

	mu        sync.Mutex
	ctx       context.Context // ends all plugin processes; nil = never
	specs     map[string]Spec // last configuration, for background refreshes
	env       Env
	cache     map[string]*entry
	procs     map[string]*process
	sent      map[string]*time.Time  // plugin -> last schedule; nil = cleared
	running   map[string]*sync.Mutex // one request per plugin at a time
	starting  map[string]*sync.Mutex // one process start per plugin at a time
	failing   map[string]time.Time   // plugin -> no new request before
	changes   map[string]int         // plugin -> number of "changed" events
	mismatch  map[string]bool        // plugin -> version mismatch already logged
	blobNote  map[string]bool        // plugin -> undeclared blobs already logged
	descs     map[string]descEntry   // plugin -> last describe answer, for values
	lastExit  map[string]ExitInfo    // plugin -> how its last process ended (issue #306)
	declGen   map[string]int         // plugin -> generation of its declaration; cached values of an older one are stale
	configGen int                    // incremented by Configure; in-flight requests check it
	builtMu   sync.Mutex
	builtCfg  map[string]bool

	// wires holds the traffic counters and the optional payload capture of
	// each plugin for the runtime view (ADR 0220). It survives a process
	// restart, so the view can explain why a plugin started again.
	wireMu sync.Mutex
	wires  map[string]*wire

	// What the runtime page reports (ADR 0104): the request timings per plugin
	// and how its requests went.
	reg          *stats.Registry
	requests     map[string]int64
	failures     map[string]int64
	lastErr      map[string]string
	starts       map[string]int
	counts       cacheCounts
	pluginCounts map[string]*pluginCacheCounts
}

// descEntry is a cached describe answer. It carries the value declarations a
// text page needs to format a value.
type descEntry struct {
	desc *plugin.Description
	at   time.Time
}

// declaration is a describe answer and the generation of its declaration. A
// value entry is only valid while its generation is current: a program that
// changed declares its values anew (issue #285).
type declaration struct {
	desc *plugin.Description
	gen  int
}

// entry is one cached widget or value and what is needed to render it again.
type entry struct {
	job        job
	img        image.Image
	value      *plugin.Value
	spec       plugin.ValueSpec
	declGen    int // generation of spec; values only
	stale      bool
	created    time.Time // when the plugin drew it; the runtime page ages the cache by it (ADR 0104)
	expires    time.Time
	nextChange time.Time     // plugin hint: the entry is not reused at or after it (ADR 0265)
	complete   *bool         // plugin fit report carried with the result (ADR 0280)
	maxAge     time.Duration // the plugin's max_age of this result, kept across a changed invalidation
	lastUsed   time.Time
	uses       int64 // one per cache hit or stale fallback; the cache log reports it on eviction
	expired    bool  // the expiry event was already counted and logged
}

// job is one widget request with its request header.
type job struct {
	plugin  string
	action  string
	levels  int
	page    plugin.PageInfo
	widget  plugin.WidgetRequest
	spec    plugin.ValueSpec   // action values: the declaration of the value
	declGen int                // action values: the generation of that declaration
	device  *plugin.DeviceInfo // action values: the display the page is for
	warmKey string             // page identity for per-page demand (issue #711)
	probe   bool               // a sizing probe: bypass the cache (ADR 0280)
}

func (j job) key(env Env) string {
	args, _ := json.Marshal(j.widget.Args) // map keys are sorted
	layout, _ := json.Marshal(j.widget.Layout)
	page, _ := json.Marshal(j.page)
	device, _ := json.Marshal(j.device)
	return fmt.Sprintf("%s|%s|%s|%d|%dx%d|%s|%s|%s|%s|%s|%s", j.plugin, j.widget.Widget, j.action, j.levels,
		j.widget.Layout.Cell.Width, j.widget.Layout.Cell.Height, args, layout, page, env.Language, env.Timezone, device)
}

// BatchKeys returns the cache keys of the widget requests in b, as the host
// stores them. The warm pass publishes them as the demanded cells of a page.
func BatchKeys(b page.Batch, env Env) []string {
	keys := make([]string, 0, len(b.Widgets))
	for _, w := range b.Widgets {
		j := job{plugin: w.Plugin, action: plugin.ActionRender, levels: b.Levels, page: b.Page, warmKey: b.WarmKey,
			widget: plugin.WidgetRequest{Widget: w.Widget, Layout: w.Layout, Args: w.Args}}
		keys = append(keys, j.key(env))
	}
	return keys
}

// ValueBatchKeys returns the cache keys of the value requests in b, as the
// host stores them. The warm pass publishes them as the demanded cells of a
// text page.
func ValueBatchKeys(b page.ValueBatch, env Env) []string {
	keys := make([]string, 0, len(b.Values))
	for _, v := range b.Values {
		j := job{plugin: v.Plugin, action: plugin.ActionValues, page: b.Page, device: b.Device, warmKey: b.WarmKey,
			widget: plugin.WidgetRequest{Widget: v.Name, Args: v.Args}}
		keys = append(keys, j.key(env))
	}
	return keys
}

// group is the batching key: the request header without the widgets. A
// values request carries one argument set, because its answer is keyed by
// name, so values of different arguments go out in separate requests
// (ADR 0120).
func (j job) group() string {
	page, _ := json.Marshal(j.page)
	device, _ := json.Marshal(j.device)
	args := ""
	if j.action == plugin.ActionValues {
		a, _ := json.Marshal(j.widget.Args)
		args = "|" + string(a)
	}
	return fmt.Sprintf("%s|%s|%d|%s|%s%s", j.plugin, j.action, j.levels, page, device, args)
}

// recordExit keeps how a plugin process ended, so the runtime page can say why
// it is gone (issue #306). The stderr tail travels with it, because the process
// object is dropped afterwards.
func (h *Host) recordExit(p *process, err error) {
	info := exitInfo(err, h.now())
	info.Stderr = p.stderr.lines(stderrLines)
	h.mu.Lock()
	if h.lastExit == nil {
		h.lastExit = map[string]ExitInfo{}
	}
	h.lastExit[p.spec.Name] = info
	h.mu.Unlock()
}

func (h *Host) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// Start sets the context that bounds all plugin processes and runs the
// background loop until it ends.
func (h *Host) Start(ctx context.Context) {
	h.mu.Lock()
	h.ctx = ctx
	h.mu.Unlock()
	go func() {
		t := time.NewTicker(tick)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				h.stopAll()
				return
			case <-t.C:
				h.maintain(ctx)
			}
		}
	}()
}

// Stop ends all running plugin processes and waits for them. Start does this
// when its context ends; a host that was not started closes with Stop.
func (h *Host) Stop() {
	h.stopAll()
}

// Configure applies a new configuration: plugins that are gone or changed
// stop and start again on the next request. The configuration watcher polls
// the same configuration every two seconds; an unchanged configuration leaves
// the generation and the in-flight requests alone.
func (h *Host) Configure(specs map[string]Spec, env Env) {
	h.mu.Lock()
	if h.specs != nil && h.env == env && sameSpecs(h.specs, specs) {
		h.mu.Unlock()
		return
	}
	h.configGen++
	old := h.specs
	h.specs, h.env = specs, env
	var stop []*process
	for name, p := range h.procs {
		if spec, ok := specs[name]; !ok || !sameSpec(spec, p.spec) {
			stop = append(stop, p)
			delete(h.procs, name)
		}
	}
	// Results of a changed or removed plugin are dropped: they were drawn
	// with the old configuration. An unchanged plugin keeps its describe
	// answer for its TTL; only a changed specification drops it.
	var dropped []cacheLog
	droppedDebug := debugCacheEnabled()
	for name, spec := range old {
		if now, ok := specs[name]; ok && sameSpec(now, spec) {
			continue
		}
		h.nextDeclarations(name)
		for k, e := range h.cache {
			if e.job.plugin == name {
				h.counts.Dropped++
				if droppedDebug {
					debugCache(&dropped, "widget cache dropped", append(entryCacheAttrs(e, h.now()), "reason", "config")...)
				}
				delete(h.cache, k)
			}
		}
		delete(h.sent, name)
	}
	h.mu.Unlock()
	emitCacheLogs(dropped)
	h.dropWires(specs)
	for _, p := range stop {
		slog.Info("plugin stopped", "plugin", p.spec.Name, "reason", "configuration changed")
		go p.stop()
	}
}

// maxParallelPlugins bounds how many plugin processes a page asks at once.
const maxParallelPlugins = 8

// forEachPlugin runs fn for every name in parallel, at most maxParallelPlugins
// at a time. Each plugin writes its own results, so a page waits for its
// slowest plugin instead of the sum of all.
func forEachPlugin(names []string, fn func(name string)) {
	sem := make(chan struct{}, maxParallelPlugins)
	var wg sync.WaitGroup
	for _, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			fn(name)
		}()
	}
	wg.Wait()
}

// Fetch returns one result per widget of the batch. Cached results are used
// while they are valid; the rest of one plugin goes out in one request.
func (h *Host) Fetch(ctx context.Context, b page.Batch) []page.Result {
	out, _ := h.FetchCounted(ctx, b)
	return out
}

// Probe renders widgets without reading or writing the cache, for editor
// sizing probes (ADR 0280). It uses the same plugins, timeouts and layout.
func (h *Host) Probe(ctx context.Context, b page.Batch) []page.Result {
	out, _ := h.fetchCounted(ctx, b, true)
	return out
}

// FetchCounted is Fetch and also reports the cache hits and misses of this
// batch, for the page render log (issue #717).
func (h *Host) FetchCounted(ctx context.Context, b page.Batch) ([]page.Result, page.CacheCounts) {
	return h.fetchCounted(ctx, b, false)
}

func (h *Host) fetchCounted(ctx context.Context, b page.Batch, probe bool) ([]page.Result, page.CacheCounts) {
	var counts page.CacheCounts
	h.mu.Lock()
	specs, env, configGen := h.specs, h.env, h.configGen
	h.mu.Unlock()
	action, levels := plugin.ActionRender, b.Levels
	out := make([]page.Result, len(b.Widgets))
	byPlugin := map[string][]int{}
	for i, w := range b.Widgets {
		byPlugin[w.Plugin] = append(byPlugin[w.Plugin], i)
	}
	names := make([]string, 0, len(byPlugin))
	for name := range byPlugin {
		names = append(names, name)
	}
	sort.Strings(names)
	forEachPlugin(names, func(name string) {
		idx := byPlugin[name]
		jobs := make([]job, 0, len(idx))
		for _, i := range idx {
			w := b.Widgets[i]
			jobs = append(jobs, job{plugin: w.Plugin, action: action, levels: levels, page: b.Page,
				widget: plugin.WidgetRequest{Widget: w.Widget, Layout: w.Layout, Args: w.Args}, warmKey: b.WarmKey, probe: probe})
		}
		if handler, ok := h.Builtin[name]; ok {
			// Only the built-in plugin gets Paperboy's device status: its
			// widgets are not cached, while a plugin process would keep stale
			// rows until its max_age runs out (ADR 0115).
			h.builtin(name, handler, jobs, idx, env, b.ServerStatus, out)
			return
		}
		spec, ok := specs[name]
		if !ok {
			for _, i := range idx {
				out[i] = page.Result{Err: fmt.Errorf("plugin %q is not configured", name)}
			}
			return
		}
		h.fetchPlugin(ctx, spec, env, configGen, jobs, idx, out, &counts)
	})
	return out, counts
}

// FetchValues returns one result per value of the batch (ADR 0111). Values of
// one plugin go out in one request, and the cache, max_age and changed events
// work like for widgets. The declaration of each value travels with it, so the
// page can format it; a value the plugin does not declare is an error for that
// cell.
func (h *Host) FetchValues(ctx context.Context, b page.ValueBatch) []page.Result {
	out, _ := h.FetchValuesCounted(ctx, b)
	return out
}

// FetchValuesCounted is FetchValues and also reports the cache hits and misses
// of this batch, for the page render log (issue #717).
func (h *Host) FetchValuesCounted(ctx context.Context, b page.ValueBatch) ([]page.Result, page.CacheCounts) {
	var counts page.CacheCounts
	h.mu.Lock()
	specs, env, configGen := h.specs, h.env, h.configGen
	h.mu.Unlock()
	out := make([]page.Result, len(b.Values))
	byPlugin := map[string][]int{}
	for i, v := range b.Values {
		byPlugin[v.Plugin] = append(byPlugin[v.Plugin], i)
	}
	names := make([]string, 0, len(byPlugin))
	for name := range byPlugin {
		names = append(names, name)
	}
	sort.Strings(names)
	forEachPlugin(names, func(name string) {
		idx := byPlugin[name]
		decl, err := h.description(ctx, name, configGen)
		if err != nil {
			for _, i := range idx {
				out[i] = page.Result{Err: err}
			}
			return
		}
		known := make(map[string]plugin.ValueSpec, len(decl.desc.Values))
		for _, v := range decl.desc.Values {
			known[v.Name] = v
		}
		var jobs []job
		var jobIdx []int
		for _, i := range idx {
			v := b.Values[i]
			spec, ok := known[v.Name]
			if !ok {
				out[i] = page.Result{Err: fmt.Errorf("plugin %q does not declare value %q", name, v.Name)}
				continue
			}
			jobs = append(jobs, job{plugin: name, action: plugin.ActionValues, page: b.Page, spec: spec, declGen: decl.gen,
				device: b.Device, warmKey: b.WarmKey, widget: plugin.WidgetRequest{Widget: v.Name, Args: v.Args}})
			jobIdx = append(jobIdx, i)
		}
		if len(jobs) == 0 {
			return
		}
		if handler, ok := h.Builtin[name]; ok {
			h.builtin(name, handler, jobs, jobIdx, env, b.ServerStatus, out)
			return
		}
		spec, ok := specs[name]
		if !ok {
			for _, i := range jobIdx {
				out[i] = page.Result{Err: fmt.Errorf("plugin %q is not configured", name)}
			}
			return
		}
		h.fetchPlugin(ctx, spec, env, configGen, jobs, jobIdx, out, &counts)
	})
	return out, counts
}

// description returns a cached describe answer, so a text page that polls
// every second does not ask the plugin for its value declarations every time.
func (h *Host) description(ctx context.Context, name string, configGen int) (declaration, error) {
	h.mu.Lock()
	if h.configGen != configGen {
		h.mu.Unlock()
		return declaration{}, errConfigChanged
	}
	if e, ok := h.descs[name]; ok && h.now().Sub(e.at) < describeTTL {
		d := declaration{desc: e.desc, gen: h.declGen[name]}
		h.mu.Unlock()
		return d, nil
	}
	h.mu.Unlock()
	d, err := h.describeAt(ctx, name, configGen)
	if err != nil {
		return declaration{}, err
	}
	h.mu.Lock()
	if h.configGen != configGen {
		h.mu.Unlock()
		return declaration{}, errConfigChanged
	}
	if h.descs == nil {
		h.descs = map[string]descEntry{}
	}
	gen := h.declGen[name]
	// A different declaration means the cached values were formatted by an
	// older program or an older answer: drop them (issue #285).
	if old, ok := h.descs[name]; ok && !reflect.DeepEqual(old.desc.Values, d.Values) {
		gen = h.nextDeclarations(name)
	}
	h.descs[name] = descEntry{desc: d, at: h.now()}
	h.mu.Unlock()
	return declaration{desc: d, gen: gen}, nil
}

// nextDeclarations drops a plugin's describe answer and marks the values it
// cached as stale, because the program or its declaration changed. Callers
// hold h.mu. It returns the new generation.
func (h *Host) nextDeclarations(name string) int {
	delete(h.descs, name)
	if h.declGen == nil {
		h.declGen = map[string]int{}
	}
	h.declGen[name]++
	return h.declGen[name]
}

// fetchPlugin answers the jobs of one plugin; jobs[n] belongs to the batch
// index idx[n], which is where its result goes.
func (h *Host) fetchPlugin(ctx context.Context, spec Spec, env Env, configGen int, jobs []job, idx []int, out []page.Result, counts *page.CacheCounts) {
	now := h.now()
	logDebug := debugCacheEnabled()
	var missing []job
	var missingIdx []int
	var events []cacheLog
	staleConfig := false
	// A panic must not leave the lock behind: a recovered render still ends
	// in this process.
	func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.configGen != configGen {
			staleConfig = true
			return
		}
		for n, i := range idx {
			j := jobs[n]
			if j.probe {
				missing = append(missing, j)
				missingIdx = append(missingIdx, i)
				continue
			}
			key := j.key(env)
			if e, ok := h.cache[key]; ok {
				e.lastUsed = now
				if e.job.action == plugin.ActionValues && e.declGen != h.declGen[e.job.plugin] {
					// The declaration changed after this value was made: its
					// unit and precision are outdated (issue #285).
					h.counts.Dropped++
					h.counts.Misses++
					h.counts.MissDeclaration++
					h.countPluginMissLocked(j.plugin, "declaration")
					countCacheMiss(counts, "declaration")
					if logDebug {
						debugCache(&events, "widget cache dropped", append(entryCacheAttrs(e, now), "reason", "declaration")...)
						debugCache(&events, "widget cache miss", append(cacheJobAttrs(j), "reason", "declaration")...)
					}
					delete(h.cache, key)
				} else if now.Before(e.expires) && (e.nextChange.IsZero() || now.Before(e.nextChange)) {
					if j.warmKey != "" {
						e.job.warmKey = j.warmKey
					}
					e.uses++
					h.counts.Hits++
					h.countPluginHitLocked(j.plugin)
					countCacheHit(counts)
					out[i] = e.result(false)
					if logDebug {
						debugCache(&events, "widget cache hit", append(entryCacheAttrs(e, now), "expires_in", e.expires.Sub(now))...)
					}
					continue
				} else {
					reason := "changed"
					if !e.expires.IsZero() {
						reason = "expired"
						if !e.expired {
							e.expired = true
							h.counts.Expiries++
							if logDebug {
								debugCache(&events, "widget cache expired", entryCacheAttrs(e, now)...)
							}
						}
						h.counts.MissExpired++
					} else {
						h.counts.MissChanged++
					}
					h.counts.Misses++
					h.countPluginMissLocked(j.plugin, reason)
					countCacheMiss(counts, reason)
					if logDebug {
						debugCache(&events, "widget cache miss", append(cacheJobAttrs(j), "reason", reason, "uses", e.uses, "age", now.Sub(e.created))...)
					}
				}
			} else {
				h.counts.Misses++
				h.counts.MissMissing++
				h.countPluginMissLocked(j.plugin, "missing")
				countCacheMiss(counts, "missing")
				if logDebug {
					debugCache(&events, "widget cache miss", append(cacheJobAttrs(j), "reason", "missing")...)
				}
			}
			missing = append(missing, j)
			missingIdx = append(missingIdx, i)
		}
	}()
	emitCacheLogs(events)
	if staleConfig {
		for _, i := range idx {
			out[i] = page.Result{Err: errConfigChanged}
		}
		return
	}
	if len(missing) == 0 {
		return
	}
	results, _ := h.run(ctx, spec, env, configGen, missing, "request")
	var stale []cacheLog
	for n, i := range missingIdx {
		if results[n].Err == nil || missing[n].probe {
			out[i] = results[n]
			continue
		}
		reason := results[n].Err
		h.mu.Lock()
		if h.configGen != configGen {
			h.mu.Unlock()
			out[i] = page.Result{Err: errConfigChanged}
			continue
		}
		e, ok := h.cache[missing[n].key(env)]
		var uses int64
		if ok {
			e.uses++
			uses = e.uses
		}
		h.mu.Unlock()
		if ok {
			out[i] = e.result(true)
			if debugCacheEnabled() {
				debugCache(&stale, "widget cache stale", append(cacheJobAttrs(missing[n]), "error", reason.Error(), "uses", uses)...)
			}
		} else {
			out[i] = page.Result{Err: reason}
		}
	}
	emitCacheLogs(stale)
}

func (e *entry) result(stale bool) page.Result {
	return page.Result{Image: e.img, Value: e.value, Spec: e.spec, Stale: stale || e.stale,
		NextChange: e.nextChange, Complete: e.complete}
}

// run sends the jobs of one plugin and request header group, stores the
// results and returns them in order. A failed group marks its own widgets;
// other groups keep their results. err names the first group error.
func (h *Host) run(ctx context.Context, spec Spec, env Env, configGen int, jobs []job, origin string) ([]page.Result, error) {
	defer h.slot(spec.Name)()

	out := make([]page.Result, len(jobs))
	h.mu.Lock()
	current := h.configGen == configGen
	blocked := h.now().Before(h.failing[spec.Name])
	gen := h.changes[spec.Name]
	h.mu.Unlock()
	if !current {
		for i := range out {
			out[i] = page.Result{Err: errConfigChanged}
		}
		return out, errConfigChanged
	}
	if blocked {
		err := errors.New("failed recently, retrying later")
		for i := range out {
			out[i] = page.Result{Err: err}
		}
		return out, err
	}
	groups := map[string][]int{}
	var order []string
	for i, j := range jobs {
		g := j.group()
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], i)
	}
	var firstErr error
	answered := false
	for gi, g := range order {
		idx := groups[g]
		first := jobs[idx[0]]
		req := plugin.Request{Version: plugin.Version, Action: first.action, Language: env.Language,
			Timezone: env.Timezone, Now: h.now(), Levels: first.levels, Page: first.page, Device: first.device}
		if first.action == plugin.ActionValues {
			req.ValueArgs = plugin.Values(first.widget.Args)
			for _, i := range idx {
				req.Values = append(req.Values, jobs[i].widget.Widget)
			}
		} else {
			for _, i := range idx {
				req.Widgets = append(req.Widgets, jobs[i].widget)
			}
		}
		start := time.Now()
		msg, err := h.call(ctx, spec, req, configGen)
		if err == nil && first.action != plugin.ActionValues && len(msg.Widgets) != len(idx) {
			err = classify(fmt.Errorf("%d results for %d widgets", len(msg.Widgets), len(idx)), errPlugin)
		}
		if err != nil {
			if !h.isCurrentConfig(configGen) {
				err = errConfigChanged
			}
			if isPluginFailure(err) || ctx.Err() != nil || errors.Is(err, errConfigChanged) {
				if isPluginFailure(err) && h.isCurrentConfig(configGen) {
					h.fail(spec.Name, err)
				}
				for _, rest := range order[gi:] {
					for _, i := range groups[rest] {
						out[i] = page.Result{Err: err}
					}
				}
				if firstErr == nil {
					firstErr = err
				}
				break
			}
			if errors.Is(err, errPlugin) {
				answered = true
			}
			for _, i := range idx {
				out[i] = page.Result{Err: err}
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		answered = true
		maxAge := DefaultMaxAge
		if msg.MaxAge > 0 {
			maxAge = time.Duration(msg.MaxAge) * time.Second
		}
		now := h.now()
		expires := now.Add(maxAge)
		var failed error
		for n, i := range idx {
			j := jobs[i]
			var r page.Result
			var err error
			if first.action == plugin.ActionValues {
				r, err = decodeValue(j, msg.Values)
			} else {
				r, err = decode(j, msg.Widgets[n])
			}
			if err != nil {
				err = fmt.Errorf("%s/%s: %w", spec.Name, j.widget.Widget, err)
				failed = cmp(failed, err)
				out[i] = page.Result{Err: err}
				continue
			}
			out[i] = r
			if j.probe {
				continue
			}
			e := &entry{job: j, img: r.Image, value: r.Value, spec: j.spec, nextChange: r.NextChange,
				complete: r.Complete, created: now, expires: expires, maxAge: maxAge, lastUsed: now}
			if stored, uses := h.store(j, env, e, configGen, gen, origin); stored && debugCacheEnabled() {
				slog.Debug("widget created", append(cacheJobAttrs(j),
					"reason", origin, "max_age", maxAge, "took", time.Since(start), "uses", uses)...)
			}
		}
		if failed != nil {
			slog.Warn("plugin widget failed", "plugin", spec.Name, "error", failed)
		}
		slog.Debug("plugin answered", "plugin", spec.Name, "widgets", len(idx), "took", time.Since(start))
	}
	if answered && h.isCurrentConfig(configGen) {
		h.recover(spec.Name)
	}
	return out, firstErr
}

func cmp(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

func decode(j job, r plugin.Result) (page.Result, error) {
	if r.Error != "" {
		return page.Result{}, errors.New(r.Error)
	}
	if len(r.PNG) == 0 {
		return page.Result{}, errors.New("no image")
	}
	// The header names the canvas, so its size is checked before the pixels
	// are allocated: a small answer cannot ask for a huge image.
	cfg, err := png.DecodeConfig(bytes.NewReader(r.PNG))
	if err != nil {
		return page.Result{}, err
	}
	if cfg.Width != j.widget.Layout.Cell.Width || cfg.Height != j.widget.Layout.Cell.Height {
		return page.Result{}, fmt.Errorf("image is %dx%d, requested %dx%d", cfg.Width, cfg.Height, j.widget.Layout.Cell.Width, j.widget.Layout.Cell.Height)
	}
	img, err := png.Decode(bytes.NewReader(r.PNG))
	if err != nil {
		return page.Result{}, err
	}
	if b := img.Bounds(); b.Dx() != j.widget.Layout.Cell.Width || b.Dy() != j.widget.Layout.Cell.Height {
		return page.Result{}, fmt.Errorf("image is %dx%d, requested %dx%d", b.Dx(), b.Dy(), j.widget.Layout.Cell.Width, j.widget.Layout.Cell.Height)
	}
	out := page.Result{Image: img}
	if t, ok := r.NextChangeTime(); ok {
		out.NextChange = t
	}
	if r.Complete != nil {
		v := *r.Complete
		out.Complete = &v
	}
	return out, nil
}

// valueResult attaches the change hint of a value answer to its result.
func valueResult(v plugin.Value, spec plugin.ValueSpec) page.Result {
	r := page.Result{Value: &v, Spec: spec}
	if t, ok := v.NextChangeTime(); ok {
		r.NextChange = t
	}
	return r
}

// decodeValue reads one answer of a values request. A missing name is an
// error for that cell, so a plugin can rarely fail one value without the page.
// An enum answer may be empty, which means the plugin has no key now; a key
// outside the declaration is an error (ADR 0127).
func decodeValue(j job, values map[string]plugin.Value) (page.Result, error) {
	v, ok := values[j.widget.Widget]
	if !ok {
		return page.Result{}, errors.New("no value")
	}
	if v.Type() == "" {
		if j.spec.Type == plugin.ValueEnum {
			return valueResult(v, j.spec), nil
		}
		return page.Result{}, errors.New("value carries no number, text, duration, timestamp or direction")
	}
	if j.spec.Type == plugin.ValueEnum {
		if v.Type() != plugin.ValueEnum {
			return page.Result{}, fmt.Errorf("value is %s, declared enum", v.Type())
		}
		for _, key := range j.spec.Enum {
			if key == *v.Enum {
				return valueResult(v, j.spec), nil
			}
		}
		return page.Result{}, fmt.Errorf("key %q is not one of %s", *v.Enum, strings.Join(j.spec.Enum, ", "))
	}
	return valueResult(v, j.spec), nil
}

// builtin answers widgets of an in-process plugin directly.
func (h *Host) builtin(name string, handler plugin.Handler, jobs []job, idx []int, env Env, status *plugin.ServerStatus, out []page.Result) {
	h.builtMu.Lock()
	defer h.builtMu.Unlock()
	if h.builtCfg == nil {
		h.builtCfg = map[string]bool{}
	}
	if !h.builtCfg[name] {
		plugin.Handle(handler, &plugin.Request{Version: plugin.Version, Action: plugin.ActionConfigure})
		h.builtCfg[name] = true
	}
	groups := map[string][]int{}
	var order []string
	for n := range jobs {
		g := jobs[n].group()
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], n)
	}
	for _, g := range order {
		pos := groups[g]
		first := jobs[pos[0]]
		req := plugin.Request{Version: plugin.Version, Action: first.action, Language: env.Language,
			Timezone: env.Timezone, Now: h.now(), Levels: first.levels, Page: first.page,
			Device: first.device, ServerStatus: status}
		if first.action == plugin.ActionValues {
			req.ValueArgs = plugin.Values(first.widget.Args)
			for _, p := range pos {
				req.Values = append(req.Values, jobs[p].widget.Widget)
			}
		} else {
			for _, p := range pos {
				req.Widgets = append(req.Widgets, jobs[p].widget)
			}
		}
		msg := plugin.Handle(handler, &req)
		for n, p := range pos {
			i := idx[p]
			if msg.Error != "" {
				out[i] = page.Result{Err: errors.New(msg.Error)}
				continue
			}
			var r page.Result
			var err error
			if first.action == plugin.ActionValues {
				r, err = decodeValue(jobs[p], msg.Values)
			} else {
				r, err = decode(jobs[p], msg.Widgets[n])
			}
			if err != nil {
				r = page.Result{Err: fmt.Errorf("%s/%s: %w", name, jobs[p].widget.Widget, err)}
			}
			out[i] = r
		}
	}
}

// Describe asks a plugin which widgets it offers.
func (h *Host) Describe(ctx context.Context, name string) (*plugin.Description, error) {
	h.mu.Lock()
	configGen := h.configGen
	h.mu.Unlock()
	return h.describeAt(ctx, name, configGen)
}

func (h *Host) describeAt(ctx context.Context, name string, configGen int) (*plugin.Description, error) {
	if handler, ok := h.Builtin[name]; ok {
		d := handler.Describe()
		return &d, nil
	}
	h.mu.Lock()
	if h.configGen != configGen {
		h.mu.Unlock()
		return nil, errConfigChanged
	}
	spec, ok := h.specs[name]
	blocked := ok && h.now().Before(h.failing[name])
	h.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("plugin %q is not configured", name)
	}
	if blocked {
		return nil, errors.New("failed recently, retrying later")
	}
	defer h.slot(name)()
	msg, err := h.call(ctx, spec, plugin.Request{Version: plugin.Version, Action: plugin.ActionDescribe, Now: h.now()}, configGen)
	if err != nil {
		if !h.isCurrentConfig(configGen) {
			return nil, errConfigChanged
		}
		if isPluginFailure(err) {
			h.fail(name, err)
		}
		return nil, err
	}
	if msg.Description == nil {
		return nil, errors.New("answer without description")
	}
	if !h.isCurrentConfig(configGen) {
		return nil, errConfigChanged
	}
	// A downloaded program carries its version in the file name only; the
	// describe answer is the only check of the two (ADR 0060, 0075).
	if reported := msg.Description.Version; reported != "" && spec.Version != "" && "v"+reported != spec.Version {
		h.versionMismatch(name, spec.Version, reported)
	}
	h.checkBlobs(spec, msg.Description.Blobs)
	h.recover(name)
	return msg.Description, nil
}

// checkBlobs names files in the plugin's blobs directory once that its describe
// answer does not declare, so a renamed blob does not linger unnoticed. Nothing
// is deleted (ADR 0081).
func (h *Host) checkBlobs(spec Spec, declared []string) {
	if spec.StateDir == "" {
		return
	}
	h.mu.Lock()
	if h.blobNote == nil {
		h.blobNote = map[string]bool{}
	}
	if h.blobNote[spec.Name] {
		h.mu.Unlock()
		return
	}
	h.blobNote[spec.Name] = true
	h.mu.Unlock()
	known := make(map[string]bool, len(declared))
	for _, name := range declared {
		known[name] = true
	}
	entries, err := os.ReadDir(filepath.Join(spec.StateDir, blobsDirName))
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() && !known[e.Name()] {
			slog.Warn("plugin blob is not declared by describe; remove it by hand when it is stale",
				"plugin", spec.Name, "name", e.Name())
		}
	}
}

// versionMismatch logs once per plugin that the version a program reports
// differs from the one in its file name.
func (h *Host) versionMismatch(name, file, reported string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.mismatch == nil {
		h.mismatch = map[string]bool{}
	}
	if h.mismatch[name] {
		return
	}
	h.mismatch[name] = true
	slog.Warn("plugin version differs from its file name", "plugin", name,
		"file_name", file, "reported", reported)
}

// Protocol reports the protocol version the named plugin last reported. A
// built-in plugin speaks the version of this package. Zero means the plugin
// has not answered yet, so a caller asks Describe first.
func (h *Host) Protocol(name string) int {
	if _, ok := h.Builtin[name]; ok {
		return plugin.Version
	}
	h.mu.Lock()
	p := h.procs[name]
	h.mu.Unlock()
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.proto
}

// spec returns the configuration of a running plugin.
func (h *Host) spec(name string) (Spec, error) {
	h.mu.Lock()
	spec, ok := h.specs[name]
	h.mu.Unlock()
	if !ok {
		return Spec{}, fmt.Errorf("plugin %q is not configured", name)
	}
	return spec, nil
}

// maintain drops idle results and renders results again that are still in
// use and expire soon or were marked changed.
func (h *Host) maintain(ctx context.Context) {
	now := h.now()
	var demand map[string]time.Time
	if h.Demand != nil {
		demand = h.Demand()
	}
	var pageDemand map[string]time.Time
	if h.PageDemand != nil {
		pageDemand = h.PageDemand()
	}
	var pageCells map[string]map[string]bool
	if h.PageCells != nil {
		pageCells = h.PageCells()
	}
	h.mu.Lock()
	env, specs, configGen := h.env, h.specs, h.configGen
	var due []job
	var events []cacheLog
	maintDebug := debugCacheEnabled()
	for k, e := range h.cache {
		if now.Sub(e.lastUsed) > idleAfter {
			h.counts.IdleEvicted++
			if maintDebug {
				debugCache(&events, "widget cache evicted", append(entryCacheAttrs(e, now), "reason", "idle")...)
			}
			delete(h.cache, k)
			continue
		}
		if e.job.action == plugin.ActionValues && e.declGen != h.declGen[e.job.plugin] {
			h.counts.Dropped++
			if maintDebug {
				debugCache(&events, "widget cache dropped", append(entryCacheAttrs(e, now), "reason", "declaration")...)
			}
			delete(h.cache, k) // formatted with an outdated declaration (issue #285)
			continue
		}
		if !e.expires.IsZero() && !e.expired && !now.Before(e.expires) {
			e.expired = true
			h.counts.Expiries++
			if maintDebug {
				debugCache(&events, "widget cache expired", entryCacheAttrs(e, now)...)
			}
		}
		if now.Before(h.failing[e.job.plugin]) {
			continue
		}
		if pageDemand != nil {
			if e.job.warmKey == "" {
				continue
			}
			at, ok := pageDemand[e.job.warmKey]
			if !ok || at.After(now.Add(refreshAhead)) {
				continue
			}
			if pageCells != nil {
				cells, ok := pageCells[e.job.warmKey]
				if !ok || !cells[k] {
					continue
				}
			}
			contact := at
			if contact.Before(now) {
				contact = now
			}
			if h.refreshDueAt(e, contact, now) {
				due = append(due, e.job)
			}
			continue
		}
		if h.refreshDue(e, demand, now) {
			due = append(due, e.job)
		}
	}
	events = append(events, h.evict()...)
	h.mu.Unlock()
	emitCacheLogs(events)
	byPlugin := map[string][]job{}
	for _, j := range due {
		byPlugin[j.plugin] = append(byPlugin[j.plugin], j)
	}
	for name, jobs := range byPlugin {
		spec, ok := specs[name]
		if !ok {
			continue
		}
		if _, err := h.run(ctx, spec, env, configGen, jobs, "background"); err != nil {
			slog.Debug("background refresh failed", "plugin", name, "error", err)
		}
	}
	h.pushSchedules(demand)
}

// refreshDueAt reports whether an entry should be refreshed now for a contact
// at contact. It refreshes at most once for that contact and waits until the
// refreshed result stays fresh there (issue #719).
func (h *Host) refreshDueAt(e *entry, contact, now time.Time) bool {
	if e.expires.After(contact) {
		return false
	}
	if e.maxAge > 0 && !now.Add(e.maxAge).After(contact) {
		return false
	}
	return true
}

// refreshDue applies refreshDueAt to plugin demand. Without demand
// information (nil) it keeps the old expires-within-refreshAhead rule.
func (h *Host) refreshDue(e *entry, demand map[string]time.Time, now time.Time) bool {
	if demand == nil {
		return e.expires.Sub(now) < refreshAhead
	}
	at, ok := demand[e.job.plugin]
	if !ok || at.After(now.Add(refreshAhead)) {
		return false
	}
	contact := at
	if contact.Before(now) {
		contact = now
	}
	return h.refreshDueAt(e, contact, now)
}

// pushSchedules tells every running protocol 9 plugin when its data is next
// needed, and clears the demand when nobody needs it. It sends only when the
// moment changes by more than a minute, so the 5-second loop stays quiet.
func (h *Host) pushSchedules(demand map[string]time.Time) {
	if demand == nil {
		return
	}
	h.mu.Lock()
	procs := make(map[string]*process, len(h.procs))
	for name, p := range h.procs {
		procs[name] = p
	}
	sent := make(map[string]*time.Time, len(h.sent))
	for name, at := range h.sent {
		sent[name] = at
	}
	h.mu.Unlock()

	for name, p := range procs {
		if p.protocol() < 9 {
			continue
		}
		at, has := demand[name]
		old, was := sent[name]
		if was {
			if !has && old == nil {
				continue
			}
			if has && old != nil && old.Sub(at).Abs() < time.Minute {
				continue
			}
		}
		ev := plugin.Event{Event: plugin.EventSchedule}
		if has {
			next := at
			ev.NextRefresh = &next
		}
		if err := p.sendEvent(ev); err != nil {
			slog.Debug("schedule event failed", "plugin", name, "error", err)
			h.drop(p)
			continue
		}
		h.mu.Lock()
		if h.procs[name] == p {
			if h.sent == nil {
				h.sent = map[string]*time.Time{}
			}
			if has {
				next := at
				h.sent[name] = &next
			} else {
				h.sent[name] = nil
			}
		}
		h.mu.Unlock()
	}
}

// evict keeps the cache below maxEntries; callers hold h.mu.
func (h *Host) evict() []cacheLog {
	if len(h.cache) <= maxEntries {
		return nil
	}
	now := h.now()
	logDebug := debugCacheEnabled()
	type aged struct {
		key  string
		used time.Time
	}
	list := make([]aged, 0, len(h.cache))
	for k, e := range h.cache {
		list = append(list, aged{k, e.lastUsed})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].used.Before(list[j].used) })
	var events []cacheLog
	for _, a := range list[:len(list)-maxEntries] {
		if e := h.cache[a.key]; e != nil {
			h.counts.CapacityEvicted++
			if logDebug {
				debugCache(&events, "widget cache evicted", append(entryCacheAttrs(e, now), "reason", "capacity")...)
			}
		}
		delete(h.cache, a.key)
	}
	return events
}

// store puts one result into the cache. gen is the changed generation before
// the request: a changed event that arrived while the plugin drew makes the
// entry expired at once, even when the event reached the cache before the
// result (issue found with TestHostChangedEventRefreshesInBackground). It
// reports whether the result was stored.
func (h *Host) store(j job, env Env, e *entry, configGen, gen int, origin string) (bool, int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.configGen != configGen {
		return false, 0 // the configuration changed while the plugin answered
	}
	if j.action == plugin.ActionValues {
		if j.declGen != h.declGen[j.plugin] {
			return false, 0 // the declaration changed while the plugin answered
		}
		e.declGen = j.declGen
	}
	if h.changes[j.plugin] != gen {
		e.expires = time.Time{}
	}
	if h.cache == nil {
		h.cache = map[string]*entry{}
	}
	if old, ok := h.cache[j.key(env)]; ok {
		// A background refresh is not a use: keep the previous timestamp so
		// idle entries still expire (issue #852).
		if origin == "background" || old.lastUsed.After(e.lastUsed) {
			e.lastUsed = old.lastUsed
		}
		e.uses = old.uses
	}
	h.cache[j.key(env)] = e
	h.counts.Created++
	if origin == "background" {
		h.counts.CreatedBackground++
	} else {
		h.counts.CreatedRequest++
	}
	return true, e.uses
}

// expire marks a plugin's results as changed after a "changed" event; the
// background loop renders them again.
func (h *Host) expire(name string, widgets []string) {
	h.mu.Lock()
	if h.changes == nil {
		h.changes = map[string]int{}
	}
	h.changes[name]++
	affected := 0
	for _, e := range h.cache {
		if e.job.plugin != name {
			continue
		}
		if len(widgets) > 0 && !slices.Contains(widgets, e.job.widget.Widget) {
			continue
		}
		e.expires = time.Time{}
		e.expired = false
		affected++
	}
	h.mu.Unlock()
	if debugCacheEnabled() {
		slog.Debug("widget cache changed", "plugin", name, "widgets", widgets, "entries", affected)
	}
}

func (h *Host) pluginLock(name string) *sync.Mutex {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.running == nil {
		h.running = map[string]*sync.Mutex{}
	}
	l, ok := h.running[name]
	if !ok {
		l = &sync.Mutex{}
		h.running[name] = l
	}
	return l
}

func (h *Host) startLock(name string) *sync.Mutex {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.starting == nil {
		h.starting = map[string]*sync.Mutex{}
	}
	l, ok := h.starting[name]
	if !ok {
		l = &sync.Mutex{}
		h.starting[name] = l
	}
	return l
}

func (h *Host) fail(name string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failing == nil {
		h.failing = map[string]time.Time{}
	}
	if _, was := h.failing[name]; !was {
		slog.Warn("plugin failed", "plugin", name, "error", err)
	}
	h.failing[name] = h.now().Add(retryAfter)
}

func (h *Host) isCurrentConfig(configGen int) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.configGen == configGen
}

func (h *Host) recover(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, was := h.failing[name]; was {
		slog.Info("plugin recovered", "plugin", name)
		delete(h.failing, name)
	}
}
