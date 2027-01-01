package paperboy

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Maintenance is where Paperboy deletes what it no longer needs (ADR 0154): the
// files of the two inventories, the state of devices that have no device file
// and the editor backups of objects that are gone. Every action previews first
// and touches nothing outside plugins/, firmware/ and state/.

//go:embed ui/maintenance.html
var maintenanceTemplate string

var maintenanceTmpl = pageTemplate("maintenance", maintenanceTemplate, nil)

// staleDeviceAge is how long the state of a device without a device file stays.
// A device that registers is unclaimed for a while and must keep its state
// until the operator claims it (ADR 0080), so only old entries go.
const staleDeviceAge = 30 * 24 * time.Hour

// maintenanceView is the cleanup page: what can go, and what the last action
// removed.
type maintenanceView struct {
	Version    string
	GoVersion  string
	Nav        []navItem // the rail, with the active section (ADR 0152)
	Breadcrumb []crumb   // the path to this page
	FileHint   string
	Self       string // this page's URI

	Preview string // which cleanup is open: "", "inventory", "devices" or "backups"
	Notice  string // result of the last action, empty before one
	Error   string // why the last action failed, empty when it worked

	Inventory inventorySection
	Devices   deviceSection
	Backups   backupSection
	Checks    []maintenanceCheck
	CheckOn   bool // paperboy.yaml has a download section
	Prunes    []maintenancePrune
	Sampler   string // last server sampler run
}

// maintenancePrune is one retention job with a Run Now action.
type maintenancePrune struct {
	Kind, Label, Detail, Schedule string
}

// maintenanceCheck is one release train on the maintenance page. Each train
// keeps its own state and runs alone (ADR 0190).
type maintenanceCheck struct {
	Key       string // plugins, firmware or paperboy
	Label     string
	Running   bool
	LastCheck string
	LastOK    string
	Error     string
	Interval  string
	Channel   string
	Bundle    string
	Hint      string
	HintURL   string
	Detail    string
	DetailURL string
}

// inventorySection is the state of plugins/ and firmware/ and what a prune
// would delete (ADR 0090).
type inventorySection struct {
	Plugins  string // "7 files, 82 MB"
	Firmware string
	Files    []pruneFile // what the preview lists
	Kept     int         // files the prune keeps
	Token    string      // binds the delete button to this list
}

// deviceSection is the state directory: one file per MAC, including the
// unclaimed hardware that the dashboard offers to claim (ADR 0080).
type deviceSection struct {
	States  int           // state files in total
	Orphans []staleDevice // without a device file, unseen for staleDeviceAge
	Age     string        // staleDeviceAge as the page says it
	Token   string        // binds the delete button to this list
}

// staleDevice is one state entry the cleanup would drop.
type staleDevice struct {
	Key      string // file name in state/devices/, the MAC without separators
	MAC      string
	Hardware string
	SeenText string // when it was last seen
}

// backupSection is state/history: up to historyRetention versions per object.
type backupSection struct {
	Dirs    int            // history directories in total
	Orphans []orphanBackup // directories whose object no longer exists
	Token   string         // binds the delete button to this list
}

// orphanBackup is one backup directory that no object uses anymore.
type orphanBackup struct {
	Kind   string // pages, plans, devices or displays
	Label  string // the object name
	Files  int    // copies in the directory
	Size   string // their size
	Newest string // when the newest copy was written
}

// handleMaintenance shows the cleanup page and its previews.
func (s *Server) handleMaintenance(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	loc := timezoneOf(cfg)
	version, goVersion := editorVersion(cfg)
	v := maintenanceView{Version: version, GoVersion: goVersion, Self: r.URL.RequestURI(),
		Nav:        navFor("Maintenance"),
		Breadcrumb: crumbPath(crumb{Label: "Maintenance"}),
		Preview:    r.URL.Query().Get("preview")}
	v.Inventory = s.inventorySection(cfg)
	v.Devices = s.deviceSection(cfg, s.now(), loc)
	v.Backups = s.backupSection(cfg, s.now(), loc)
	v.Checks, v.CheckOn = s.maintenanceChecks(cfg, s.now(), loc)
	v.Prunes = []maintenancePrune{
		{Kind: "server-logs", Label: "Log prune · Server logs", Detail: "state/logs/server", Schedule: "on new day · keep 7 days"},
		{Kind: "device-logs", Label: "Log prune · Device logs", Detail: "state/logs/devices", Schedule: "on new day · keep 28 days"},
		{Kind: "metrics", Label: "Metric prune · Metrics", Detail: "state/metrics", Schedule: "on new day · per stream"},
	}
	if last := s.samplerLastRun(); !last.IsZero() {
		v.Sampler = downloadTime(last, s.now(), loc)
	} else {
		v.Sampler = "–"
	}
	if done := r.URL.Query().Get("done"); done != "" {
		v.Notice = maintenanceNotice(done, r.URL.Query().Get("removed"), r.URL.Query().Get("failed"))
	} else if check := r.URL.Query().Get("check"); check != "" {
		v.Notice = "Release check started: " + trainLabel(train(check))
	} else if pruned := r.URL.Query().Get("pruned"); pruned != "" {
		v.Notice = maintenancePruneNotice(pruned, r.URL.Query().Get("files"))
	}
	v.Error = r.URL.Query().Get("error")
	if cfg.degraded && v.Error == "" {
		v.Error = maintenanceDegradedReason
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := maintenanceTmpl.Execute(w, v); err != nil {
		slog.Error("maintenance page rendering failed", "error", err)
	}
}

// inventorySection counts the two inventories and, when the page asks for it,
// lists what the prune would delete.
func (s *Server) inventorySection(cfg *Config) inventorySection {
	pluginFiles, pluginBytes, firmwareFiles, firmwareBytes := inventorySummary(cfg)
	remove, kept := s.prunePlan(cfg)
	entries := make([]string, len(remove))
	for i, f := range remove {
		entries[i] = f.Train + "\x00" + f.File
	}
	return inventorySection{
		Plugins:  inventoryText(pluginFiles, pluginBytes),
		Firmware: inventoryText(firmwareFiles, firmwareBytes),
		Files:    remove,
		Kept:     kept,
		Token:    maintenanceToken("inventory", entries),
	}
}

// deviceSection counts the state files and lists the ones that are old and
// unclaimed. Deletion goes through forgetDeviceState, so the running server
// drops them from memory too.
func (s *Server) deviceSection(cfg *Config, now time.Time, loc *time.Location) deviceSection {
	section := deviceSection{Age: daysText(staleDeviceAge)}
	s.mu.Lock()
	section.States = len(s.state)
	s.mu.Unlock()
	for _, u := range s.unclaimedDevices(cfg) {
		seen := u.LastSeen
		if seen.IsZero() {
			seen = u.FirstSeen
		}
		if seen.IsZero() || now.Sub(seen) < staleDeviceAge {
			continue
		}
		section.Orphans = append(section.Orphans, staleDevice{Key: u.Key, MAC: u.MAC,
			Hardware: u.Hardware, SeenText: agoText(seen, now)})
	}
	seen := map[string]bool{}
	for _, u := range section.Orphans {
		seen[u.Key] = true
	}
	s.mu.Lock()
	live := make(map[string]bool, len(s.state)+len(cfg.Devices))
	for key := range s.state {
		live[key] = true
	}
	s.mu.Unlock()
	for i := range cfg.Devices {
		if key := cfg.Devices[i].stateKey(); key != "" {
			live[key] = true
		}
	}
	var storeKeys []string
	for _, root := range []string{
		filepath.Join(cfg.StateDir, stateMetricsDirName, metricDeviceDir),
		filepath.Join(cfg.StateDir, stateLogsDirName, metricDeviceDir),
	} {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			key := strings.ToUpper(entry.Name())
			if !validStateKey(key) || live[key] || seen[key] {
				continue
			}
			seen[key] = true
			storeKeys = append(storeKeys, key)
		}
	}
	sort.Strings(storeKeys)
	for _, key := range storeKeys {
		section.Orphans = append(section.Orphans, staleDevice{
			Key: key, MAC: formatStateKey(key), Hardware: "store", SeenText: "–"})
	}
	entries := make([]string, len(section.Orphans))
	for i, u := range section.Orphans {
		entries[i] = u.Key
	}
	section.Token = maintenanceToken("devices", entries)
	return section
}

// backupSection finds the backup directories whose object is gone: a deleted
// page, plan, device or display type leaves its copies behind.
func (s *Server) backupSection(cfg *Config, now time.Time, loc *time.Location) backupSection {
	root := cfg.HistoryDir
	section := backupSection{}
	kinds := map[string]string{
		historyPages:    cfg.Pages,
		historyPlans:    cfg.Plans,
		historyDevices:  cfg.DevicesDir,
		historyDisplays: cfg.DisplaysDir,
		historyPlugins:  cfg.PluginConfigDir,
	}
	dirs, err := os.ReadDir(root)
	if err != nil {
		return section
	}
	for _, kindDir := range dirs {
		dir, ok := kinds[kindDir.Name()]
		if !kindDir.IsDir() || !ok {
			continue
		}
		labels, err := os.ReadDir(filepath.Join(root, kindDir.Name()))
		if err != nil {
			continue
		}
		for _, labelDir := range labels {
			if !labelDir.IsDir() {
				continue
			}
			section.Dirs++
			dirPath := filepath.Join(root, kindDir.Name(), labelDir.Name())
			if _, err := os.Stat(filepath.Join(dir, labelDir.Name()+".yaml")); err == nil {
				continue
			}
			copies, err := os.ReadDir(dirPath)
			if err != nil {
				continue
			}
			orphan := orphanBackup{Kind: kindDir.Name(), Label: labelDir.Name()}
			var bytes int64
			var newest time.Time
			for _, c := range copies {
				if c.IsDir() || !strings.HasSuffix(c.Name(), ".yaml") {
					continue
				}
				info, err := c.Info()
				if err != nil {
					continue
				}
				orphan.Files++
				bytes += info.Size()
				if info.ModTime().After(newest) {
					newest = info.ModTime()
				}
			}
			orphan.Size, orphan.Newest = byteText(bytes), downloadTime(newest, now, loc)
			section.Orphans = append(section.Orphans, orphan)
		}
	}
	sort.Slice(section.Orphans, func(i, j int) bool {
		if section.Orphans[i].Kind != section.Orphans[j].Kind {
			return section.Orphans[i].Kind < section.Orphans[j].Kind
		}
		return section.Orphans[i].Label < section.Orphans[j].Label
	})
	entries := make([]string, len(section.Orphans))
	for i, old := range section.Orphans {
		entries[i] = old.Kind + "\x00" + old.Label
	}
	section.Token = maintenanceToken("backups", entries)
	return section
}

// maintenanceChecks builds the release-check rows for the three trains.
func (s *Server) maintenanceChecks(cfg *Config, now time.Time, loc *time.Location) ([]maintenanceCheck, bool) {
	if cfg.Download == nil {
		return nil, false
	}
	var checks []maintenanceCheck
	hint, hintURL := paperboyUpdateText(s.download.hint())
	for _, t := range []train{trainPlugins, trainFirmware, trainPaperboy} {
		state := s.download.view(t)
		row := maintenanceCheck{
			Key: string(t), Label: trainLabel(t), Running: state.Running,
			LastCheck: downloadTime(state.LastCheck, now, loc),
			LastOK:    downloadTime(state.LastOK, now, loc),
			Error:     state.Error,
			Interval:  downloadIntervalText(cfg.Download.interval(t)),
			Bundle:    state.Bundle,
		}
		switch t {
		case trainPlugins:
			row.Channel = cfg.Download.PluginChannel
		case trainFirmware:
			row.Channel = cfg.Download.FirmwareChannel
		case trainPaperboy:
			row.Hint, row.HintURL = hint, hintURL
			row.Detail, row.DetailURL = hint, hintURL
		}
		if row.Detail == "" {
			var parts []string
			if row.Channel != "" {
				parts = append(parts, "channel "+row.Channel)
			}
			if row.Bundle != "" {
				parts = append(parts, "bundle "+row.Bundle)
			}
			row.Detail = strings.Join(parts, " · ")
		}
		if row.LastOK == "never" {
			row.LastOK = ""
		}
		checks = append(checks, row)
	}
	return checks, true
}

// handleMaintenanceCheck starts one release check from the maintenance page
// and returns there. Each train keeps its own lock, so a second click while it
// runs changes nothing.
func (s *Server) handleMaintenanceCheck(w http.ResponseWriter, r *http.Request) {
	t := train(r.FormValue("train"))
	switch t {
	case trainPlugins, trainFirmware, trainPaperboy:
	default:
		http.Error(w, "unknown release train", http.StatusBadRequest)
		return
	}
	cfg := s.config()
	if cfg.Download != nil && s.download.begin(t) {
		go s.runTrain(s.ctx, cfg, t)
	}
	http.Redirect(w, r, "/ui/system/maintenance?check="+url.QueryEscape(string(t)), http.StatusSeeOther)
}

// handleMaintenanceJob runs one retention prune now and returns to Maintenance.
func (s *Server) handleMaintenanceJob(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	kind := r.FormValue("kind")
	now := s.now()
	var removed int
	switch kind {
	case "server-logs":
		removed = pruneServerLogs(cfg.ServerLogDir(), now)
	case "device-logs":
		removed = pruneDeviceLogs(filepath.Join(cfg.StateDir, stateLogsDirName, metricDeviceDir), now)
	case "metrics":
		removed = pruneMetricsStore(filepath.Join(cfg.StateDir, stateMetricsDirName), now)
	default:
		http.Error(w, "unknown maintenance job", http.StatusBadRequest)
		return
	}
	slog.Info("maintenance prune done", "job", kind, "removed", removed)
	http.Redirect(w, r, fmt.Sprintf("/ui/system/maintenance?pruned=%s&files=%d", url.QueryEscape(kind), removed), http.StatusSeeOther)
}

func maintenancePruneNotice(kind, files string) string {
	what := map[string]string{"server-logs": "old server log files", "device-logs": "old device log files", "metrics": "old metric files"}[kind]
	if what == "" {
		return ""
	}
	return "Removed " + files + " " + what + "."
}

// pruneServerLogs deletes server log parts older than the retention window.
func pruneServerLogs(dir string, now time.Time) int {
	cutoff := now.UTC().AddDate(0, 0, -(serverLogRetentionDays - 1)).Format("2006-01-02")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		day, _, ok := parseLogFileName(entry.Name())
		if !ok || day >= cutoff {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err == nil {
			removed++
		} else {
			slog.Warn("server log file not removable", "file", entry.Name(), "error", err)
		}
	}
	return removed
}

// pruneDeviceLogs deletes daily device log files older than the retention.
func pruneDeviceLogs(root string, now time.Time) int {
	cutoff := now.UTC().AddDate(0, 0, -(deviceLogStorageDays - 1)).Format(metricDayLayout)
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	removed := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		removed += pruneDayFiles(filepath.Join(root, entry.Name()), cutoff, metricFileSuffix)
	}
	return removed
}

// pruneMetricsStore deletes old day files in every known metric stream.
func pruneMetricsStore(root string, now time.Time) int {
	removed := 0
	devices, err := os.ReadDir(filepath.Join(root, metricDeviceDir))
	if err == nil {
		for _, entry := range devices {
			if !entry.IsDir() {
				continue
			}
			base := filepath.Join(root, metricDeviceDir, entry.Name())
			removed += pruneDays(base, "wake", wakeStorageDays, now)
			removed += pruneDays(filepath.Join(base, "battery"), batteryHoursStream, batteryHoursRetention, now)
			removed += pruneDays(filepath.Join(base, "battery"), batteryDaysStream, batteryDaysRetention, now)
			removed += pruneDays(filepath.Join(base, "battery"), batteryChargesStream, batteryChargesRetention, now)
		}
	}
	server := filepath.Join(root, serverMetricDir)
	removed += pruneDays(server, serverMinutesStream, serverMinutesRetention, now)
	removed += pruneDays(server, serverFiveMinutesStream, serverFiveMinutesRetention, now)
	removed += pruneDays(server, serverHoursStream, serverHoursRetention, now)
	return removed
}

func pruneDays(base, stream string, retention int, now time.Time) int {
	if retention <= 0 {
		return 0
	}
	cutoff := now.UTC().AddDate(0, 0, -(retention - 1)).Format(metricDayLayout)
	return pruneDayFiles(filepath.Join(base, stream), cutoff, metricFileSuffix)
}

func pruneDayFiles(dir, cutoff, suffix string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), suffix) {
			continue
		}
		day := strings.TrimSuffix(entry.Name(), suffix)
		if _, err := time.Parse(metricDayLayout, day); err != nil || day >= cutoff {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err == nil {
			removed++
		} else {
			slog.Warn("metric day file not removable", "file", entry.Name(), "error", err)
		}
	}
	return removed
}

// samplerLastRun returns the last minute the server sampler flushed.
func (s *Server) samplerLastRun() time.Time {
	if s.sampler == nil {
		return time.Time{}
	}
	s.sampler.mu.Lock()
	defer s.sampler.mu.Unlock()
	return s.sampler.lastMinute
}

// maintenanceToken fingerprints one previewed list. The delete form carries it
// back, so a file or configuration change between preview and confirmation
// answers stale instead of deleting a different set.
func maintenanceToken(kind string, entries []string) string {
	h := sha256.New()
	h.Write([]byte(kind))
	h.Write([]byte{0})
	for _, e := range entries {
		h.Write([]byte(e))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// maintenanceDegradedReason explains why destructive maintenance is off while
// the configuration is degraded: pins, devices and plugins are unknown then.
const maintenanceDegradedReason = "cleanup is disabled while the configuration is degraded"

// handleMaintenanceDelete runs one cleanup. It touches nothing outside the
// three areas the preview named: a program that is still running holds its file
// on Windows, so a failed file stays and the next click tries again. A degraded
// configuration has no devices or plugins, so its pins protect nothing and
// every state entry looks unclaimed; it refuses every delete.
func (s *Server) handleMaintenanceDelete(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	if cfg.degraded {
		http.Redirect(w, r, "/ui/system/maintenance?error="+url.QueryEscape(maintenanceDegradedReason), http.StatusSeeOther)
		return
	}
	kind := r.FormValue("kind")
	token := r.FormValue("token")
	removed, failed := 0, 0
	switch kind {
	case "inventory":
		section := s.inventorySection(cfg)
		if token == "" || token != section.Token {
			s.staleMaintenancePreview(w, r, kind)
			return
		}
		for _, f := range section.Files {
			if err := os.Remove(filepath.Join(f.dir, f.File)); err != nil {
				slog.Warn("inventory file not removable", "file", f.File, "error", err)
				failed++
				continue
			}
			slog.Info("inventory file deleted", "train", f.Train, "file", f.File)
			removed++
		}
	case "devices":
		section := s.deviceSection(cfg, s.now(), timezoneOf(cfg))
		if token == "" || token != section.Token {
			s.staleMaintenancePreview(w, r, kind)
			return
		}
		for _, u := range section.Orphans {
			if err := s.forgetDeviceState(u.Key); err != nil {
				slog.Warn("device state not removable", "key", u.Key, "error", err)
				failed++
				continue
			}
			slog.Info("device state deleted", "mac", u.MAC)
			removed++
		}
	case "backups":
		section := s.backupSection(cfg, s.now(), timezoneOf(cfg))
		if token == "" || token != section.Token {
			s.staleMaintenancePreview(w, r, kind)
			return
		}
		for _, old := range section.Orphans {
			dir := filepath.Join(cfg.HistoryDir, old.Kind, old.Label)
			if err := os.RemoveAll(dir); err != nil {
				slog.Warn("editor backups not removable", "dir", dir, "error", err)
				failed++
				continue
			}
			slog.Info("editor backups deleted", "kind", old.Kind, "label", old.Label)
			removed++
		}
	default:
		http.Redirect(w, r, "/ui/system/maintenance?error=unknown+cleanup", http.StatusSeeOther)
		return
	}
	target := fmt.Sprintf("/ui/system/maintenance?done=%s&removed=%d&failed=%d", kind, removed, failed)
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// staleMaintenancePreview rejects a delete whose preview list changed since
// the page rendered it.
func (s *Server) staleMaintenancePreview(w http.ResponseWriter, r *http.Request, kind string) {
	target := "/ui/system/maintenance?preview=" + url.QueryEscape(kind) +
		"&error=" + url.QueryEscape("the preview changed; review the list and delete again")
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// maintenanceNotice says what the last cleanup did.
func maintenanceNotice(kind, removed, failed string) string {
	what := map[string]string{"inventory": "files", "devices": "device states", "backups": "backup directories"}[kind]
	if what == "" {
		return ""
	}
	text := fmt.Sprintf("Removed %s %s", removed, what)
	if failed != "0" && failed != "" {
		text += fmt.Sprintf(", %s failed", failed)
	}
	return text + "."
}

// daysText prints a duration in days for the page: "30 days".
func daysText(d time.Duration) string {
	days := int(d.Hours() / 24)
	if days == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", days)
}
