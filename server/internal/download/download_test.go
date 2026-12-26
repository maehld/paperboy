package download

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// releaseServer serves a fake release API and the files of its releases.
type releaseServer struct {
	t      *testing.T
	tags   []string
	files  map[string][]byte // "<tag>/<name>"
	pre    map[string]bool   // tag -> published as a prerelease
	notMod atomic.Int64
	etag   string
	noEtag bool
}

func newReleaseServer(t *testing.T, tags ...string) (*releaseServer, *httptest.Server) {
	rs := &releaseServer{t: t, tags: tags, files: map[string][]byte{}, pre: map[string]bool{}, etag: `"v1"`}
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/me/paperboy/releases", func(w http.ResponseWriter, r *http.Request) {
		if rs.noEtag || r.Header.Get("If-None-Match") != rs.etag {
			w.Header().Set("ETag", rs.etag)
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
			for _, tag := range rs.tags {
				rel := release{TagName: tag, Prerelease: rs.pre[tag]}
				for key := range rs.files {
					fileTag, name, ok := strings.Cut(key, "/")
					if ok && fileTag == tag {
						rel.Assets = append(rel.Assets, asset{Name: name, URL: rs.url(r, tag, name)})
					}
				}
				out = append(out, rel)
			}
			json.NewEncoder(w).Encode(out)
			return
		}
		rs.notMod.Add(1)
		w.WriteHeader(http.StatusNotModified)
	})
	mux.HandleFunc("/releases/download/", func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/releases/download/")
		data, ok := rs.files[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return rs, srv
}

func (rs *releaseServer) url(r *http.Request, tag, name string) string {
	return "http://" + r.Host + "/releases/download/" + tag + "/" + name
}

// add stores a file of a release; withSHA256 adds its checksum to SHA256SUMS.
func (rs *releaseServer) add(t *testing.T, tag, name string, data []byte) {
	rs.files[tag+"/"+name] = data
	sums := rs.sumFile(tag)
	sum := sha256.Sum256(data)
	sums = append(sums, []byte(hex.EncodeToString(sum[:])+"  "+name+"\n")...)
	rs.files[tag+"/SHA256SUMS"] = sums
}

// sumFile returns the checksums collected for the release so far.
func (rs *releaseServer) sumFile(tag string) []byte {
	return bytes.Clone(rs.files[tag+"/SHA256SUMS"])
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

func TestListUsesETag(t *testing.T) {
	rs, srv := newReleaseServer(t, "plugins-2026.11.21")
	rs.add(t, "plugins-2026.11.21", "paperboy-plugins-"+platformSuffix()+".zip", []byte("zip"))
	c := New(srv.URL+"/repos/me/paperboy/releases", "", t.TempDir())

	releases, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(releases) != 1 || releases[0].Tag != "plugins-2026.11.21" || releases[0].Version != "2026.11.21" {
		t.Fatalf("releases: %+v", releases)
	}
	if _, err := os.Stat(filepath.Join(c.Dir, "cache.json")); err != nil {
		t.Fatal("cache file missing")
	}
	again, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rs.notMod.Load() != 1 {
		t.Fatalf("second list must be conditional, got %d not-modified answers", rs.notMod.Load())
	}
	if len(again) != 1 || again[0].Tag != "plugins-2026.11.21" {
		t.Fatalf("cached releases: %+v", again)
	}
}

func TestVersionOf(t *testing.T) {
	for tag, want := range map[string]string{
		"v2.1.0":              "2.1.0",
		"server-v2.1.0":       "2.1.0",
		"plugins-2026.11.21":  "2026.11.21",
		"firmware-2026.11.21": "2026.11.21",
		"plugins-v2.2.0":      "2.2.0",
		"firmware-v1.0.0":     "1.0.0",
	} {
		if got := versionOf(tag); got != want {
			t.Fatalf("%s: %q", tag, got)
		}
	}
}

func TestPluginEntry(t *testing.T) {
	cases := map[string]struct {
		plugin, version string
		ok              bool
	}{
		"testplugin-v1.4.0":       {"testplugin", "1.4.0", true},
		"testplugin-v1.4.0.exe":   {"testplugin", "1.4.0", true},
		"testplugin-v2":           {"testplugin", "2", true},
		"testplugin-v1.4.0-rc.1":  {"testplugin", "1.4.0-rc.1", true},
		"testplugin-v1.4.0-bad/1": {"", "", false},
		"testplugin":              {"", "", false}, // an old zip ships unversioned programs
		"testplugin-vnext":        {"", "", false},
		"-v1.0.0":                 {"", "", false},
	}
	for name, want := range cases {
		plugin, version, ok := PluginEntry(name)
		if plugin != want.plugin || version != want.version || ok != want.ok {
			t.Fatalf("%s: %q %q %v", name, plugin, version, ok)
		}
	}
}

// TestPluginZipReadsTheVersionsInTheNames verifies that a plugin zip is read
// once and answers the version of every program it carries (ADR 0075).
func TestPluginZipReadsTheVersionsInTheNames(t *testing.T) {
	rs, srv := newReleaseServer(t, "v2.1.0")
	rs.add(t, "v2.1.0", PluginAsset(), zipOf(t, map[string]string{
		"plugins/weather-v1.4.0":  "weather",
		"plugins/calendar-v1.0.0": "calendar",
		"plugins/notes":           "unversioned",
	}))
	c := New(srv.URL+"/repos/me/paperboy/releases", "", t.TempDir())
	rel, ok, err := c.Latest(context.Background(), func(a Asset) bool { return a.Name == PluginAsset() })
	if err != nil || !ok {
		t.Fatalf("latest: %v %v", ok, err)
	}
	versions, path, err := c.PluginZip(context.Background(), rel)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "v2.1.0-"+PluginAsset() {
		t.Fatalf("archive: %q", path)
	}
	if len(versions) != 2 || versions["weather"] != "1.4.0" || versions["calendar"] != "1.0.0" {
		t.Fatalf("versions: %v", versions)
	}
	// The entry list outlives the zip (ADR 0090): after the cache dropped it,
	// the versions come from cache.json without a download, and Ensure fetches
	// the zip again only when it has to be unpacked.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	again, local, err := c.PluginZip(context.Background(), rel)
	if err != nil || again["weather"] != "1.4.0" || local != path {
		t.Fatalf("second read: %v %q %v", again, local, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("a cached entry list must not download the zip again")
	}
	if _, err := c.Ensure(context.Background(), rel, PluginAsset(), local); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("Ensure must fetch the zip again: %v", err)
	}
}

// TestListKeepsPrereleases verifies that the channel, not the list, decides
// about a prerelease (ADR 0089).
func TestListKeepsPrereleases(t *testing.T) {
	rs, srv := newReleaseServer(t, "server-v2.2.0-rc.1", "server-v2.1.0")
	rs.pre["server-v2.2.0-rc.1"] = true
	rs.add(t, "server-v2.2.0-rc.1", FirmwareAsset, []byte("rc"))
	rs.add(t, "server-v2.1.0", FirmwareAsset, []byte("final"))
	c := New(srv.URL+"/repos/me/paperboy/releases", "", t.TempDir())

	releases, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(releases) != 2 || releases[0].Tag != "server-v2.2.0-rc.1" || !releases[0].Prerelease || releases[1].Prerelease {
		t.Fatalf("releases: %+v", releases)
	}
	if releases[0].Version != "2.2.0-rc.1" {
		t.Fatalf("version of a prerelease tag: %q", releases[0].Version)
	}
}

// TestCachedVersionsAnswersWithoutADownload reads a zip once and answers its
// versions afterwards, which keeps a pin's lookup free (ADR 0090).
func TestPruneKeepsOneZipPerAsset(t *testing.T) {
	rs, srv := newReleaseServer(t, "v2.1.0", "v2.0.0")
	for _, tag := range []string{"v2.1.0", "v2.0.0"} {
		rs.add(t, tag, PluginAsset(), zipOf(t, map[string]string{"plugins/weather-v1.0.0": "program"}))
	}
	c := New(srv.URL+"/repos/me/paperboy/releases", "", t.TempDir())
	releases, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, archive, err := c.PluginZip(context.Background(), releases[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.Dir, "notes.txt"), []byte("stray"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.Prune(archive)
	entries, err := os.ReadDir(c.Dir)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if len(left) != 2 || left[0] != "cache.json" || left[1] != filepath.Base(archive) {
		t.Fatalf("cache after pruning: %v", left)
	}
}

func TestCachedVersionsAnswersWithoutADownload(t *testing.T) {
	rs, srv := newReleaseServer(t, "v2.1.0")
	rs.add(t, "v2.1.0", PluginAsset(), zipOf(t, map[string]string{"plugins/weather-v1.4.0-rc.1": "program"}))
	c := New(srv.URL+"/repos/me/paperboy/releases", "", t.TempDir())
	releases, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.CachedVersions("v2.1.0"); ok {
		t.Fatal("an unread release has no cached versions")
	}
	if _, _, err := c.PluginZip(context.Background(), releases[0]); err != nil {
		t.Fatal(err)
	}
	versions, ok := c.CachedVersions("v2.1.0")
	if !ok || versions["weather"] != "1.4.0-rc.1" {
		t.Fatalf("cached versions: %v %v", versions, ok)
	}
}

func TestBundleUsesConstantName(t *testing.T) {
	rs, srv := newReleaseServer(t, "v2.1.0")
	rs.add(t, "v2.1.0", FirmwareAsset, zipOf(t, map[string]string{"firmware/e1001-v1.0.0.bin": "image"}))
	c := New(srv.URL+"/repos/me/paperboy/releases", "", t.TempDir())
	rel, ok, err := c.Latest(context.Background(), func(a Asset) bool { return a.Name == FirmwareAsset })
	if err != nil || !ok {
		t.Fatalf("latest: %v %v", ok, err)
	}
	entries, path, err := c.Bundle(context.Background(), rel)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "v2.1.0-"+FirmwareAsset || len(entries) != 1 {
		t.Fatalf("bundle: %q %v", path, entries)
	}
	// The old versioned name is no longer a bundle (ADR 0063).
	legacy := Release{Tag: "v2.1.0", Assets: []Asset{{Name: "paperboy-firmware-2.1.0.zip"}}}
	if bundleName(legacy) != "" {
		t.Fatalf("legacy bundle name must not match: %q", bundleName(legacy))
	}
}

func TestFetchVerifiesChecksum(t *testing.T) {
	rs, srv := newReleaseServer(t, "v2.1.0")
	rs.add(t, "v2.1.0", FirmwareAsset, []byte("bundle"))
	rs.files["v2.1.0/SHA256SUMS"] = []byte("0000  " + FirmwareAsset + "\n")
	c := New(srv.URL+"/repos/me/paperboy/releases", "", t.TempDir())

	rel, ok, err := c.Latest(context.Background(), func(a Asset) bool { return a.Name == FirmwareAsset })
	if err != nil || !ok {
		t.Fatalf("latest: %v %v", ok, err)
	}
	if _, err := c.Fetch(context.Background(), rel, FirmwareAsset); err == nil ||
		!strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("wrong checksum must fail: %v", err)
	}
	if _, err := os.Stat(filepath.Join(c.Dir, "v2.1.0-"+FirmwareAsset)); !os.IsNotExist(err) {
		t.Fatal("a file with a wrong checksum must be removed")
	}

	rs.add(t, "v2.1.0", FirmwareAsset, []byte("bundle"))
	c = New(srv.URL+"/repos/me/paperboy/releases", "", t.TempDir()) // a check starts with fresh checksums
	again, _, err := c.Latest(context.Background(), func(a Asset) bool { return a.Name == FirmwareAsset })
	if err != nil {
		t.Fatal(err)
	}
	path, err := c.Fetch(context.Background(), again, FirmwareAsset)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "bundle" {
		t.Fatalf("download: %q %v", data, err)
	}
}

// TestFetchVerifiesBeforeFinalName verifies that the checksum runs while the
// archive still has its .part name and a mismatch never creates the final file.
func TestFetchVerifiesBeforeFinalName(t *testing.T) {
	data := []byte("bundle")
	for _, staged := range []bool{false, true} {
		name := "staging directory"
		if !staged {
			name = "target directory"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			tmp := ""
			if staged {
				tmp = t.TempDir()
			}
			final := filepath.Join(dir, "v2.1.0-"+FirmwareAsset)
			part := final + ".part"
			if staged {
				part = filepath.Join(tmp, "v2.1.0-"+FirmwareAsset+".part")
			}
			var sawFinal, sawPart atomic.Bool
			mux := http.NewServeMux()
			mux.HandleFunc("/bundle", func(w http.ResponseWriter, r *http.Request) {
				w.Write(data)
			})
			mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) {
				_, err := os.Stat(final)
				sawFinal.Store(err == nil)
				_, err = os.Stat(part)
				sawPart.Store(err == nil)
				w.Write([]byte(strings.Repeat("0", 64) + "  " + FirmwareAsset + "\n"))
			})
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)
			c := New(srv.URL, "", dir)
			c.Tmp = tmp
			rel := Release{Tag: "v2.1.0", Assets: []Asset{
				{Name: FirmwareAsset, URL: srv.URL + "/bundle"},
				{Name: "SHA256SUMS", URL: srv.URL + "/sums"},
			}}
			if _, err := c.Fetch(context.Background(), rel, FirmwareAsset); err == nil ||
				!strings.Contains(err.Error(), "checksum mismatch") {
				t.Fatalf("wrong checksum must fail: %v", err)
			}
			if sawFinal.Load() {
				t.Fatal("the archive had its final name before the checksum was verified")
			}
			if !sawPart.Load() {
				t.Fatal("the checksum must read the staged .part file")
			}
			if _, err := os.Stat(final); !os.IsNotExist(err) {
				t.Fatalf("a file with a wrong checksum must leave no final name: %v", err)
			}
			if _, err := os.Stat(part); !os.IsNotExist(err) {
				t.Fatalf("a file with a wrong checksum must leave no part file: %v", err)
			}
		})
	}
}

// TestFetchUsesIdleTimeoutInsteadOfTotalTimeout verifies that a slow transfer
// may run longer than the idle timeout while it keeps sending bytes, and that
// a stalled response fails at the idle timeout.
func TestFetchUsesIdleTimeoutInsteadOfTotalTimeout(t *testing.T) {
	payload := []byte(strings.Repeat("x", 20))
	sum := sha256.Sum256(payload)
	sums := hex.EncodeToString(sum[:]) + "  " + FirmwareAsset + "\n"
	newServer := func(t *testing.T, bundle http.HandlerFunc) *httptest.Server {
		t.Helper()
		mux := http.NewServeMux()
		mux.HandleFunc("/bundle", bundle)
		mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(sums))
		})
		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)
		return srv
	}
	relFor := func(srv *httptest.Server) Release {
		return Release{Tag: "v2.1.0", Assets: []Asset{
			{Name: FirmwareAsset, URL: srv.URL + "/bundle"},
			{Name: "SHA256SUMS", URL: srv.URL + "/sums"},
		}}
	}

	t.Run("slow progress", func(t *testing.T) {
		var srv *httptest.Server
		srv = newServer(t, func(w http.ResponseWriter, r *http.Request) {
			flusher, _ := w.(http.Flusher)
			for _, b := range payload {
				w.Write([]byte{b})
				if flusher != nil {
					flusher.Flush()
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
		c := New(srv.URL, "", t.TempDir())
		if c.HTTP.Timeout != 0 {
			t.Fatalf("the client still has a total timeout: %s", c.HTTP.Timeout)
		}
		// Keep ample headroom over a 10 ms byte interval for Windows timer
		// resolution and busy CI runners. The 20 bytes still outlast this idle.
		c.IdleTimeout = 120 * time.Millisecond
		start := time.Now()
		path, err := c.Fetch(context.Background(), relFor(srv), FirmwareAsset)
		if err != nil {
			t.Fatalf("a slow transfer with progress must finish: %v", err)
		}
		if elapsed := time.Since(start); elapsed < c.IdleTimeout {
			t.Fatalf("transfer took %s, shorter than the idle timeout %s", elapsed, c.IdleTimeout)
		}
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, payload) {
			t.Fatalf("downloaded %q, err %v", data, err)
		}
	})

	t.Run("stall", func(t *testing.T) {
		srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("x"))
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			select {
			case <-r.Context().Done():
			case <-time.After(time.Second):
			}
		})
		dir := t.TempDir()
		tmp := t.TempDir()
		c := New(srv.URL, "", dir)
		c.Tmp = tmp
		c.IdleTimeout = 50 * time.Millisecond
		start := time.Now()
		_, err := c.Fetch(context.Background(), relFor(srv), FirmwareAsset)
		if err == nil || !strings.Contains(err.Error(), "stalled") {
			t.Fatalf("a stalled response must fail at the idle timeout: %v", err)
		}
		// Leave headroom for a busy race-detector runner. The handler still
		// holds the response open, so a broken idle timer fails this bound.
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Fatalf("fetch waited %s for a stalled response", elapsed)
		}
		if _, err := os.Stat(filepath.Join(dir, "v2.1.0-"+FirmwareAsset)); !os.IsNotExist(err) {
			t.Fatalf("stalled download left a final archive: %v", err)
		}
		if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
			t.Fatalf("stalled download left staging files: %v %v", entries, err)
		}
	})
}

func TestCopyCappedRefusesOversizedAsset(t *testing.T) {
	for _, tc := range []struct {
		name    string
		body    string
		limit   int64
		wantErr bool
	}{
		{name: "below the cap", body: "1234", limit: 5},
		{name: "at the cap", body: "12345", limit: 5},
		{name: "above the cap", body: "123456", limit: 5, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			err := copyCapped(&buf, strings.NewReader(tc.body), tc.limit)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "larger than") {
					t.Fatalf("oversized asset must fail: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if buf.String() != tc.body {
				t.Fatalf("copied %q, want %q", buf.String(), tc.body)
			}
		})
	}
}

func TestExtractKeepsFlatEntries(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "bundle.zip")
	data := zipOf(t, map[string]string{
		"firmware/sticky-v1.0.0.bin":         "image",
		"firmware/e1001-v1.0.0.bin":          "other hardware",
		"firmware/notes.txt":                 "not an image",
		"firmware/../evil.bin":               "escape",
		"plugins/weather":                    "program",
		"plugins/sub/calendar":               "too deep",
		"plugins/weather-v9.9.9":             "versioned",
		"firmware/lcd2004/lcd2004-1.0.0.bin": "old bundle layout",
	})
	if err := os.WriteFile(archive, data, 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "firmware")
	names, err := Extract(archive, dest, func(name string) bool {
		return name == "sticky-v1.0.0.bin" || name == "weather" || name == "evil.bin" || name == "lcd2004-1.0.0.bin"
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 3 || names[0] != "lcd2004-1.0.0.bin" || names[1] != "sticky-v1.0.0.bin" || names[2] != "weather" {
		t.Fatalf("installed: %v", names)
	}
	if _, err := os.Stat(filepath.Join(dest, "sticky-v1.0.0.bin")); err != nil {
		t.Fatal(err)
	}
	// An old bundle keeps its images below the hardware type; they land flat.
	if _, err := os.Stat(filepath.Join(dest, "lcd2004-1.0.0.bin")); err != nil {
		t.Fatal(err)
	}
	// Existing files are never overwritten.
	if _, err := Extract(archive, dest, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dest, "sticky-v1.0.0.bin")); string(data) != "image" {
		t.Fatalf("file was replaced: %q", data)
	}
}

// platformSuffix returns the platform part of the plugin asset name.
func platformSuffix() string {
	name := PluginAsset()
	return strings.TrimSuffix(strings.TrimPrefix(name, "paperboy-plugins-"), ".zip")
}

func TestListSkipsUnusableTags(t *testing.T) {
	_, srv := newReleaseServer(t, "v2.1.0", "../evil", "plugins-v1.0.0/../x")
	c := New(srv.URL+"/repos/me/paperboy/releases", "", t.TempDir())
	releases, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(releases) != 1 || releases[0].Tag != "v2.1.0" {
		t.Fatalf("releases: %+v", releases)
	}
}

func TestExtractRefusesALyingSize(t *testing.T) {
	data := zipOf(t, map[string]string{"plugins/weather": "program"})
	// The central directory names the uncompressed size; a wrong one would
	// install a truncated file silently.
	i := bytes.Index(data, []byte("PK\x01\x02"))
	if i < 0 {
		t.Fatal("no central directory")
	}
	binary.LittleEndian.PutUint32(data[i+24:], 4096)
	dir := t.TempDir()
	archive := filepath.Join(dir, "plugins.zip")
	if err := os.WriteFile(archive, data, 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "plugins")
	if _, err := Extract(archive, dest, func(string) bool { return true }); err == nil {
		t.Fatal("a zip with a lying size was accepted")
	}
	if _, err := os.Stat(filepath.Join(dest, "weather")); !os.IsNotExist(err) {
		t.Fatalf("truncated file installed: %v", err)
	}
}
