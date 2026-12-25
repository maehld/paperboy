package paperboy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/server/internal/download"
)

const validConfig = `
format: 6
language: en
timezone: Europe/Berlin
defaults:
  refresh: 10m
firmware:
  update: auto
`

// The weather plugin of validConfig: one file per plugin (ADR 0183).
const pluginWeather = `
version: 2.1.0
timeout: 20s
env: { OPEN_METEO_KEY: secret }
config: { lat: 52.52, lon: 13.4, place: "${TEST_PLACE}", price: "5 $$", list: ["${TEST_PLACE}"] }
`

// The display type files of validConfig (ADR 0071).
const displayE1001 = `
kind: image
size: [800, 480]
gray_levels: 4
ppi: 125
min_refresh: 2m
`

const displaySticky = `
size: [800, 480]
ppi: 236
gray_levels: 1
`

var validDisplays = map[string]string{"e1001": displayE1001, "sticky": displaySticky}

// replaceDisplay returns validDisplays with one file edited, for the error cases.
func replaceDisplay(name, old, new string) map[string]string {
	out := make(map[string]string, len(validDisplays))
	for k, v := range validDisplays {
		out[k] = v
	}
	out[name] = strings.Replace(out[name], old, new, 1)
	return out
}

// The device files of validConfig (ADR 0070).
const deviceWohnzimmer = `
display_type: e1001
protocol: paperboy
mac: "AA:BB:CC:DD:EE:01"
plan: standard
firmware: hold
`

const deviceFlur = `
display_type: sticky
mac: "AA:BB:CC:DD:EE:02"
`

var validDevices = map[string]string{"wohnzimmer": deviceWohnzimmer, "flur": deviceFlur}

// replaceDevice returns validDevices with one file edited, for the error cases.
func replaceDevice(id, old, new string) map[string]string {
	out := make(map[string]string, len(validDevices))
	for k, v := range validDevices {
		out[k] = v
	}
	out[id] = strings.Replace(out[id], old, new, 1)
	return out
}

// loadConfig writes text as paperboy.yaml into a fresh instance directory and
// loads it.
func loadConfig(t *testing.T, text string) (*Config, string, error) {
	t.Helper()
	return loadInstance(t, text, validDisplays, nil)
}

// loadConfigWith writes paperboy.yaml and the given device files into a fresh
// instance directory and loads it (ADR 0070).
func loadConfigWith(t *testing.T, text string, devices map[string]string) (*Config, string, error) {
	t.Helper()
	return loadInstance(t, text, validDisplays, devices)
}

// loadInstance writes paperboy.yaml and the given display type and device files
// into a fresh instance directory and loads it (ADR 0070, 0071).
func loadInstance(t *testing.T, text string, displays, devices map[string]string) (*Config, string, error) {
	t.Helper()
	return loadInstancePlugins(t, text, displays, devices, nil)
}

// loadInstancePlugins also writes plugin configuration files (ADR 0183). The
// helper adds "format: 6" when a test names no format, so an error case can
// focus on its own key.
func loadInstancePlugins(t *testing.T, text string, displays, devices, plugins map[string]string) (*Config, string, error) {
	t.Helper()
	if strings.TrimSpace(text) != "" && !strings.Contains(text, "format:") {
		text = "format: 6\n" + text
	}
	dir := t.TempDir()
	path := filepath.Join(dir, configDirName, configFileName)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, content := range plugins {
		writePluginConfig(t, dir, name, content)
	}
	for name, content := range displays {
		writeDisplayFile(t, dir, name, content)
	}
	for id, content := range devices {
		writeDeviceFile(t, dir, id, content)
	}
	cfg, err := LoadConfig(dir)
	return cfg, dir, err
}

func TestLoadConfig(t *testing.T) {
	t.Setenv("TEST_PLACE", "Berlin")
	cfg, dir, err := loadInstancePlugins(t, validConfig, validDisplays, validDevices, map[string]string{"weather": pluginWeather})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Language != "en" {
		t.Fatalf("language: %q", cfg.Language)
	}
	if cfg.Timezone == nil || cfg.Timezone.String() != "Europe/Berlin" {
		t.Fatalf("timezone: %v", cfg.Timezone)
	}
	config := filepath.Join(dir, "config")
	if cfg.Dir != dir || cfg.Config != config || cfg.Pages != filepath.Join(config, "pages") ||
		cfg.Plans != filepath.Join(config, "plans") || cfg.DisplaysDir != filepath.Join(config, "displays") ||
		cfg.DevicesDir != filepath.Join(config, "devices") || cfg.PluginConfigDir != filepath.Join(config, "plugins") {
		t.Fatalf("instance layout: %q %q %q %q %q %q", cfg.Dir, cfg.Pages, cfg.Plans, cfg.DisplaysDir, cfg.DevicesDir, cfg.PluginConfigDir)
	}
	if cfg.PluginsDir != filepath.Join(dir, "bin", "plugins") || cfg.FirmwareDir != filepath.Join(dir, "bin", "firmware") {
		t.Fatalf("bin directories: %q %q", cfg.PluginsDir, cfg.FirmwareDir)
	}
	if cfg.HistoryDir != filepath.Join(dir, "state", "history") || cfg.ReleasesDir != filepath.Join(dir, "cache", "releases") ||
		cfg.PreviewsDir != filepath.Join(dir, "cache", "previews") {
		t.Fatalf("state and cache: %q %q %q", cfg.HistoryDir, cfg.ReleasesDir, cfg.PreviewsDir)
	}
	if len(cfg.Plugins) != 1 {
		t.Fatalf("plugins: %+v", cfg.Plugins)
	}
	if p := cfg.Plugins[0]; p.Name != "weather" || p.Version != "v2.1.0" || p.Timeout != Duration(20*time.Second) ||
		p.Env["OPEN_METEO_KEY"] != "secret" || p.Config["lat"] != 52.52 || p.Config["place"] != "Berlin" ||
		p.Config["price"] != "5 $" || p.Config["list"].([]any)[0] != "Berlin" {
		t.Fatalf("plugin: %+v", p)
	}
	spec := cfg.pluginSpecs()["weather"]
	if spec.Env["PAPERBOY_LANGUAGE"] != "en" || spec.Env["PAPERBOY_TIMEZONE"] != "Europe/Berlin" || spec.Dir != cfg.PluginsDir {
		t.Fatalf("plugin spec: %+v", spec)
	}
	if want := filepath.Join(dir, "state", "plugins", "weather"); spec.StateDir != want {
		t.Fatalf("state directory: %q, want %q", spec.StateDir, want)
	}
	if cfg.Refresh != Duration(10*time.Minute) {
		t.Fatalf("defaults: %v", cfg.Refresh)
	}
	if p := cfg.Profiles["e1001"]; p.Width != 800 || p.Height != 480 || p.Levels != 4 || p.PPI != 125 || p.MinRefresh != Duration(2*time.Minute) {
		t.Fatalf("e1001: %+v", p)
	}
	if p := cfg.Profiles["sticky"]; p.Levels != 2 || p.MinRefresh != 0 || p.Power != powerAuto {
		t.Fatalf("sticky: %+v", p)
	}
	devFlur, devWohnzimmer := &cfg.Devices[0], &cfg.Devices[1]
	if cfg.minRefresh(devWohnzimmer, "") != 2*time.Minute || cfg.minRefresh(devFlur, "") != time.Minute {
		t.Fatal("min refresh floor")
	}
	if len(cfg.Devices) != 2 || cfg.Devices[0].ID != "flur" || cfg.Devices[1].ID != "wohnzimmer" {
		t.Fatalf("devices: %+v", cfg.Devices)
	}
	flur, living := cfg.Devices[0], cfg.Devices[1]
	if flur.Type != TypePaperboy || flur.MAC != "AA:BB:CC:DD:EE:02" || flur.Refresh != Duration(10*time.Minute) || flur.Plan != "" {
		t.Fatalf("flur: %+v", flur)
	}
	if living.Type != TypePaperboy || living.MAC != "AA:BB:CC:DD:EE:01" || living.Plan != "standard" || !living.Hold || flur.Hold {
		t.Fatalf("wohnzimmer: %+v", living)
	}
	if cfg.Firmware.Update != firmwareAuto {
		t.Fatalf("firmware: %+v", cfg.Firmware)
	}
}

// TestLoadConfigKeepsDeviceWithMissingDisplayType: renaming a display type
// leaves device files that point at the old name. The loader keeps such a
// device, marks it and loads the rest, so the server stays usable while the
// operator repairs the file by hand (ADR 0079).
func TestLoadConfigKeepsDeviceWithMissingDisplayType(t *testing.T) {
	t.Setenv("TEST_PLACE", "Berlin")
	devices := replaceDevice("flur", "display_type: sticky", "display_type: fehlt")
	cfg, _, err := loadInstance(t, validConfig, validDisplays, devices)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Devices) != 2 {
		t.Fatalf("devices: %+v", cfg.Devices)
	}
	flur, living := cfg.Devices[0], cfg.Devices[1]
	if flur.ID != "flur" || !strings.Contains(flur.Problem, `"fehlt"`) || !strings.Contains(flur.Problem, "not configured") {
		t.Fatalf("flur: %+v", flur)
	}
	if living.Problem != "" {
		t.Fatalf("wohnzimmer: %+v", living)
	}
	// The defaults are filled before the display type is looked at, so the
	// device is complete once its file names a configured type.
	if flur.Refresh != Duration(10*time.Minute) || flur.MAC != "AA:BB:CC:DD:EE:02" {
		t.Fatalf("flur defaults: %+v", flur)
	}
	// The strict API check still refuses the same device.
	strict := flur
	strict.Problem = ""
	if err := cfg.validateDevice(&strict); err == nil || !strings.Contains(err.Error(), "unknown display_type") {
		t.Fatalf("API check: %v", err)
	}
}

func TestLoadConfigErrors(t *testing.T) {
	t.Setenv("TEST_PLACE", "Berlin")
	tests := []struct {
		name     string
		yaml     string
		displays map[string]string
		devices  map[string]string
		want     string
	}{
		{"unknown key", strings.Replace(validConfig, "  refresh: 10m", "  refrsh: 10m", 1), nil, nil, "field refrsh not found"},
		{"page timeout", strings.Replace(validConfig, "  refresh: 10m", "  refresh: 10m\n  page_timeout: 3m", 1), nil, nil, "on_refresh"},
		{"menu duration", strings.Replace(validConfig, "  refresh: 10m", "  refresh: 10m\n  menu_show_duration: 30s", 1), nil, nil, "menu_show_duration"},
		{"server section", "server:\n  upload_token: abc\n" + validConfig, nil, nil, "no data API"},
		{"providers section", "providers: {}\n" + validConfig, nil, nil, "replaced by plugins"},
		{"devices section", validConfig + "devices: {}\n", nil, nil, "devices moved to files of their own"},
		{"display_types section", validConfig + "display_types: {}\n", nil, nil, "display types moved to files of their own"},
		{"no display type", validConfig, map[string]string{}, nil, "no display type"},
		{"opendisplay", validConfig, nil, replaceDevice("wohnzimmer", "protocol: paperboy", "protocol: opendisplay"), "was removed"},
		{"http protocol", validConfig, nil, replaceDevice("wohnzimmer", "protocol: paperboy", "protocol: text-http"), "ADR 0044"},
		{"trmnl", validConfig, nil, replaceDevice("wohnzimmer", "protocol: paperboy", "protocol: trmnl"), "protocol trmnl was removed"},
		{"address", validConfig, nil, replaceDevice("wohnzimmer", `mac: "AA:BB:CC:DD:EE:01"`, "address: 10.0.0.1"), "field address not found"},
		{"text kind with gray levels", validConfig, replaceDisplay("e1001", "kind: image\nsize: [800, 480]", "kind: text\nsize: [20, 4]"), nil, "do not apply to kind text"},
		{"unknown kind", validConfig, replaceDisplay("e1001", "kind: image", "kind: led"), nil, "unknown kind"},
		{"duplicate mac", validConfig, nil, replaceDevice("flur", `"AA:BB:CC:DD:EE:02"`, `"AA:BB:CC:DD:EE:01"`), "duplicate device"},
		{"bad size", validConfig, replaceDisplay("e1001", "size: [800, 480]", "size: [0, 480]"), nil, "invalid size"},
		{"width_mm", validConfig, replaceDisplay("e1001", "ppi: 125", "width_mm: 163"), nil, "width_mm was replaced by ppi"},
		{"missing ppi", validConfig, replaceDisplay("sticky", "ppi: 236\n", ""), nil, "ppi is required"},
		{"bad ppi", validConfig, replaceDisplay("sticky", "ppi: 236", "ppi: 5000"), nil, "ppi is required"},
		{"NaN ppi", validConfig, replaceDisplay("sticky", "ppi: 236", "ppi: .nan"), nil, "finite"},
		{"infinite ppi", validConfig, replaceDisplay("sticky", "ppi: 236", "ppi: .inf"), nil, "finite"},
		{"NaN text_scale", validConfig, replaceDisplay("e1001", "ppi: 125", "ppi: 125\ntext_scale: .nan"), nil, "finite"},
		{"infinite text_scale", validConfig, replaceDisplay("e1001", "ppi: 125", "ppi: 125\ntext_scale: -.inf"), nil, "finite"},
		{"text kind with ppi", validConfig, replaceDisplay("e1001", "kind: image\nsize: [800, 480]", "kind: text\nsize: [20, 4]"), nil, "do not apply to kind text"},
		{"display type name", validConfig, map[string]string{"Gross": displayE1001}, nil, "only a-z"},
		{"bad plan", validConfig, nil, replaceDevice("wohnzimmer", "plan: standard", `plan: "Standard"`), "only a-z"},
		{"bad language", strings.Replace(validConfig, "language: en", "language: fr", 1), nil, nil, "expected de or en"},
		{"bad timezone", strings.Replace(validConfig, "timezone: Europe/Berlin", "timezone: Mars/Olympus", 1), nil, nil, "timezone"},
		{"firmware update", strings.Replace(validConfig, "update: auto", "update: always", 1), nil, nil, "expected auto or off"},
		{"gray levels", validConfig, replaceDisplay("e1001", "gray_levels: 4", "gray_levels: 2"), nil, "gray_levels must be 1, 4 or 16"},
		{"directories", "directories:\n  pages: pages\n" + validConfig, nil, nil, "field directories not found"},
		{"firmware volts", strings.Replace(validConfig, "update: auto", "update: auto\n  min_battery_volts: 3.6", 1), nil, nil, "min_battery_volts"},
		{"battery section", strings.Replace(validConfig, "  refresh: 10m", "  refresh: 10m\n  battery: { warn_volts: 3.4 }", 1), nil, nil, "defaults.battery"},
		{"bare battery", strings.Replace(validConfig, "  refresh: 10m", "  refresh: 10m\n  battery:", 1), nil, nil, "defaults.battery"},
		{"bare firmware volts", strings.Replace(validConfig, "  update: auto", "  update: auto\n  min_battery_volts:", 1), nil, nil, "min_battery_volts"},
		{"plugins section", validConfig + "plugins: {}\n", nil, nil, "moved to one file per plugin"},
		{"bare plugins", validConfig + "plugins:\n", nil, nil, "moved to one file per plugin"},
		{"bare server", "server:\n" + validConfig, nil, nil, "no data API"},
		{"bare providers", "providers:\n" + validConfig, nil, nil, "replaced by plugins"},
		{"bare display types", validConfig + "display_types:\n", nil, nil, "display types moved"},
		{"bare devices", validConfig + "devices:\n", nil, nil, "devices moved"},
		{"bare page timeout", strings.Replace(validConfig, "  refresh: 10m", "  refresh: 10m\n  page_timeout:", 1), nil, nil, "on_refresh"},
		{"bare menu duration", strings.Replace(validConfig, "  refresh: 10m", "  refresh: 10m\n  menu_show_duration:", 1), nil, nil, "menu_show_duration"},
		{"device battery", validConfig, nil, replaceDevice("wohnzimmer", "plan: standard", "plan: standard\nbattery: { warn_volts: 3.5 }"), "battery block was removed"},
		{"bare device battery", validConfig, nil, replaceDevice("wohnzimmer", "plan: standard", "plan: standard\nbattery:"), "battery block was removed"},
		{"bare device menu", validConfig, nil, replaceDevice("wohnzimmer", "plan: standard", "plan: standard\nmenu_show_duration:"), "menu_show_duration"},
		{"firmware hold", validConfig, nil, replaceDevice("wohnzimmer", "firmware: hold", "firmware: pin"), "expected hold or a version"},
		{"device unknown key", validConfig, nil, replaceDevice("flur", "display_type: sticky", "display_typ: sticky"), "field display_typ not found"},
		{"device id", validConfig, nil, map[string]string{"Flur": deviceFlur}, "id must use a-z, 0-9 and -"},
		{"empty", "", nil, nil, "empty configuration"},
		{"two documents", validConfig + "\n---\ndefaults: {}\n", nil, nil, "only one YAML document"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			displays := tt.displays
			if displays == nil {
				displays = validDisplays
			}
			devices := tt.devices
			if devices == nil {
				devices = validDevices
			}
			_, _, err := loadInstance(t, tt.yaml, displays, devices)
			if err == nil {
				t.Fatal("expected an error")
			}
			if tt.want != "" && !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}

func TestLoadConfigRejectsJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "paperboy.json")
	if err := os.WriteFile(path, []byte(`{"upload_token":"0123456789abcdef"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(dir); err == nil || !strings.Contains(err.Error(), "paperboy.yaml") {
		t.Fatalf("JSON config: %v", err)
	}
}

func TestLoadConfigRejectsMissingConfig(t *testing.T) {
	if _, err := LoadConfig(t.TempDir()); err == nil || !strings.Contains(err.Error(), "paperboy.yaml") {
		t.Fatalf("missing config: %v", err)
	}
}

func TestLoadConfigRejectsFilePath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "paperboy.yaml")
	if err := os.WriteFile(path, []byte(validConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), "instance directory") {
		t.Fatalf("file argument: %v", err)
	}
}

// TestLoadConfigEmptyDownloadSection verifies that the bare key is the opt-in
// (ADR 0060, 0062). YAML reads "download:" as null, which a pointer field
// cannot tell from a missing section, yet the section's presence is what turns
// the release checks on; a source is optional (the official repository).
func TestLoadConfigEmptyDownloadSection(t *testing.T) {
	cfg, _, err := loadConfig(t, "format: 6\ntimezone: UTC\ndownload:\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Download == nil {
		t.Fatal("an empty download section must enable the release checks")
	}
	if cfg.Download.Source != download.OfficialSource || cfg.Download.Interval != defaultDownloadInterval {
		t.Fatalf("download: %+v", cfg.Download)
	}
}

// TestLoadConfigDownloadSectionOptional guards the two neighbours of the bare
// key: no section at all stays off, and a section without a source works.
func TestLoadConfigDownloadSectionOptional(t *testing.T) {
	cfg, _, err := loadConfig(t, "format: 6\ntimezone: UTC\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Download != nil {
		t.Fatalf("a missing download section must stay off: %+v", cfg.Download)
	}
	cfg, _, err = loadConfig(t, "format: 6\ntimezone: UTC\ndownload:\n  interval: 2h\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Download == nil || cfg.Download.Source != download.OfficialSource || cfg.Download.Interval != 2*time.Hour {
		t.Fatalf("download: %+v", cfg.Download)
	}
}

func TestLoadConfigDefaultsLanguageAndTimezone(t *testing.T) {
	t.Setenv("TEST_PLACE", "Berlin")
	text := strings.Replace(validConfig, "language: en\n", "", 1)
	text = strings.Replace(text, "timezone: Europe/Berlin\n", "", 1)
	cfg, _, err := loadConfig(t, text)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Timezone != time.Local {
		t.Fatalf("default timezone: %v", cfg.Timezone)
	}
	if cfg.Language != "de" && cfg.Language != "en" {
		t.Fatalf("default language: %q", cfg.Language)
	}
	cfg, _, err = loadConfig(t, strings.Replace(validConfig, "firmware:\n  update: auto\n", "", 1))
	if err != nil || cfg.Firmware.Update != firmwareOff {
		t.Fatalf("firmware defaults: %+v %v", cfg, err)
	}
}

// writePluginConfig writes one plugin configuration file (ADR 0183).
func writePluginConfig(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, configDirName, pluginsDirName, name+".yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestPluginConfigErrors checks the strict parser of one plugin file.
func TestPluginConfigErrors(t *testing.T) {
	t.Setenv("TEST_PLACE", "Berlin")
	tests := []struct {
		name, file, plugin, want string
	}{
		{"command", "weather", "command: [weather]", "command is no longer supported"},
		{"bare command", "weather", "command:", "command is no longer supported"},
		{"version", "weather", "version: latest", "expected a version like v2.1.0 or v2.1.0-rc.1"},
		{"name", "Weather", "version: v2.1.0", "name must use"},
		{"reserved", "paperboy", "version: v2.1.0", "reserved"},
		{"variable", "weather", "config: { place: \"${TEST_MISSING}\" }", "TEST_MISSING is not set"},
		{"unknown key", "weather", "timeout: 1m\ncommands: []", "field commands not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := loadInstancePlugins(t, validConfig, validDisplays, validDevices, map[string]string{tt.file: tt.plugin})
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}

func TestPluginConfigEmptyFileLoadsPlugin(t *testing.T) {
	for name, content := range map[string]string{
		"empty":    "",
		"comments": "# the plugin runs with its defaults\n",
	} {
		t.Run(name, func(t *testing.T) {
			cfg, _, err := loadInstancePlugins(t, validConfig, validDisplays, nil, map[string]string{"weather": content})
			if err != nil {
				t.Fatalf("an empty plugin file must load the plugin: %v", err)
			}
			if len(cfg.Plugins) != 1 || cfg.Plugins[0].Name != "weather" || len(cfg.Plugins[0].Config) != 0 {
				t.Fatalf("plugins: %+v", cfg.Plugins)
			}
		})
	}
}

// TestDeprecatedFirmwareVersionLoads keeps the instance-wide pin loadable but
// ineffective, so the manifest editor can offer the move (ADR 0188).
func TestDeprecatedFirmwareVersionLoads(t *testing.T) {
	manifest := strings.Replace(validConfig, "update: auto", "update: auto\n  version: 0.9.2", 1)
	cfg, _, err := loadInstance(t, manifest, validDisplays, validDevices)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DeprecatedFirmwareVersion != "0.9.2" {
		t.Fatalf("deprecated pin: %q", cfg.DeprecatedFirmwareVersion)
	}
	if cfg.Firmware.Update != firmwareAuto {
		t.Fatalf("update: %q", cfg.Firmware.Update)
	}
}

// TestDeviceFirmwarePin reads hold, a version and the empty field (ADR 0188).
func TestDeviceFirmwarePin(t *testing.T) {
	devices := replaceDevice("wohnzimmer", "firmware: hold", "firmware: v1.2.3")
	cfg, _, err := loadInstance(t, validConfig, validDisplays, devices)
	if err != nil {
		t.Fatal(err)
	}
	living := cfg.Devices[1]
	if living.FirmwarePin != "v1.2.3" || living.Hold {
		t.Fatalf("pin: %+v", living)
	}
	flur := cfg.Devices[0]
	if flur.FirmwarePin != "" || flur.Hold {
		t.Fatalf("a device without a firmware key: %+v", flur)
	}
}
