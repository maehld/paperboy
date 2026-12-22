// Package download fetches plugin and firmware assets from releases
// (ADR 0060). It lists the releases of a repository, picks the newest one that
// carries a wanted asset, verifies a download against the release's
// SHA256SUMS, and unpacks the archives into the instance directories.
package download

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/maehld/paperboy/server/internal/semver"
)

// FirmwareAsset is the firmware bundle of a release; its name is constant
// because the release tag carries the version (ADR 0063).
const FirmwareAsset = "paperboy-firmware.zip"

// OfficialSource is the repository Paperboy comes from.
const OfficialSource = "https://github.com/maehld/paperboy"

const (
	// maxAsset caps one downloaded file. A plugin zip carries every program
	// with its embedded fonts and is tens of megabytes.
	maxAsset = 128 << 20
	// maxEntry caps one file inside an archive.
	maxEntry = 32 << 20
	// DefaultIdleTimeout is the longest a response may stall without bytes.
	// There is no total request timeout: a slow transfer may take as long as
	// it keeps making progress, up to maxAsset.
	DefaultIdleTimeout = 30 * time.Second
)

// Asset is one file of a release.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Release is one release as far as Paperboy needs it.
type Release struct {
	Tag        string  `json:"tag"`        // server-v2.1.0, plugins-2026.11.21, firmware-2026.11.21
	Version    string  `json:"version"`    // tag without the train prefix: 2.1.0
	Prerelease bool    `json:"prerelease"` // published as a prerelease (ADR 0089)
	Assets     []Asset `json:"assets"`
}

// Asset returns the named asset of the release.
func (r Release) Asset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// Client talks to the release API of one repository.
type Client struct {
	Source      string // https://github.com/maehld/paperboy, or the API base of a mirror
	Token       string // optional bearer token
	Dir         string // cache directory: <instance>/cache/releases/<train>
	Tmp         string // staging directory: <instance>/cache/tmp; empty = write target+".part"
	HTTP        *http.Client
	IdleTimeout time.Duration // longest wait for response bytes; 0 disables

	mu   sync.Mutex
	sums map[string]map[string]string // tag -> SHA256SUMS by file name
}

// New returns a client for the given source; an empty source is the official
// repository.
func New(source, token, dir string) *Client {
	if source == "" {
		source = OfficialSource
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = DefaultIdleTimeout
	return &Client{
		Source:      source,
		Token:       token,
		Dir:         dir,
		HTTP:        &http.Client{Transport: transport},
		IdleTimeout: DefaultIdleTimeout,
	}
}

// cacheFile is what the client remembers between checks (ADR 0060).
type cacheFile struct {
	ETag       string              `json:"etag,omitempty"`
	Releases   []Release           `json:"releases,omitempty"`
	Bundles    map[string][]string `json:"bundles,omitempty"`     // tag -> entries of its firmware bundle
	PluginZips map[string][]string `json:"plugin_zips,omitempty"` // tag -> entries of its plugin zip (ADR 0075)
}

// List returns the recent releases, newest first, drafts aside. Prereleases are
// part of the answer: the channel decides per train whether they may be used
// (ADR 0089). The answer is cached with its ETag, so a check that changes
// nothing costs one conditional request.
func (c *Client) List(ctx context.Context) ([]Release, error) {
	cache := c.readCache()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiBase()+"?per_page=100", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	c.authorize(req)
	if cache.ETag != "" {
		req.Header.Set("If-None-Match", cache.ETag)
	}
	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		return cache.Releases, nil
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("release list: %s", resp.Status)
	}
	var raw []struct {
		TagName    string `json:"tag_name"`
		Prerelease bool   `json:"prerelease"`
		Draft      bool   `json:"draft"`
		Assets     []struct {
			Name    string `json:"name"`
			URL     string `json:"url"`                  // API URL: works for private repositories too
			Browser string `json:"browser_download_url"` // plain link, public repositories only
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("release list: %w", err)
	}
	releases := make([]Release, 0, len(raw))
	for _, r := range raw {
		if r.Draft {
			continue
		}
		// The tag names a file in the cache, so a tag that is not a plain
		// version is skipped: it can never leave the cache directory.
		if !plainName(r.TagName) {
			slog.Warn("ignoring a release with an unusable tag", "tag", r.TagName)
			continue
		}
		rel := Release{Tag: r.TagName, Version: versionOf(r.TagName), Prerelease: r.Prerelease}
		for _, a := range r.Assets {
			u := a.URL
			if u == "" {
				u = a.Browser
			}
			rel.Assets = append(rel.Assets, Asset{Name: a.Name, URL: u})
		}
		releases = append(releases, rel)
	}
	cache.ETag = resp.Header.Get("ETag")
	cache.Releases = releases
	c.writeCache(cache)
	return releases, nil
}

// Latest returns the newest release that carries an asset matching pick, a
// prerelease included; callers that follow a channel filter before.
func (c *Client) Latest(ctx context.Context, pick func(Asset) bool) (Release, bool, error) {
	releases, err := c.List(ctx)
	if err != nil {
		return Release{}, false, err
	}
	for _, rel := range releases {
		for _, a := range rel.Assets {
			if pick(a) {
				return rel, true, nil
			}
		}
	}
	return Release{}, false, nil
}

// plainName reports whether a release tag can name a file in the cache. Tags
// are server-v1.2.3, plugins-2026.11.21 or firmware-2026.11.21, so anything
// outside letters,
// digits, dot, dash and underscore is refused.
func plainName(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '-' || r == '_':
		default:
			return false
		}
	}
	return true
}

// Fetch downloads an asset into the cache directory and verifies it against the
// release's SHA256SUMS. It returns the local file name.
func (c *Client) Fetch(ctx context.Context, rel Release, name string) (string, error) {
	if !plainName(rel.Tag) {
		return "", fmt.Errorf("%q: invalid release tag", rel.Tag)
	}
	asset, ok := rel.Asset(name)
	if !ok {
		return "", fmt.Errorf("%s: no asset %s", rel.Tag, name)
	}
	if strings.ContainsAny(name, `/\`) || name != filepath.Base(name) {
		return "", fmt.Errorf("%s: invalid asset name", name)
	}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(c.Dir, rel.Tag+"-"+name)
	part, err := c.download(ctx, asset.URL, target)
	if err != nil {
		return "", err
	}
	fail := func(err error) (string, error) {
		os.Remove(part)
		return "", err
	}
	sums, err := c.checksums(ctx, rel)
	if err != nil {
		return fail(err)
	}
	want, ok := sums[name]
	if !ok {
		return fail(fmt.Errorf("%s: %s is missing in SHA256SUMS", rel.Tag, name))
	}
	got, err := fileSHA256(part)
	if err != nil {
		return fail(err)
	}
	if !strings.EqualFold(got, want) {
		return fail(fmt.Errorf("%s: checksum mismatch for %s", rel.Tag, name))
	}
	if err := os.Rename(part, target); err != nil {
		return fail(err)
	}
	return target, nil
}

// Bundle returns the entry names of the release's firmware bundle and the local
// zip; a bundle is only downloaded and read once per release. The answer needs
// no file on disk: the entries outlive a pruned zip (ADR 0090), and Ensure
// fetches the bundle again when it has to be unpacked.
func (c *Client) Bundle(ctx context.Context, rel Release) ([]string, string, error) {
	if !plainName(rel.Tag) {
		return nil, "", fmt.Errorf("%q: invalid release tag", rel.Tag)
	}
	cache := c.readCache()
	if entries, ok := cache.Bundles[rel.Tag]; ok {
		return entries, filepath.Join(c.Dir, rel.Tag+"-"+bundleName(rel)), nil
	}
	name := bundleName(rel)
	if name == "" {
		return nil, "", fmt.Errorf("%s: no firmware bundle", rel.Tag)
	}
	local, err := c.Fetch(ctx, rel, name)
	if err != nil {
		return nil, "", err
	}
	entries, err := listZip(local)
	if err != nil {
		return nil, "", err
	}
	if cache.Bundles == nil {
		cache.Bundles = map[string][]string{}
	}
	cache.Bundles[rel.Tag] = entries
	c.writeCache(cache)
	return entries, local, nil
}

// bundleName returns the firmware bundle asset of a release.
func bundleName(rel Release) string {
	if _, ok := rel.Asset(FirmwareAsset); ok {
		return FirmwareAsset
	}
	return ""
}

// PluginZip returns the version of every program in the release's plugin zip by
// plugin name, plus the local zip; a zip is downloaded and read once per release
// (ADR 0075). A release without a plugin zip for this platform answers an error.
func (c *Client) PluginZip(ctx context.Context, rel Release) (map[string]string, string, error) {
	if !plainName(rel.Tag) {
		return nil, "", fmt.Errorf("%q: invalid release tag", rel.Tag)
	}
	cache := c.readCache()
	local := filepath.Join(c.Dir, rel.Tag+"-"+PluginAsset())
	if entries, ok := cache.PluginZips[rel.Tag]; ok {
		return pluginVersions(entries), local, nil
	}
	if _, ok := rel.Asset(PluginAsset()); !ok {
		return nil, "", fmt.Errorf("%s: no plugin zip", rel.Tag)
	}
	local, err := c.Fetch(ctx, rel, PluginAsset())
	if err != nil {
		return nil, "", err
	}
	entries, err := listZip(local)
	if err != nil {
		return nil, "", err
	}
	if cache.PluginZips == nil {
		cache.PluginZips = map[string][]string{}
	}
	cache.PluginZips[rel.Tag] = entries
	c.writeCache(cache)
	return pluginVersions(entries), local, nil
}

// Ensure returns the local archive, fetching it when the cache no longer holds
// it (ADR 0090): the entry lists survive a pruned zip, the zip itself does not.
func (c *Client) Ensure(ctx context.Context, rel Release, name, local string) (string, error) {
	if local != "" {
		if _, err := os.Stat(local); err == nil {
			return local, nil
		}
	}
	return c.Fetch(ctx, rel, name)
}

// CachedVersions answers the plugin versions of a release whose zip was read
// before, without downloading anything (ADR 0089). ok is false for a release
// the cache does not know.
func (c *Client) CachedVersions(tag string) (map[string]string, bool) {
	entries, ok := c.readCache().PluginZips[tag]
	if !ok {
		return nil, false
	}
	return pluginVersions(entries), true
}

// Prune removes every archive in the cache directory except keep, so at most
// one file per asset stays (ADR 0090). Best effort: a file that a running
// program locks is logged and left for the next check, and cache.json is never
// touched.
func (c *Client) Prune(keep string) {
	entries, err := os.ReadDir(c.Dir)
	if err != nil {
		return
	}
	keep = filepath.Base(keep)
	cache := filepath.Base(c.cachePath())
	for _, e := range entries {
		if e.IsDir() || e.Name() == keep || e.Name() == cache {
			continue
		}
		if err := os.Remove(filepath.Join(c.Dir, e.Name())); err != nil {
			slog.Warn("download cache not removable", "file", e.Name(), "error", err)
			continue
		}
		slog.Info("download cache pruned", "file", e.Name())
	}
}

// pluginVersions maps every program of a plugin zip to the version its name
// carries; entries without a version (an old zip) are left out.
func pluginVersions(entries []string) map[string]string {
	versions := map[string]string{}
	for _, entry := range entries {
		name, version, ok := PluginEntry(path.Base(entry))
		if !ok {
			continue
		}
		versions[name] = version
	}
	return versions
}

// PluginEntry splits the name of a program from the plugin zip,
// <plugin>-v<version>[.exe], into plugin and version. An unversioned program of
// an older zip does not parse (ADR 0075).
func PluginEntry(file string) (plugin, ver string, ok bool) {
	base := strings.TrimSuffix(file, ".exe")
	name, rest, found := strings.Cut(base, "-v")
	if !found || name == "" {
		return "", "", false
	}
	if _, ok := semver.Parse(rest); !ok {
		return "", "", false
	}
	return name, rest, true
}

// Extract unpacks the entries of a zip that keep accepts into destDir, flat and
// without paths. Existing files are left alone. It returns what it installed.
func Extract(zipPath, destDir string, keep func(name string) bool) ([]string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	var installed []string
	for _, f := range zr.File {
		if !f.Mode().IsRegular() {
			continue // no directories, links or devices
		}
		clean := strings.ReplaceAll(f.Name, `\`, "/")
		name, dir := path.Base(clean), path.Dir(clean)
		switch {
		case dir == "plugins", dir == "firmware":
		case strings.HasPrefix(dir, "firmware/"):
			// An old bundle keeps its images below the hardware type
			// (ADR 0043, 0059); they are installed flat (ADR 0060).
			if strings.Contains(strings.TrimPrefix(dir, "firmware/"), "/") {
				continue
			}
		default:
			continue
		}
		if name == "." || strings.HasPrefix(name, ".") {
			continue
		}
		if !keep(name) {
			continue
		}
		target := filepath.Join(destDir, name)
		if _, err := os.Stat(target); err == nil {
			continue // never overwrite: a new version is a new name
		}
		if err := extractFile(f, target); err != nil {
			return installed, err
		}
		installed = append(installed, name)
	}
	sort.Strings(installed)
	return installed, nil
}

// extractFile writes one archive entry next to its target and renames it, so a
// reader never sees a half-written file.
func extractFile(f *zip.File, target string) error {
	if f.UncompressedSize64 > maxEntry {
		return fmt.Errorf("%s: entry too large", f.Name)
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	tmp := target + ".part"
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	written, err := io.Copy(file, io.LimitReader(r, maxEntry+1))
	if err != nil {
		file.Close()
		os.Remove(tmp)
		return err
	}
	// A lying header must not install a truncated file silently.
	if written != int64(f.UncompressedSize64) {
		file.Close()
		os.Remove(tmp)
		return fmt.Errorf("%s: size is %d bytes, header names %d", f.Name, written, f.UncompressedSize64)
	}
	if err := file.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// listZip returns the entry names of an archive.
func listZip(name string) ([]string, error) {
	zr, err := zip.OpenReader(name)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	entries := make([]string, 0, len(zr.File))
	for _, f := range zr.File {
		if f.Mode().IsRegular() {
			entries = append(entries, f.Name)
		}
	}
	return entries, nil
}

// download streams a URL into a .part file next to target or in the staging
// directory and returns its path. The caller verifies the content before it
// renames the part file to target.
func (c *Client) download(ctx context.Context, rawURL, target string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	c.authorize(req)
	req.Header.Set("Accept", "application/octet-stream")
	resp, err := c.do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", rawURL, resp.Status)
	}
	tmp := target + ".part"
	if c.Tmp != "" {
		if err := os.MkdirAll(c.Tmp, 0o755); err != nil {
			return "", err
		}
		tmp = filepath.Join(c.Tmp, filepath.Base(target)+".part")
	}
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}
	if err := copyCapped(file, resp.Body, maxAsset); err != nil {
		file.Close()
		os.Remove(tmp)
		return "", fmt.Errorf("%s: %w", rawURL, err)
	}
	if err := file.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// do runs a request and cancels it when the response stalls for IdleTimeout.
// There is no total deadline, so a slow but moving transfer can finish.
func (c *Client) do(req *http.Request) (*http.Response, error) {
	if c.IdleTimeout <= 0 {
		return c.HTTP.Do(req)
	}
	ctx, cancel := context.WithCancel(req.Context())
	resp, err := c.HTTP.Do(req.WithContext(ctx))
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Body = newIdleBody(resp.Body, c.IdleTimeout, cancel)
	return resp, nil
}

// idleBody fails a read that waits longer than idle for bytes and cancels the
// request. A transfer that keeps sending data resets the timer on each read.
type idleBody struct {
	body   io.ReadCloser
	idle   time.Duration
	cancel context.CancelFunc

	mu      sync.Mutex
	gen     uint64
	timer   *time.Timer
	stalled bool
	closed  bool
}

func newIdleBody(body io.ReadCloser, idle time.Duration, cancel context.CancelFunc) *idleBody {
	return &idleBody{body: body, idle: idle, cancel: cancel}
}

func (b *idleBody) stallError() error {
	return fmt.Errorf("response stalled: no data for %s", b.idle)
}

func (b *idleBody) expire(gen uint64) {
	b.mu.Lock()
	if b.closed || b.stalled || b.gen != gen {
		b.mu.Unlock()
		return
	}
	b.stalled = true
	b.mu.Unlock()
	b.cancel()
	b.body.Close()
}

func (b *idleBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	if b.stalled {
		b.mu.Unlock()
		return 0, b.stallError()
	}
	if b.closed {
		b.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	b.gen++
	gen := b.gen
	b.mu.Unlock()

	timer := time.AfterFunc(b.idle, func() { b.expire(gen) })
	b.mu.Lock()
	if b.gen == gen {
		b.timer = timer
	}
	b.mu.Unlock()

	n, err := b.body.Read(p)

	b.mu.Lock()
	if b.gen == gen {
		b.gen++
	}
	if b.timer == timer {
		b.timer = nil
	}
	stalled := b.stalled
	b.mu.Unlock()
	timer.Stop()
	if stalled {
		return n, b.stallError()
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	timer := b.timer
	b.timer = nil
	b.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
	b.cancel()
	return b.body.Close()
}

// copyCapped copies src into dst and fails when src carries more than limit
// bytes. A shortened file must not reach the checksum, where it would look like
// a broken release instead of an oversized asset.
func copyCapped(dst io.Writer, src io.Reader, limit int64) error {
	written, err := io.Copy(dst, io.LimitReader(src, limit+1))
	if err != nil {
		return err
	}
	if written > limit {
		return fmt.Errorf("asset is larger than %d bytes", limit)
	}
	return nil
}

// checksums returns the SHA256SUMS of a release, read once per release.
func (c *Client) checksums(ctx context.Context, rel Release) (map[string]string, error) {
	c.mu.Lock()
	if c.sums == nil {
		c.sums = map[string]map[string]string{}
	}
	sums, ok := c.sums[rel.Tag]
	c.mu.Unlock()
	if ok {
		return sums, nil
	}
	asset, ok := rel.Asset("SHA256SUMS")
	if !ok {
		return nil, fmt.Errorf("%s: no SHA256SUMS", rel.Tag)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return nil, err
	}
	c.authorize(req)
	req.Header.Set("Accept", "application/octet-stream")
	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: SHA256SUMS: %s", rel.Tag, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	sums = parseSums(string(body))
	c.mu.Lock()
	c.sums[rel.Tag] = sums
	c.mu.Unlock()
	return sums, nil
}

// parseSums reads the "<hex>  <name>" lines of a SHA256SUMS file.
func parseSums(body string) map[string]string {
	sums := map[string]string{}
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := path.Base(strings.TrimPrefix(fields[1], "*"))
		sums[name] = strings.ToLower(fields[0])
	}
	return sums
}

// fileSHA256 returns the hex digest of a file.
func fileSHA256(name string) (string, error) {
	file, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// authorize adds the token when one is configured.
func (c *Client) authorize(req *http.Request) {
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
}

// apiBase returns the release API endpoint of the source: github.com URLs map
// to the REST API, anything else is used as the endpoint (with /releases
// appended when it does not name it already).
func (c *Client) apiBase() string {
	source := strings.TrimSuffix(strings.TrimSpace(c.Source), "/")
	if source == "" {
		source = OfficialSource
	}
	u, err := url.Parse(source)
	if err != nil {
		return source + "/releases"
	}
	if u.Host == "github.com" || u.Host == "www.github.com" {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 2 {
			return "https://api.github.com/repos/" + parts[0] + "/" + parts[1] + "/releases"
		}
	}
	if strings.HasSuffix(source, "/releases") {
		return source
	}
	return source + "/releases"
}

// versionOf strips the train prefix of a tag: server-v2.1.0 becomes 2.1.0,
// plugins-2026.11.21 becomes 2026.11.21. A bare v tag stays readable as before.
func versionOf(tag string) string {
	for _, prefix := range []string{"server-v", "plugins-", "firmware-"} {
		if rest, ok := strings.CutPrefix(tag, prefix); ok {
			return strings.TrimPrefix(rest, "v")
		}
	}
	return strings.TrimPrefix(tag, "v")
}

// AssetName returns the plugin zip of this platform.
func PluginAsset() string {
	return "paperboy-plugins-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
}

// readCache loads the cached release list; a broken file is ignored.
func (c *Client) readCache() cacheFile {
	var cache cacheFile
	data, err := os.ReadFile(c.cachePath())
	if err != nil {
		return cache
	}
	if err := json.Unmarshal(data, &cache); err != nil {
		slog.Warn("download cache unreadable", "file", c.cachePath(), "error", err)
		return cacheFile{}
	}
	return cache
}

func (c *Client) writeCache(cache cacheFile) {
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		slog.Warn("download cache not writable", "dir", c.Dir, "error", err)
		return
	}
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return
	}
	if err := os.WriteFile(c.cachePath(), data, 0o644); err != nil {
		slog.Warn("download cache not writable", "file", c.cachePath(), "error", err)
	}
}

func (c *Client) cachePath() string { return filepath.Join(c.Dir, "cache.json") }
