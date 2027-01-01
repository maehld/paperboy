package paperboy

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/server/internal/builtin"
	"github.com/maehld/paperboy/server/internal/page"
	"github.com/maehld/paperboy/server/internal/stats"
	"github.com/maehld/paperboy/server/internal/widget"
)

// Server implements the device API (ADR 0042). Pages are composed from plugin
// widgets (ADR 0049) and chosen by plans. The configuration reloads from
// paperboy.yaml when the file changes (ADR 0047): handlers read the current
// configuration through config, and the plugins are reconfigured on the same
// reload.
type Server struct {
	cfg        *configLoader  // current configuration, reloaded on change (ADR 0047)
	stateDir   string         // state/ root
	devicesDir string         // state/devices/ with one file per MAC (ADR 0080)
	metrics    *metricStore   // state/metrics/ daily files (ADR 0288)
	deviceLogs *metricStore   // state/logs/devices/ daily log files (ADR 0288)
	sampler    *serverSampler // state/metrics/server/ tier sampler (ADR 0288)
	now        func() time.Time
	ctx        context.Context // lifecycle context for background checks (ADR 0062)

	mu    sync.Mutex
	state map[string]*deviceState // device key (MAC) → state
	// deviceLocks serializes the requests of one device state by its MAC key,
	// so a sync, a text poll, a register and a pairing cannot interleave
	// (ADR 0211). The map holds one entry per active state and drops it with
	// the last request, so a forgotten MAC leaves nothing behind.
	deviceLocks   map[string]*stateLock
	deviceLocksMu sync.Mutex
	// fileLocks serializes the read-check-write cycle of editor saves per
	// file path, so concurrent saves cannot both pass the hash check. The map
	// drops an entry with its last user, like the device state locks.
	fileLocks   map[string]*stateLock
	fileLocksMu sync.Mutex
	// virtual holds the state of the virtual displays, keyed by plan and
	// display type: in memory only, never in state/devices (ADR 0091).
	virtual map[string]*deviceState
	plans   *planLoader // device plans (ADR 0025)

	rendered       map[string]*renderedPage // "<profile>/<page>[/footer][/<device>]" → last render
	renderedHash   map[string]*renderedPage // content hash → render, for the page download
	previewMu      sync.Mutex
	previewClock   uint64                   // access order for the bounded preview cache
	previews       map[string]exposePreview // "<profile>/<page>" → saved page preview (ADR 0230, 0266)
	previewWriteMu sync.Mutex
	previewsDir    string // cache/previews, empty without an instance directory
	// previewPending deduplicates background preview renders; previewScanMu
	// serializes scanning all targets at startup and after a config reload.
	previewPendingMu sync.Mutex
	previewPending   map[string]bool
	previewAgain     map[string]bool
	previewScanMu    sync.Mutex
	running          atomic.Bool // Start turned on background preview refresh
	exposeThumbMu    sync.Mutex
	exposeThumbs     map[exposeThumbKey]exposeThumb // scaled previews for the expose view
	hints            map[string]hintPage            // content hash → notice page (ADR 0097 keeps its display type)
	logs             *logSeen                       // delivered device log entries (own lock)
	deviceLogMu      sync.Mutex                     // guards deviceLogRecent
	deviceLogRecent  map[string][]string            // device key → recent delivery keys for dedup
	firmware         *firmwareStore                 // OTA images (ADR 0043; own lock)
	fwNotes          map[string]string              // device ID → last logged reason for withholding an update
	pages            *pageLoader                    // pages by file, reloaded on change (own lock)
	skipNotes        map[string]string              // "<profile>/<page>" → last logged reason for skipping it
	qoiNotes         map[string]string              // page path → last logged reason for simplifying it (ADR 0088)
	pageKeyNotes     map[string]pageKeyNote         // page path → last logged reason for refusing it (ADR 0097)
	unknownNotes     map[string]time.Time           // MAC key → last log about its unclaimed registration (ADR 0137)
	widgets          *widget.Host                   // plugins and their widget cache (ADR 0049; own lock)
	download         *downloadStatus                // the release checks, one state per train (ADR 0060, 0190)

	// Runtime numbers of the operator page (ADR 0104): the named timings of
	// the device handlers, when the server started, and the CPU gauges that
	// turn the processes' cumulative CPU time into a rate between two page
	// views.
	started   time.Time
	stats     *stats.Registry
	cpuMu     sync.Mutex
	cpu       stats.Gauge
	pluginCPU map[int]*stats.Gauge
	pageMu    sync.Mutex
	pageStats pageRenderCounts
	events    serverEventCounters

	// Per-page demand and warm state (issue #711).
	warmMu    sync.Mutex
	warmPages map[string]time.Time       // warm key → next contact
	warmCells map[string]map[string]bool // warm key → demanded cell cache keys
	warmed    map[string]warmMark        // device ID → contact whose pages were warmed
}

// config returns the current configuration, reloading it from paperboy.yaml
// when the file changed (ADR 0047).
func (s *Server) config() *Config {
	return s.cfg.get()
}

// New loads the device state and prepares templates and plans. State and the
// download staging are the only directories it creates; config/ and bin/ stay
// operator-owned (ADR 0183).
func New(cfg *Config) (*Server, error) {
	if cfg.Dir == "" {
		return nil, errors.New("instance directory missing")
	}
	cfg.useDefaultLayout()
	applyConfiguredLogging(cfg)
	if err := os.MkdirAll(cfg.StateDir, 0o755); err != nil {
		return nil, err
	}
	if err := clearTmpDir(cfg.TmpDir); err != nil {
		return nil, err
	}
	devicesDir := filepath.Join(cfg.StateDir, devicesStateDirName)
	state, err := loadDeviceStates(devicesDir)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(cfg.StateDir, legacyDevicesFileName)); err == nil {
		slog.Warn("state/devices.json is no longer used; move its entries to state/devices/<MAC>.json (ADR 0080)",
			"file", filepath.Join(cfg.StateDir, legacyDevicesFileName))
	}
	for _, st := range state {
		if st != nil && st.APIKey != "" {
			registerDeviceSecret(st.APIKey)
		}
	}
	// The configuration is normalized here and then reloaded from
	// config/paperboy.yaml whenever the file changes (ADR 0047). The given
	// configuration is the last valid one; a degraded start hands over a
	// configuration without display types or devices and applies the file as
	// soon as it becomes valid.
	s := &Server{cfg: newConfigLoader(cfg), ctx: context.Background(),
		widgets:  &widget.Host{Builtin: map[string]plugin.Handler{builtin.Name: builtin.Plugin{}}},
		stateDir: cfg.StateDir, devicesDir: devicesDir, metrics: newMetricStore(cfg.StateDir),
		deviceLogs: newDeviceLogStore(cfg.StateDir),
		now:        time.Now, state: state, virtual: map[string]*deviceState{},
		plans: newPlanLoader(), rendered: map[string]*renderedPage{},
		renderedHash: map[string]*renderedPage{}, previews: map[string]exposePreview{},
		previewsDir: cfg.PreviewsDir, hints: map[string]hintPage{},
		logs: newLogSeen(), fwNotes: map[string]string{}, pages: newPageLoader(), skipNotes: map[string]string{},
		started: time.Now(), stats: stats.NewRegistry(), pluginCPU: map[int]*stats.Gauge{},
		warmPages: map[string]time.Time{}, warmCells: map[string]map[string]bool{}, warmed: map[string]warmMark{}}
	s.firmware = newFirmwareStore(cfg.FirmwareDir)
	// The host answers the built-in values from the same clock as the plan and
	// the sync, so a fixed test clock reaches them too.
	s.widgets.Now = func() time.Time { return s.now() }
	s.download = newDownloadStatus()
	s.sampler = newServerSampler(s)
	s.cfg.onReload = func() { s.events.configReloads.Add(1) }
	// A plan named in the configuration is reported when it is missing or broken
	// (ADR 0026); the device gets a notice page instead of an error, so a
	// reloaded configuration never aborts the server.
	for i := range cfg.Devices {
		d := &cfg.Devices[i]
		if d.Plan == "" {
			continue
		}
		if p, err := s.plans.get(cfg.Plans, d.Plan, cfg.Timezone); p == nil || err != nil {
			slog.Error("plan not usable", "device", d.ID, "plan", d.Plan, "error", err)
		}
	}
	s.widgets.Now = func() time.Time { return s.now() }
	s.widgets.Demand = s.pluginDemand
	s.widgets.PageDemand = s.warmPageDemand
	s.widgets.PageCells = s.warmPageCells
	s.migrateWakeEvents()
	s.migrateDeviceLogs()
	s.migrateBatteryHistory()
	s.configurePlugins(cfg)
	return s, nil
}

// Start runs the plugins, the configuration reload loop and the release checks
// until ctx is done (ADR 0047, 0049, 0060). Plugins start on first use and stop
// with ctx.
func (s *Server) Start(ctx context.Context) {
	s.ctx = ctx
	s.running.Store(true)
	s.widgets.Start(ctx)
	go s.configLoop(ctx)
	go s.downloadLoop(ctx)
	go s.warmLoop(ctx)
	go s.warmExposePreviews(ctx)
	if s.sampler == nil {
		s.sampler = newServerSampler(s)
	}
	go s.sampler.run(ctx)
}

// route is one entry of a handler table: the method and path pattern of an
// http.ServeMux together with its handler.
type route struct {
	pattern string
	handle  http.HandlerFunc
}

// deviceRoutes are what a display touches: the device API (ADR 0042) and the
// images, notice pages and firmware it downloads. They stay reachable without
// the UI password, so nothing else belongs here; TestUIDeviceRoutesStayOpen
// pins their prefixes.
func (s *Server) deviceRoutes() []route {
	return []route{
		{"POST /api/device/register", s.handleRegister},
		{"POST /api/device/sync", s.handleSync},
		{"GET /api/device/text", s.handleText},
		{"GET /pages/{profile}/{page}/{file}", s.requirePageKey(s.handleRenderedImage)},
		{"GET /hints/{file}", s.requirePageKey(s.handleHint)},
		{"GET /firmware/{file}", s.handleFirmware},
	}
}

// uiRoutes are the operator UI, the API behind its editors and the widget and
// preview endpoints they use (ADR 0066, 0070, 0071, 0076). Every entry sits
// behind the password from ui.password (ADR 0096), because the pages carry the
// instance's content: calendars, departures, the home's energy.
func (s *Server) uiRoutes() []route {
	return []route{
		{"GET /{$}", s.handleRoot},
		{"GET /ui", s.handleDashboard},
		{"GET /ui/devices", s.uiList("devices")},
		{"GET /ui/devices/{id}", s.uiObject("id", "id", s.handleDeviceEditor)},
		{"GET /ui/devices/{id}/plan", s.uiObject("id", "device", s.handlePlanView)},
		{"GET /ui/pages", s.uiList("pages")},
		{"GET /ui/pages/{name}", s.uiObject("name", "name", s.handleEditorPage)},
		{"GET /ui/plans", s.uiList("plans")},
		{"GET /ui/plans/{name}", s.uiObject("name", "name", s.handlePlanEditor)},
		{"GET /ui/display-types", s.uiList("displays")},
		{"GET /ui/display-types/{name}", s.uiObject("name", "name", s.handleDisplayEditor)},
		// The config editor edits the manifest and one plugin file at a time
		// (ADR 0184); the history view restores what Paperboy wrote.
		{"GET /ui/config", s.handleManifestEditor},
		{"POST /ui/config", s.handleManifestForm},
		{"POST /ui/config/pin-devices", s.handlePinDevices},
		{"GET /ui/config/plugins", s.handleConfigPlugins},
		{"GET /ui/config/plugins/{name}", s.handlePluginConfigEditor},
		{"POST /ui/config/plugins/{name}", s.handlePluginConfigForm},
		// The plugin detail of the Stats page: state, blobs, request counters and
		// the optional payload capture (ADR 0220).
		{"GET /ui/system/stats/plugins", s.handleStatsPlugins},
		{"GET /ui/system/stats/plugins/{name}", s.handlePluginRuntime},
		{"POST /ui/system/stats/plugins/{name}/trace", s.handlePluginTrace},
		{"GET /ui/system/stats/plugins/{name}/blobs/{blob}", s.handlePluginBlob},
		// A creation form sends its fields as the query, so these routes move the
		// new name into the path and open the editor (ADR 0152).
		{"GET /ui/pages/new", uiCreate("/ui/pages", "name")},
		{"GET /ui/plans/new", uiCreate("/ui/plans", "name")},
		{"GET /ui/devices/new", uiCreate("/ui/devices", "id")},
		{"GET /ui/display-types/new", uiCreate("/ui/display-types", "name")},
		{"GET /ui/system/plugins", s.handlePluginsPage},
		{"GET /ui/system/firmware", s.handleFirmwarePage},
		{"GET /ui/system/maintenance", s.handleMaintenance},
		{"GET /ui/system/logs", s.handleServerLogs},
		{"GET /ui/system/maintenance/history", s.handleHistory},
		{"GET /ui/system/maintenance/history/{kind}/{label}", historyRoute(s.handleHistoryObject)},
		{"POST /ui/system/maintenance/history/{kind}/{label}", historyRoute(s.handleHistoryRestore)},
		// Stats is a group of pages since issue #1002: Server, Cache, Plugins
		// and Devices (the wake timeline).
		{"GET /ui/system/stats", s.handleStats},
		{"GET /ui/system/stats/cache", s.handleStatsCache},
		{"GET /ui/system/stats/devices", s.handleWakeTimeline},
		{"GET /ui/system/about", s.handleAbout},
		{"GET /ui/playground", s.handleWidgetsPage},
		{"GET /ui/virtual", s.handleVirtual},
		{"GET /ui/virtual.js", s.handleVirtualJS},
		{"GET /ui/previews/{display}/{page}", s.handleUIPreview},
		// The virtual display has no device key, so it loads its picture
		// through these two routes (ADR 0091, 0097).
		{"GET /ui/virtual/pages/{profile}/{page}/{file}", withPageDevice(virtualDeviceID, s.handleRenderedImage)},
		{"GET /ui/virtual/hints/{file}", s.handleHint},
		{"POST /ui/virtual/sync", s.handleVirtualSync},
		{"POST /ui/virtual/reset", s.handleVirtualReset},
		{"GET /ui/editor.js", s.handleEditorJS},
		{"GET /ui/ui.css", s.handleUICSS},
		{"GET /ui/tokens.css", s.handleUITokens},
		{"GET /ui/theme.js", s.handleUIThemeJS},
		{"GET /ui/dialog.js", s.handleUIDialogJS},
		{"GET /ui/args.js", s.handleUIArgsJS},
		{"GET /ui/config-value.js", s.handleUIConfigValueJS},
		{"GET /ui/secret.js", s.handleUISecretJS},
		{"GET /ui/titlebar.js", s.handleUITitlebarJS},
		{"GET /ui/zoom.js", s.handleUIZoomJS},
		{"GET /ui/command.js", s.handleUICommandJS},
		{"GET /ui/htmx.js", s.handleUIHtmx},
		{"GET /ui/logo.svg", s.handleUILogo},
		{"GET /ui/favicon.svg", s.handleUIFavicon},
		{"GET /ui/plan-editor.js", s.handlePlanEditorJS},
		{"GET /ui/device-editor.js", s.handleDeviceEditorJS},
		{"GET /ui/display-editor.js", s.handleDisplayEditorJS},
		{"GET /ui/fonts/dotgothic16-latin.woff2", s.handleUIFont},
		{"POST /ui/system/maintenance/delete", s.handleMaintenanceDelete},
		{"POST /ui/system/maintenance/check", s.handleMaintenanceCheck},
		{"POST /ui/system/maintenance/job", s.handleMaintenanceJob},
		{"GET /api/profiles", s.handleProfiles},
		{"GET /api/plugins", s.handlePlugins},
		{"GET /api/devices", s.handleDevices},
		{"DELETE /api/state/devices/{mac}", s.handleForgetDeviceState},
		{"POST /api/state/devices/{mac}/pair", s.handlePairDevice},
		{"GET /api/preview/{display}/{page}", s.handlePreview},
		{"GET /api/widget/{plugin}/{widget}", s.handleWidget},
		{"GET /api/widget/{plugin}/{widget}/fit", s.handleWidgetFit},
		// The config editor and the history restore (ADR 0184).
		{"GET /api/config", s.handleConfig},
		{"PUT /api/config", s.handleSaveConfig},
		{"GET /api/config/plugins", s.handlePluginConfigs},
		{"GET /api/config/plugins/{name}", s.handlePluginConfig},
		{"PUT /api/config/plugins/{name}", s.handleSavePluginConfig},
		{"DELETE /api/config/plugins/{name}", s.handleDeletePluginConfig},
		// Page and plan editing (ADR 0066, ADR 0073, ADR 0110).
		{"GET /api/pages", s.handlePages},
		{"GET /api/pages/{name}", s.handlePage},
		{"PUT /api/pages/{name}", s.handleSavePage},
		{"DELETE /api/pages/{name}", s.handleDeletePage},
		{"POST /api/pages/{name}/rename", s.handleRenamePage},
		{"POST /api/pages/{name}/copy", s.handleCopyPage},
		{"GET /api/plans", s.handlePlans},
		{"GET /api/plans/{name}", s.handlePlan},
		{"PUT /api/plans/{name}", s.handleSavePlan},
		{"DELETE /api/plans/{name}", s.handleDeletePlan},
		{"POST /api/plans/{name}/rename", s.handleRenamePlan},
		// Device files (ADR 0070).
		{"GET /api/devices/{id}", s.handleDevice},
		{"GET /api/devices/{id}/image", s.handleDeviceImage},
		{"POST /api/devices/{id}/alert", s.handleDeviceAlert},
		{"POST /api/devices/{id}/queue", s.handleDeviceQueue},
		{"POST /api/devices/{id}/queue/clear", s.handleDeviceQueueClear},
		{"PUT /api/devices/{id}", s.handleSaveDevice},
		{"DELETE /api/devices/{id}", s.handleDeleteDevice},
		{"POST /api/devices/{id}/rename", s.handleRenameDevice},
		// Display type files (ADR 0071).
		{"GET /api/displays", s.handleDisplays},
		{"GET /api/displays/{name}", s.handleDisplay},
		{"PUT /api/displays/{name}", s.handleSaveDisplay},
		{"DELETE /api/displays/{name}", s.handleDeleteDisplay},
		{"POST /api/displays/{name}/rename", s.handleRenameDisplay},
		{"POST /api/preview/{display}", s.handleDraftPreview},
		{"POST /api/displays/{name}/status-bar-preview", s.handleDisplayStatusBarPreview},
	}
}

func (s *Server) newMux(routes []route) *http.ServeMux {
	mux := http.NewServeMux()
	for _, r := range routes {
		mux.HandleFunc(r.pattern, s.wrapDeadline(routeDeadline(r.pattern), r.handle))
	}
	return mux
}

// Handler serves the device API and the operator UI under one origin. The route
// tables keep the two apart (ADR 0096): the UI mux decides which side a request
// belongs to, and only the UI side is wrapped in the password check. A new UI
// route is therefore protected by construction, and a route can only be open
// when it is listed in deviceRoutes.
func (s *Server) Handler() http.Handler {
	uiMux := s.newMux(s.uiRoutes())
	ui := s.requireUI(uiMux)
	devices := s.newMux(s.deviceRoutes())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Every answer refuses framing and content sniffing (ADR 0136): a
		// framed UI would send same-origin writes and pass the CSRF check.
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if uiRequest(uiMux, r) {
			ui.ServeHTTP(w, r)
			return
		}
		devices.ServeHTTP(w, r)
	})
}

// uiRequest reports whether the UI table owns r. A request whose method no UI
// route accepts still belongs to the UI (it answers 405 once the password is
// right) instead of falling through to the device API's 404.
func uiRequest(ui *http.ServeMux, r *http.Request) bool {
	if _, pattern := ui.Handler(r); pattern != "" {
		return true
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return false
	}
	probe := *r
	probe.Method = http.MethodGet
	_, pattern := ui.Handler(&probe)
	return pattern != ""
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

type profileInfo struct {
	Name string `json:"name"`
	Profile
}

func (s *Server) handleProfiles(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	s.mu.Lock()
	defer s.mu.Unlock()
	list := []profileInfo{}
	for name, p := range cfg.Profiles {
		list = append(list, profileInfo{Name: name, Profile: p})
	}
	writeJSON(w, http.StatusOK, profilesAnswer{Profiles: list})
}

// profilesAnswer is the body of GET /api/profiles.
type profilesAnswer struct {
	Profiles []profileInfo `json:"profiles"`
}

// devicesAnswer is the body of GET /api/devices.
type devicesAnswer struct {
	Devices []deviceAPIInfo `json:"devices"`
}

// macAnswer confirms that state was forgotten; the MAC names the display in a
// form an operator recognises.
type macAnswer struct {
	MAC string `json:"mac"`
}

type deviceInfo struct {
	ID      string `json:"id"`
	Type    string `json:"protocol"`
	MAC     string `json:"mac,omitempty"`
	Profile string `json:"display_type"`
	Plan    string `json:"plan,omitempty"`
	// The state stays in memory for the dashboard; the API answer is the
	// explicit deviceAPIInfo below, so a new state field cannot leak (ADR 0140).
	deviceState       `json:"-"`
	batterySamples    []batterySample // state/metrics hours, loaded outside the state lock
	Registered        bool            `json:"registered"`
	Status            string          `json:"status"`                       // ok, late, never or unregistered
	LastPageURL       string          `json:"last_page_url,omitempty"`      // UI route for the last served image (ADR 0097)
	FirmwareAvailable string          `json:"firmware_available,omitempty"` // newest image for the hardware (ADR 0043)
	FirmwareStatus    string          `json:"firmware_status"`              // current, offered, available, failed, held or none
	Power             string          `json:"power"`                        // effective power source: battery or mains (ADR 0051)
	Problem           string          `json:"problem,omitempty"`            // why the device cannot sync, e.g. a missing display type (ADR 0079)
}

// apiHistoryWindow is the part of the battery history that GET /api/devices
// lists. The state keeps a month for the device editor.
const apiHistoryWindow = 7 * 24 * time.Hour

// deviceAPIInfo is what GET /api/devices answers. The explicit field list keeps
// the pairing secrets and the API key out, whatever the state gains later
// (ADR 0140).
type deviceAPIInfo struct {
	ID                string          `json:"id"`
	Type              string          `json:"protocol"`
	MAC               string          `json:"mac,omitempty"`
	Profile           string          `json:"display_type"`
	Plan              string          `json:"plan,omitempty"`
	Registered        bool            `json:"registered"`
	Status            string          `json:"status"`
	LastPageURL       string          `json:"last_page_url,omitempty"`
	FirmwareAvailable string          `json:"firmware_available,omitempty"`
	FirmwareStatus    string          `json:"firmware_status"`
	Power             string          `json:"power"`
	Problem           string          `json:"problem,omitempty"`
	Page              int             `json:"page,omitempty"`
	PageName          string          `json:"page_name,omitempty"`
	FirstSeen         time.Time       `json:"first_seen,omitzero"`
	LastSeen          time.Time       `json:"last_seen,omitzero"`
	ClientIP          string          `json:"client_ip,omitempty"`
	BatteryVoltage    string          `json:"battery_voltage,omitempty"`
	BatteryPercent    *float64        `json:"battery_percent,omitempty"`
	BatteryMAH        *float64        `json:"battery_mah,omitempty"`
	BatteryMA         *float64        `json:"battery_ma,omitempty"`
	BatteryCharging   *bool           `json:"battery_charging,omitempty"`
	RSSI              string          `json:"rssi,omitempty"`
	Firmware          string          `json:"firmware,omitempty"`
	Hardware          string          `json:"hardware,omitempty"`
	WakeReason        string          `json:"wake_reason,omitempty"`
	BatteryLevel      string          `json:"battery_level,omitempty"`
	Trigger           string          `json:"trigger,omitempty"`
	Charge            *chargeEpisode  `json:"charge,omitempty"`
	LastCharge        *chargeEpisode  `json:"last_charge,omitempty"`
	BatteryHistory    []batterySample `json:"battery_history,omitempty"`
	ReportedPower     string          `json:"reported_power,omitempty"`
	TouchReported     bool            `json:"reported_touch,omitempty"`
	PairedAt          time.Time       `json:"paired_at,omitzero"`
	LastPage          string          `json:"last_page,omitempty"`
	LastPageKind      string          `json:"last_page_kind,omitempty"`
	LastPageHash      string          `json:"last_page_hash,omitempty"`
	LastPages         int             `json:"last_pages,omitempty"`
	ScrollHash        string          `json:"scroll_hash,omitempty"`
	LastPageTime      time.Time       `json:"last_page_time,omitzero"`
	LastRefresh       int             `json:"last_refresh,omitempty"`
	LastInterval      int             `json:"last_interval,omitempty"`
	LastError         string          `json:"last_error,omitempty"`
	LastStale         string          `json:"last_stale,omitempty"`
	LastText          []string        `json:"last_text,omitempty"`
	LastEventID       int64           `json:"last_event_id,omitempty"`
	FirmwarePending   bool            `json:"firmware_pending,omitempty"`
	FirmwareFailures  int             `json:"firmware_failures,omitempty"`
}

// api returns the fields that the devices API exposes.
func (d deviceInfo) api() deviceAPIInfo {
	st := d.deviceState
	samples := d.batterySamples
	if len(samples) == 0 {
		samples = legacyBatterySamples(st)
	}
	// The store keeps a month for the editor, but the list keeps the last week
	// that it carried before the history grew (ADR 0198).
	return deviceAPIInfo{
		ID: d.ID, Type: d.Type, MAC: d.MAC, Profile: d.Profile, Plan: d.Plan,
		Registered: d.Registered, Status: d.Status, LastPageURL: d.LastPageURL,
		FirmwareAvailable: d.FirmwareAvailable, FirmwareStatus: d.FirmwareStatus,
		Power: d.Power, Problem: d.Problem,
		Page: st.Page, PageName: st.PageName, FirstSeen: st.FirstSeen, LastSeen: st.LastSeen,
		ClientIP: st.ClientIP, BatteryVoltage: st.BatteryVoltage, BatteryPercent: st.BatteryPercent,
		BatteryMAH: st.BatteryMAH, BatteryMA: st.BatteryMA, BatteryCharging: st.BatteryCharging,
		RSSI: st.RSSI, Firmware: st.Firmware, Hardware: st.Hardware, WakeReason: st.WakeReason,
		BatteryLevel: st.BatteryLevel, Trigger: st.Trigger, Charge: st.Charge, LastCharge: st.LastCharge,
		BatteryHistory: recentHistory(samples, apiHistoryWindow), ReportedPower: st.ReportedPower, TouchReported: st.TouchReported,
		PairedAt: st.PairedAt, LastPage: st.LastPage, LastPageKind: st.LastPageKind,
		LastPageHash: st.LastPageHash, LastPages: st.LastPages, ScrollHash: st.ScrollHash,
		LastPageTime: st.LastPageTime, LastRefresh: st.LastRefresh, LastInterval: st.LastInterval,
		LastError: st.LastError, LastStale: st.LastStale, LastText: st.LastText, LastEventID: st.LastEventID,
		FirmwarePending: st.FirmwarePending, FirmwareFailures: st.FirmwareFailures,
	}
}

func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	infos := s.deviceInfos()
	list := make([]deviceAPIInfo, len(infos))
	for i, info := range infos {
		list[i] = info.api()
	}
	writeJSON(w, http.StatusOK, devicesAnswer{Devices: list})
}

// lastImagePath is the UI route that serves the last image a device received
// (ADR 0040, 0097).
func lastImagePath(id string) string {
	return "/api/devices/" + url.PathEscape(id) + "/image"
}

// handleDeviceImage serves the last image a device received. The page routes
// ask for the device key (ADR 0097) and the operator's browser has no key, so
// the dashboard reads the last served image through the UI instead of falling
// back to a live preview.
func (s *Server) handleDeviceImage(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	var device *Device
	for i := range cfg.Devices {
		if cfg.Devices[i].ID == r.PathValue("id") {
			device = &cfg.Devices[i]
			break
		}
	}
	if device == nil {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	var data []byte
	var hash, kind, page string
	if st := s.state[device.stateKey()]; st != nil {
		hash, kind, page = st.LastPageHash, st.LastPageKind, st.LastPage
	}
	switch {
	case kind == "page" && page != "":
		if rp := s.renderedPageLocked(device.Profile, page, device.ID, hash); rp != nil {
			data = rp.data
		}
	default:
		if hp, ok := s.hints[hash]; ok && hp.profile == device.Profile {
			data = hp.data
		}
	}
	s.mu.Unlock()
	if data == nil {
		http.NotFound(w, r)
		return
	}
	// The dashboard names the hash in the URL, and the picture behind a hash
	// never changes: the browser keeps it, so a tick of the self-updating page
	// fetches nothing (ADR 0106). Any other request stays uncached, as before.
	if h := r.URL.Query().Get("h"); h != "" && h == hash {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	writePNG(w, data)
}

// handleForgetDeviceState deletes the state file of one MAC, so hardware the
// operator no longer needs disappears from the device editor (ADR 0080). A
// configured device loses its key and registers again on its next sync.
func (s *Server) handleForgetDeviceState(w http.ResponseWriter, r *http.Request) {
	key, err := deviceStateKey(r.PathValue("mac"))
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid MAC address")
		return
	}
	if err := s.forgetDeviceState(key); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "%v", err)
		return
	}
	slog.Info("device state forgotten", "mac", formatStateKey(key))
	writeJSON(w, http.StatusOK, macAnswer{MAC: formatStateKey(key)})
}

// deviceInfos builds the device list for the devices API and the dashboard.
// The firmware directory is read after the state lock is released.
func (s *Server) deviceInfos() []deviceInfo {
	cfg := s.config()
	s.mu.Lock()
	now := s.now()
	list := []deviceInfo{}
	devices := make([]Device, 0, len(cfg.Devices))
	for _, d := range cfg.Devices {
		info := deviceInfo{ID: d.ID, Type: d.Type, MAC: d.MAC, Profile: d.Profile, Plan: d.Plan, Problem: d.Problem}
		if st := s.state[d.stateKey()]; st != nil {
			info.deviceState = st.clone()
			info.Registered = st.APIKey != ""
		}
		info.Status = deviceStatus(d, info.deviceState, now)
		info.Power = cfg.power(&d, info.ReportedPower)
		// Rendered images live in memory only: after a restart the stored
		// hash points nowhere, so the URL is left out instead of a dead link.
		// Page downloads carry the device key (ADR 0097), so the card links the
		// UI's own route for the last served image (ADR 0040).
		if info.LastPageHash != "" && !cfg.Profiles[d.Profile].text() {
			if info.LastPageKind == "page" && info.LastPage != "" {
				if rp := s.renderedPageLocked(d.Profile, info.LastPage, d.ID, info.LastPageHash); rp != nil {
					info.LastPageURL = lastImagePath(d.ID)
				}
			} else if hp, ok := s.hints[info.LastPageHash]; ok && hp.profile == d.Profile {
				info.LastPageURL = lastImagePath(d.ID)
			}
		}
		list = append(list, info)
		devices = append(devices, d)
	}
	s.mu.Unlock()
	for i := range list {
		key := devices[i].stateKey()
		list[i].batterySamples = s.batterySamplesFor(key, list[i].deviceState)
	}
	images := map[string]*firmwareImage{}
	for i := range list {
		hw := list[i].Hardware
		family := list[i].FirmwareFamily
		key := hw + "\x00" + family + "\x00" + devices[i].FirmwarePin
		img, ok := images[key]
		if !ok {
			img, _ = s.firmware.latest(hw, family, devices[i].FirmwarePin)
			images[key] = img
		}
		if img != nil {
			list[i].FirmwareAvailable = img.Version
		}
		list[i].FirmwareStatus = firmwareStatus(devices[i], list[i].deviceState, img)
	}
	return list
}

// deviceStatus summarizes the last contact. Devices deep-sleep between syncs,
// so "ok" only means the last sync is not overdue: it may be twice the
// reported refresh old before a device counts as "late".
func deviceStatus(d Device, st deviceState, now time.Time) string {
	if st.APIKey == "" {
		return "unregistered"
	}
	if st.LastSeen.IsZero() {
		return "never"
	}
	interval := time.Duration(st.LastRefresh) * time.Second
	if interval <= 0 {
		interval = d.refresh()
	}
	if now.Sub(st.LastSeen) <= 2*interval {
		return "ok"
	}
	return "late"
}

// stateLocked returns the state of a device key (its MAC), creating it if
// needed; callers hold s.mu.
func (s *Server) stateLocked(key string) *deviceState {
	st := s.state[key]
	if st == nil {
		st = &deviceState{}
		s.state[key] = st
	}
	return st
}

// stateSnapshotLocked serializes one device's state; callers hold s.mu and
// write the result with saveState after unlocking, so that a slow disk cannot
// block other requests.
func (s *Server) stateSnapshotLocked(st *deviceState) []byte {
	if st == nil {
		return nil
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		slog.Error("failed to encode device state", "error", err)
		return nil
	}
	return data
}

// lock takes the state lock and records how long the request had to wait for
// it; on the runtime page that is the time one request spends behind another
// (ADR 0104).
func (s *Server) lock(name string) {
	start := time.Now()
	s.mu.Lock()
	s.stats.Observe(name, time.Since(start))
}

// lockDevice serializes the requests of one device and returns the state
// generation the request started with. The bearer key names the device before
// the state lock; a request without a known key fails later and needs no lock.
// The caller must call the returned function.
func (s *Server) lockDevice(cfg *Config, r *http.Request) (func(), uint64) {
	s.mu.Lock()
	d, st := s.deviceByKeyLocked(r, cfg)
	s.mu.Unlock()
	if d == nil || st == nil {
		return func() {}, 0
	}
	return s.lockState(d.stateKey()), st.Generation
}

// stateLock is a refcounted mutex for one device state or editor file: the
// count keeps an entry until its last user leaves.
type stateLock struct {
	mu   sync.Mutex
	refs int
}

// lockState serializes the requests of one device state by its MAC key. A
// request never holds it while it waits for the state lock in the opposite
// order: device lock first, state lock second.
func (s *Server) lockState(key string) func() {
	if key == "" {
		return func() {}
	}
	s.deviceLocksMu.Lock()
	if s.deviceLocks == nil {
		s.deviceLocks = map[string]*stateLock{}
	}
	lock := s.deviceLocks[key]
	if lock == nil {
		lock = &stateLock{}
		s.deviceLocks[key] = lock
	}
	lock.refs++
	s.deviceLocksMu.Unlock()
	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()
		s.deviceLocksMu.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(s.deviceLocks, key)
		}
		s.deviceLocksMu.Unlock()
	}
}

// saveState persists the state of one device; call it without the lock.
func (s *Server) saveState(key string, data []byte) {
	if data == nil || key == "" {
		return
	}
	if err := writeStateFile(deviceStateFile(s.devicesDir, key), data); err != nil {
		slog.Error("failed to store device state", "device", key, "error", err)
	}
}

func newAPIKey() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// handlePreview composes a page as PNG (or text for text displays), so a
// layout can be checked without a device. An optional device=<id> names the
// device the page is drawn for, so its status widgets show real values; without
// it a preview shows the sample device of ADR 0123.
func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	// The preview shows a page of the instance (ADR 0096): no shared cache may
	// keep it.
	w.Header().Set("Cache-Control", "no-store")
	display, name := r.PathValue("display"), r.PathValue("page")
	self := r.URL.Query().Get("device")
	cfg := s.config()
	p, ok := cfg.Profiles[display]
	if !ok {
		http.NotFound(w, r)
		return
	}
	now := s.now()
	if v := r.URL.Query().Get("at"); v != "" {
		loc := cfg.Timezone
		if loc == nil {
			loc = time.Local
		}
		t, err := time.ParseInLocation(atLayout, v, loc)
		if err != nil {
			http.Error(w, fmt.Sprintf("at: expected %s, got %q", atLayout, v), http.StatusBadRequest)
			return
		}
		now = t
	}
	if p.text() {
		text, err := s.renderText(cfg, display, name, now, pagePosition{index: 0, count: 1}, self, nil, "preview", nil)
		if errors.Is(err, page.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			slog.Error("page preview failed", "display", display, "page", name, "error", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte(strings.Join(text.Lines, "\n") + "\n"))
		return
	}
	dev := devicesByID(cfg)[self]
	if dev == nil && self != "" {
		// Keep an unknown ?device= as a device without a file: the status stays
		// empty instead of showing the sample device.
		dev = &Device{ID: self}
	}
	rp, err := s.renderPage(cfg, display, name, now, pagePosition{index: 0, count: 1}, dev, "", "", "preview", nil)
	if errors.Is(err, page.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("page preview failed", "display", display, "page", name, "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writePNG(w, rp.data)
}

// withPageDevice marks a UI request as the virtual display, so it may read
// the device-scoped renders drawn for that virtual device.
func withPageDevice(id string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r.WithContext(context.WithValue(r.Context(), pageDeviceKey{}, id)))
	}
}

// handleRenderedImage serves a page rendered from a template. The hash names
// the bytes, so a device-scoped page keeps its own render (ADR 0115); the
// render must belong to the requested display type, page and device (ADR 0097).
func (s *Server) handleRenderedImage(w http.ResponseWriter, r *http.Request) {
	hash, ok := strings.CutSuffix(r.PathValue("file"), ".png")
	if !ok {
		http.NotFound(w, r)
		return
	}
	profile, page := r.PathValue("profile"), r.PathValue("page")
	s.mu.Lock()
	rp := s.renderedPageLocked(profile, page, pageDevice(r), hash)
	s.mu.Unlock()
	if rp == nil {
		http.NotFound(w, r)
		return
	}
	s.writePageImage(w, r, rp.data)
}

// handleHint serves notice pages such as "Plan fehlt".
func (s *Server) handleHint(w http.ResponseWriter, r *http.Request) {
	key, ok := strings.CutSuffix(r.PathValue("file"), ".png")
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	hp := s.hints[key]
	if hp.data != nil {
		hp.used = time.Now()
		s.hints[key] = hp
	}
	s.mu.Unlock()
	if hp.data == nil {
		http.NotFound(w, r)
		return
	}
	s.writePageImage(w, r, hp.data)
}

// qoiLimit is the largest page a firmware reads, and it has to agree with the
// buffer the firmware allocates: a larger answer is truncated, which makes the
// device keep its old picture. The 800x480 panels read 512 KiB and cannot
// exceed 384 KB because a paletted page costs at most one QOI byte per pixel;
// the E1003 reads 1 MiB (its pages are 190-205 KB, a dithered photograph about
// 1.5 MB and therefore simplified). A page above the limit is simplified here
// (ADR 0088, 0105).
const qoiLimit = 1024 * 1024

// writePageImage serves a rendered page as PNG (browsers, the dashboard) or, on
// ?format=qoi, as QOI for the firmware, which decodes that far faster
// (ADR 0072). The device's shown hash stays the hash of the PNG, so the
// encoding is the device's business only, including a page that had to be
// simplified to fit the firmware's buffer (ADR 0088).
func (s *Server) writePageImage(w http.ResponseWriter, r *http.Request, data []byte) {
	if r.URL.Query().Get("format") != "qoi" {
		writePNG(w, data)
		return
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		slog.Error("qoi encoding failed", "error", err)
		writePNG(w, data)
		return
	}
	qoi := qoiWithin(img, qoiLimit)
	s.noteQOI(r.URL.Path, qoi)
	w.Header().Set("Content-Type", "image/qoi")
	w.Header().Set("Content-Length", strconv.Itoa(len(qoi.data)))
	w.Write(qoi.data)
}

// noteQOI reports a page that Paperboy could not send as it is, once per page
// and reduction.
func (s *Server) noteQOI(path string, qoi qoiResult) {
	note := qoi.note
	if !qoi.fits {
		note = "does not fit the buffer even without dither"
	}
	if note == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.qoiNotes == nil {
		s.qoiNotes = map[string]string{}
	}
	if s.qoiNotes[path] == note {
		return
	}
	s.qoiNotes[path] = note
	if !qoi.fits {
		slog.Error("page is too large as QOI for the firmware", "page", path, "bytes", len(qoi.data), "limit", qoiLimit)
		return
	}
	slog.Warn("page sent simplified for the firmware", "page", path, "bytes", len(qoi.data), "reduction", note)
}

func writePNG(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}
