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
	writePageFile(t, filepath.Join(dir, pagesDirName, "eins.yaml"), textPage("eins"))
	writePageFile(t, filepath.Join(dir, plansDirName, "zimmer.yaml"), "pages: [eins]\n")
	writePageFile(t, filepath.Join(dir, pluginsDirName, "weather-v1.2.3"), "program")
	writePageFile(t, filepath.Join(dir, firmwareDirName, "e1001-v1.0.0.bin"), "image")
	writePageFile(t, filepath.Join(dir, stateDirName, "editor", "pages", "alt", "1.yaml"), "old")
	writePageFile(t, filepath.Join(dir, stateDirName, "download", "plugins", "cache.json"), `{}`)
	return dir
}

func TestMigrateV3Instance(t *testing.T) {
	dir := writeV3Instance(t)
	report, err := Migrate(MigrationOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if report.AlreadyV4 || len(report.Split) != 1 || report.Split[0] != "weather" {
		t.Fatalf("report: %+v", report)
	}
	if len(report.Battery) != 1 || report.Battery[0] != "flur" {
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
		filepath.Join(l.FirmwareDir, "e1001-v1.0.0.bin"),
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
	if !strings.Contains(string(manifest), "format: 4") || strings.Contains(string(manifest), "battery") ||
		strings.Contains(string(manifest), "min_battery_volts") || strings.Contains(string(manifest), "plugins:") {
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
	if report.Snapshot == "" {
		t.Fatal("no snapshot")
	}
	if _, err := os.Stat(filepath.Join(report.Snapshot, configFileName)); err != nil {
		t.Fatalf("snapshot manifest: %v", err)
	}
	if _, err := os.Stat(filepath.Join(report.Snapshot, pluginsDirName, "weather-v1.2.3")); !os.IsNotExist(err) {
		t.Fatal("the snapshot must not carry programs")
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
	if !report.AlreadyV4 {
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
	_, _, err := loadInstance(t, strings.Replace(validConfig, "format: 4", "format: 5", 1), validDisplays, nil)
	if err == nil || !strings.Contains(err.Error(), "needs a newer Paperboy") || !errors.Is(err, ErrLayout) {
		t.Fatalf("format 5: %v", err)
	}
}

func TestLoadConfigRejectsMigrationMarker(t *testing.T) {
	t.Setenv("TEST_PLACE", "Berlin")
	_, dir, err := loadInstance(t, validConfig, validDisplays, nil)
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
