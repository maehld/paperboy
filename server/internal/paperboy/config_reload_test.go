package paperboy

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
	"github.com/maehld/paperboy/server/internal/atomicfile"
)

const reloadConfig = `
format: 6
language: de
`

// reloadDisplay is the display type file of reloadConfig (ADR 0071).
const reloadDisplay = `
kind: image
size: [800, 480]
gray_levels: 4
ppi: 125
`

// reloadDevice is the device file of reloadConfig (ADR 0070).
const reloadDevice = `
display_type: e1001
protocol: paperboy
mac: "AA:BB:CC:DD:EE:01"
`

func writeConfig(t *testing.T, dir, content string) {
	t.Helper()
	writePageFile(t, filepath.Join(dir, configDirName, configFileName), content)
}

// configServer loads paperboy.yaml from dir like the binary does and fixes the
// clock so that replies are deterministic.
func configServer(t *testing.T, dir string) *Server {
	t.Helper()
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC) }
	return s
}

// TestConfigReloadChangesDeviceList verifies that a device added to
// paperboy.yaml registers without a restart and that a removed device stops
// being served (ADR 0047).
func TestConfigReloadChangesDeviceList(t *testing.T) {
	dir := t.TempDir()
	writePageFile(t, filepath.Join(dir, configDirName, pagesDirName, "seite.yaml"), textPage("eins"))
	writeConfig(t, dir, reloadConfig)
	writeDisplayFile(t, dir, "e1001", reloadDisplay)
	writeDeviceFile(t, dir, "flur", reloadDevice)
	s := configServer(t, dir)

	pair(t, s, "AA:BB:CC:DD:EE:01")
	if rec := register(t, s, `{"mac":"AA:BB:CC:DD:EE:01","hardware":"sticky"}`); rec.Code != http.StatusOK {
		t.Fatalf("registered device refused: %d %s", rec.Code, rec.Body)
	}
	resp := call(t, s, "/api/profiles", nil)
	profiles := resp["profiles"].([]any)
	if len(profiles) != 1 {
		t.Fatalf("profiles: %#v", profiles)
	}
	if p := profiles[0].(map[string]any); p["width"] != float64(800) {
		t.Fatalf("profile width not reloaded: %#v", p)
	}

	// A second device file registers without a restart.
	writeDeviceFile(t, dir, "kueche", strings.Replace(reloadDevice, "AA:BB:CC:DD:EE:01", "AA:BB:CC:DD:EE:02", 1))
	pair(t, s, "AA:BB:CC:DD:EE:02")
	if rec := register(t, s, `{"mac":"AA:BB:CC:DD:EE:02","hardware":"sticky"}`); rec.Code != http.StatusOK {
		t.Fatalf("added device does not register: %d %s", rec.Code, rec.Body)
	}

	// The device file disappears from devices/; without a restart it must no
	// longer register.
	if err := os.Remove(filepath.Join(dir, configDirName, devicesDirName, "flur.yaml")); err != nil {
		t.Fatal(err)
	}
	if rec := register(t, s, `{"mac":"AA:BB:CC:DD:EE:01","hardware":"sticky"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("removed device still registers: %d %s", rec.Code, rec.Body)
	}
	// The display type stays; only the device list changed.
	if resp := call(t, s, "/api/profiles", nil); len(resp["profiles"].([]any)) != 1 {
		t.Fatalf("profiles after removal: %#v", resp)
	}
}

// TestConfigReloadReloadsDisplayTypes verifies that a changed or added display
// type file applies without a restart (ADR 0047, 0071).
func TestConfigReloadReloadsDisplayTypes(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, reloadConfig)
	writeDisplayFile(t, dir, "e1001", reloadDisplay)
	s := configServer(t, dir)

	ppi := func() float64 {
		profiles := call(t, s, "/api/profiles", nil)["profiles"].([]any)
		for _, p := range profiles {
			if p.(map[string]any)["name"] == "e1001" {
				return p.(map[string]any)["ppi"].(float64)
			}
		}
		t.Fatal("display type e1001 is missing")
		return 0
	}
	if got := ppi(); got != 125 {
		t.Fatalf("ppi before the change: %v", got)
	}
	writeDisplayFile(t, dir, "e1001", strings.Replace(reloadDisplay, "ppi: 125", "ppi: 236", 1))
	if got := ppi(); got != 236 {
		t.Fatalf("ppi after the change: %v", got)
	}
	writeDisplayFile(t, dir, "small", "size: [40, 20]\nppi: 150\n")
	if n := len(call(t, s, "/api/profiles", nil)["profiles"].([]any)); n != 2 {
		t.Fatalf("profiles after adding a display type: %d", n)
	}
}

// TestConfigReloadKeepsLastValidOnBrokenDevice verifies that a broken device
// file keeps the last valid configuration active (ADR 0047, 0070).
func TestConfigReloadKeepsLastValidOnBrokenDevice(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, reloadConfig)
	writeDisplayFile(t, dir, "e1001", reloadDisplay)
	writeDeviceFile(t, dir, "flur", reloadDevice)
	s := configServer(t, dir)

	writeDeviceFile(t, dir, "flur", "display_type: [\n") // truncated, invalid YAML
	pair(t, s, "AA:BB:CC:DD:EE:01")
	if rec := register(t, s, `{"mac":"AA:BB:CC:DD:EE:01","hardware":"sticky"}`); rec.Code != http.StatusOK {
		t.Fatalf("broken device file must keep the last valid configuration: %d %s", rec.Code, rec.Body)
	}
}

// TestConfigReloadKeepsLastValid verifies that a broken paperboy.yaml keeps the
// last valid configuration active, like a broken plan keeps the last plan
// (ADR 0025, 0047).
func TestConfigReloadKeepsLastValid(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, reloadConfig)
	writeDisplayFile(t, dir, "e1001", reloadDisplay)
	s := configServer(t, dir)

	writeConfig(t, dir, "language: [\n") // truncated, invalid YAML
	if resp := call(t, s, "/api/profiles", nil); len(resp["profiles"].([]any)) != 1 {
		t.Fatalf("broken config must keep the last valid one: %#v", resp)
	}

	// Removing the file keeps the current configuration too.
	os.Remove(filepath.Join(dir, configFileName))
	if resp := call(t, s, "/api/profiles", nil); len(resp["profiles"].([]any)) != 1 {
		t.Fatalf("missing config must keep the current configuration: %#v", resp)
	}
}

// TestDegradedStartAppliesConfig verifies the startup path of the binary: with
// no usable paperboy.yaml the server still starts (ADR 0047), serves an empty
// configuration, and applies the file once it becomes valid.
func TestDegradedStartAppliesConfig(t *testing.T) {
	dir := t.TempDir()
	writePageFile(t, filepath.Join(dir, configDirName, pagesDirName, "seite.yaml"), textPage("eins"))
	if _, err := LoadConfig(dir); err == nil {
		t.Fatal("unexpected: directory without paperboy.yaml loads")
	}
	s, err := New(DegradedConfig(dir))
	if err != nil {
		t.Fatal(err)
	}
	if resp := callLocal(t, s, "/api/profiles"); len(resp["profiles"].([]any)) != 0 {
		t.Fatalf("degraded start must serve no profiles: %#v", resp)
	}

	writeConfig(t, dir, reloadConfig)
	writeDisplayFile(t, dir, "e1001", reloadDisplay)
	writeDeviceFile(t, dir, "flur", reloadDevice)
	if resp := call(t, s, "/api/profiles", nil); len(resp["profiles"].([]any)) != 1 {
		t.Fatalf("configuration not applied after a reload: %#v", resp)
	}
	pair(t, s, "AA:BB:CC:DD:EE:01")
	if rec := register(t, s, `{"mac":"AA:BB:CC:DD:EE:01","hardware":"sticky"}`); rec.Code != http.StatusOK {
		t.Fatalf("device cannot register after reload: %d %s", rec.Code, rec.Body)
	}
}

// TestMain doubles as the plugin of the tests below: with PAPERBOY_TEST_PLUGIN
// set, the copied test binary serves the plugin instead of running tests
// (ADR 0060: a plugin program is named like the plugin, without arguments).
func TestMain(m *testing.M) {
	if mode := os.Getenv("PAPERBOY_TEST_PLUGIN"); mode != "" {
		if mode == "old" {
			serveOldTestPlugin()
		} else {
			plugin.Serve(&testPlugin{})
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// serveOldTestPlugin speaks protocol 16: it declares its config keys but has no
// validate_config request, so the editor keeps the static checks (ADR 0267).
func serveOldTestPlugin() {
	enc := json.NewEncoder(os.Stdout)
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		var req plugin.Request
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			continue
		}
		m := plugin.Message{ID: req.ID, Version: 16}
		switch req.Action {
		case plugin.ActionConfigure, plugin.ActionLoadState:
		case plugin.ActionDescribe:
			d := (&testPlugin{}).Describe()
			m.Description = &d
		default:
			m.Error = fmt.Sprintf("unknown action %q", req.Action)
		}
		if err := enc.Encode(m); err != nil {
			return
		}
	}
}

// installTestPlugin copies the test binary into the instance's plugins
// directory as the program of the plugin, so that no command is needed.
func installTestPlugin(t *testing.T, dir, name string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, binDirName, pluginsDirName, name)
	if runtime.GOOS == "windows" {
		program += ".exe"
	}
	if err := os.MkdirAll(filepath.Dir(program), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(program, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

// testPlugin fills its widget black when its config says so. It answers one
// enum value for plan conditions from a file, so a test can take the data away
// (issue #458).
type testPlugin struct {
	black     bool
	stateFile string
}

func (p *testPlugin) Describe() plugin.Description {
	return plugin.Description{Title: "Test",
		Config:  testPluginConfig,
		Widgets: []plugin.WidgetInfo{{Widget: "area", Kinds: []string{plugin.KindImage}}},
		Values:  []plugin.ValueSpec{{Name: "state", Type: plugin.ValueEnum, Enum: []string{"normal", "low"}}}}
}

// testPluginConfig covers the config form types and a cross-field rule.
var testPluginConfig = map[string]plugin.Arg{
	"secret":     {Type: "string", Required: true, Secret: true, Description: "plugin secret"},
	"black":      {Type: "bool", Default: false, Description: "fill black"},
	"state_file": {Type: "string", Description: "value source file"},
	"email":      {Type: "string", Description: "account e-mail"},
	"password":   {Type: "string", Secret: true, Description: "account password"},
	"ratio":      {Type: "float", Default: 0.5, Description: "a ratio from 0 to 1"},
	"interval":   {Type: "duration", Default: "5m", Description: "interval"},
	"mode":       {Type: "string", Default: "auto", Enum: []any{"auto", "cards"}, EnumLabels: map[string]string{"auto": "Automatic"}, Description: "mode"},
	"modes":      {Type: "list", Enum: []any{"a", "b"}, Description: "enabled modes"},
	"cards":      {Type: "list", Description: "YAML entries"},
	"entries": {
		Type: "list", Description: "entries as URL or {name, url}",
		Items: &plugin.Arg{Type: "one_of", OneOf: []plugin.Arg{
			{Type: "string", Title: "URL", Description: "plain URL"},
			{Type: "object", Title: "Named entry", Fields: map[string]plugin.Arg{
				"name": {Type: "string", Description: "entry name"},
				"url":  {Type: "string", Required: true, Description: "entry URL"},
			}},
		}},
	},
	"groups": {
		Type: "map", Description: "groups by name",
		Values: &plugin.Arg{Type: "object", Fields: map[string]plugin.Arg{
			"items":   {Type: "list", Description: "group items", Items: &plugin.Arg{Type: "string"}},
			"enabled": {Type: "bool", Default: true, Description: "whether the group is enabled"},
		}},
	},
}

func (p *testPlugin) Configure(cfg plugin.Values, _ *plugin.Request) error {
	if cfg.String("secret", "") != "s3cret" {
		return fmt.Errorf("secret not expanded: %v", cfg["secret"])
	}
	p.black = cfg.Bool("black", false)
	p.stateFile = cfg.String("state_file", "")
	return nil
}

// ValidateConfig checks the test plugin's cross-field rules without network
// or state (ADR 0267).
func (p *testPlugin) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	errs := plugin.CheckConfig(cfg, testPluginConfig)
	if len(errs) > 0 {
		return errs
	}
	email, password := cfg.String("email", ""), cfg.String("password", "")
	switch {
	case email != "" && password == "":
		errs = append(errs, plugin.ConfigError{Key: "password", Message: "required when email is set"})
	case email == "" && password != "":
		errs = append(errs, plugin.ConfigError{Key: "email", Message: "required when password is set"})
	}
	if ratio := cfg.Float("ratio", 0.5); ratio < 0 || ratio > 1 {
		errs = append(errs, plugin.ConfigError{Key: "ratio", Message: "must be within 0..1"})
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

func (p *testPlugin) Render(_ *plugin.Request, _ plugin.WidgetRequest, img *image.Paletted) error {
	if p.black {
		render.FillSolid(img, img.Rect)
	}
	return nil
}

func (p *testPlugin) Values(req *plugin.Request) (map[string]plugin.Value, error) {
	for _, name := range req.Values {
		if name != "state" {
			return nil, fmt.Errorf("%w %q", plugin.ErrUnknownValue, name)
		}
	}
	if p.stateFile == "" {
		return nil, fmt.Errorf("no state file configured")
	}
	data, err := os.ReadFile(p.stateFile)
	if err != nil {
		return nil, err
	}
	switch strings.TrimSpace(string(data)) {
	case "low":
		return map[string]plugin.Value{"state": plugin.EnumValue("low")}, nil
	case "normal":
		return map[string]plugin.Value{"state": plugin.EnumValue("normal")}, nil
	}
	// The data is gone, like a plugin whose source fails.
	return nil, fmt.Errorf("no data")
}

// MaxAge keeps a value short, so a test can let the cache go stale.
func (*testPlugin) MaxAge(*plugin.Request) time.Duration { return time.Second }

// TestConfigReloadReconfiguresPlugins verifies that a plugin gets its config
// section with ${VAR} expanded, and that a changed section restarts it so the
// next page shows the new configuration (ADR 0047, 0049).
func TestConfigReloadReconfiguresPlugins(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PAPERBOY_TEST_SECRET", "s3cret")
	pluginYAML := func(black bool) string {
		return `env: { PAPERBOY_TEST_PLUGIN: "1" }
config: { black: ` + fmt.Sprint(black) + `, secret: "${PAPERBOY_TEST_SECRET}" }
`
	}
	writePageFile(t, filepath.Join(dir, configDirName, pagesDirName, "eins.yaml"), "kind: image\nlayout: {widget: test/area}\n")
	writePageFile(t, filepath.Join(dir, configDirName, plansDirName, "zimmer.yaml"), "pages: [eins]\n")
	installTestPlugin(t, dir, "test")
	writeConfig(t, dir, fmt.Sprintf(timezoneConfig, "UTC"))
	writePluginConfig(t, dir, "test", pluginYAML(true))
	writeDisplayFile(t, dir, "e1001", reloadDisplay)
	writeDeviceFile(t, dir, "flur", planDeviceFile)
	s := configServer(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx)
	dev := planDevice(t, s)
	if n := blackPixels(t, s, pagePath(displayPage(t, s, dev))); n < 800*480/2 {
		t.Fatalf("plugin with black: true drew %d black pixels", n)
	}
	writePluginConfig(t, dir, "test", pluginYAML(false))
	s.configurePlugins(s.config())
	if n := blackPixels(t, s, pagePath(displayPage(t, s, dev))); n > 800*480/10 {
		t.Fatalf("reconfigured plugin still draws black: %d pixels", n)
	}
}

func waitFor(t *testing.T, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestConfigLoaderConcurrentGets reads the configuration from many goroutines
// while the manifest changes, and observes every update without a data race.
func TestConfigLoaderConcurrentGets(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, reloadConfig)
	writeDisplayFile(t, dir, "e1001", reloadDisplay)
	s := configServer(t, dir)
	path := filepath.Join(dir, configDirName, configFileName)

	stop := make(chan struct{})
	errs := make(chan error, 16)
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				cfg := s.config()
				if cfg == nil || (cfg.Language != "de" && cfg.Language != "en") {
					select {
					case errs <- fmt.Errorf("unexpected config: %v", cfg):
					default:
					}
					return
				}
			}
		}()
	}
	for i := range 20 {
		language := "de"
		if i%2 == 1 {
			language = "en"
		}
		content := strings.Replace(reloadConfig, "language: de", "language: "+language, 1)
		content += strings.Repeat(" ", i%2)
		if err := atomicfile.WriteFileIn(path, []byte(content), 0o755, 0o644); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for s.config().Language != language {
			if time.Now().After(deadline) {
				t.Fatalf("configuration did not reload %q", language)
			}
			time.Sleep(time.Millisecond)
		}
	}
	close(stop)
	wg.Wait()
	select {
	case err := <-errs:
		t.Fatal(err)
	default:
	}
}

// TestDegradedStartRetriesUnchangedFile verifies that a degraded start applies
// paperboy.yaml even when its mod time and size did not change: a repaired file
// or a fixed permission must not need a restart or a touch (ADR 0047).
func TestDegradedStartRetriesUnchangedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, configDirName, configFileName)
	// Same length as the valid file, only the language is unsupported.
	broken := strings.Replace(reloadConfig, "language: de", "language: xx", 1)
	if len(broken) != len(reloadConfig) {
		t.Fatal("test setup: broken and valid file must have the same length")
	}
	writeDisplayFile(t, dir, "e1001", reloadDisplay)
	writeConfig(t, dir, broken)
	if _, err := LoadConfig(dir); err == nil {
		t.Fatal("unexpected: the broken configuration loads")
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(DegradedConfig(dir))
	if err != nil {
		t.Fatal(err)
	}
	if resp := call(t, s, "/api/profiles", nil); len(resp["profiles"].([]any)) != 0 {
		t.Fatalf("degraded start must serve no profiles: %#v", resp)
	}

	// Repair the file, then put the mod time back: only the content changed.
	writeConfig(t, dir, reloadConfig)
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(path); err != nil || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("test setup: the file signature changed: %v %v", after, err)
	}
	if resp := call(t, s, "/api/profiles", nil); len(resp["profiles"].([]any)) != 1 {
		t.Fatalf("degraded start did not retry the unchanged file: %#v", resp)
	}
}

// TestDegradedStartAnswers503: while paperboy.yaml is unusable, the device API
// answers 503 instead of 401 or 403, so a display keeps its key (ADR 0047, 0079).
func TestDegradedStartAnswers503(t *testing.T) {
	dir := t.TempDir()
	s, err := New(DegradedConfig(dir))
	if err != nil {
		t.Fatal(err)
	}
	if rec := register(t, s, `{"mac":"aa:bb:cc:dd:ee:01"}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("register: %d %s", rec.Code, rec.Body)
	}
	if rec := syncRaw(t, s, "stale-key", `{"reason":"timer","family":"idf"}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("sync: %d %s", rec.Code, rec.Body)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/device/text", nil)
	req.Header.Set("Authorization", "Bearer stale-key")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("text poll: %d %s", rec.Code, rec.Body)
	}
	// The register must not create a state file for a display it cannot judge.
	entries, err := os.ReadDir(filepath.Join(dir, stateDirName, devicesStateDirName))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("degraded register wrote %d state files", len(entries))
	}
}

// timezoneConfig is one device on a plan, parameterized by the global timezone.
const timezoneConfig = `
format: 6
timezone: %s
`

// timezoneDisplay is the display type file of timezoneConfig (ADR 0071).
const timezoneDisplay = `
kind: image
size: [800, 480]
ppi: 236
`

// planDeviceFile is the device of timezoneConfig (ADR 0070).
const planDeviceFile = `
display_type: e1001
protocol: paperboy
mac: "AA:BB:CC:DD:EE:01"
plan: zimmer
`

// TestConfigReloadMovesPlanWindows verifies that the global timezone is part of
// the plan cache key, so changing it re-parses the plans and the refresh windows
// move without a restart (ADR 0033, 0047, 0158).
func TestConfigReloadMovesPlanWindows(t *testing.T) {
	dir := t.TempDir()
	writePageFile(t, filepath.Join(dir, configDirName, pagesDirName, "eins.yaml"), textPage("eins"))
	writePageFile(t, filepath.Join(dir, configDirName, plansDirName, "zimmer.yaml"), `
pages: [eins]
refresh:
  default: 30m
  windows:
    - { from: "09:00", to: "17:00", interval: 5m }
`)
	writeConfig(t, dir, fmt.Sprintf(timezoneConfig, "UTC"))
	writeDisplayFile(t, dir, "e1001", timezoneDisplay)
	writeDeviceFile(t, dir, "flur", planDeviceFile)
	s := configServer(t, dir) // 08:00 UTC
	dev := planDevice(t, s)
	if got := displayPage(t, s, dev)["refresh_s"].(float64); got != 1800 {
		t.Fatalf("refresh at 08:00 UTC: %v", got)
	}

	// Central European Summer Time is two hours ahead: 10:00, inside the
	// window. Without the timezone in the cache key the plan would keep the
	// default interval.
	writeConfig(t, dir, fmt.Sprintf(timezoneConfig, "Europe/Berlin"))
	if got := displayPage(t, s, dev)["refresh_s"].(float64); got != 300 {
		t.Fatalf("refresh after the timezone change: %v", got)
	}
}
