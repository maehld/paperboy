package paperboy

import (
	"go.yaml.in/yaml/v3"

	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/server/internal/download"
	"github.com/maehld/paperboy/server/internal/otamanifest"
)

// releaseFeed is a fake release API with assets, used by the download tests.
type releaseFeed struct {
	t     *testing.T
	tags  []string
	files map[string][]byte // "<tag>/<name>"
	pre   map[string]bool   // tag -> published as a prerelease (ADR 0089)
}

func newReleaseFeed(t *testing.T, tags ...string) (*releaseFeed, *httptest.Server) {
	f := &releaseFeed{t: t, tags: tags, files: map[string][]byte{}, pre: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/me/paperboy/releases", func(w http.ResponseWriter, r *http.Request) {
		type asset struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		}
		type release struct {
			TagName    string  `json:"tag_name"`
			Prerelease bool    `json:"prerelease"`
			Assets     []asset `json:"assets"`
		}
		var out []release
		for _, tag := range f.tags {
			rel := release{TagName: tag, Prerelease: f.pre[tag]}
			for key := range f.files {
				fileTag, name, ok := strings.Cut(key, "/")
				if ok && fileTag == tag {
					rel.Assets = append(rel.Assets, asset{Name: name,
						URL: "http://" + r.Host + "/releases/download/" + tag + "/" + name})
				}
			}
			out = append(out, rel)
		}
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/releases/download/", func(w http.ResponseWriter, r *http.Request) {
		data, ok := f.files[strings.TrimPrefix(r.URL.Path, "/releases/download/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, srv
}

// add stores an asset and appends its checksum to the release's SHA256SUMS.
func (f *releaseFeed) add(tag, name string, data []byte) {
	f.files[tag+"/"+name] = data
	sums := f.files[tag+"/SHA256SUMS"]
	sum := sha256.Sum256(data)
	f.files[tag+"/SHA256SUMS"] = append(sums, []byte(hex.EncodeToString(sum[:])+"  "+name+"\n")...)
}

// zipOf builds an archive with the given entries.
func zipOf(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// pluginEntry is how the test program appears in the plugin zip: the program is
// named <plugin>-v<version> (ADR 0075).
func pluginEntry(version string) string {
	return pluginEntryOf("testplugin", version)
}

// pluginEntryOf names one program of a plugin zip (ADR 0075).
func pluginEntryOf(plugin, version string) string {
	if runtime.GOOS == "windows" {
		return "plugins/" + plugin + "-v" + version + ".exe"
	}
	return "plugins/" + plugin + "-v" + version
}

// downloadConfig builds an instance configuration with the download section.
func downloadConfig(t *testing.T, source, plugins, firmware string) string {
	t.Helper()
	return downloadConfigInterval(t, source, plugins, firmware, "")
}

// downloadConfigInterval adds a download interval (ADR 0062).
func downloadConfigInterval(t *testing.T, source, plugins, firmware, interval string) string {
	t.Helper()
	return fmt.Sprintf(timezoneConfig, "UTC") + `
download:
  source: ` + source + `
` + interval + `firmware:
  update: auto
` + firmware + `
plugins:
  testplugin:
` + plugins + `
    env: { PAPERBOY_TEST_PLUGIN: "1" }
    config: { secret: "x" }
`
}

// testDownloadServer builds an instance and a server for the download tests.
func testDownloadServer(t *testing.T, config string) *Server {
	t.Helper()
	dir := t.TempDir()
	writePageFile(t, filepath.Join(dir, configDirName, pagesDirName, "eins.yaml"), textPage("eins"))
	writePageFile(t, filepath.Join(dir, configDirName, plansDirName, "zimmer.yaml"), "pages: [eins]\n")
	manifest, plugin := splitTestPlugins(t, config)
	writeConfig(t, dir, manifest)
	for name, text := range plugin {
		writePluginConfig(t, dir, name, text)
	}
	writeDisplayFile(t, dir, "e1001", timezoneDisplay)
	writeDeviceFile(t, dir, "flur", planDeviceFile)
	return configServer(t, dir)
}

// runAllTrains runs the three release trains once, as a due check does, and
// returns the joined error of the two installable trains (ADR 0190).
func runAllTrains(ctx context.Context, s *Server) error {
	cfg := s.config()
	var errs []error
	if _, err := s.downloadPlugins(ctx, cfg); err != nil {
		errs = append(errs, err)
	}
	if err := s.downloadFirmware(ctx, cfg); err != nil {
		errs = append(errs, err)
	}
	s.checkPaperboyRelease(ctx, cfg)
	return errors.Join(errs...)
}

// checkAndWait starts every due train and waits until they all finish.
func checkAndWait(t *testing.T, s *Server) {
	t.Helper()
	s.checkDownloads(context.Background())
	deadline := time.Now().Add(5 * time.Second)
	for s.download.running() {
		if time.Now().After(deadline) {
			t.Fatal("a release check did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitTrain waits until one train's check finishes.
func waitTrain(t *testing.T, s *Server, tr train) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for s.download.view(tr).Running {
		if time.Now().After(deadline) {
			t.Fatalf("%s check did not finish", tr)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDownloadInstallsPluginsAndFirmware(t *testing.T) {
	feed, srv := newReleaseFeed(t, "v2.1.0")
	feed.add("v2.1.0", download.PluginAsset(), zipOf(t, map[string]string{
		pluginEntry("2.1.0"):   "program",
		"plugins/other-v0.1.0": "another plugin",
	}))
	priv := testOTAKey(t)
	signed, err := otamanifest.Sign(otamanifest.Manifest{
		Schema: otamanifest.Schema, Hardware: "e1001", Family: firmwareFamilyIDF,
		Version: "1.0.0", SHA256: otamanifest.SHA256Hex([]byte("image")),
	}, priv)
	if err != nil {
		t.Fatal(err)
	}
	feed.add("v2.1.0", download.FirmwareAsset, zipOf(t, map[string]string{
		"firmware/e1001-idf-v1.0.0.bin":          "image",
		"firmware/e1001-idf-v1.0.0.bin.manifest": string(otamanifest.Format(signed)),
		"firmware/e1001-esphome-v9.9.9.bin":      "esphome image",
		"firmware/sticky-v9.9.9.bin":             "legacy image",
		"firmware/sticky-idf-v0.8.0.bin":         "own image",
	}))

	s := testDownloadServer(t, downloadConfig(t, srv.URL+"/repos/me/paperboy/releases", "", ""))
	if err := runAllTrains(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	cfg := s.config()
	program, version := pluginProgram(cfg.PluginsDir, "testplugin", "")
	if !strings.HasSuffix(program, "testplugin-v2.1.0"+exeSuffix()) || version != "v2.1.0" {
		t.Fatalf("plugin program: %q %q", program, version)
	}
	if _, err := os.Stat(filepath.Join(cfg.FirmwareDir, "e1001-idf-v1.0.0.bin")); err != nil {
		t.Fatalf("firmware image missing: %v", err)
	}
	// Every idf image of the bundle is installed: a display type's name says
	// nothing about the hardware a device reports (ADR 0061).
	if _, err := os.Stat(filepath.Join(cfg.FirmwareDir, "sticky-idf-v0.8.0.bin")); err != nil {
		t.Fatalf("image of an unconfigured hardware type missing: %v", err)
	}
	for _, ignored := range []string{"e1001-esphome-v9.9.9.bin", "sticky-v9.9.9.bin"} {
		if _, err := os.Stat(filepath.Join(cfg.FirmwareDir, ignored)); !os.IsNotExist(err) {
			t.Fatalf("ignored image %s must not be installed: %v", ignored, err)
		}
	}
	// The archives are staged in cache/tmp and leave nothing behind.
	if entries, err := os.ReadDir(cfg.TmpDir); err != nil || len(entries) != 0 {
		t.Fatalf("download staging not empty: %v %v", entries, err)
	}
	// The host now runs the downloaded program (spec changed, ADR 0049).
	spec := cfg.pluginSpecs()["testplugin"]
	if spec.Version != "v2.1.0" || !strings.HasSuffix(spec.Command[0], "testplugin-v2.1.0"+exeSuffix()) {
		t.Fatalf("plugin spec: %+v", spec)
	}
	// A device of the display type gets the downloaded image offered.
	dev := planDevice(t, s)
	dev.req.Hardware = "e1001"
	dev.req.Battery = &syncBattery{Volts: 3.9}
	if offer := offerOf(displayPage(t, s, dev)); offer == nil || offer["version"] != "1.0.0" ||
		offer["path"] != "/firmware/e1001-idf-v1.0.0.bin" || offer["family"] != firmwareFamilyIDF {
		t.Fatalf("firmware offer: %v", offer)
	}
	// The page says when the program and the image arrived: the file times of
	// what Paperboy installed.
	arrived := time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC)
	for _, file := range []string{program, filepath.Join(cfg.FirmwareDir, "e1001-idf-v1.0.0.bin")} {
		if err := os.Chtimes(file, arrived, arrived); err != nil {
			t.Fatal(err)
		}
	}
	// Each train has its own page (ADR 0154): the plugin program on one, the
	// firmware image on the other, both with the time they arrived.
	plugins := htmlRequest(t, s, "/ui/system/plugins").Body.String()
	for _, want := range []string{"testplugin", "v2.1.0", "Downloaded", "2026-03-04 05:06"} {
		if !strings.Contains(plugins, want) {
			t.Fatalf("plugins page lacks %q: %s", want, plugins)
		}
	}
	if strings.Contains(plugins, "e1001-idf-v1.0.0.bin") {
		t.Fatalf("the plugins page lists the firmware images: %s", plugins)
	}
	firmware := htmlRequest(t, s, "/ui/system/firmware").Body.String()
	for _, want := range []string{"e1001", "e1001-idf-v1.0.0.bin", "2026-03-04 05:06"} {
		if !strings.Contains(firmware, want) {
			t.Fatalf("firmware page lacks %q: %s", want, firmware)
		}
	}
	if strings.Contains(firmware, "testplugin") {
		t.Fatalf("the firmware page lists the plugins: %s", firmware)
	}
	for _, body := range []string{plugins, firmware} {
		if strings.Contains(body, "/ui/devices/") {
			t.Fatalf("a train page still lists the devices: %s", body)
		}
		if strings.Contains(body, "Release check") || strings.Contains(body, "Check now") || strings.Contains(body, "/ui/download") {
			t.Fatalf("a train page still carries the release check: %s", body)
		}
	}
	maintenance := htmlRequest(t, s, "/ui/system/maintenance").Body.String()
	for _, want := range []string{"Background jobs", "Release check · Plugins", "Release check · Firmware", "Release check · Paperboy", "Run Now", `action="/ui/system/maintenance/check"`} {
		if !strings.Contains(maintenance, want) {
			t.Fatalf("maintenance lacks %q: %s", want, maintenance)
		}
	}
	// The dashboard keeps a link, not the card: a running check must not
	// reload every device card.
	dash := htmlRequest(t, s, "/ui").Body.String()
	if strings.Contains(dash, "Check now") || !strings.Contains(dash, "href=\"/ui/system/plugins\"") {
		t.Fatalf("dashboard still carries the download card: %s", dash)
	}
	// A train page polls itself and keeps its own URI (ADR 0106).
	for _, page := range []struct{ path, body string }{
		{"/ui/system/plugins", plugins},
		{"/ui/system/firmware", firmware},
	} {
		if !strings.Contains(page.body, `hx-get="`+page.path+`"`) || !strings.Contains(page.body, `hx-trigger="every 5s`) {
			t.Fatalf("%s does not poll itself: %s", page.path, page.body)
		}
		for _, want := range []string{`hx-swap="innerMorph"`, `hx-select="#live > *"`, `id="live"`, `src="/ui/htmx.js"`} {
			if !strings.Contains(page.body, want) {
				t.Fatalf("%s misses %q: %s", page.path, want, page.body)
			}
		}
		if strings.Contains(page.body, `http-equiv="refresh"`) {
			t.Fatalf("%s still reloads the document: %s", page.path, page.body)
		}
	}
	// The cleanup preview keeps its list of files still: no poll may change
	// what the button next to it would delete.
	preview := htmlRequest(t, s, "/ui/system/maintenance?preview=inventory").Body.String()
	if strings.Contains(preview, "hx-get=") || strings.Contains(preview, "hx-trigger=") {
		t.Fatalf("the cleanup preview must not poll: %s", preview)
	}
}

func TestDownloadHonoursPins(t *testing.T) {
	feed, srv := newReleaseFeed(t, "plugins-v2.4.0", "v2.3.0", "v2.1.0", "v2.0.0")
	feed.add("plugins-v2.4.0", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.5.0"): "program newer"}))
	priv := testOTAKey(t)
	for _, rel := range []struct{ tag, plugin, image string }{
		{"v2.3.0", "1.4.0", "1.1.0"},
		{"v2.1.0", "1.3.0", "1.0.0"},
		{"v2.0.0", "1.2.0", "0.9.0"},
	} {
		feed.add(rel.tag, download.PluginAsset(), zipOf(t, map[string]string{pluginEntry(rel.plugin): "program " + rel.tag}))
		content := "image " + rel.tag
		signed, err := otamanifest.Sign(otamanifest.Manifest{
			Schema: otamanifest.Schema, Hardware: "e1001", Family: firmwareFamilyIDF,
			Version: rel.image, SHA256: otamanifest.SHA256Hex([]byte(content)),
		}, priv)
		if err != nil {
			t.Fatal(err)
		}
		name := "firmware/e1001-idf-v" + rel.image + ".bin"
		feed.add(rel.tag, download.FirmwareAsset, zipOf(t, map[string]string{
			name:               content,
			name + ".manifest": string(otamanifest.Format(signed)),
		}))
	}

	// A pin names a plugin version, not a release tag (ADR 0075). The firmware
	// has no instance-wide pin any more: the newest bundle installs (ADR 0188).
	config := downloadConfig(t, srv.URL+"/repos/me/paperboy/releases",
		"    version: v1.2.0\n", "")
	s := testDownloadServer(t, config)
	if err := runAllTrains(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	cfg := s.config()
	program, version := pluginProgram(cfg.PluginsDir, "testplugin", "v1.2.0")
	if !strings.HasSuffix(program, "testplugin-v1.2.0"+exeSuffix()) || version != "v1.2.0" {
		t.Fatalf("pinned plugin: %q %q", program, version)
	}
	for _, other := range []string{"v1.3.0", "v1.4.0", "v1.5.0"} {
		if _, err := os.Stat(filepath.Join(cfg.PluginsDir, "testplugin-"+other+exeSuffix())); !os.IsNotExist(err) {
			t.Fatalf("a pinned plugin must not install %s", other)
		}
	}
	if _, err := os.Stat(filepath.Join(cfg.FirmwareDir, "e1001-idf-v1.1.0.bin")); err != nil {
		t.Fatalf("the newest bundle must install: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.FirmwareDir, "e1001-idf-v0.9.0.bin")); !os.IsNotExist(err) {
		t.Fatal("an older bundle must not install")
	}
	dev := planDevice(t, s)
	dev.req.Hardware = "e1001"
	dev.req.Firmware = "1.0.0" // a newer image than the device runs is offered
	dev.req.Battery = &syncBattery{Volts: 3.9}
	if offer := offerOf(displayPage(t, s, dev)); offer == nil || offer["version"] != "1.1.0" {
		t.Fatalf("newest offer: %v", offer)
	}
	// A device pin marks its image on the train page.
	s.config().Devices[0].FirmwarePin = "v1.1.0"
	for _, page := range []struct{ path, pinned string }{
		{"/ui/system/plugins", "v1.2.0 <span class=\"muted\">(pinned)</span>"},
		{"/ui/system/firmware", "1.1.0 <span class=\"muted\">(pinned by "},
	} {
		body := htmlRequest(t, s, page.path).Body.String()
		if !strings.Contains(body, page.pinned) {
			t.Fatalf("%s lacks %q: %s", page.path, page.pinned, body)
		}
		if strings.Contains(body, "<th>Pin</th>") {
			t.Fatalf("%s still has a pin column: %s", page.path, body)
		}
	}
}

// TestDownloadPinResolvesAcrossReleases verifies that plugins sharing one pin
// resolve independently across the releases: one release need not carry all
// of them (ADR 0075).
func TestDownloadPinResolvesAcrossReleases(t *testing.T) {
	feed, srv := newReleaseFeed(t, "plugins-2026.11.22", "plugins-2026.11.21")
	feed.add("plugins-2026.11.22", download.PluginAsset(), zipOf(t, map[string]string{
		pluginEntryOf("alpha", "1.2.0"): "alpha program",
	}))
	feed.add("plugins-2026.11.21", download.PluginAsset(), zipOf(t, map[string]string{
		pluginEntryOf("beta", "1.2.0"): "beta program",
	}))
	config := fmt.Sprintf(timezoneConfig, "UTC") + `
download:
  source: ` + srv.URL + `/repos/me/paperboy/releases
firmware:
  update: auto
plugins:
  alpha:
    version: v1.2.0
  beta:
    version: v1.2.0
`
	s := testDownloadServer(t, config)
	changed, err := s.downloadPlugins(context.Background(), s.config())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("installing the pinned plugins must report a change")
	}
	cfg := s.config()
	for _, name := range []string{"alpha", "beta"} {
		program, version := pluginProgram(cfg.PluginsDir, name, "v1.2.0")
		want := name + "-v1.2.0" + exeSuffix()
		if !strings.HasSuffix(program, want) || version != "v1.2.0" {
			t.Fatalf("%s pin: program %q version %q, want suffix %q", name, program, version, want)
		}
	}
}

// TestDownloadUnresolvablePinKeepsOtherUpdates verifies that one pin without
// a matching release reports its error without blocking other pins or
// unpinned plugins (ADR 0075).
func TestDownloadUnresolvablePinKeepsOtherUpdates(t *testing.T) {
	feed, srv := newReleaseFeed(t, "plugins-2026.11.22")
	feed.add("plugins-2026.11.22", download.PluginAsset(), zipOf(t, map[string]string{
		pluginEntryOf("alpha", "1.2.0"): "alpha program",
		pluginEntryOf("fresh", "2.0.0"): "fresh program",
	}))
	config := fmt.Sprintf(timezoneConfig, "UTC") + `
download:
  source: ` + srv.URL + `/repos/me/paperboy/releases
firmware:
  update: auto
plugins:
  badone:
    version: v0.0.0
  badtwo:
    version: v9.9.9
  alpha:
    version: v1.2.0
  fresh:
    timeout: 10s
`
	s := testDownloadServer(t, config)
	changed, err := s.downloadPlugins(context.Background(), s.config())
	if err == nil {
		t.Fatal("unresolvable pins must report an error")
	}
	for _, want := range []string{"no release carries v0.0.0", "no release carries v9.9.9"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q lacks %q", err, want)
		}
	}
	if !changed {
		t.Fatal("the resolvable plugin and the unpinned plugin must still install")
	}
	cfg := s.config()
	if program, version := pluginProgram(cfg.PluginsDir, "alpha", "v1.2.0"); version != "v1.2.0" ||
		!strings.HasSuffix(program, "alpha-v1.2.0"+exeSuffix()) {
		t.Fatalf("pinned plugin alpha: %q %q", program, version)
	}
	if program, _ := pluginProgram(cfg.PluginsDir, "fresh", ""); !strings.HasSuffix(program, "fresh-v2.0.0"+exeSuffix()) {
		t.Fatalf("unpinned plugin fresh: %q", program)
	}
}

// TestDownloadSkipsHandPlacedProgram verifies that an unversioned program wins
// and keeps the download away (ADR 0060).
func TestDownloadSkipsHandPlacedProgram(t *testing.T) {
	feed, srv := newReleaseFeed(t, "v2.1.0")
	feed.add("v2.1.0", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("2.1.0"): "program"}))
	feed.add("v2.1.0", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.0.0.bin": "image"}))
	s := testDownloadServer(t, downloadConfig(t, srv.URL+"/repos/me/paperboy/releases", "", ""))
	if err := os.MkdirAll(s.config().PluginsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(s.config().PluginsDir, "testplugin"+exeSuffix())
	if err := os.WriteFile(own, []byte("own build"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := runAllTrains(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(s.config().PluginsDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), "-v") {
			t.Fatalf("nothing may be downloaded next to a hand-placed program: %s", e.Name())
		}
	}
}

// TestDownloadUpdatesDownloadedPlugin verifies that a newer plugin version in a
// release replaces the program in use with a new file next to the old one
// (ADR 0062, 0075).
func TestDownloadUpdatesDownloadedPlugin(t *testing.T) {
	feed, srv := newReleaseFeed(t, "plugins-2026.11.21", "firmware-2026.11.21")
	feed.add("plugins-2026.11.21", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.0.0"): "old program"}))
	feed.add("firmware-2026.11.21", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.0.0.bin": "image"}))
	s := testDownloadServer(t, downloadConfig(t, srv.URL+"/repos/me/paperboy/releases", "", ""))
	if err := runAllTrains(context.Background(), s); err != nil {
		t.Fatal(err)
	}

	// A newer release with the same plugin version downloads nothing: only the
	// plugin's own version decides (ADR 0075).
	feed.tags = []string{"plugins-2026.11.22", "firmware-2026.11.22", "plugins-2026.11.21", "firmware-2026.11.21"}
	feed.add("plugins-2026.11.22", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.0.0"): "same program"}))
	feed.add("firmware-2026.11.22", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.0.0.bin": "image"}))
	if err := runAllTrains(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if _, version := pluginProgram(s.config().PluginsDir, "testplugin", ""); version != "v1.0.0" {
		t.Fatalf("an unchanged plugin version must not install anything, got %q", version)
	}

	feed.tags = []string{
		"plugins-2026.11.23", "firmware-2026.11.23",
		"plugins-2026.11.22", "firmware-2026.11.22",
		"plugins-2026.11.21", "firmware-2026.11.21",
	}
	feed.add("plugins-2026.11.23", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.1.0"): "new program"}))
	feed.add("firmware-2026.11.23", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.1.0.bin": "image"}))
	if err := runAllTrains(context.Background(), s); err != nil {
		t.Fatal(err)
	}

	cfg := s.config()
	program, version := pluginProgram(cfg.PluginsDir, "testplugin", "")
	if !strings.HasSuffix(program, "testplugin-v1.1.0"+exeSuffix()) || version != "v1.1.0" {
		t.Fatalf("plugin program: %q %q", program, version)
	}
	// The old version stays for a manual rollback, and the host restarts the
	// plugin on its next use because the resolved spec changed (ADR 0049).
	if _, err := os.Stat(filepath.Join(cfg.PluginsDir, "testplugin-v1.0.0"+exeSuffix())); err != nil {
		t.Fatalf("old plugin version missing: %v", err)
	}
	spec := cfg.pluginSpecs()["testplugin"]
	if spec.Version != "v1.1.0" || !strings.HasSuffix(spec.Command[0], "testplugin-v1.1.0"+exeSuffix()) {
		t.Fatalf("plugin spec: %+v", spec)
	}

	// Deleting the newer file rolls back to the older one; the same run does
	// not reinstall what the operator removed (ADR 0062).
	if err := os.Remove(filepath.Join(cfg.PluginsDir, "testplugin-v1.1.0"+exeSuffix())); err != nil {
		t.Fatal(err)
	}
	if err := runAllTrains(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	program, version = pluginProgram(cfg.PluginsDir, "testplugin", "")
	if !strings.HasSuffix(program, "testplugin-v1.0.0"+exeSuffix()) || version != "v1.0.0" {
		t.Fatalf("deleted version must fall back: %q %q", program, version)
	}
	if _, err := os.Stat(filepath.Join(cfg.PluginsDir, "testplugin-v1.1.0"+exeSuffix())); !os.IsNotExist(err) {
		t.Fatal("the deleted version must not be installed again in the same run")
	}
}

// TestDownloadsShowsLastBundles names the release tag a train's page used: a
// page names its own bundle and not the other train's (ADR 0190).
func TestDownloadsShowsLastBundles(t *testing.T) {
	feed, srv := newReleaseFeed(t, "plugins-2026.11.21", "firmware-2026.11.21")
	feed.add("plugins-2026.11.21", download.PluginAsset(), zipOf(t, map[string]string{
		pluginEntry("2.1.0"): "program",
	}))
	feed.add("firmware-2026.11.21", download.FirmwareAsset, zipOf(t, map[string]string{
		"firmware/e1001-idf-v1.0.0.bin": "image",
	}))
	s := testDownloadServer(t, downloadConfig(t, srv.URL+"/repos/me/paperboy/releases", "", ""))
	if err := runAllTrains(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	body := htmlRequest(t, s, "/ui/system/maintenance").Body.String()
	for _, want := range []string{"bundle plugins-2026.11.21", "bundle firmware-2026.11.21"} {
		if !strings.Contains(body, want) {
			t.Fatalf("maintenance lacks %q: %s", want, body)
		}
	}
	for _, path := range []string{"/ui/system/plugins", "/ui/system/firmware"} {
		page := htmlRequest(t, s, path).Body.String()
		if strings.Contains(page, "Last bundle") || strings.Contains(page, "Release check") {
			t.Fatalf("%s still carries the release check: %s", path, page)
		}
	}
}

// TestDownloadInterval verifies that each train follows its own interval and
// that a reload with a shorter interval applies without a restart (ADR 0062,
// 0190).
func TestDownloadInterval(t *testing.T) {
	feed, srv := newReleaseFeed(t, "plugins-2026.11.21", "firmware-2026.11.21")
	feed.add("plugins-2026.11.21", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.0.0"): "old program"}))
	feed.add("firmware-2026.11.21", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.0.0.bin": "image"}))
	source := srv.URL + "/repos/me/paperboy/releases"
	config := downloadConfigInterval(t, source, "", "",
		"  interval: 24h\n  plugin_interval: 2h\n  firmware_interval: 6h\n")
	s := testDownloadServer(t, config)
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	// The first check is due right away for both installable trains.
	checkAndWait(t, s)

	feed.tags = []string{"plugins-2026.11.22", "firmware-2026.11.22", "plugins-2026.11.21", "firmware-2026.11.21"}
	feed.add("plugins-2026.11.22", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.1.0"): "new program"}))
	feed.add("firmware-2026.11.22", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.1.0.bin": "new image"}))

	// After three hours the plugin train is due, the firmware train is not.
	now = now.Add(3 * time.Hour)
	checkAndWait(t, s)
	if _, version := pluginProgram(s.config().PluginsDir, "testplugin", ""); version != "v1.1.0" {
		t.Fatalf("the plugin train must follow its own interval, got %q", version)
	}
	if _, err := os.Stat(filepath.Join(s.config().FirmwareDir, "e1001-idf-v1.1.0.bin")); !os.IsNotExist(err) {
		t.Fatalf("the firmware train ran before its interval: %v", err)
	}

	// After six hours the firmware train is due too.
	now = now.Add(3 * time.Hour)
	checkAndWait(t, s)
	if _, err := os.Stat(filepath.Join(s.config().FirmwareDir, "e1001-idf-v1.1.0.bin")); err != nil {
		t.Fatalf("the firmware train must follow its own interval: %v", err)
	}

	// A reload with a shorter plugin interval applies at once, while the
	// firmware train keeps its longer one.
	writeConfig(t, s.config().Dir, downloadConfigInterval(t, source, "", "",
		"  interval: 24h\n  plugin_interval: 1h\n  firmware_interval: 12h\n"))
	feed.tags = []string{"plugins-2026.11.23", "firmware-2026.11.23", "plugins-2026.11.22", "firmware-2026.11.22",
		"plugins-2026.11.21", "firmware-2026.11.21"}
	feed.add("plugins-2026.11.23", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.2.0"): "newest program"}))
	feed.add("firmware-2026.11.23", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.2.0.bin": "newest image"}))
	now = now.Add(2 * time.Hour)
	checkAndWait(t, s)
	if _, version := pluginProgram(s.config().PluginsDir, "testplugin", ""); version != "v1.2.0" {
		t.Fatalf("the shorter plugin interval from the reload must apply, got %q", version)
	}
	if _, err := os.Stat(filepath.Join(s.config().FirmwareDir, "e1001-idf-v1.2.0.bin")); !os.IsNotExist(err) {
		t.Fatalf("the firmware train ignored its longer interval: %v", err)
	}
}

func TestDownloadIntervalValidation(t *testing.T) {
	cfg, _, err := loadConfig(t, withoutPlugins(t, downloadConfigInterval(t, "https://example.invalid", "", "", "")))
	if err != nil || cfg.Download.Interval != defaultDownloadInterval ||
		cfg.Download.PluginInterval != defaultDownloadInterval ||
		cfg.Download.FirmwareInterval != defaultDownloadInterval {
		t.Fatalf("default intervals: %+v %v", cfg.Download, err)
	}
	cfg, _, err = loadConfig(t, withoutPlugins(t, downloadConfigInterval(t, "https://example.invalid", "", "",
		"  plugin_interval: 2h\n")))
	if err != nil || cfg.Download.PluginInterval != 2*time.Hour ||
		cfg.Download.FirmwareInterval != defaultDownloadInterval {
		t.Fatalf("one train interval: %+v %v", cfg.Download, err)
	}
	if _, _, err := loadConfig(t, withoutPlugins(t, downloadConfigInterval(t, "https://example.invalid", "", "",
		"  interval: 30m\n"))); err == nil || !strings.Contains(err.Error(), "at least 1h") {
		t.Fatalf("short shared interval: %v", err)
	}
	if _, _, err := loadConfig(t, withoutPlugins(t, downloadConfigInterval(t, "https://example.invalid", "", "",
		"  firmware_interval: 30m\n"))); err == nil || !strings.Contains(err.Error(), "firmware_interval") {
		t.Fatalf("short firmware interval: %v", err)
	}
}

// TestDownloadCheckEndpoint verifies that a train page's button starts a check
// of that train only and returns to the page at once (ADR 0062, 0190).
func TestDownloadCheckEndpoint(t *testing.T) {
	feed, srv := newReleaseFeed(t, "v2.1.0")
	feed.add("v2.1.0", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.0.0"): "program"}))
	feed.add("v2.1.0", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.0.0.bin": "image"}))
	s := testDownloadServer(t, downloadConfig(t, srv.URL+"/repos/me/paperboy/releases", "", ""))

	post := func(form string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/ui/system/maintenance/check", strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		s.Handler().ServeHTTP(rec, req)
		return rec
	}

	// The plugin button checks the plugin train and installs nothing of
	// the firmware train.
	rec := post("train=plugins")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui/system/maintenance?check=plugins" {
		t.Fatalf("plugins button: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	waitTrain(t, s, trainPlugins)
	if _, version := pluginProgram(s.config().PluginsDir, "testplugin", ""); version != "v1.0.0" {
		t.Fatalf("the plugin button must install the plugin, got %q", version)
	}
	if _, err := os.Stat(filepath.Join(s.config().FirmwareDir, "e1001-idf-v1.0.0.bin")); !os.IsNotExist(err) {
		t.Fatalf("the plugin button installed firmware too: %v", err)
	}

	// The firmware page's button checks the firmware train only.
	rec = post("train=firmware")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui/system/maintenance?check=firmware" {
		t.Fatalf("firmware button: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	waitTrain(t, s, trainFirmware)
	if _, err := os.Stat(filepath.Join(s.config().FirmwareDir, "e1001-idf-v1.0.0.bin")); err != nil {
		t.Fatalf("the firmware button must install the image: %v", err)
	}

	// A request without a train names no train to check.
	if rec := post(""); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing train: %d", rec.Code)
	}

	body := htmlRequest(t, s, "/ui/system/maintenance").Body.String()
	if strings.Count(body, "Run Now") != 6 {
		t.Fatalf("maintenance lacks the Run Now buttons: %s", body)
	}
	for _, path := range []string{"/ui/system/plugins", "/ui/system/firmware"} {
		page := htmlRequest(t, s, path).Body.String()
		if strings.Contains(page, "Check now") || strings.Contains(page, "Run Now") {
			t.Fatalf("%s still carries a check button: %s", path, page)
		}
	}
}

// TestDownloadTrainsFailIndependently covers the separate locks and statuses: a
// failing plugin train leaves the firmware train and its result untouched
// (ADR 0190).
func TestDownloadTrainsFailIndependently(t *testing.T) {
	feed, srv := newReleaseFeed(t, "v2.1.0")
	feed.add("v2.1.0", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.0.0"): "program"}))
	feed.add("v2.1.0", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.0.0.bin": "image"}))
	s := testDownloadServer(t, downloadConfig(t, srv.URL+"/repos/me/paperboy/releases", "    version: v9.9.9\n", ""))
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	checkAndWait(t, s)

	plugins, firmware := s.download.view(trainPlugins), s.download.view(trainFirmware)
	if !strings.Contains(plugins.Error, "no release carries v9.9.9") {
		t.Fatalf("plugin error: %q", plugins.Error)
	}
	if firmware.Error != "" || firmware.LastOK.IsZero() {
		t.Fatalf("firmware train: %+v", firmware)
	}
	if _, err := os.Stat(filepath.Join(s.config().FirmwareDir, "e1001-idf-v1.0.0.bin")); err != nil {
		t.Fatalf("the firmware train must run although plugins failed: %v", err)
	}
	if body := htmlRequest(t, s, "/ui/system/firmware").Body.String(); strings.Contains(body, "no release carries v9.9.9") {
		t.Fatalf("the firmware page shows the plugin error: %s", body)
	}
	dash := htmlRequest(t, s, "/ui").Body.String()
	if !strings.Contains(dash, "The last Plugins check failed") || !strings.Contains(dash, "no release carries v9.9.9") {
		t.Fatalf("dashboard does not name the failing train: %s", dash)
	}
	if strings.Contains(dash, "The last Firmware check failed") {
		t.Fatalf("dashboard blames the firmware train: %s", dash)
	}
}

// TestDownloadDashboardNamesEachFailedTrain names both failing trains with
// their own error and page (ADR 0190).
func TestDownloadDashboardNamesEachFailedTrain(t *testing.T) {
	_, srv := newReleaseFeed(t)
	s := testDownloadServer(t, downloadConfig(t, srv.URL+"/repos/me/paperboy/releases", "", ""))
	checkAndWait(t, s)

	if s.download.view(trainPlugins).Error == "" || s.download.view(trainFirmware).Error == "" {
		t.Fatalf("both trains must record their own error: %+v %+v",
			s.download.view(trainPlugins), s.download.view(trainFirmware))
	}
	dash := htmlRequest(t, s, "/ui").Body.String()
	for _, want := range []string{
		"The last Plugins check failed", "The last Firmware check failed",
		`href="/ui/system/plugins"`, `href="/ui/system/firmware"`,
	} {
		if !strings.Contains(dash, want) {
			t.Fatalf("dashboard lacks %q: %s", want, dash)
		}
	}
}

// TestDownloadsPageWithoutDownloadSection explains the missing section instead
// of drawing an empty page, and the dashboard links the page.
func TestDownloadsPageWithoutDownloadSection(t *testing.T) {
	s, _ := testServer(t)
	body := htmlRequest(t, s, "/ui/system/maintenance").Body.String()
	if !strings.Contains(body, "Background jobs") || !strings.Contains(body, "No download section") {
		t.Fatalf("maintenance lacks the missing download note: %s", body)
	}
	if !strings.Contains(htmlRequest(t, s, "/ui").Body.String(), `href="/ui/system/plugins"`) {
		t.Fatal("the dashboard does not link the downloads page")
	}
}

// paperboyConfig is an instance configuration with only a download section: a
// check has no plugin or firmware work to do, so only the hint about Paperboy
// itself runs (ADR 0101).
func paperboyConfig(t *testing.T, source string) string {
	t.Helper()
	return fmt.Sprintf(timezoneConfig, "UTC") + `
download:
  source: ` + source + `
plugins: {}
`
}

// setBuildVersion gives the test binary the version a release build carries
// (ADR 0056), which the hint compares against the releases (ADR 0101).
func setBuildVersion(t *testing.T, version string) {
	t.Helper()
	old := build
	build = buildVersion{Version: version, Go: old.Go}
	t.Cleanup(func() { build = old })
}

// TestPaperboyReleaseHint names a newer Paperboy release and installs nothing:
// the channel follows the running version, so a final build is never pointed at
// an rc (ADR 0101).
func TestPaperboyReleaseHint(t *testing.T) {
	feed, srv := newReleaseFeed(t, "server-v2.5.0-rc.1", "server-v2.4.0", "plugins-2026.11.21")
	feed.pre["server-v2.5.0-rc.1"] = true
	source := srv.URL + "/repos/me/paperboy/releases"

	for _, tc := range []struct {
		name    string
		running string
		want    string // newest version the running one hears about
		page    string // line on the releases page
	}{
		{"a final build follows the finals", "v2.3.0", "2.4.0", "2.4.0 is available"},
		{"a final build that is current", "v2.4.0", "", "up to date"},
		{"an rc follows the prereleases", "v2.5.0-rc.0", "2.5.0-rc.1", "2.5.0-rc.1 is available"},
		{"the newest rc is current", "v2.5.0-rc.1", "", "up to date"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setBuildVersion(t, tc.running)
			s := testDownloadServer(t, paperboyConfig(t, source))
			// The feed carries no firmware bundle, so the firmware half fails;
			// the hint still runs and stays out of the check's error (ADR 0101).
			_ = runAllTrains(context.Background(), s)

			update := s.download.hint()
			if !update.Compared || !update.Found || update.Version != tc.want {
				t.Fatalf("hint after %s: %+v, want version %q", tc.running, update, tc.want)
			}
			body := htmlRequest(t, s, "/ui/system/maintenance").Body.String()
			if !strings.Contains(body, tc.page) {
				t.Fatalf("downloads page lacks %q: %s", tc.page, body)
			}
			dash := htmlRequest(t, s, "/ui").Body.String()
			if tc.want == "" {
				if strings.Contains(dash, "is available") {
					t.Fatalf("dashboard points at a release although %s is current: %s", tc.running, dash)
				}
				return
			}
			// The version itself is the link; this feed has no browsable page,
			// so the text stays plain (ADR 0101).
			if !strings.Contains(dash, ">"+tc.want+" is available</p>") {
				t.Fatalf("dashboard lacks the hint %q: %s", tc.want, dash)
			}
		})
	}
}

// TestPaperboyReleaseHintForDevBuild stays quiet: a local build has no release
// version to compare with (ADR 0056, 0101).
func TestPaperboyReleaseHintForDevBuild(t *testing.T) {
	_, srv := newReleaseFeed(t, "v9.9.9")
	s := testDownloadServer(t, paperboyConfig(t, srv.URL+"/repos/me/paperboy/releases"))
	setBuildVersion(t, "v0.0.0-20261030223002-0bb9c234b652")

	_ = runAllTrains(context.Background(), s)
	update := s.download.hint()
	if !update.Checked || update.Compared || update.Found || update.Version != "" {
		t.Fatalf("a dev build must not compare: %+v", update)
	}
	if body := htmlRequest(t, s, "/ui/system/maintenance").Body.String(); !strings.Contains(body, "dev build, no comparison") {
		t.Fatalf("downloads page lacks the dev build note: %s", body)
	}
	if dash := htmlRequest(t, s, "/ui").Body.String(); strings.Contains(dash, "is available") {
		t.Fatalf("the dashboard names a release for a dev build: %s", dash)
	}
}

// TestPaperboyReleaseHintWithoutPaperboyTrain stays silent instead of failing
// the check: a mirror may only carry plugin and firmware releases (ADR 0101).
func TestPaperboyReleaseHintWithoutPaperboyTrain(t *testing.T) {
	_, srv := newReleaseFeed(t, "plugins-2026.11.21", "firmware-2026.11.21")
	s := testDownloadServer(t, paperboyConfig(t, srv.URL+"/repos/me/paperboy/releases"))
	setBuildVersion(t, "v2.0.0")

	_ = runAllTrains(context.Background(), s)
	update := s.download.hint()
	if !update.Compared || update.Found || update.Version != "" {
		t.Fatalf("a source without Paperboy releases: %+v", update)
	}
	if body := htmlRequest(t, s, "/ui/system/maintenance").Body.String(); !strings.Contains(body, "no release in the channel") {
		t.Fatalf("downloads page lacks the note about the missing release: %s", body)
	}
}

// TestReleasePage links the public source and refuses to build a page for an API
// endpoint or another host (ADR 0101).
func TestReleasePage(t *testing.T) {
	const want = "https://github.com/maehld/paperboy/releases/tag/v2.4.0"
	for _, tc := range []struct{ source, want string }{
		{"", want},
		{"https://github.com/maehld/paperboy", want},
		{"https://github.com/maehld/paperboy/", want},
		{"https://github.com/maehld/paperboy/releases", want},
		{"https://example.com/repos/me/paperboy/releases", ""},
		{"https://api.github.com/repos/me/paperboy/releases", ""},
	} {
		if got := releasePage(tc.source, "v2.4.0"); got != tc.want {
			t.Fatalf("release page of %q: %q, want %q", tc.source, got, tc.want)
		}
	}
}

// exeSuffix is the platform suffix of a plugin program.
func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// prereleaseFeed is a release feed with one final and one prerelease release,
// each carrying a plugin program and a firmware image of the same version.
func prereleaseFeed(t *testing.T) (*releaseFeed, *httptest.Server) {
	t.Helper()
	feed, srv := newReleaseFeed(t, "v2.2.0-rc.1", "v2.1.0")
	feed.pre["v2.2.0-rc.1"] = true
	feed.add("v2.2.0-rc.1", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.1.0-rc.1"): "rc program"}))
	feed.add("v2.2.0-rc.1", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.1.0-rc.1.bin": "rc image"}))
	feed.add("v2.1.0", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.0.0"): "released program"}))
	feed.add("v2.1.0", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.0.0.bin": "released image"}))
	return feed, srv
}

// TestDownloadChannels verifies that the channel decides which delivery a check
// may install (ADR 0089).
func TestDownloadChannels(t *testing.T) {
	for _, tc := range []struct {
		name    string
		channel string
		program string
		image   string
	}{
		{"stable", "", "testplugin-v1.0.0", "e1001-idf-v1.0.0.bin"},
		{"latest", "  plugin_channel: latest\n  firmware_channel: latest\n", "testplugin-v1.1.0-rc.1", "e1001-idf-v1.1.0-rc.1.bin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, srv := prereleaseFeed(t)
			s := testDownloadServer(t, downloadConfigInterval(t, srv.URL+"/repos/me/paperboy/releases", "", "", tc.channel))
			if err := runAllTrains(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			cfg := s.config()
			program, _ := pluginProgram(cfg.PluginsDir, "testplugin", "")
			if !strings.HasSuffix(program, tc.program+exeSuffix()) {
				t.Fatalf("plugin program: %q", program)
			}
			if _, err := os.Stat(filepath.Join(cfg.FirmwareDir, tc.image)); err != nil {
				t.Fatalf("firmware image %s: %v", tc.image, err)
			}
			// The other channel's image is not touched: a check installs one
			// delivery, it does not mix them.
			other := "e1001-idf-v1.1.0-rc.1.bin"
			if tc.name == "latest" {
				other = "e1001-idf-v1.0.0.bin"
			}
			if _, err := os.Stat(filepath.Join(cfg.FirmwareDir, other)); !os.IsNotExist(err) {
				t.Fatalf("channel %s installed %s", tc.name, other)
			}
		})
	}
}

// TestDownloadPinBypassesChannel verifies that a pin names a version, not a
// delivery: a version out of a prerelease release is installed although the
// channel is stable (ADR 0089).
func TestDownloadPinBypassesChannel(t *testing.T) {
	feed, srv := newReleaseFeed(t, "plugins-2026.11.21-rc.1", "firmware-2026.11.21")
	feed.pre["plugins-2026.11.21-rc.1"] = true
	feed.add("plugins-2026.11.21-rc.1", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.5.0-rc.1"): "pinned rc"}))
	feed.add("firmware-2026.11.21", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.0.0.bin": "image"}))
	s := testDownloadServer(t, downloadConfig(t, srv.URL+"/repos/me/paperboy/releases", "    version: v1.5.0-rc.1\n", ""))
	if err := runAllTrains(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	program, version := pluginProgram(s.config().PluginsDir, "testplugin", "v1.5.0-rc.1")
	if !strings.HasSuffix(program, "testplugin-v1.5.0-rc.1"+exeSuffix()) || version != "v1.5.0-rc.1" {
		t.Fatalf("pinned prerelease: %q %q", program, version)
	}
}

// TestDownloadChannelSkipsPrereleaseInAStableRelease covers the second guard: a
// release nobody flagged must not smuggle an rc into stable (ADR 0089).
func TestDownloadChannelSkipsPrereleaseInAStableRelease(t *testing.T) {
	feed, srv := newReleaseFeed(t, "v2.1.0")
	feed.add("v2.1.0", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.0.0-rc.1"): "rc program"}))
	feed.add("v2.1.0", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.0.0-rc.1.bin": "rc image"}))
	s := testDownloadServer(t, downloadConfig(t, srv.URL+"/repos/me/paperboy/releases", "", ""))
	if err := runAllTrains(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if program, _ := pluginProgram(s.config().PluginsDir, "testplugin", ""); program != "" {
		t.Fatalf("stable installed a prerelease program: %q", program)
	}
	entries, err := os.ReadDir(s.config().FirmwareDir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("stable installed a prerelease image: %v", entries)
	}
}

// TestDownloadChannelValidation checks the two keys and their defaults.
func TestDownloadChannelValidation(t *testing.T) {
	cfg, _, err := loadConfig(t, withoutPlugins(t, downloadConfig(t, "https://example.invalid", "", "")))
	if err != nil || cfg.Download.PluginChannel != channelStable || cfg.Download.FirmwareChannel != channelStable {
		t.Fatalf("default channels: %+v %v", cfg.Download, err)
	}
	cfg, _, err = loadConfig(t, withoutPlugins(t, downloadConfigInterval(t, "https://example.invalid", "", "",
		"  plugin_channel: latest\n")))
	if err != nil || cfg.Download.PluginChannel != channelLatest || cfg.Download.FirmwareChannel != channelStable {
		t.Fatalf("one key alone: %+v %v", cfg.Download, err)
	}
	if _, _, err := loadConfig(t, withoutPlugins(t, downloadConfigInterval(t, "https://example.invalid", "", "",
		"  firmware_channel: beta\n"))); err == nil || !strings.Contains(err.Error(), "expected stable or latest") {
		t.Fatalf("unknown channel: %v", err)
	}
}

// TestDownloadCacheKeepsOneFilePerTrain verifies the cache layout: one directory
// per train, one zip per asset, and the learned entry lists survive it
// (ADR 0090).
func TestDownloadCacheKeepsOneFilePerTrain(t *testing.T) {
	feed, srv := newReleaseFeed(t, "v2.1.0")
	feed.add("v2.1.0", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.0.0"): "program"}))
	feed.add("v2.1.0", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.0.0.bin": "image"}))
	s := testDownloadServer(t, downloadConfig(t, srv.URL+"/repos/me/paperboy/releases", "", ""))
	check := func() {
		t.Helper()
		if err := runAllTrains(context.Background(), s); err != nil {
			t.Fatal(err)
		}
		for _, train := range []string{"plugins", "firmware"} {
			dir := filepath.Join(s.config().ReleasesDir, train)
			files := cacheFiles(t, dir)
			if len(files) != 1 {
				t.Fatalf("%s cache: %v", train, files)
			}
			if _, err := os.Stat(filepath.Join(dir, "cache.json")); err != nil {
				t.Fatalf("%s cache.json: %v", train, err)
			}
		}
	}
	check()
	feed.tags = []string{"v2.2.0", "v2.1.0"}
	feed.add("v2.2.0", download.PluginAsset(), zipOf(t, map[string]string{pluginEntry("1.1.0"): "newer program"}))
	feed.add("v2.2.0", download.FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-idf-v1.1.0.bin": "newer image"}))
	check()
	if _, version := pluginProgram(s.config().PluginsDir, "testplugin", ""); version != "v1.1.0" {
		t.Fatalf("the second check must install the newer program, got %q", version)
	}
	// The programs and images are the inventory: both versions stay (ADR 0090).
	for _, name := range []string{"testplugin-v1.0.0", "testplugin-v1.1.0"} {
		if _, err := os.Stat(filepath.Join(s.config().PluginsDir, name+exeSuffix())); err != nil {
			t.Fatalf("inventory lost %s: %v", name, err)
		}
	}
}

// cacheFiles lists the archives of a cache directory, cache.json aside.
func cacheFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.Name() != "cache.json" && !e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

// splitTestPlugins separates a test manifest from its inline plugins section,
// so the download tests can still name a plugin inline (ADR 0183).
func splitTestPlugins(t *testing.T, text string) (string, map[string]string) {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Content) == 0 {
		return text, nil
	}
	root := doc.Content[0]
	plugins := map[string]string{}
	if node := mappingValue(root, "plugins"); node != nil && node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			name := node.Content[i].Value
			value := node.Content[i+1]
			out, err := marshalDocument(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{value}})
			if err != nil {
				t.Fatal(err)
			}
			plugins[name] = string(out)
		}
		removeMappingKey(root, "plugins")
	}
	out, err := marshalDocument(&doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), plugins
}

// withoutPlugins removes the inline plugins section that the download tests
// use for convenience, so a manifest can go through the v4 loader (ADR 0183).
func withoutPlugins(t *testing.T, config string) string {
	t.Helper()
	manifest, _ := splitTestPlugins(t, config)
	return manifest
}
