package paperboy

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// configPollInterval is how often the background loop re-checks paperboy.yaml
// and reconfigures the plugins. Handlers also check on every request, so a
// change becomes visible there immediately; the loop keeps the plugins in line
// even when no device wakes up.
const configPollInterval = 2 * time.Second

// configEntry caches one paperboy.yaml; mod and size detect changes on disk.
type configEntry struct {
	mod  time.Time
	size int64
}

// configLoader holds the active configuration and reloads it from
// paperboy.yaml when the file changes, using the same stat check as the plan
// loader (ADR 0025): a broken file keeps the last valid configuration active
// and is logged, a missing file leaves the current configuration alone. On a
// degraded start (no usable paperboy.yaml yet) the server runs on the initial
// configuration and applies the file as soon as it becomes usable, even when
// its mod time did not change (ADR 0047).
//
// Requests inspect the files without a lock and read the immutable snapshot.
// Only a changed snapshot or a degraded retry takes the reload lock.
type configLoader struct {
	layout  Layout
	current atomic.Pointer[configSnapshot]

	mu       sync.Mutex // serializes reloads and swaps of current
	lastErr  string     // message of the last load failure; the same failure logs once
	pinNote  string     // the last deprecated firmware.version that was logged
	onReload func()     // counts a successful reload for the server metrics sampler
}

// configSnapshot is one immutable configuration view: the parsed configuration
// and the file stamps it was loaded with.
type configSnapshot struct {
	entry    configEntry
	displays string // stamp of the display type files (ADR 0071)
	devices  string // stamp of the device files (ADR 0070)
	plugins  string // stamp of the plugin configuration files (ADR 0183)
	cfg      *Config
	missing  bool // the last stat failed; the problem is logged once
}

func newConfigLoader(cfg *Config) *configLoader {
	l := &configLoader{layout: cfg.Layout}
	snap := &configSnapshot{cfg: cfg,
		displays: displaysStamp(cfg.DisplaysDir),
		devices:  devicesStamp(cfg.DevicesDir),
		plugins:  pluginConfigStamp(cfg.PluginConfigDir)}
	if info, err := os.Stat(cfg.ManifestPath()); err == nil {
		snap.entry = configEntry{mod: info.ModTime(), size: info.Size()}
	} else {
		snap.missing = true
		// main logs the startup failure; New also runs in tests without a file.
		slog.Debug("paperboy.yaml unreadable, starting with the given configuration",
			"path", cfg.ManifestPath(), "error", err)
	}
	l.current.Store(snap)
	l.warnDeprecatedPin(cfg)
	return l
}

// get returns the current configuration and reloads it from disk when the
// file changed. The file check runs without the reload lock; a reload that
// fails keeps the last valid configuration, and a missing file keeps the
// current one.
func (l *configLoader) get() *Config {
	snap := l.current.Load()
	path := l.layout.ManifestPath()
	info, err := os.Stat(path)
	if err != nil {
		if snap.missing {
			return snap.cfg
		}
		return l.reload()
	}
	// Display types and devices live in their own files (ADR 0070, 0071), so a
	// change there has to reload the configuration as well.
	displays := displaysStamp(l.layout.DisplaysDir)
	devices := devicesStamp(l.layout.DevicesDir)
	plugins := pluginConfigStamp(l.layout.PluginConfigDir)
	changed := snap.entry.size != info.Size() || !snap.entry.mod.Equal(info.ModTime()) ||
		displays != snap.displays || devices != snap.devices || plugins != snap.plugins
	// A changed file reloads at once. A degraded start retries the file on
	// every access even when it did not change, so a repaired file or a fixed
	// permission applies without touching it; the same failure is logged once
	// (ADR 0047).
	if !changed && !snap.cfg.degraded {
		return snap.cfg
	}
	return l.reload()
}

// reload re-checks the files under the reload lock and replaces the snapshot
// only when the configuration changed or a degraded start still retries.
func (l *configLoader) reload() *Config {
	l.mu.Lock()
	defer l.mu.Unlock()
	cur := l.current.Load()
	path := l.layout.ManifestPath()
	info, err := os.Stat(path)
	if err != nil {
		if !cur.missing {
			next := *cur
			next.missing = true
			l.current.Store(&next)
			slog.Error("paperboy.yaml unreadable, keeping the current configuration",
				"path", path, "error", err)
		}
		return cur.cfg
	}
	displays := displaysStamp(l.layout.DisplaysDir)
	devices := devicesStamp(l.layout.DevicesDir)
	plugins := pluginConfigStamp(l.layout.PluginConfigDir)
	changed := cur.entry.size != info.Size() || !cur.entry.mod.Equal(info.ModTime()) ||
		displays != cur.displays || devices != cur.devices || plugins != cur.plugins
	if !changed && !cur.cfg.degraded {
		return cur.cfg
	}
	next := *cur
	next.missing = false
	next.entry = configEntry{mod: info.ModTime(), size: info.Size()}
	next.displays, next.devices, next.plugins = displays, devices, plugins
	cfg, loadErr := LoadConfig(l.layout.Dir)
	if loadErr != nil {
		result := cur.cfg
		if cur.cfg.degraded {
			// The rest is still unusable, but a repaired or changed ui section
			// must apply without a restart (ADR 0253).
			ui, ok := uiFromManifest(path)
			ui.LoopbackOnly = !ok
			updated := *cur.cfg
			updated.UI = ui
			applyConfiguredLogging(&updated)
			next.cfg = &updated
			result = &updated
		}
		if msg := loadErr.Error(); msg != l.lastErr {
			l.lastErr = msg
			slog.Error("paperboy.yaml invalid, keeping the last valid configuration",
				"path", path, "error", loadErr)
		}
		l.current.Store(&next)
		return result
	}
	l.lastErr = ""
	applyConfiguredLogging(cfg)
	l.warnDeprecatedPin(cfg)
	slog.Info("configuration loaded", "display_types", len(cfg.Profiles),
		"devices", len(cfg.Devices), "plugins", len(cfg.Plugins))
	next.cfg = cfg
	l.current.Store(&next)
	if l.onReload != nil {
		l.onReload()
	}
	return cfg
}

// warnDeprecatedPin logs the ineffective firmware.version once per value, so a
// start with a pinned v4.1 manifest names the move (ADR 0188).
func (l *configLoader) warnDeprecatedPin(cfg *Config) {
	note := cfg.DeprecatedFirmwareVersion
	if note == l.pinNote {
		return
	}
	l.pinNote = note
	if note != "" {
		slog.Warn("firmware.version has no effect; pin the devices in the manifest editor",
			"version", note)
	}
}

// DegradedConfig returns a minimal configuration for a startup without a
// usable paperboy.yaml: the server serves the profiles and the dashboard with
// no display types and no devices, and applies the real configuration as soon
// as the file becomes usable (ADR 0047). The ui section is read on its own so
// the password and host list stay active; when it cannot be read, the UI
// accepts loopback clients only (ADR 0253).
func DegradedConfig(dir string) *Config {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	l := layoutOf(dir)
	ui, ok := uiFromManifest(l.ManifestPath())
	ui.LoopbackOnly = !ok
	return &Config{Layout: l, Profiles: map[string]Profile{}, UI: ui, degraded: true}
}

// configLoop re-reads paperboy.yaml every configPollInterval and hands the
// plugin section to the widget host, so plugins follow the configuration
// even when no device wakes up (ADR 0047, 0049).
func (s *Server) configLoop(ctx context.Context) {
	last := s.config()
	s.configurePlugins(last)
	ticker := time.NewTicker(configPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		cfg := s.config()
		if cfg != last {
			last = cfg
			// A changed display type or page changes what the saved previews
			// look like; refresh only the targets whose sources changed
			// (ADR 0266).
			go s.warmExposePreviews(ctx)
		}
		s.configurePlugins(cfg)
	}
}
