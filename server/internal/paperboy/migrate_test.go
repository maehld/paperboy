package paperboy

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeV3Instance builds the flat v3 tree that the migration has to convert.
func writeV3Instance(t *testing.T) string {
	t.Helper()
	t.Setenv("TEST_SECRET", "s3cret")
	dir := t.TempDir()
	writePageFile(t, filepath.Join(dir, configFileName), `# the manifest
language: de
defaults:
  refresh: 10m
  battery: { warn_volts: 3.4, critical_volts: 3.2 }
firmware:
  update: auto
  version: v0.9.2
  min_battery_volts: 3.7
plugins:
  # the weather plugin
  weather:
    version: v1.2.3
    timeout: 20s
    env: { TEST_SECRET: "${TEST_SECRET}" }
    config: { lat: 52.52 }   # Berlin
`)
	writePageFile(t, filepath.Join(dir, displaysDirName, "e1001.yaml"), "kind: image\nsize: [800, 480]\nppi: 125\n")
	writePageFile(t, filepath.Join(dir, devicesDirName, "flur.yaml"), `display_type: e1001
mac: "AA:BB:CC:DD:EE:01"
battery: { warn_volts: 3.5 }
`)
	writePageFile(t, filepath.Join(dir, pagesDirName, "eins.yaml"), `kind: image
grid: [1, 1]
style: { padding: 4.5, divider: 0.6 }
cells:
  - {widget: paperboy/text, args: {text: "eins"}}
`)
	writePageFile(t, filepath.Join(dir, plansDirName, "zimmer.yaml"), "pages: [eins]\n")
	writePageFile(t, filepath.Join(dir, pluginsDirName, "weather-v1.2.3"), "program")
	writePageFile(t, filepath.Join(dir, firmwareDirName, "e1001-idf-v1.0.0.bin"), "image")
	writePageFile(t, filepath.Join(dir, stateDirName, "editor", "pages", "alt", "1.yaml"), "old")
	writePageFile(t, filepath.Join(dir, stateDirName, "editor", "devices", "wohn", "2.yaml"),
		"display_type: e1001\nmac: \"AA:BB:CC:DD:EE:01\"\nbattery: { warn_volts: 3.5 }\n")
	writePageFile(t, filepath.Join(dir, stateDirName, "download", "plugins", "cache.json"), `{}`)
	writePageFile(t, filepath.Join(dir, stateDirName, "devices", "AABBCCDDEE01.json"),
		`{"api_key":"k","hardware":"sticky"}`)
	writePageFile(t, filepath.Join(dir, stateDirName, "plugins", "weather", "state.json"), `{"ok":true}`)
	return dir
}

func TestMigrateV3Instance(t *testing.T) {
	dir := writeV3Instance(t)
	report, err := Migrate(MigrationOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if report.AlreadyCurrent || report.FromFormat != 3 || len(report.Split) != 1 || report.Split[0] != "weather" {
		t.Fatalf("report: %+v", report)
	}
	if len(report.Battery) != 1 || report.Battery[0].Device != "flur" || report.Battery[0].Hardware != "sticky" {
		t.Fatalf("battery devices: %+v", report.Battery)
	}
	l := layoutOf(dir)
	for _, path := range []string{
		l.ManifestPath(),
		filepath.Join(l.PluginConfigDir, "weather.yaml"),
		filepath.Join(l.Pages, "eins.yaml"),
		filepath.Join(l.Plans, "zimmer.yaml"),
		filepath.Join(l.DevicesDir, "flur.yaml"),
		filepath.Join(l.DisplaysDir, "e1001.yaml"),
		filepath.Join(l.PluginsDir, "weather-v1.2.3"),
		filepath.Join(l.FirmwareDir, "e1001-idf-v1.0.0.bin"),
		filepath.Join(l.HistoryDir, "pages", "alt", "1.yaml"),
		filepath.Join(l.ReleasesDir, "plugins", "cache.json"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("missing %s: %v", path, err)
		}
	}
	for _, old := range []string{configFileName, pagesDirName, plansDirName, displaysDirName, devicesDirName, pluginsDirName, firmwareDirName} {
		if _, err := os.Stat(filepath.Join(dir, old)); !os.IsNotExist(err) {
			t.Fatalf("%s must be gone", old)
		}
	}
	manifest, err := os.ReadFile(l.ManifestPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "format: 6") || strings.Contains(string(manifest), "battery") ||
		strings.Contains(string(manifest), "min_battery_volts") || strings.Contains(string(manifest), "plugins:") ||
		strings.Contains(string(manifest), "version") {
		t.Fatalf("manifest:\n%s", manifest)
	}
	if !strings.Contains(string(manifest), "# the manifest") {
		t.Fatalf("comments must survive:\n%s", manifest)
	}
	plugin, err := os.ReadFile(filepath.Join(l.PluginConfigDir, "weather.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# the weather plugin", "${TEST_SECRET}", "version: v1.2.3", "# Berlin"} {
		if !strings.Contains(string(plugin), want) {
			t.Fatalf("plugin file lacks %q:\n%s", want, plugin)
		}
	}
	device, err := os.ReadFile(filepath.Join(l.DevicesDir, "flur.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(device), "battery") {
		t.Fatalf("device battery block survived:\n%s", device)
	}
	if !strings.Contains(string(device), "firmware: v0.9.2") {
		t.Fatalf("the instance pin did not move to the device:\n%s", device)
	}
	if report.Snapshot == "" {
		t.Fatal("no snapshot")
	}
	if _, err := os.Stat(filepath.Join(report.Snapshot, configFileName)); err != nil {
		t.Fatalf("snapshot manifest: %v", err)
	}
	if _, err := os.Stat(filepath.Join(report.Snapshot, pluginsDirName, "weather-v1.2.3")); !os.IsNotExist(err) {
		t.Fatal("the snapshot must not carry programs")
	}
	if _, err := os.Stat(filepath.Join(report.Snapshot, stateDirName, devicesStateDirName)); !os.IsNotExist(err) {
		t.Fatal("a snapshot without --with-state must not carry state")
	}
	// The loader accepts the result and expands the secret.
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("migrated instance does not load: %v", err)
	}
	if len(cfg.Plugins) != 1 || cfg.Plugins[0].Name != "weather" || cfg.Plugins[0].Env["TEST_SECRET"] != "s3cret" {
		t.Fatalf("plugin after migration: %+v", cfg.Plugins)
	}
	if _, err := os.Stat(filepath.Join(l.StateDir, migratingMarker)); !os.IsNotExist(err) {
		t.Fatal("the migration marker must be gone")
	}
	// The old editor copy now carries metadata, and the migration recorded its
	// own writes as history versions.
	if _, err := os.Stat(filepath.Join(l.HistoryDir, "pages", "alt", "1.json")); err != nil {
		t.Fatalf("legacy history metadata: %v", err)
	}
	if files, _ := filepath.Glob(filepath.Join(l.HistoryDir, "pages", "alt", "*.yaml")); len(files) != 1 {
		t.Fatalf("legacy history versions: %v", files)
	}
	if files, _ := filepath.Glob(filepath.Join(l.HistoryDir, "devices", "wohn", "2.yaml")); len(files) != 1 {
		t.Fatalf("legacy device history: %v", files)
	} else if data, err := os.ReadFile(files[0]); err != nil || strings.Contains(string(data), "battery") {
		t.Fatalf("legacy device history keeps the battery block: %q %v", data, err)
	}
	if files, _ := filepath.Glob(filepath.Join(l.HistoryDir, "config", "*.yaml")); len(files) != 1 {
		t.Fatalf("migration did not record the manifest: %v", files)
	}
	if files, _ := filepath.Glob(filepath.Join(l.HistoryDir, "plugins", "weather", "*.yaml")); len(files) != 1 {
		t.Fatalf("migration did not record the plugin: %v", files)
	}
	if files, _ := filepath.Glob(filepath.Join(l.HistoryDir, "devices", "flur", "*.yaml")); len(files) != 1 {
		t.Fatalf("migration did not record the device: %v", files)
	} else if data, err := os.ReadFile(files[0]); err != nil || strings.Contains(string(data), "battery") {
		t.Fatalf("the recorded device still carries a battery block: %q %v", data, err)
	}
}

func TestMigrateDryRunWritesNothing(t *testing.T) {
	dir := writeV3Instance(t)
	report, err := Migrate(MigrationOptions{Dir: dir, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Moved) == 0 || report.Snapshot != "" {
		t.Fatalf("report: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(dir, pagesDirName)); err != nil {
		t.Fatalf("dry run moved the pages: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, configDirName)); !os.IsNotExist(err) {
		t.Fatal("dry run created config/")
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	dir := writeV3Instance(t)
	if _, err := Migrate(MigrationOptions{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	report, err := Migrate(MigrationOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !report.AlreadyCurrent || report.FromFormat != 6 {
		t.Fatalf("second run: %+v", report)
	}
}

func TestLoadConfigRejectsV3Layout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, configFileName)
	if err := os.WriteFile(path, []byte("format: 4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadConfig(dir)
	if err == nil || !strings.Contains(err.Error(), "paperboy migrate -instance") || !errors.Is(err, ErrLayout) {
		t.Fatalf("v3 layout: %v", err)
	}
}

func TestLoadConfigRejectsNewerFormat(t *testing.T) {
	t.Setenv("TEST_PLACE", "Berlin")
	_, _, err := loadInstance(t, "format: 7\nlanguage: en\n", validDisplays, nil)
	if err == nil || !strings.Contains(err.Error(), "needs a newer Paperboy") || !errors.Is(err, ErrLayout) {
		t.Fatalf("format 6: %v", err)
	}
}

func TestLoadConfigRejectsMigrationMarker(t *testing.T) {
	t.Setenv("TEST_PLACE", "Berlin")
	_, dir, err := loadInstance(t, "format: 6\nlanguage: en\n", validDisplays, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, stateDirName), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, stateDirName, migratingMarker), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(dir); err == nil || !strings.Contains(err.Error(), "migration is in progress") {
		t.Fatalf("marker: %v", err)
	}
}

func TestMigrateDoesNotNeedSecrets(t *testing.T) {
	const secret = "PAPERBOY_REVIEW_MISSING_SECRET"
	os.Unsetenv(secret)
	t.Cleanup(func() { os.Unsetenv(secret) })
	dir := t.TempDir()
	writePageFile(t, filepath.Join(dir, configFileName), `format: 3
plugins:
  weather:
    config: { token: "${`+secret+`}" }
`)
	writePageFile(t, filepath.Join(dir, displaysDirName, "e1001.yaml"), "kind: image\nsize: [800, 480]\nppi: 125\n")
	if _, err := Migrate(MigrationOptions{Dir: dir}); err != nil {
		t.Fatalf("the migration must not need the runtime secrets: %v", err)
	}
	// The server, unlike the migration, expands the secret and refuses to start.
	if _, err := LoadConfig(dir); err == nil || !strings.Contains(err.Error(), secret) {
		t.Fatalf("LoadConfig must still expand the secret: %v", err)
	}
}

func TestMigrateIncompleteRunKeepsTheMarkerError(t *testing.T) {
	dir := writeV3Instance(t)
	if _, err := Migrate(MigrationOptions{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, stateDirName, migratingMarker)
	if err := os.WriteFile(marker, []byte("half\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(MigrationOptions{Dir: dir}); err == nil || !errors.Is(err, ErrMigrating) {
		t.Fatalf("a half-migrated instance must refuse a second run: %v", err)
	}
}

func TestMigrateValidationFailureKeepsTheSnapshot(t *testing.T) {
	dir := writeV3Instance(t)
	// A duplicate MAC is valid YAML but an invalid v4 configuration.
	writePageFile(t, filepath.Join(dir, devicesDirName, "zwei.yaml"), `display_type: e1001
mac: "AA:BB:CC:DD:EE:01"
`)
	if _, err := Migrate(MigrationOptions{Dir: dir}); err == nil {
		t.Fatal("a duplicate MAC must fail the migration")
	}
	snapshots, err := filepath.Glob(filepath.Join(dir, stateDirName, migrationsName, "v3-*", configFileName))
	if err != nil || len(snapshots) != 1 {
		t.Fatalf("snapshot after a validation failure: %v %v", snapshots, err)
	}
	if _, err := os.Stat(filepath.Join(dir, configDirName)); !os.IsNotExist(err) {
		t.Fatal("a failed validation must leave the old tree")
	}
	if _, err := os.Stat(filepath.Join(dir, pagesDirName)); err != nil {
		t.Fatalf("the old pages must stay: %v", err)
	}
}

func TestMigrateSnapshotWithState(t *testing.T) {
	dir := writeV3Instance(t)
	report, err := Migrate(MigrationOptions{Dir: dir, WithState: true})
	if err != nil {
		t.Fatal(err)
	}
	if !report.WithState {
		t.Fatal("the report must name the state snapshot")
	}
	for _, path := range []string{
		filepath.Join(report.Snapshot, stateDirName, devicesStateDirName, "AABBCCDDEE01.json"),
		filepath.Join(report.Snapshot, stateDirName, pluginsDirName, "weather", "state.json"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("with-state snapshot misses %s: %v", path, err)
		}
	}
	// The migration leaves state/devices in place, so a rollback restores the
	// same content.
	if _, err := os.Stat(filepath.Join(dir, stateDirName, "devices", "AABBCCDDEE01.json")); err != nil {
		t.Fatalf("the migrated state is gone: %v", err)
	}
}

func TestMigrateDryRunWithStateWritesNothing(t *testing.T) {
	dir := writeV3Instance(t)
	report, err := Migrate(MigrationOptions{Dir: dir, DryRun: true, WithState: true})
	if err != nil {
		t.Fatal(err)
	}
	if report.Snapshot != "" || !report.WithState {
		t.Fatalf("dry run: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(dir, configDirName)); !os.IsNotExist(err) {
		t.Fatal("dry run wrote the layout")
	}
}

func TestMigrateEmptyPluginEntries(t *testing.T) {
	dir := t.TempDir()
	writePageFile(t, filepath.Join(dir, configFileName), `language: de
plugins:
  countdown:
  weather:
    version:
    timeout:
    env:
    config:
  evcc:
    config: {}
`)
	writePageFile(t, filepath.Join(dir, displaysDirName, "e1001.yaml"), "kind: image\nsize: [800, 480]\nppi: 125\n")
	if _, err := Migrate(MigrationOptions{Dir: dir}); err != nil {
		t.Fatalf("an empty plugin entry must not fail the migration: %v", err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("the migrated instance does not load: %v", err)
	}
	if len(cfg.Plugins) != 3 {
		t.Fatalf("plugins: %+v", cfg.Plugins)
	}
	for _, name := range []string{"countdown", "weather", "evcc"} {
		if _, err := os.Stat(filepath.Join(dir, configDirName, pluginsDirName, name+".yaml")); err != nil {
			t.Fatalf("plugin file %s: %v", name, err)
		}
	}
}

func TestMigrateBarePluginsSection(t *testing.T) {
	dir := t.TempDir()
	writePageFile(t, filepath.Join(dir, configFileName), "language: de\nplugins:\n")
	writePageFile(t, filepath.Join(dir, displaysDirName, "e1001.yaml"), "kind: image\nsize: [800, 480]\nppi: 125\n")
	if _, err := Migrate(MigrationOptions{Dir: dir}); err != nil {
		t.Fatalf("a bare plugins key must not fail the migration: %v", err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("the migrated instance does not load: %v", err)
	}
	if len(cfg.Plugins) != 0 {
		t.Fatalf("plugins: %+v", cfg.Plugins)
	}
}

// TestMigrateKeepsDevicePins keeps hold and an own pin when the instance pin
// moves (ADR 0188).
func TestMigrateKeepsDevicePins(t *testing.T) {
	dir := t.TempDir()
	writePageFile(t, filepath.Join(dir, configFileName), "language: en\nfirmware:\n  version: v0.9.2\n")
	writePageFile(t, filepath.Join(dir, displaysDirName, "e1001.yaml"), "kind: image\nsize: [800, 480]\nppi: 125\n")
	devices := map[string]string{
		"flur": "display_type: e1001\nmac: \"AA:BB:CC:DD:EE:01\"\n",
		"hold": "display_type: e1001\nmac: \"AA:BB:CC:DD:EE:02\"\nfirmware: hold\n",
		"own":  "display_type: e1001\nmac: \"AA:BB:CC:DD:EE:03\"\nfirmware: v1.0.0\n",
	}
	for name, content := range devices {
		writePageFile(t, filepath.Join(dir, devicesDirName, name+".yaml"), content)
	}
	if _, err := Migrate(MigrationOptions{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	l := layoutOf(dir)
	for name, want := range map[string]string{
		"flur": "firmware: v0.9.2",
		"hold": "firmware: hold",
		"own":  "firmware: v1.0.0",
	} {
		data, err := os.ReadFile(filepath.Join(l.DevicesDir, name+".yaml"))
		if err != nil || !strings.Contains(string(data), want) {
			t.Fatalf("%s: %v\n%s", name, err, data)
		}
		if name != "flur" && strings.Contains(string(data), "v0.9.2") {
			t.Fatalf("%s took the instance pin:\n%s", name, data)
		}
	}
}

// TestManifestFirmwarePin reads the instance pin and refuses a version that is
// not one, so the migration never writes an invalid device file (ADR 0188).
func TestManifestFirmwarePin(t *testing.T) {
	for text, want := range map[string]string{
		"firmware:\n  version: 1.2.3\n":  "v1.2.3",
		"firmware:\n  version: v1.2.3\n": "v1.2.3",
		"firmware:\n  version: main\n":   "",
		"language: en\n":                 "",
	} {
		if got := manifestFirmwarePin([]byte(text)); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
