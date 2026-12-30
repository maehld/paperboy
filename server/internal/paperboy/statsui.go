package paperboy

import (
	_ "embed"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/maehld/paperboy/server/internal/stats"
	"github.com/maehld/paperboy/server/internal/widget"
)

// Stats has three pages since issue #1002: Server, Cache and Plugins. Each
// builds only the numbers it shows, so the cache page never reads /proc of
// the plugin processes. They answer what Paperboy costs and where a sync
// spends its time (ADR 0104). They read live numbers only: no history is
// written, so they show what happened since the process started.

//go:embed ui/stats-common.html
var statsCommonTemplate string

//go:embed ui/stats.html
var statsServerTemplate string

//go:embed ui/stats-cache.html
var statsCacheTemplate string

//go:embed ui/stats-plugins.html
var statsPluginsTemplate string

var (
	statsServerTmpl  = pageTemplate("stats-server", statsCommonTemplate+statsServerTemplate, nil)
	statsCacheTmpl   = pageTemplate("stats-cache", statsCommonTemplate+statsCacheTemplate, nil)
	statsPluginsTmpl = pageTemplate("stats-plugins", statsCommonTemplate+statsPluginsTemplate, nil)
)

// statsFact is one row of the description lists: what is measured and its
// display-ready value.
type statsFact struct {
	Label string
	Value string
}

// statsPlugin is one row of the plugin table.
type statsPlugin struct {
	Name      string
	Builtin   bool   // runs in the Paperboy process, so it has no plugin page
	State     string // running, stopped, failing or built-in
	Program   string // version and program file
	PID       string
	Memory    string
	CPU       string
	Requests  string
	Answer    string // average and p95 answer time of the plugin
	Wait      string // average and p95 wait for another request of the same plugin
	Cache     string // entries and bytes
	LastError string
}

// statsAge is one row of the cache age table.
type statsAge struct {
	Range   string
	Entries string
	Images  string
	Bytes   string
}

// statsTiming is one row of the timing table.
type statsTiming struct {
	Operation string
	Count     string
	Last      string
	Avg       string
	P50       string
	P95       string
	Max       string
}

// statsSync is one row of the device table: the syncs and text polls of one
// device with their durations.
type statsSync struct {
	Device  string
	Syncs   string
	Last    string
	Avg     string
	P95     string
	Max     string
	Polls   string
	PollAvg string
}

// statsPluginObs is what one plugin opened and where it talks to (stage 0 of
// issue #306). The lists are cut to keep the page readable; More names what is
// left out.
type statsPluginObs struct {
	Name      string
	State     string // running, stopped or built-in
	Disk      string // disk bytes read and written
	LastExit  string // code or signal with the time
	Files     []string
	FilesMore int
	Conns     []string
	ConnsMore int
	Stderr    []string // at most widget.StderrLines lines
	Note      string   // why there is nothing to show
}

// How many entries of one list the page shows before it counts the rest.
const (
	obsFiles = 8
	obsConns = 6
)

// statsServerView is the Server page: Paperboy itself, the log level switch,
// the named timings and the syncs per device.
type statsServerView struct {
	Version    string
	GoVersion  string
	Nav        []navItem // the rail, with the active section (ADR 0152)
	Breadcrumb []crumb   // the path to this page
	FileHint   string
	Platform   string
	Paperboy   []statsFact
	Timings    []statsTiming
	Syncs      []statsSync
	LogConsole string
	LogFile    string
}

// statsCacheView is the Cache page: the widget cache with its age buckets and
// the in-memory page caches of Paperboy.
type statsCacheView struct {
	Version    string
	GoVersion  string
	Nav        []navItem
	Breadcrumb []crumb
	FileHint   string
	Cache      []statsFact
	Ages       []statsAge
	PageCache  []statsFact
}

// statsPluginsView is the Plugins page: the plugin table and what the plugin
// processes open.
type statsPluginsView struct {
	Version    string
	GoVersion  string
	Nav        []navItem
	Breadcrumb []crumb
	FileHint   string
	Plugins    []statsPlugin
	Observed   []statsPluginObs
}

// timingOrder lists the operations in the order a sync runs them; everything
// else follows sorted by name.
var timingOrder = []string{
	"sync.total", "sync.decode", "sync.config", "sync.device_lock", "sync.firmware",
	"sync.preflight", "sync.values", "sync.resolve", "sync.lock", "sync.apply",
	"sync.plan", "sync.persist", "sync.render", "render.widgets",
	"render.encode", "sync.finish", "sync.state_write", "render.page", "poll.total",
}

// timingLabels name the operations for the operator.
var timingLabels = map[string]string{
	"sync.total":       "Sync, whole request",
	"sync.decode":      "Reading the sync body",
	"sync.config":      "Configuration snapshot",
	"sync.device_lock": "Waiting for the device lock",
	"sync.firmware":    "Firmware lookup",
	"sync.preflight":   "Device lookup and preflight",
	"sync.values":      "Plan values",
	"sync.resolve":     "Plan and pages resolution",
	"sync.lock":        "Waiting for the state lock",
	"sync.apply":       "Applying the state (lock held)",
	"sync.plan":        "Plan selection (state lock held)",
	"sync.persist":     "Writing the state snapshot",
	"sync.render":      "Page render",
	"render.widgets":   "… waiting for plugins",
	"render.encode":    "… PNG encoding",
	"sync.finish":      "Finishing the sync",
	"sync.state_write": "Writing the state file",
	"render.page":      "Every page render (devices, preview, editor)",
	"poll.total":       "Text poll, whole request",
}

// handleLogLevel changes the server log levels while Paperboy runs and saves
// them in the manifest log block through the manifest write rules (ADR 0288).
func (s *Server) handleLogLevel(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	console := strings.TrimSpace(r.PostFormValue("console"))
	file := strings.TrimSpace(r.PostFormValue("file"))
	if console == "" && file == "" {
		// The older single switch submitted only "level".
		if legacy := strings.TrimSpace(r.PostFormValue("level")); legacy != "" {
			console, file = legacy, legacy
		}
	}
	if console == "" {
		console = consoleLogLevelName()
	}
	if file == "" {
		file = fileLogLevelName()
	}
	normalizedConsole, err := normalizeLogLevel(console)
	if err != nil {
		http.Error(w, "log: console: "+err.Error(), http.StatusBadRequest)
		return
	}
	normalizedFile, err := normalizeLogLevel(file)
	if err != nil {
		http.Error(w, "log: file: "+err.Error(), http.StatusBadRequest)
		return
	}
	cfg := s.config()
	st, err := s.readManifestState(cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if st.Form == nil {
		http.Error(w, "the manifest is not usable; the log levels were not saved", http.StatusBadRequest)
		return
	}
	form := manifestSaveForm(st.Form)
	form.Log = logForm{Console: normalizedConsole, File: normalizedFile}
	_, status, err := s.saveManifestState(cfg, manifestSave{Hash: st.Hash, Form: form})
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	_ = setConsoleLogLevel(normalizedConsole)
	_ = setFileLogLevel(normalizedFile)
	slog.Info("log level changed", "console", consoleLogLevelName(), "file", fileLogLevelName())
	http.Redirect(w, r, "/ui/system/stats", http.StatusSeeOther)
}

// handleStats shows the Server page of Stats: Paperboy itself, the log level
// switch, the timings and the syncs per device (ADR 0104, issue #1002).
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	loc := timezoneOf(s.config())
	now := s.now()
	// The plugin processes add their resident memory to the Paperboy total.
	_, _, pluginRSS := s.pluginFacts(now, loc)
	view := statsServerView{
		Version:    versionText(build, loc),
		GoVersion:  build.Go,
		Nav:        navFor("Stats server"),
		Breadcrumb: crumbPath(crumb{Label: "Stats"}, crumb{Label: "Server"}),
		Platform:   runtime.GOOS + "/" + runtime.GOARCH,
		Paperboy:   s.paperboyFacts(now, loc, pluginRSS),
		LogConsole: consoleLogLevelName(),
		LogFile:    fileLogLevelName(),
	}
	view.Timings, view.Syncs = s.timingFacts()
	renderStatsPage(w, statsServerTmpl, view)
}

// handleStatsCache shows the Cache page of Stats: the widget cache and the
// in-memory page caches (issue #1002).
func (s *Server) handleStatsCache(w http.ResponseWriter, r *http.Request) {
	loc := timezoneOf(s.config())
	now := s.now()
	view := statsCacheView{
		Version:    versionText(build, loc),
		GoVersion:  build.Go,
		Nav:        navFor("Stats cache"),
		Breadcrumb: crumbPath(crumb{Label: "Stats"}, crumb{Label: "Cache"}),
		PageCache:  s.pageCacheFacts(now),
	}
	view.Cache, view.Ages = s.cacheFacts(now)
	renderStatsPage(w, statsCacheTmpl, view)
}

// handleStatsPlugins shows the Plugins page of Stats: the plugin table and
// what the plugin processes open (issue #1002).
func (s *Server) handleStatsPlugins(w http.ResponseWriter, r *http.Request) {
	loc := timezoneOf(s.config())
	now := s.now()
	view := statsPluginsView{
		Version:    versionText(build, loc),
		GoVersion:  build.Go,
		Nav:        navFor("Stats plugins"),
		Breadcrumb: crumbPath(crumb{Label: "Stats"}, crumb{Label: "Plugins"}),
	}
	view.Plugins, view.Observed, _ = s.pluginFacts(now, loc)
	renderStatsPage(w, statsPluginsTmpl, view)
}

// renderStatsPage writes one Stats page. None of them is cached: the numbers
// are live.
func renderStatsPage(w http.ResponseWriter, tmpl *template.Template, view any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := tmpl.Execute(w, view); err != nil {
		slog.Error("runtime page rendering failed", "error", err)
	}
}

// paperboyFacts is what the process itself reports: version, uptime, memory
// and CPU. pluginRSS is the memory of the running plugin processes, which the
// total adds to Paperboy's own figure.
func (s *Server) paperboyFacts(now time.Time, loc *time.Location, pluginRSS int64) []statsFact {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	facts := []statsFact{
		{Label: "Started", Value: s.started.In(loc).Format("2006-01-02 15:04") + " · " + agoText(s.started, now)},
		{Label: "Goroutines", Value: strconv.Itoa(runtime.NumGoroutine())},
		{Label: "GOMAXPROCS", Value: strconv.Itoa(runtime.GOMAXPROCS(0))},
		{Label: "Heap in use", Value: bytesText(int64(mem.HeapInuse)) + " of " + bytesText(int64(mem.Sys)) + " system"},
		{Label: "Live heap", Value: bytesText(int64(mem.HeapAlloc)) + " in " + strconv.Itoa(int(mem.HeapObjects)) + " objects"},
		{Label: "Stack", Value: bytesText(int64(mem.StackInuse))},
		{Label: "GC", Value: fmt.Sprintf("%d cycles · next at %s", mem.NumGC, bytesText(int64(mem.NextGC)))},
		{Label: "Last GC pause", Value: latencyText(lastPause(mem))},
	}
	if p, ok := stats.Process(os.Getpid()); ok {
		if p.RSS > 0 {
			facts = append(facts, statsFact{Label: "Resident memory", Value: bytesText(int64(p.RSS))})
			if fact, ok := totalMemoryFact(int64(p.RSS), pluginRSS); ok {
				facts = append(facts, fact)
			}
		}
		if p.CPUSeconds > 0 {
			text := latencyText(time.Duration(p.CPUSeconds*float64(time.Second))) + " in total"
			percent, window, measured := s.cpuPercent(p.CPUSeconds, now)
			if measured {
				text += " · " + percentText(percent) + " since the last view (" + spanText(window) + ")"
			} else {
				text += " · the next view shows the percentage"
			}
			facts = append(facts, statsFact{Label: "CPU", Value: text})
		}
	} else {
		facts = append(facts, statsFact{Label: "Resident memory", Value: "not reported on " + runtime.GOOS})
	}
	return facts
}

// totalMemoryFact sums the resident memory of Paperboy and of its running
// plugin processes. ok is false while the plugin processes report nothing, so
// the page does not show Paperboy's figure twice.
func totalMemoryFact(paperboy, plugins int64) (statsFact, bool) {
	if paperboy <= 0 || plugins <= 0 {
		return statsFact{}, false
	}
	return statsFact{Label: "Including plugins", Value: bytesText(paperboy + plugins)}, true
}

// lastPause is the duration of the most recent garbage collection.
func lastPause(mem runtime.MemStats) time.Duration {
	if mem.NumGC == 0 {
		return 0
	}
	return time.Duration(mem.PauseNs[(mem.NumGC+255)%256])
}

// cpuPercent turns the cumulative CPU time of Paperboy into a rate over the
// time since the last view of the page.
func (s *Server) cpuPercent(total float64, now time.Time) (float64, time.Duration, bool) {
	s.cpuMu.Lock()
	defer s.cpuMu.Unlock()
	return s.cpu.Observe(total, now)
}

// pluginCPUPercent does the same for one plugin process, keyed by its PID so a
// restart starts a new measurement.
func (s *Server) pluginCPUPercent(pid int, cpu float64, now time.Time) (float64, time.Duration, bool) {
	s.cpuMu.Lock()
	defer s.cpuMu.Unlock()
	g := s.pluginCPU[pid]
	if g == nil {
		g = &stats.Gauge{}
		s.pluginCPU[pid] = g
	}
	return g.Observe(cpu, now)
}

// pluginFacts builds the plugin table and the observation rows. It also sums
// the resident memory of the running plugin processes for the total on the
// Paperboy card.
func (s *Server) pluginFacts(now time.Time, loc *time.Location) ([]statsPlugin, []statsPluginObs, int64) {
	rows, _ := s.widgets.Stats(now)
	plugins := make([]statsPlugin, 0, len(rows))
	observed := make([]statsPluginObs, 0, len(rows))
	live := map[int]bool{}
	var pluginRSS int64
	for _, p := range rows {
		observed = append(observed, pluginObservation(p, now))
		row := statsPlugin{
			Name:      p.Name,
			Builtin:   p.Builtin,
			Program:   programText(p.Version, p.Program),
			Requests:  requestText(p.Requests, p.Errors),
			Answer:    timingText(p.Answer),
			Wait:      timingText(p.Wait),
			Cache:     strconv.Itoa(p.CacheEntries) + " · " + bytesText(p.CacheBytes),
			LastError: p.LastError,
		}
		switch {
		case p.Builtin:
			row.State = "built-in"
		case p.Running && p.Failing:
			row.State = "failing until " + p.RetryAt.In(loc).Format("15:04:05")
		case p.Running:
			row.State = "running since " + p.Started.In(loc).Format("15:04")
			if p.Starts > 1 {
				row.State += fmt.Sprintf(" · started %d times", p.Starts)
			}
		default:
			row.State = "not running"
		}
		if p.PID != 0 && p.Running {
			live[p.PID] = true
			row.PID = strconv.Itoa(p.PID)
			row.Memory = bytesText(int64(p.Proc.RSS))
			if p.Proc.RSS == 0 {
				row.Memory = "–"
			} else {
				pluginRSS += int64(p.Proc.RSS)
			}
			if percent, window, ok := s.pluginCPUPercent(p.PID, p.Proc.CPUSeconds, now); ok {
				row.CPU = percentText(percent) + " · " + spanText(window)
			} else {
				row.CPU = "measuring"
			}
		}
		// A built-in plugin, or a platform without process numbers, has
		// nothing to show here; an empty cell would look like a zero.
		if row.Memory == "" {
			row.Memory = "–"
		}
		if row.CPU == "" {
			row.CPU = "–"
		}
		plugins = append(plugins, row)
	}
	// Forget the gauges of plugin processes that are gone.
	s.cpuMu.Lock()
	for pid := range s.pluginCPU {
		if !live[pid] {
			delete(s.pluginCPU, pid)
		}
	}
	s.cpuMu.Unlock()

	return plugins, observed, pluginRSS
}

// cacheFacts builds the widget cache totals and the age buckets. It reads
// only the cache, not the plugin processes (issue #1002).
func (s *Server) cacheFacts(now time.Time) ([]statsFact, []statsAge) {
	cache := s.widgets.CacheStats(now)
	facts := []statsFact{
		{Label: "Widgets", Value: fmt.Sprintf("%d entries · %d with an image · %s", cache.Entries, cache.Images, bytesText(cache.Bytes))},
		{Label: "Stale", Value: strconv.Itoa(cache.Stale)},
		{Label: "Past expiry", Value: strconv.Itoa(cache.Expired)},
		{Label: "Oldest", Value: agoText(cache.Oldest, now)},
		{Label: "Hits", Value: strconv.FormatInt(cache.Hits, 10)},
		{Label: "Misses", Value: fmt.Sprintf("%d · %d missing · %d expired · %d changed · %d declaration",
			cache.Misses, cache.MissMissing, cache.MissExpired, cache.MissChanged, cache.MissDeclaration)},
		{Label: "Created", Value: fmt.Sprintf("%d · %d on request · %d background",
			cache.Created, cache.CreatedRequest, cache.CreatedBackground)},
		{Label: "Expiries", Value: strconv.FormatInt(cache.Expiries, 10)},
		{Label: "Evicted", Value: fmt.Sprintf("%d idle · %d capacity", cache.IdleEvicted, cache.CapacityEvicted)},
		{Label: "Dropped", Value: strconv.FormatInt(cache.Dropped, 10)},
	}
	ages := make([]statsAge, 0, len(cache.Ages))
	for i, b := range cache.Ages {
		ages = append(ages, statsAge{
			Range:   ageRange(i, cache.Ages),
			Entries: strconv.Itoa(b.Entries),
			Images:  strconv.Itoa(b.Images),
			Bytes:   bytesText(b.Bytes),
		})
	}
	return facts, ages
}

// pluginObservation turns the numbers of one plugin into the observation rows
// of the page (stage 0 of issue #306).
func pluginObservation(p widget.PluginStat, now time.Time) statsPluginObs {
	obs := statsPluginObs{Name: p.Name}
	switch {
	case p.Builtin:
		obs.State = "built-in"
		obs.Note = "runs in the Paperboy process"
	case p.Running:
		obs.State = "running"
	default:
		obs.State = "stopped"
	}
	obs.Disk = "–"
	if p.Proc.ReadBytes > 0 || p.Proc.WriteBytes > 0 {
		obs.Disk = "read " + bytesText(int64(p.Proc.ReadBytes)) + " · wrote " + bytesText(int64(p.Proc.WriteBytes))
	}
	obs.LastExit = "–"
	if e := p.LastExit; e != nil {
		state := "code " + strconv.Itoa(e.Code)
		if e.Signal != "" {
			state = e.Signal
		}
		obs.LastExit = state + " · " + agoText(e.At, now)
	}
	obs.Files, obs.FilesMore = firstEntries(p.Proc.Files, obsFiles)
	obs.Conns, obs.ConnsMore = firstEntries(p.Proc.Conns, obsConns)
	obs.Stderr = p.Stderr
	if !p.Builtin && p.Running && len(obs.Files) == 0 && len(obs.Conns) == 0 && p.Proc.RSS == 0 {
		obs.Note = "not reported on " + runtime.GOOS
	}
	return obs
}

// firstEntries cuts a list to the first n entries and says how many remain.
func firstEntries(list []string, n int) ([]string, int) {
	if len(list) <= n {
		return list, 0
	}
	return list[:n], len(list) - n
}

// ageRange names the age bucket of row i: its upper bound and the bound of the
// bucket above it.
func ageRange(i int, buckets []widget.AgeBucket) string {
	within := buckets[i].Within
	switch {
	case i == 0:
		return "< " + spanText(within)
	case within == 0:
		return "≥ " + spanText(buckets[i-1].Within)
	}
	return spanText(buckets[i-1].Within) + " – " + spanText(within)
}

// pageCacheFacts counts what Paperboy keeps in memory besides the widget cache:
// rendered pages, notice pages and the parsed page and plan files.
func (s *Server) pageCacheFacts(now time.Time) []statsFact {
	s.mu.Lock()
	var rendered, bytes int64
	var oldest time.Time
	for _, rp := range s.rendered {
		rendered++
		bytes += int64(len(rp.data) + len(rp.pix))
		if oldest.IsZero() || rp.at.Before(oldest) {
			oldest = rp.at
		}
	}
	var hints, hintBytes int64
	var oldestHint time.Time
	for _, h := range s.hints {
		hints++
		hintBytes += int64(len(h.data))
		if oldestHint.IsZero() || h.at.Before(oldestHint) {
			oldestHint = h.at
		}
	}
	s.mu.Unlock()
	pageFiles, pageBytes := s.pages.stats()
	planFiles, planBytes := s.plans.stats()
	pages := s.pageRenderCounts()
	return []statsFact{
		{Label: "Page renders", Value: fmt.Sprintf("%d encoded · %d identical reused · %d text · %d notice · %d failed",
			pages.Encoded, pages.Reused, pages.Text, pages.Notice, pages.Failed)},
		{Label: "Rendered pages", Value: fmt.Sprintf("%d · %s · oldest %s", rendered, bytesText(bytes), agoText(oldest, now))},
		{Label: "Notice pages", Value: fmt.Sprintf("%d · %s · oldest %s", hints, bytesText(hintBytes), agoText(oldestHint, now))},
		{Label: "Page files", Value: fmt.Sprintf("%d parsed · %s", pageFiles, bytesText(pageBytes))},
		{Label: "Plan files", Value: fmt.Sprintf("%d parsed · %s", planFiles, bytesText(planBytes))},
	}
}

// timingFacts splits the timers into the operations of a request and the rows
// per device.
func (s *Server) timingFacts() ([]statsTiming, []statsSync) {
	all := s.stats.Timings()
	byName := make(map[string]stats.Timing, len(all))
	devices := map[string]*statsSync{}
	device := func(id string) *statsSync {
		row := devices[id]
		if row == nil {
			row = &statsSync{Device: id}
			devices[id] = row
		}
		return row
	}
	for _, t := range all {
		switch {
		case strings.HasPrefix(t.Name, "sync.device:"):
			row := device(strings.TrimPrefix(t.Name, "sync.device:"))
			row.Syncs, row.Last = strconv.Itoa(t.Count), latencyText(t.Last)
			row.Avg, row.P95, row.Max = latencyText(t.Avg), latencyText(t.P95), latencyText(t.Max)
		case strings.HasPrefix(t.Name, "poll.device:"):
			row := device(strings.TrimPrefix(t.Name, "poll.device:"))
			row.Polls, row.PollAvg = strconv.Itoa(t.Count), latencyText(t.Avg)
		default:
			byName[t.Name] = t.Timing
		}
	}
	timings := make([]statsTiming, 0, len(byName))
	seen := map[string]bool{}
	add := func(name string, t stats.Timing) {
		seen[name] = true
		label := timingLabels[name]
		if label == "" {
			label = name
		}
		timings = append(timings, statsTiming{
			Operation: label,
			Count:     strconv.Itoa(t.Count),
			Last:      latencyText(t.Last),
			Avg:       latencyText(t.Avg),
			P50:       latencyText(t.P50),
			P95:       latencyText(t.P95),
			Max:       latencyText(t.Max),
		})
	}
	for _, name := range timingOrder {
		if t, ok := byName[name]; ok {
			add(name, t)
		}
	}
	rest := make([]string, 0, len(byName))
	for name := range byName {
		if !seen[name] {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	for _, name := range rest {
		add(name, byName[name])
	}
	syncs := make([]statsSync, 0, len(devices))
	for _, row := range devices {
		if row.Syncs == "" {
			row.Syncs = "0"
		}
		if row.Polls == "" {
			row.Polls = "0"
		}
		for _, text := range []*string{&row.Last, &row.Avg, &row.P95, &row.Max, &row.PollAvg} {
			if *text == "" {
				*text = "–"
			}
		}
		syncs = append(syncs, *row)
	}
	sort.Slice(syncs, func(i, j int) bool { return syncs[i].Device < syncs[j].Device })
	return timings, syncs
}

// programText names the version and the program file of a plugin.
func programText(version, program string) string {
	switch {
	case program == "" && version == "":
		return "in process"
	case version == "":
		return program
	case program == "":
		return version
	}
	return version + " · " + program
}

// requestText counts requests and names the errors when there were any.
func requestText(requests, errors int64) string {
	text := strconv.FormatInt(requests, 10)
	if errors > 0 {
		text += fmt.Sprintf(" · %d failed", errors)
	}
	return text
}

// timingText shows the average and the p95 of a timer.
func timingText(t stats.Timing) string {
	if t.Count == 0 {
		return "–"
	}
	return latencyText(t.Avg) + " avg · " + latencyText(t.P95) + " p95"
}

// bytesText prints a size with the unit that fits, e.g. "1.2 MiB".
func bytesText(n int64) string {
	switch {
	case n <= 0:
		return "0 B"
	case n < 1<<10:
		return strconv.FormatInt(n, 10) + " B"
	case n < 1<<20:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	case n < 1<<30:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
}

// latencyText prints a duration for the tables; zero means "no sample".
func latencyText(d time.Duration) string {
	switch {
	case d == 0:
		return "–"
	case d < time.Microsecond:
		return "< 1 µs"
	case d < time.Millisecond:
		return fmt.Sprintf("%d µs", d.Microseconds())
	case d < 10*time.Millisecond:
		return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
	case d < time.Second:
		return fmt.Sprintf("%d ms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.2f s", d.Seconds())
	}
	return fmt.Sprintf("%.1f min", d.Minutes())
}

// spanText prints a window such as "1 min" or "24 h".
func spanText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 24*time.Hour:
		if d%time.Hour == 0 {
			return fmt.Sprintf("%d h", int(d.Hours()))
		}
		return fmt.Sprintf("%.0f min", d.Minutes())
	}
	if d%(24*time.Hour) == 0 {
		return fmt.Sprintf("%d d", int(d.Hours()/24))
	}
	return fmt.Sprintf("%.0f h", d.Hours())
}

// percentText prints a CPU share of one core.
func percentText(p float64) string {
	switch {
	case p <= 0:
		return "0 %"
	case p < 0.1:
		return "< 0.1 %"
	case p < 10:
		return fmt.Sprintf("%.1f %%", p)
	}
	return fmt.Sprintf("%.0f %%", p)
}
