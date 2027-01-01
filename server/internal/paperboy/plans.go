package paperboy

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/server/internal/page"
	"github.com/maehld/paperboy/server/internal/plan"
)

// hintRefresh is reported for pages that only announce a configuration problem,
// so the device comes back after the problem was fixed.
const hintRefresh = 15 * time.Minute

// servedPage is the page an answer points the device to.
type servedPage struct {
	path       string           // image path below the server root
	refresh    time.Duration    // sleep time to report, after the plan boundary and timeout caps
	interval   time.Duration    // the regular interval before those caps, for the alignment (ADR 0129)
	name       string           // page or template name for logging; empty for a notice
	page       int              // page index within the plan pages, for logging
	pages      int              // pages in the rule, for logging
	hash       string           // content hash of the PNG or the lines; the device repaints when it changes
	lines      []string         // text displays: the lines to show (ADR 0044)
	scrolls    []page.ScrollBox // text displays: boxes that scroll (ADR 0118)
	statusBar  bool             // the image contains the status bar, also when the page hides it
	stale      []string         // widgets that answered from an older result
	nextChange time.Time        // earliest next_change hint of the shown widgets (ADR 0265)
	err        error            // render error that turned the page into a notice
	expose     bool             // the full-screen expose view (ADR 0226)
	patches    []syncPatch      // changed rectangles of the expose overlay (ADR 0229)
}

// renderedPage is a page template rendered for one profile and page.
type renderedPage struct {
	data       []byte
	hash       string
	profile    string          // display type the page was rendered for
	page       string          // page name the render belongs to
	device     string          // device id of a device-scoped page (ADR 0115), empty for a shared render
	key        string          // render cache key, per device on device-scoped pages (ADR 0115)
	pix        []byte          // composed palette indexes; an identical composition reuses data and hash
	rect       image.Rectangle // bounds of pix
	at         time.Time       // when the image was encoded; the runtime page ages the cache by it (ADR 0104)
	statusBar  bool            // the image contains the status bar, also when the page hides it
	stale      []string        // widgets that answered from an older result
	nextChange time.Time       // earliest next_change hint of the shown widgets (ADR 0265)
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:6])
}

// pagePosition is the 0-based page index and page count of the plan pages. The
// preview uses a single page so that no indicator is appended.
type pagePosition struct {
	index int
	count int
}

// pageRenderCounts are the outcomes of page composition since the process
// started, for the Stats page (issue #717).
type pageRenderCounts struct {
	Encoded int64
	Reused  int64
	Text    int64
	Notice  int64
	Failed  int64
}

// notePageRender counts one page render outcome.
func (s *Server) notePageRender(outcome string) {
	s.pageMu.Lock()
	defer s.pageMu.Unlock()
	switch outcome {
	case "encoded":
		s.pageStats.Encoded++
	case "reused":
		s.pageStats.Reused++
	case "text":
		s.pageStats.Text++
	case "notice":
		s.pageStats.Notice++
	case "failed":
		s.pageStats.Failed++
	}
}

// renderMeasure is what one page composition reports to its caller: the time
// spent waiting for plugins and the widget cache hits and misses of the page.
type renderMeasure struct {
	widgetWait time.Duration
	cache      page.CacheCounts
}

// pageRenderCounts returns a snapshot of the page render counters.
func (s *Server) pageRenderCounts() pageRenderCounts {
	s.pageMu.Lock()
	defer s.pageMu.Unlock()
	return s.pageStats
}

// renderPage composes pages/<name>.<profile>.yaml (or pages/<name>.yaml) from
// plugin widgets.
// A panicking template or font problem is reported as an error instead of
// tearing down the request, so the device can be served a notice page. cfg is
// the configuration snapshot of the request; the render path never reloads the
// configuration itself, so a device sees one configuration from start to end.
// dev names the device the page is drawn for; nil for a preview without one.
// purpose names the caller for the debug log, and trace collects the waits of
// the sync that asked for the page.
func (s *Server) renderPage(cfg *Config, profile, name string, now time.Time, pos pagePosition, dev *Device, message, messageKind, purpose string, trace *syncTrace) (rp *renderedPage, err error) {
	defer s.stats.Start("render.page")()
	start := time.Now()
	device := ""
	if dev != nil {
		device = dev.ID
	}
	var measure renderMeasure
	defer func() {
		if r := recover(); r != nil {
			slog.Error("page rendering panicked", "profile", profile, "page", name, "panic", r, "stack", string(debug.Stack()))
			rp, err = nil, fmt.Errorf("page rendering panicked: %v", r)
			s.notePageRender("failed")
			slog.Debug("page rendered", "profile", profile, "page", name, "device", device,
				"purpose", purpose, "outcome", "failed", "took", time.Since(start),
				"hits", measure.cache.Hits, "misses", measure.cache.Misses, "error", err)
		}
	}()
	rendered, tmpl, status, measured, err := s.composePage(cfg, profile, name, now, pos, dev, message, messageKind, warmPurpose(purpose))
	measure = measured
	if trace != nil {
		trace.add("widgets", measure.widgetWait)
		trace.addCache(measure.cache)
	}
	if err != nil {
		s.notePageRender("failed")
		slog.Debug("page rendered", "profile", profile, "page", name, "device", device,
			"purpose", purpose, "outcome", "failed", "took", time.Since(start),
			"widget_wait", measure.widgetWait, "hits", measure.cache.Hits, "misses", measure.cache.Misses, "error", err)
		return nil, err
	}
	if took := time.Since(start); took > 2*time.Second {
		slog.Warn("page rendering is slow", "profile", profile, "page", name, "took", took)
	}
	if len(rendered.Stale) > 0 && dev != nil {
		slog.Warn("page has stale widgets", "profile", profile, "page", name,
			"widgets", strings.Join(rendered.Stale, ", "))
	}
	// Short intervals compose the same page again and again (ADR 0051): when
	// the pixels match the last render, its PNG and hash are reused instead of
	// encoding again, so the device sees an unchanged hash and does not redraw.
	p := cfg.Profiles[profile]
	footer := dev != nil && dev.StatusBar == statusBarFooter && rendered.StatusBarShown
	scoped, _ := scopedDevice(tmpl, p.StatusBar, status)
	key := statusKey(profile, name, tmpl, p.StatusBar, footer, status)
	key += statusMessageKey(message, messageKind, rendered.Stale)
	s.mu.Lock()
	prev := s.rendered[key]
	reused := prev != nil && prev.rect == rendered.Image.Rect && bytes.Equal(prev.pix, rendered.Image.Pix)
	if reused {
		// A reused render is in use now: refresh its timestamp so the prune in
		// storePage does not drop it as stale (ADR 0139). The hint comes from
		// this composition, not from the older one (ADR 0265).
		prev.at = time.Now()
		prev.nextChange = rendered.NextChange
	}
	s.mu.Unlock()
	if reused {
		s.notePageRender("reused")
		slog.Debug("page rendered", "profile", profile, "page", name, "device", device,
			"purpose", purpose, "outcome", "reused", "took", time.Since(start),
			"widget_wait", measure.widgetWait, "hits", measure.cache.Hits, "misses", measure.cache.Misses,
			"stale", len(rendered.Stale), "bytes", len(prev.data))
		return prev, nil
	}
	encodeStart := time.Now()
	encodeDone := s.stats.Start("render.encode")
	data := encodePNG(rendered.Image)
	encodeDone()
	encodeTook := time.Since(encodeStart)
	if trace != nil {
		trace.add("encode", encodeTook)
	}
	s.notePageRender("encoded")
	slog.Debug("page rendered", "profile", profile, "page", name, "device", device,
		"purpose", purpose, "outcome", "encoded", "took", time.Since(start),
		"widget_wait", measure.widgetWait, "hits", measure.cache.Hits, "misses", measure.cache.Misses,
		"encode", encodeTook, "stale", len(rendered.Stale), "bytes", len(data))
	return &renderedPage{data: data, hash: hashBytes(data), profile: profile, page: name, device: scoped,
		key: key, pix: rendered.Image.Pix, rect: rendered.Image.Rect,
		at: time.Now(), statusBar: rendered.StatusBarShown, stale: rendered.Stale,
		nextChange: rendered.NextChange}, nil
}

// composePage renders one page outside the state lock. It is the shared path of
// a device page or a notice page. The measure carries the plugin wait and the
// cache hits and misses of the page.
func (s *Server) composePage(cfg *Config, profile, name string, now time.Time, pos pagePosition, dev *Device, message, messageKind string, warm bool) (rendered page.Rendered, tmpl *page.Template, status *plugin.ServerStatus, measure renderMeasure, err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("page rendering panicked", "profile", profile, "page", name, "panic", r, "stack", string(debug.Stack()))
			rendered, tmpl, status, err = page.Rendered{}, nil, nil, fmt.Errorf("page rendering panicked: %v", r)
		}
	}()
	p, ok := cfg.Profiles[profile]
	if !ok {
		return page.Rendered{}, nil, nil, measure, fmt.Errorf("unknown display type %q", profile)
	}
	tmpl, err = s.pages.get(cfg.Pages, name, profile)
	if err != nil {
		return page.Rendered{}, nil, nil, measure, err
	}
	self := ""
	if dev != nil {
		self = dev.ID
	}
	status = s.statusSnapshot(cfg, profile, self, selectedDeviceIDs(tmpl, p.StatusBar), now)
	timedSource := func(b page.Batch) []page.Result {
		start := time.Now()
		res, counts := s.fetchWidgets(b)
		measure.widgetWait += time.Since(start)
		measure.cache.Add(counts)
		return res
	}
	d := s.displayFor(cfg, profile, p, dev)
	ctx := page.Context{Now: now, Page: pos.index + 1, Pages: pos.count,
		Message: message, MessageKind: messageKind, Widgets: timedSource, ServerStatus: status}
	if warm {
		ctx.WarmKey = warmPageKey(cfg, profile, name, tmpl.PageInfo(d, ctx), nil)
	}
	rendered, err = tmpl.RenderImageLayout(d, ctx)
	return rendered, tmpl, status, measure, err
}

// deviceInfo names a device for a plugin request (ADR 0111).
func pluginDevice(d *Device) *plugin.DeviceInfo {
	return &plugin.DeviceInfo{ID: d.ID}
}

// display describes a display type for the page package.
func (s *Server) display(cfg *Config, profile string, p Profile) page.Display {
	return page.Display{Width: p.Width, Height: p.Height, Levels: p.Levels, Text: p.text(), Charset: p.Charset,
		TextScale: p.TextScale, RowDensity: p.RowDensity, ColumnDensity: p.ColumnDensity,
		Language: cfg.Language, Timezone: cfg.Timezone, StatusBar: p.StatusBar}
}

// displayFor describes a display type for one device, so a footer status bar
// sits below the grid (ADR 0195). A nil device keeps the header.
func (s *Server) displayFor(cfg *Config, profile string, p Profile, dev *Device) page.Display {
	d := s.display(cfg, profile, p)
	if dev != nil && dev.StatusBar == statusBarFooter {
		d.StatusBarFooter = true
	}
	return d
}

// hashText is the content hash of a text page. The full text of scrolling
// boxes is part of it, so a change behind the visible window still repaints the
// display (ADR 0118).
func hashText(lines []string, scrolls []page.ScrollBox) string {
	data := strings.Join(lines, "\n")
	if len(scrolls) > 0 {
		raw, _ := json.Marshal(scrolls)
		data += "\x00" + string(raw)
	}
	return hashBytes([]byte(data))
}

// legacyScroll fills the old per-row scroll list for horizontal, single-row
// boxes, so an older firmware keeps working until it reads scrolls (ADR 0118).
func legacyScroll(scrolls []page.ScrollBox, height int) []string {
	if len(scrolls) == 0 {
		return nil
	}
	out := make([]string, height)
	used := false
	for _, box := range scrolls {
		if box.Direction != page.ScrollHorizontal || box.Span[1] != 1 || len(box.Lines) == 0 {
			continue
		}
		row := box.At[1]
		if row >= 0 && row < height {
			out[row] = box.Lines[0]
			used = true
		}
	}
	if !used {
		return nil
	}
	return out
}

// renderText renders pages/<name>.<profile>.yaml for a text display type
// (ADR 0044). The page lays out plugin values (ADR 0111); device names the
// display a device render is for, nil for a preview. self is the device the
// built-in status widget may show (ADR 0115). Like renderPage it turns a
// panic into an error.
func (s *Server) renderText(cfg *Config, profile, name string, now time.Time, pos pagePosition, self string, device *plugin.DeviceInfo, purpose string, trace *syncTrace) (text page.Text, err error) {
	start := time.Now()
	var wait time.Duration
	var counts page.CacheCounts
	defer func() {
		if r := recover(); r != nil {
			slog.Error("text page rendering panicked", "profile", profile, "page", name, "panic", r, "stack", string(debug.Stack()))
			text, err = page.Text{}, fmt.Errorf("page rendering panicked: %v", r)
			s.notePageRender("failed")
			slog.Debug("page rendered", "profile", profile, "page", name, "device", self,
				"purpose", purpose, "outcome", "failed", "took", time.Since(start),
				"hits", counts.Hits, "misses", counts.Misses, "error", err)
		}
	}()
	p, ok := cfg.Profiles[profile]
	if !ok || !p.text() {
		err = fmt.Errorf("unknown text display type %q", profile)
		s.notePageRender("failed")
		slog.Debug("page rendered", "profile", profile, "page", name, "device", self,
			"purpose", purpose, "outcome", "failed", "took", time.Since(start),
			"hits", counts.Hits, "misses", counts.Misses, "error", err)
		return page.Text{}, err
	}
	tmpl, err := s.pages.get(cfg.Pages, name, profile)
	if err != nil {
		s.notePageRender("failed")
		slog.Debug("page rendered", "profile", profile, "page", name, "device", self,
			"purpose", purpose, "outcome", "failed", "took", time.Since(start),
			"hits", counts.Hits, "misses", counts.Misses, "error", err)
		return page.Text{}, err
	}
	status := s.statusSnapshot(cfg, profile, self, selectedDeviceIDs(tmpl, nil), now)
	timedSource := func(b page.ValueBatch) []page.Result {
		start := time.Now()
		res, c := s.fetchValues(b)
		wait += time.Since(start)
		counts.Add(c)
		return res
	}
	d := s.display(cfg, profile, p)
	ctx := page.Context{Now: now, Page: pos.index + 1, Pages: pos.count,
		Values: timedSource, Device: device, ServerStatus: status}
	if warmPurpose(purpose) {
		ctx.WarmKey = warmPageKey(cfg, profile, name, tmpl.PageInfo(d, ctx), device)
	}
	text, err = tmpl.RenderText(d, ctx)
	if trace != nil {
		trace.add("widgets", wait)
		trace.addCache(counts)
	}
	if err == nil {
		err = checkTextResponse(text, p)
	}
	if err != nil {
		s.notePageRender("failed")
		slog.Debug("page rendered", "profile", profile, "page", name, "device", self,
			"purpose", purpose, "outcome", "failed", "took", time.Since(start),
			"widget_wait", wait, "hits", counts.Hits, "misses", counts.Misses, "error", err)
		return page.Text{}, err
	}
	s.notePageRender("text")
	slog.Debug("page rendered", "profile", profile, "page", name, "device", self,
		"purpose", purpose, "outcome", "text", "took", time.Since(start),
		"widget_wait", wait, "hits", counts.Hits, "misses", counts.Misses)
	return text, nil
}

// checkTextResponse bounds the device answer of a text page. The answer
// carries the lines, legacy scroll rows and the full text of every scrolling
// box, so a page with long running text must fit the firmware response buffer.
func checkTextResponse(text page.Text, p Profile) error {
	served := servedPage{lines: text.Lines, scrolls: text.Scrolls, hash: hashText(text.Lines, text.Scrolls)}
	part, _ := textResponse(served, p, "")
	raw, err := json.Marshal(part)
	if err != nil {
		return err
	}
	if len(raw) > page.MaxTextResponseBytes {
		return fmt.Errorf("text answer is %d bytes; the limit is %d bytes", len(raw), page.MaxTextResponseBytes)
	}
	return nil
}

// hintPage is a generated notice page and the display type it was drawn for:
// notice pages contain a page of the instance, so
// a device may only fetch those of its own type (ADR 0097).
type hintPage struct {
	data    []byte
	profile string
	at      time.Time // when the notice was drawn (ADR 0104)
	used    time.Time // last download or notice use, for the LRU eviction (ADR 0139)
}

// maxHints bounds the generated notice pages in memory (ADR 0139). A page that
// falls out is drawn again on the next request; a device with an old URL gets
// 404 and keeps its screen until the next sync.
const maxHints = 500

// notice registers a generated page and returns where it is served. Only the
// registration needs the lock; drawing happens before.
func (s *Server) notice(profile string, img *image.Paletted) servedPage {
	data := encodePNG(img)
	key := hashBytes(data)
	now := s.now()
	s.mu.Lock()
	s.hints[key] = hintPage{data: data, profile: profile, at: now, used: now}
	s.pruneHintsLocked()
	s.mu.Unlock()
	return servedPage{path: "/hints/" + key + ".png", hash: key}
}

// pruneHintsLocked drops the least recently used notice pages above the cap.
// Callers hold s.mu.
func (s *Server) pruneHintsLocked() {
	for len(s.hints) > maxHints {
		oldest, oldestAt := "", time.Time{}
		for key, hp := range s.hints {
			at := hp.used
			if at.IsZero() {
				at = hp.at
			}
			if oldest == "" || at.Before(oldestAt) {
				oldest, oldestAt = key, at
			}
		}
		delete(s.hints, oldest)
	}
}

// hint registers a notice page with a title and a line of text. It draws the
// page before touching the server state and may be called without the lock.
func (s *Server) hint(cfg *Config, profile, title, text string) servedPage {
	p, ok := cfg.Profiles[profile]
	if !ok { // never expected: the device's display type was validated
		p = Profile{Width: 400, Height: 300}
	}
	if p.text() {
		lines := page.NoticeLines(s.display(cfg, profile, p), title, text)
		// Text displays come back sooner: their sync is cheap and they never sleep.
		return servedPage{lines: lines, hash: hashText(lines, nil), refresh: time.Minute}
	}
	sp := s.notice(profile, placeholder(p, title, text))
	sp.refresh = hintRefresh
	return sp
}

// storePage caches a rendered page for /pages/{profile}/{page}/{file} and
// returns where the device can fetch it.
func (s *Server) storePage(profile, name string, rp *renderedPage) servedPage {
	key := rp.key
	if key == "" {
		key = profile + "/" + name
	}
	s.mu.Lock()
	if prev := s.rendered[key]; prev != nil && prev.hash != rp.hash {
		s.forgetRenderedLocked(key, prev.hash)
	}
	s.rendered[key] = rp
	s.renderedHash[rp.hash] = rp
	s.pruneRenderedLocked(time.Now())
	s.mu.Unlock()
	return servedPage{path: fmt.Sprintf("/pages/%s/%s/%s.png", profile, name, rp.hash), hash: rp.hash,
		statusBar: rp.statusBar, stale: rp.stale, nextChange: rp.nextChange}
}

// maxRendered and renderedTTL bound the rendered page cache (ADR 0139). The
// cache is memory only; a dropped entry is composed again on the next request.
const (
	maxRendered = 256
	renderedTTL = 24 * time.Hour
)

// pruneRenderedLocked drops stale renders and the oldest entries above the
// cap. Callers hold s.mu.
func (s *Server) pruneRenderedLocked(now time.Time) {
	for key, rp := range s.rendered {
		if !rp.at.IsZero() && now.Sub(rp.at) > renderedTTL {
			s.forgetRenderedLocked(key, rp.hash)
			delete(s.rendered, key)
		}
	}
	for len(s.rendered) > maxRendered {
		oldest, oldestAt := "", time.Time{}
		for key, rp := range s.rendered {
			if oldest == "" || rp.at.Before(oldestAt) {
				oldest, oldestAt = key, rp.at
			}
		}
		s.forgetRenderedLocked(oldest, s.rendered[oldest].hash)
		delete(s.rendered, oldest)
	}
}

// forgetRenderedLocked drops an old hash unless another cache key still names
// it; callers hold s.mu.
func (s *Server) forgetRenderedLocked(key, hash string) {
	for k, rp := range s.rendered {
		if k != key && rp.hash == hash {
			return
		}
	}
	delete(s.renderedHash, hash)
}

// renderedPageLocked finds the render behind a content hash for one profile,
// page and device; callers hold s.mu. The hash index keeps one render per
// content hash, so identical pixels on another page or display type must not
// answer the request: the lookup searches the page's own renders in that case.
func (s *Server) renderedPageLocked(profile, page, device, hash string) *renderedPage {
	if rp := s.renderedHash[hash]; rp != nil && rp.serves(profile, page, device) {
		return rp
	}
	for _, rp := range s.rendered {
		if rp.hash == hash && rp.serves(profile, page, device) {
			return rp
		}
	}
	return nil
}

// serves reports whether a render may answer a request for profile, page and
// device. A device-scoped render only goes to the device it was drawn for
// (ADR 0097, 0115).
func (rp *renderedPage) serves(profile, page, device string) bool {
	if rp.profile != profile || rp.page != page {
		return false
	}
	return rp.device == "" || rp.device == device
}

// planEntry caches one plan file; mod and size detect changes on disk. The
// timezone belongs to the cache key too: a changed global timezone re-parses
// the plan even when the file itself did not change (ADR 0047).
type planEntry struct {
	mod  time.Time
	size int64
	loc  string // timezone name the plan was parsed with
	p    *plan.Plan
	err  error
}

// locName names a timezone for the plan cache key; the system local timezone
// gets a stable name that does not depend on the process location.
func locName(loc *time.Location) string {
	if loc == nil {
		return "local"
	}
	return loc.String()
}

// planLoader reloads plans when their file changes. A broken file keeps the
// last valid version active (ADR 0025).
type planLoader struct {
	mu      sync.Mutex
	entries map[string]*planEntry
}

func newPlanLoader() *planLoader {
	return &planLoader{entries: map[string]*planEntry{}}
}

// get returns the current plan and the error of the last load attempt. p is
// nil when the plan was never valid; err may be set even when p is usable. Time
// windows use loc, the global timezone (ADR 0033); a changed timezone re-parses
// the plan, so reloading the configuration also moves the plan windows (ADR 0047).
func (l *planLoader) get(dir, name string, loc *time.Location) (*plan.Plan, error) {
	path := filepath.Join(dir, name+".yaml")
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	zone := locName(loc)
	if e := l.entries[name]; e != nil && e.mod.Equal(info.ModTime()) && e.size == info.Size() && e.loc == zone {
		return e.p, e.err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	p, parseErr := plan.Parse(bytes.NewReader(data), loc)
	entry := &planEntry{mod: info.ModTime(), size: info.Size(), loc: zone, p: p, err: parseErr}
	if parseErr != nil {
		slog.Error("plan invalid, keeping the last valid version", "plan", name, "error", parseErr)
		if old := l.entries[name]; old != nil && old.p != nil {
			entry.p, entry.err = old.p, parseErr
		}
	} else {
		slog.Info("plan loaded", "plan", name, "pages", len(p.Pages))
		for _, warning := range p.Warnings {
			slog.Warn("plan uses an older key", "plan", name, "hint", warning)
		}
	}
	l.entries[name] = entry
	return entry.p, entry.err
}

// stats reports what the plan loader keeps: the number of cached plan files
// and their size on disk (ADR 0104).
func (l *planLoader) stats() (files int, bytes int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range l.entries {
		files++
		bytes += e.size
	}
	return files, bytes
}

// planChoice is the page a plan picked for one device request, resolved without
// rendering: either a page template or a notice to show.
type planChoice struct {
	page        int
	pages       int
	name        string        // page template; empty when only a notice is shown
	title       string        // notice title
	text        string        // notice text
	err         error         // reason for the notice, shown as the device's last error
	refresh     time.Duration // sleep time to report, after the plan boundary and timeout caps
	interval    time.Duration // the regular interval before those caps, for the alignment (ADR 0129)
	timerSource string        // floor, ceiling or edge before render adds a hint or notice
	message     string        // status bar message, e.g. the low battery warning
	messageKind string
	alert       bool // let the device alert with this answer (ADR 0131)
}

// planResolution is a device plan evaluated before the state lock: the plan,
// the trigger that matches the values and which pages fit the display type. A
// slow page read therefore never blocks the other devices (ADR 0138).
type planResolution struct {
	plan        *plan.Plan
	err         error
	trigger     string // page of the first matching trigger that fits; "" = none
	triggerWhen string // conditions of that trigger, for the wake timeline
	show        plan.ShowMode
	alert       plan.AlertMode
	fit         map[string]string // declared page → reason it does not fit ("" = fits)
	noted       map[string]string // pages worth a skip line: visible pages and trigger targets
	skipped     []string          // visible pages that do not fit, "page: reason"
}

// resolvePlan loads the plan and checks every declared page against the
// display type. It runs outside the state lock; a missing plan or a failing
// page is part of the answer, not an error of the caller.
func (s *Server) resolvePlan(cfg *Config, d *Device, now time.Time, values plan.Values) planResolution {
	r := planResolution{fit: map[string]string{}, noted: map[string]string{}}
	if d.Plan == "" {
		return r
	}
	r.plan, r.err = s.plans.get(cfg.Plans, d.Plan, cfg.Timezone)
	if r.plan == nil {
		return r
	}
	for _, pg := range r.plan.Pages {
		if err := s.fits(cfg, d.Profile, pg.Name); err != nil {
			r.fit[pg.Name] = err.Error()
		}
		if r.plan.InRotation(pg.Name, now) {
			r.noted[pg.Name] = r.fit[pg.Name]
			if r.fit[pg.Name] != "" {
				r.skipped = append(r.skipped, pg.Name+": "+r.fit[pg.Name])
			}
		}
	}
	for _, tr := range r.plan.Triggers {
		r.noted[tr.Page] = r.fit[tr.Page]
	}
	for _, tr := range r.plan.Matching(now, values) {
		if r.fit[tr.Page] != "" {
			continue // the page does not fit; the next matching trigger may
		}
		r.trigger, r.triggerWhen, r.show, r.alert = tr.Page, conditionSummary(tr.When), tr.Show, tr.Alert
		break
	}
	return r
}

// conditionSummary names the conditions of a trigger in a short form for the
// wake timeline tooltip.
func conditionSummary(when plan.Conditions) string {
	parts := make([]string, 0, len(when))
	for _, c := range when {
		switch c.Kind() {
		case plan.ConditionTime:
			if c.From != nil && c.To != nil {
				parts = append(parts, fmt.Sprintf("time %s–%s", planClockText(*c.From), planClockText(*c.To)))
			}
		case plan.ConditionDates:
			if c.DateFrom != nil && c.DateTo != nil {
				parts = append(parts, "date "+string(*c.DateFrom)+"–"+string(*c.DateTo))
			}
		default:
			parts = append(parts, c.Value+" · "+strings.Join(c.Is, ", "))
		}
	}
	return strings.Join(parts, " + ")
}

func planClockText(c plan.Clock) string { return fmt.Sprintf("%02d:%02d", int(c)/60, int(c)%60) }

// effective returns the page order a device sees at the moment, without the
// pages that do not fit its display type.
func (r planResolution) effective(trigger string, at time.Time) []string {
	out := make([]string, 0, len(r.plan.Pages))
	for _, name := range r.plan.Effective(trigger, at) {
		if r.fit[name] == "" {
			out = append(out, name)
		}
	}
	return out
}

// resolve puts a cursor on a page of the list. A page that left the list is
// resolved by the refresh mode (ADR 0158, 0192): current keeps the page before
// the trigger, cycle the next page at the declared position, first the first
// page. A page that time removed from the rotation hands its position to the
// next declared page, also under current; a page the plan no longer lists
// falls back to the first page.
func (r planResolution) resolve(name string, pages []string, mode plan.RefreshMode, before string) string {
	if len(pages) == 0 {
		return ""
	}
	if slices.Contains(pages, name) {
		return name
	}
	switch mode {
	case plan.RefreshCurrent:
		if before != "" && slices.Contains(pages, before) {
			return before
		}
		if next := r.nextAfter(name, pages); next != "" {
			return next
		}
	case plan.RefreshCycle:
		if next := r.nextAfter(name, pages); next != "" {
			return next
		}
	}
	return pages[0]
}

// leaveTrigger picks the page a show: once trigger leaves after its first sync
// (ADR 0200). It resolves against the rotation without the trigger page, so a
// visible trigger page also gives way. The trigger page stays when it is the
// only page of the rotation.
func (r planResolution) leaveTrigger(trigger string, pages []string, mode plan.RefreshMode, before string) string {
	candidates := make([]string, 0, len(pages))
	for _, name := range pages {
		if name != trigger {
			candidates = append(candidates, name)
		}
	}
	if len(candidates) == 0 {
		return trigger
	}
	return r.resolve(trigger, candidates, mode, before)
}

// nextAfter finds the next page of the list after name in the plan's declared
// order, wrapping once. A name the plan no longer lists has no next page.
func (r planResolution) nextAfter(name string, pages []string) string {
	start := -1
	for i, pg := range r.plan.Pages {
		if pg.Name == name {
			start = i
			break
		}
	}
	if start < 0 {
		return ""
	}
	for k := 1; k <= len(r.plan.Pages); k++ {
		candidate := r.plan.Pages[(start+k)%len(r.plan.Pages)].Name
		if slices.Contains(pages, candidate) {
			return candidate
		}
	}
	return ""
}

// announceSkippedLocked updates the skip notes and logs a page that stopped
// fitting once per display type and page. Callers hold s.mu.
func (s *Server) announceSkippedLocked(d *Device, r planResolution) {
	for name, reason := range r.noted {
		key := d.Profile + "/" + name
		if reason == "" {
			delete(s.skipNotes, key)
			continue
		}
		if s.skipNotes[key] != reason {
			s.skipNotes[key] = reason
			slog.Info("page skipped for display type", "display_type", d.Profile, "page", name, "reason", reason)
		}
	}
}

// choosePlanPage applies a resolved plan under the state lock and moves the
// page cursor. Callers hold s.mu and pass the configuration snapshot of the
// request: plan loading and page reads happen before the lock (ADR 0138).
// Rendering happens later in renderPlan. buttonInput marks a wake with button
// input, which keeps the page and the trigger decision so that a trigger
// waits for the next sync (ADR 0161). timed marks a timed refresh, which is
// when a trigger with alert: refresh alerts again (ADR 0131). Button input
// keeps the trigger decision; next and previous page the extended list, a long
// press jumps to its first or last page (ADR 0158, 0170). takeQueue is false
// while the expose view is open, so a queued page waits for the next sync.
func (s *Server) choosePlanPage(res planResolution, cfg *Config, d *Device, st *deviceState, now time.Time, firstContact, timed bool, buttons []string, buttonInput, quiet, takeQueue bool, batterySamples []batterySample) planChoice {
	p, err := res.plan, res.err
	if p == nil {
		if !quiet {
			slog.Error("plan unavailable", "device", d.ID, "plan", d.Plan, "error", err)
		}
		title, text := cfg.texts().planMissing(), shorten(fmt.Sprintf("%s: %v", d.Plan, err))
		if err == nil {
			err = fmt.Errorf("plan %s missing", d.Plan)
		}
		return planChoice{title: title, text: text, err: err}
	}
	if err != nil && !quiet {
		slog.Warn("plan invalid, using the last valid version", "device", d.ID, "plan", d.Plan, "error", err)
	}
	s.announceSkippedLocked(d, res)
	base := res.effective("", now)
	if len(base) == 0 {
		title, text := cfg.texts().noFittingPage(d.Profile)
		return planChoice{title: title, text: shorten(text + " " + joinReasons(res.skipped)),
			err: fmt.Errorf("plan %s has no page for display type %s: %s", d.Plan, d.Profile, joinReasons(res.skipped))}
	}
	mode := p.ModeAt(now)
	prev := st.Trigger
	// A trigger decides on every sync without button input. A button sync
	// keeps the last decision; next and previous page the extended list
	// (ADR 0158).
	trigger := res.trigger
	if buttonInput {
		trigger = prev
	}
	if trigger != "" && res.fit[trigger] != "" {
		trigger = ""
	}
	pages := res.effective(trigger, now)
	missing := !slices.Contains(pages, st.PageName)
	// The cursor holds the page, not its index: a plan edit follows the name
	// (ADR 0133), and a page that left the list is resolved by the mode.
	st.PageName = res.resolve(st.PageName, pages, mode, st.PageBeforeTrigger)
	alert := false
	queued := ""
	if buttonInput {
		// A button ends a one-shot; the page stays where the user leaves it.
		st.TriggerShown = false
	}
	started := trigger != "" && trigger != prev
	if started && slices.Contains(base, st.PageName) && st.PageName != trigger {
		// The page this trigger displaces, for on_refresh: current.
		st.PageBeforeTrigger = st.PageName
	}
	// A show: once trigger remembers that its page still waits for the
	// restore. A button ends the one-shot; another trigger clears the
	// flag (ADR 0200).
	switch {
	case trigger == "":
		st.TriggerShown = false
	case started:
		st.TriggerShown = res.show == plan.ShowOnce
	case res.show != plan.ShowOnce:
		st.TriggerShown = false
	}
	// A spent show: once trigger no longer forces the page, so the refresh
	// mode pages the rotation again.
	force := trigger != "" && (res.show != plan.ShowOnce || started || st.TriggerShown)
	triggerDecided := false
	switch {
	case len(buttons) > 0:
		// Button roles apply in order (ADR 0042): presses made while the
		// panel was painting arrive together and only the final page is
		// rendered. A button also pages away from a trigger page.
		for _, role := range buttons {
			switch role {
			case buttonNext:
				st.PageName = nextPage(pages, st.PageName)
			case buttonPrevious:
				st.PageName = prevPage(pages, st.PageName)
			case roleFirst:
				st.PageName = pages[0]
			case roleLast:
				st.PageName = pages[len(pages)-1]
			}
		}
	case buttonInput:
		// A home press keeps the served page, also while a trigger is
		// active (ADR 0161).
	case force:
		triggerDecided = true
		if res.show == plan.ShowOnce && !started {
			if st.PageName == trigger {
				st.PageName = res.leaveTrigger(trigger, base, mode, st.PageBeforeTrigger)
			}
			st.TriggerShown = false
		} else {
			st.PageName = trigger
		}
	case timed && !firstContact && !missing:
		// Only a timed refresh pages on its own (ADR 0130); a touch or a
		// retried event never does. A page that just left the list was
		// resolved above; advancing again would skip one more page.
		switch mode {
		case plan.RefreshCycle:
			st.PageName = nextPage(pages, st.PageName)
		case plan.RefreshFirst:
			st.PageName = pages[0]
		}
	}
	// A queued page waits for this sync (ADR 0214). A page-changing button
	// cancels it, a trigger that decides the page discards it, and a timed
	// cycle applies it after the rotation step above. The page is served
	// once; the cursor stays on the rotation, so the next sync returns to
	// the plan. The text poll peeks with quiet and leaves it queued.
	if !quiet && takeQueue {
		switch {
		case len(buttons) > 0:
			dropQueuedPage(d, st, now, "page button")
		case triggerDecided:
			dropQueuedPage(d, st, now, "trigger")
		default:
			queued = takeQueuedPage(res, d, st, pages, now)
		}
	}
	st.Trigger = trigger
	if trigger == "" && prev != "" {
		// The trigger ended and hid its page again; the cursor was
		// resolved above, so its memory can go.
		st.PageBeforeTrigger = ""
	}
	if !buttonInput {
		switch res.alert {
		case plan.AlertOnce:
			alert = trigger != "" && trigger != prev
		case plan.AlertRefresh:
			alert = trigger != "" && (trigger != prev || timed)
		}
	}
	index := slices.Index(pages, st.PageName)
	if index < 0 {
		index = 0
		st.PageName = pages[0]
	}
	st.Page = index
	// A queued page is served in place of the cursor page for one sync. The
	// cursor keeps the rotation, so on_refresh continues from there.
	served, servedIndex := st.PageName, index
	if queued != "" {
		if i := slices.Index(pages, queued); i >= 0 {
			served, servedIndex = queued, i
		}
	}
	floor := cfg.minRefresh(d, st.ReportedPower)
	interval := p.Interval(now)
	if interval == 0 {
		interval = d.refresh()
	}
	timerSource := timerSourceCeiling
	if interval < floor {
		interval = floor
		timerSource = timerSourceFloor
	}
	refresh := interval
	// Wake up at the next edge instead of sleeping through it. A visibility
	// edge only counts when the page the device shows leaves the rotation
	// (ADR 0192); on_refresh: first also watches the first page of this
	// device, which leaves out the pages its display type does not fit.
	var first func(at time.Time) string
	if mode == plan.RefreshFirst {
		first = func(at time.Time) string {
			if list := res.effective("", at); len(list) > 0 {
				return list[0]
			}
			return ""
		}
	}
	if until := p.UntilNextChange(now, st.PageName, first); until > 0 && until < refresh {
		capped := max(floor, until)
		if capped < refresh {
			refresh = capped
			if capped <= floor {
				timerSource = timerSourceFloor
			} else {
				timerSource = timerSourceEdge
			}
		}
	}
	c := planChoice{page: servedIndex, pages: len(pages), name: served, refresh: refresh, interval: interval,
		timerSource: timerSource, alert: alert}
	if st.BatteryLevel == batteryWarn {
		rest := ""
		if e := estimateBatteryFrom(*st, batterySamples); e.Runtime > 0 {
			rest = runtimeText(e.Runtime, cfg.Language)
		}
		c.message, c.messageKind = cfg.texts().lowBattery(rest), "battery"
	}
	return c
}

// nextPage and prevPage walk the effective list, wrapping at its ends.
func nextPage(pages []string, name string) string {
	if len(pages) == 0 {
		return ""
	}
	i := slices.Index(pages, name)
	if i < 0 {
		return pages[0]
	}
	return pages[(i+1)%len(pages)]
}

func prevPage(pages []string, name string) string {
	if len(pages) == 0 {
		return ""
	}
	i := slices.Index(pages, name)
	if i < 0 {
		return pages[0]
	}
	return pages[(i-1+len(pages))%len(pages)]
}

// renderPlan draws the chosen page or notice outside s.mu. A broken template
// becomes a notice page so that a device is never left without an answer.
// quiet suppresses the error log for the text poll, which repeats every
// second; the next sync logs it.
func (s *Server) renderPlan(cfg *Config, d *Device, c planChoice, now time.Time, quiet bool, purpose string, trace *syncTrace) servedPage {
	if c.name == "" {
		sp := s.hint(cfg, d.Profile, c.title, c.text)
		sp.page, sp.pages = c.page, c.pages
		return sp
	}
	if cfg.Profiles[d.Profile].text() {
		text, err := s.renderText(cfg, d.Profile, c.name, now, pagePosition{index: c.page, count: c.pages}, d.ID, pluginDevice(d), purpose, trace)
		if err != nil {
			return s.pageFailed(cfg, d, c, err, quiet)
		}
		return servedPage{lines: text.Lines, scrolls: text.Scrolls, hash: hashText(text.Lines, text.Scrolls),
			name: c.name, page: c.page, pages: c.pages, refresh: c.refresh, interval: c.interval}
	}
	rp, err := s.renderPage(cfg, d.Profile, c.name, now, pagePosition{index: c.page, count: c.pages}, d, c.message, c.messageKind, purpose, trace)
	if err != nil {
		return s.pageFailed(cfg, d, c, err, quiet)
	}
	sp := s.storePage(d.Profile, c.name, rp)
	if sharedExposeRender(d.Profile, c.name, rp.key) {
		s.saveExposePreview(d.Profile, c.name, rp, cfg.Profiles[d.Profile].Levels)
	}
	sp.name, sp.page, sp.pages, sp.refresh, sp.interval = c.name, c.page, c.pages, c.refresh, c.interval
	return sp
}

// pageFailed turns a render error into a notice page; its log line says so
// instead of naming a page that was not drawn.
func (s *Server) pageFailed(cfg *Config, d *Device, c planChoice, err error, quiet bool) servedPage {
	if !quiet {
		slog.Error("page rendering failed", "device", d.ID, "page", c.name, "error", err)
	}
	sp := s.hint(cfg, d.Profile, cfg.texts().pageError(c.name), shorten(err.Error()))
	sp.page, sp.pages, sp.interval = c.page, c.pages, c.interval
	sp.err = err
	return sp
}

// shorten keeps notice texts on one short line.
func shorten(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 90 {
		s = string(r[:90]) + "…"
	}
	return s
}

// shortError keeps a rendered error readable in the devices API and the state
// file: long enough for the file name and the YAML message, short enough to
// stay on one line.
func shortError(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}
