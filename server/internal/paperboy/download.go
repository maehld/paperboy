package paperboy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/maehld/paperboy/server/internal/download"
	"github.com/maehld/paperboy/server/internal/semver"
)

// Release checks run once a day by default; the interval is configurable down
// to an hour (ADR 0062). A check at startup happens right away.
const (
	defaultDownloadInterval = 24 * time.Hour
	minDownloadInterval     = time.Hour
)

// train names one release train. A check runs per train, so a failure in one
// never hides or blocks another (ADR 0190).
type train string

const (
	trainPlugins  train = "plugins"
	trainFirmware train = "firmware"
	trainPaperboy train = "paperboy"
)

// trainLabel is the train's name on a page.
func trainLabel(t train) string {
	switch t {
	case trainFirmware:
		return "Firmware"
	case trainPaperboy:
		return "Paperboy"
	}
	return "Plugins"
}

// downloadStatus is what the train pages and the dashboard show about the
// release checks: one state per train, and the installed versions of both
// installable trains (ADR 0060, 0190).
type downloadStatus struct {
	plugins  *trainStatus
	firmware *trainStatus
	paperboy *trainStatus

	mu         sync.Mutex
	pluginsIn  map[string]string // plugin -> installed version
	firmwareIn map[string]string // hardware and family -> installed version
	update     paperboyUpdate    // what the last hint check learned about Paperboy itself (ADR 0101)
	notified   string            // version the journal already named, so a check does not repeat it
}

// trainStatus is the state of one release train.
type trainStatus struct {
	mu        sync.Mutex
	running   bool
	lastCheck time.Time
	lastOK    time.Time
	lastError string
	bundle    string // release tag of the last bundle the check used
}

// trainView is a copy of one train's state for a page.
type trainView struct {
	Running   bool
	LastCheck time.Time
	LastOK    time.Time
	Error     string
	Bundle    string
}

// paperboyUpdate is the result of looking at Paperboy's own release train: the
// newer version, or the reason why there is nothing to name (ADR 0101).
type paperboyUpdate struct {
	Checked  bool   // a check reached the hint
	Compared bool   // the running version could be compared with the releases
	Found    bool   // the source carries a release of Paperboy's train in the channel
	Version  string // a newer version than the running one, without the leading v
	URL      string // the release page, empty when the source has none
}

func newDownloadStatus() *downloadStatus {
	return &downloadStatus{
		plugins:    &trainStatus{},
		firmware:   &trainStatus{},
		paperboy:   &trainStatus{},
		pluginsIn:  map[string]string{},
		firmwareIn: map[string]string{},
	}
}

// train returns the state of one release train.
func (d *downloadStatus) train(t train) *trainStatus {
	switch t {
	case trainFirmware:
		return d.firmware
	case trainPaperboy:
		return d.paperboy
	}
	return d.plugins
}

// view returns a copy of one train's state for a page.
func (d *downloadStatus) view(t train) trainView {
	state := d.train(t)
	state.mu.Lock()
	defer state.mu.Unlock()
	return trainView{Running: state.running, LastCheck: state.lastCheck, LastOK: state.lastOK,
		Error: state.lastError, Bundle: state.bundle}
}

// running reports whether any train runs a check right now.
func (d *downloadStatus) running() bool {
	for _, t := range []train{trainPlugins, trainFirmware, trainPaperboy} {
		if d.view(t).Running {
			return true
		}
	}
	return false
}

// begin marks one train's check as running; false when that train already runs
// one, so a second click and the background loop never overlap (ADR 0190).
func (d *downloadStatus) begin(t train) bool {
	state := d.train(t)
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.running {
		return false
	}
	state.running = true
	return true
}

// checked records the outcome of one train's check.
func (d *downloadStatus) checked(t train, now time.Time, err error) {
	state := d.train(t)
	state.mu.Lock()
	defer state.mu.Unlock()
	state.running = false
	state.lastCheck = now
	if err != nil {
		state.lastError = err.Error()
		return
	}
	state.lastOK, state.lastError = now, ""
}

// lastCheck returns when a train last checked, zero before the first check.
func (d *downloadStatus) lastCheck(t train) time.Time {
	return d.view(t).LastCheck
}

// installed records the versions a check installed.
func (d *downloadStatus) installed(plugins, firmware map[string]string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for name, version := range plugins {
		d.pluginsIn[name] = version
	}
	for hw, version := range firmware {
		d.firmwareIn[hw] = version
	}
}

// usedBundle records the release a train's check used.
func (d *downloadStatus) usedBundle(t train, tag string) {
	state := d.train(t)
	state.mu.Lock()
	defer state.mu.Unlock()
	state.bundle = tag
}

// pluginVersion returns the version a check installed for a plugin during this
// server run (ADR 0062).
func (d *downloadStatus) pluginVersion(name string) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	version, ok := d.pluginsIn[name]
	return version, ok
}

// notice records what a hint check learned about Paperboy's own train and
// answers whether the journal should name the version: one line per release,
// not one per check (ADR 0101).
func (d *downloadStatus) notice(u paperboyUpdate) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.update = u
	if u.Version == "" || u.Version == d.notified {
		return false
	}
	d.notified = u.Version
	return true
}

// hint returns what the last hint check learned about Paperboy's own train.
func (d *downloadStatus) hint() paperboyUpdate {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.update
}

// downloadLoop checks each release train at startup and then when its own
// interval has passed. It wakes every minute so that a configuration change is
// picked up quickly; a train only runs when its interval is due (ADR 0062,
// 0190).
func (s *Server) downloadLoop(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		s.checkDownloads(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// checkDownloads starts every train whose own interval has passed. Each train
// runs on its own goroutine and lock, so a slow or failing train never holds
// back another (ADR 0190).
func (s *Server) checkDownloads(ctx context.Context) {
	if s.download == nil {
		return
	}
	cfg := s.config()
	if cfg.Download == nil {
		return
	}
	for _, t := range []train{trainPlugins, trainFirmware, trainPaperboy} {
		if !s.downloadDue(t, cfg) || !s.download.begin(t) {
			continue
		}
		go s.runTrain(ctx, cfg, t)
	}
}

// downloadDue reports whether a train's interval has passed.
func (s *Server) downloadDue(t train, cfg *Config) bool {
	last := s.download.lastCheck(t)
	return last.IsZero() || s.now().Sub(last) >= cfg.Download.interval(t)
}

// runTrain runs one release check and records its outcome.
func (s *Server) runTrain(ctx context.Context, cfg *Config, t train) {
	var err error
	switch t {
	case trainPlugins:
		var changed bool
		changed, err = s.downloadPlugins(ctx, cfg)
		if err == nil && changed {
			// A new file changes the resolved command; the host restarts the
			// plugin on its next use (ADR 0049).
			s.configurePlugins(s.config())
		}
	case trainFirmware:
		err = s.downloadFirmware(ctx, cfg)
	case trainPaperboy:
		// The hint only reads the release list and installs nothing, so it
		// never fails its train (ADR 0101).
		s.checkPaperboyRelease(ctx, cfg)
	}
	s.finishDownloadCheck(t, cfg, err)
}

// finishDownloadCheck records the outcome of one train's check (ADR 0062).
func (s *Server) finishDownloadCheck(t train, cfg *Config, err error) {
	if err != nil {
		slog.Warn("release check incomplete", "train", string(t), "error", err)
		s.download.checked(t, s.now(), err)
		return
	}
	s.download.checked(t, s.now(), nil)
	slog.Info("release check done", "train", string(t), "source", cfg.Download.Source)
}

// downloadClient returns the client of one release train. Every train has its
// own cache directory, so a tag that both a plugin and a firmware repository
// would use cannot collide when the trains split into repositories (ADR 0090).
func (s *Server) downloadClient(cfg *Config, t train) *download.Client {
	c := download.New(cfg.Download.Source, cfg.Download.Token,
		filepath.Join(cfg.ReleasesDir, string(t)))
	c.Tmp = cfg.TmpDir
	return c
}

// checkPaperboyRelease names the newest release of Paperboy's own train when it
// is newer than the running binary. The channel follows the running version: a
// final version hears about the final releases, a prerelease about the
// prereleases too, so a stable instance is never pointed at an rc (ADR 0101).
// Nothing is downloaded, installed or restarted, and a source without Paperboy
// releases answers no hint instead of an error.
func (s *Server) checkPaperboyRelease(ctx context.Context, cfg *Config) {
	running, ok := runningVersion()
	if !ok {
		// A local build carries no release version to compare with (ADR 0101).
		s.download.notice(paperboyUpdate{Checked: true})
		return
	}
	channel := channelStable
	if running.Prerelease() {
		channel = channelLatest
	}
	releases, err := s.downloadClient(cfg, trainPaperboy).List(ctx)
	if err != nil {
		slog.Warn("paperboy release list unavailable", "train", string(trainPaperboy), "error", err)
		return
	}
	update := paperboyUpdate{Checked: true, Compared: true}
	if rel, ok := paperboyTrainRelease(releases, channel); ok {
		update.Found = true
		if newest, ok := semver.Parse(rel.Version); ok && semver.Compare(newest, running) > 0 {
			update.Version = rel.Version
			update.URL = releasePage(cfg.Download.Source, rel.Tag)
		}
	}
	if s.download.notice(update) {
		slog.Info("paperboy update available", "running", build.Version, "available", "v"+update.Version,
			"url", update.URL)
	}
}

// runningVersion parses the stamped version of this binary. A local build has
// none: its version is empty, "(devel)" or a pseudo-version derived from the
// commit, none of which names a release (ADR 0056, 0101).
func runningVersion() (semver.Version, bool) {
	if build.Version == "" || isPseudoVersion(build.Version) {
		return semver.Version{}, false
	}
	return semver.Parse(strings.TrimPrefix(build.Version, "v"))
}

// paperboyTrainRelease returns the newest release of Paperboy's own train: the
// tag of the form server-vX.Y.Z that no other train uses (ADR 0147), filtered
// by the channel (ADR 0101).
func paperboyTrainRelease(releases []download.Release, channel string) (download.Release, bool) {
	for _, rel := range releases {
		if !strings.HasPrefix(rel.Tag, "server-v") || !channelAllows(channel, rel.Prerelease) {
			continue
		}
		if !channelAllowsVersion(channel, rel.Version) {
			continue
		}
		if _, ok := semver.Parse(rel.Version); !ok {
			continue
		}
		return rel, true
	}
	return download.Release{}, false
}

// releasePage is the browsable page of a release tag, derived from the
// configured source so that a fork is linked as it is. Only the public GitHub
// source has such a page; an API endpoint or another host answers "" and the
// version stays plain text (ADR 0101).
func releasePage(source, tag string) string {
	source = strings.TrimSuffix(strings.TrimSpace(source), "/")
	if source == "" {
		source = download.OfficialSource
	}
	u, err := url.Parse(strings.TrimSuffix(source, "/releases"))
	if err != nil || (u.Host != "github.com" && u.Host != "www.github.com") {
		return ""
	}
	return "https://" + u.Host + "/" + strings.Trim(u.Path, "/") + "/releases/tag/" + url.PathEscape(tag)
}

// channelAllows reports whether a delivery fits the channel: stable follows the
// final releases only, latest takes prereleases too (ADR 0089).
func channelAllows(channel string, prerelease bool) bool {
	return channel == channelLatest || !prerelease
}

// channelAllowsVersion reports whether a version may be installed in the
// channel. stable never installs a version with a prerelease suffix, even when
// the release that carries it was not flagged, so a forgotten flag cannot
// smuggle an rc into stable (ADR 0089).
func channelAllowsVersion(channel, v string) bool {
	if channel == channelLatest {
		return true
	}
	parsed, ok := semver.Parse(v)
	return ok && !parsed.Prerelease()
}

// newestRelease returns the newest release that carries an asset pick accepts
// and that the channel allows; the list comes newest first (ADR 0089).
func newestRelease(releases []download.Release, channel string, pick func(download.Asset) bool) (download.Release, bool) {
	for _, rel := range releases {
		if !channelAllows(channel, rel.Prerelease) {
			continue
		}
		for _, a := range rel.Assets {
			if pick(a) {
				return rel, true
			}
		}
	}
	return download.Release{}, false
}

// newestPluginRelease returns the newest release that carries a plugin zip.
func newestPluginRelease(releases []download.Release, channel string) (download.Release, bool) {
	return newestRelease(releases, channel, func(a download.Asset) bool {
		return a.Name == download.PluginAsset()
	})
}

// prereleaseHint names the newest prerelease that carries a plugin whose zip the
// cache already read, so a missing plugin is explained instead of "not in the
// release zip" (ADR 0089). It downloads nothing.
func prereleaseHint(c *download.Client, releases []download.Release, channel, plugin string) string {
	if channel == channelLatest {
		return ""
	}
	for _, rel := range releases {
		if !rel.Prerelease {
			continue
		}
		if versions, ok := c.CachedVersions(rel.Tag); ok {
			if _, has := versions[plugin]; has {
				return rel.Tag
			}
		}
	}
	return ""
}

// downloadPlugins installs the programs of configured plugins: missing ones and
// newer versions from the channel's newest release, a pinned version from the
// release whose zip carries it (ADR 0062, 0075, 0089). An unversioned program
// and a pin stay where they are.
func (s *Server) downloadPlugins(ctx context.Context, cfg *Config) (bool, error) {
	c := s.downloadClient(cfg, trainPlugins)
	channel := cfg.Download.PluginChannel
	var missing, candidates []Plugin
	current := map[string]string{}
	pinned := map[string][]Plugin{}
	for _, p := range cfg.Plugins {
		program, programVersion := pluginProgram(cfg.PluginsDir, p.Name, p.Version)
		switch {
		case p.Version != "" && program == "":
			pinned[p.Version] = append(pinned[p.Version], p)
		case p.Version != "":
			slog.Info("plugin left alone", "plugin", p.Name, "reason", "version pinned", "version", p.Version)
		case program == "":
			missing = append(missing, p)
		case programVersion == "":
			// An unversioned program in plugins/ or one on PATH belongs to the
			// operator and wins over every download (ADR 0060).
			slog.Info("plugin left alone", "plugin", p.Name, "reason", "unversioned program wins",
				"program", program)
		default:
			candidates = append(candidates, p)
			current[p.Name] = programVersion
		}
	}
	// The release list is fetched once and serves the channel and every pin
	// (ADR 0089); it is cached with its ETag.
	releases, err := c.List(ctx)
	if err != nil {
		return false, err
	}
	if len(missing)+len(candidates)+len(pinned) == 0 {
		// Nothing to install, but the train still read its source and records
		// the bundle it would use, so its page names a result (ADR 0190).
		if rel, ok := newestPluginRelease(releases, channel); ok {
			s.download.usedBundle(trainPlugins, rel.Tag)
		}
		return false, nil
	}
	// The zip of the newest release this check looked at is the one the cache
	// keeps; earlier ones are dropped afterwards (ADR 0090).
	var archive string
	defer func() { keepNewest(c, archive) }()
	changed := false
	var errs []error
	for _, pin := range sortedKeys(pinned) {
		installs, pinErr := s.pinnedPlugins(ctx, c, releases, pinned[pin], pin)
		if pinErr != nil {
			errs = append(errs, pinErr)
		}
		for _, install := range installs {
			s.download.usedBundle(trainPlugins, install.rel.Tag)
			archive = install.archive
			installed, err := s.installPlugins(ctx, cfg, c, install.rel, archive, install.targets)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			changed = changed || len(installed) > 0
		}
	}
	if len(missing)+len(candidates) > 0 {
		rel, ok := newestPluginRelease(releases, channel)
		if !ok {
			errs = append(errs, fmt.Errorf("plugins: no release with %s in channel %s", download.PluginAsset(), channel))
		} else {
			s.download.usedBundle(trainPlugins, rel.Tag)
			versions, pluginArchive, err := c.PluginZip(ctx, rel)
			if err != nil {
				errs = append(errs, err)
			} else {
				archive = pluginArchive
				targets := map[string]string{}
				for _, p := range missing {
					releaseVersion, ok := versions[p.Name]
					if !ok {
						// A release whose zip still ships unversioned programs carries
						// no version to install (ADR 0075), and a plugin that the
						// channel leaves out is not an error.
						if hint := prereleaseHint(c, releases, channel, p.Name); hint != "" {
							slog.Warn("plugin only in a prerelease", "plugin", p.Name, "release", hint, "channel", channel)
						} else {
							slog.Warn("plugin not in the release zip", "plugin", p.Name, "release", rel.Tag)
						}
						continue
					}
					if !channelAllowsVersion(channel, releaseVersion) {
						slog.Info("plugin left alone", "plugin", p.Name, "version", "v"+releaseVersion,
							"channel", channel, "reason", "prerelease")
						continue
					}
					targets[p.Name] = releaseVersion
				}
				for _, p := range candidates {
					releaseVersion, ok := versions[p.Name]
					if !ok {
						continue
					}
					if !channelAllowsVersion(channel, releaseVersion) {
						if pluginVersionNewer(releaseVersion, current[p.Name]) {
							slog.Info("plugin update left alone", "plugin", p.Name, "version", "v"+releaseVersion,
								"channel", channel, "reason", "prerelease")
						}
						continue
					}
					if !pluginVersionNewer(releaseVersion, current[p.Name]) {
						continue
					}
					// A version this run already installed but that no longer resolves
					// was deleted on purpose: keep the older program (ADR 0062).
					if recorded, ok := s.download.pluginVersion(p.Name); ok && recorded == "v"+releaseVersion {
						slog.Info("plugin update left deleted", "plugin", p.Name, "version", recorded,
							"reason", "deleted program falls back to the older version")
						changed = true // the resolved program changed even without a download
						continue
					}
					targets[p.Name] = releaseVersion
				}
				if len(targets) > 0 {
					installed, err := s.installPlugins(ctx, cfg, c, rel, archive, targets)
					if err != nil {
						errs = append(errs, err)
					} else {
						changed = changed || len(installed) > 0
					}
				}
			}
		}
	}
	return changed, errors.Join(errs...)
}

// pinnedInstall is the set of pinned plugins installed from one release.
type pinnedInstall struct {
	rel     download.Release
	archive string
	targets map[string]string
}

// pinnedPlugins resolves each plugin with the pinned version independently
// across the releases, newest first: a plugin pin names a plugin version, not
// a release tag, and it bypasses the channel (ADR 0075, 0089). Plugins that
// share a pin may live in different releases.
func (s *Server) pinnedPlugins(ctx context.Context, c *download.Client, releases []download.Release, plugins []Plugin, pin string) ([]pinnedInstall, error) {
	want, _ := semver.Parse(strings.TrimPrefix(pin, "v"))
	resolved := map[string]string{}
	var installs []pinnedInstall
	index := map[string]int{}
	for _, rel := range releases {
		if _, ok := rel.Asset(download.PluginAsset()); !ok {
			continue // a release of another train carries no plugin zip
		}
		if len(resolved) == len(plugins) {
			break
		}
		versions, archive, err := c.PluginZip(ctx, rel)
		if err != nil {
			return installs, err
		}
		for _, p := range plugins {
			if _, ok := resolved[p.Name]; ok {
				continue
			}
			pv, ok := versions[p.Name]
			if !ok {
				continue
			}
			if got, ok := semver.Parse(pv); !ok || semver.Compare(got, want) != 0 {
				continue
			}
			resolved[p.Name] = pv
			i, ok := index[rel.Tag]
			if !ok {
				i = len(installs)
				index[rel.Tag] = i
				installs = append(installs, pinnedInstall{rel: rel, archive: archive, targets: map[string]string{}})
			}
			installs[i].targets[p.Name] = pv
		}
	}
	if len(resolved) < len(plugins) {
		var missing []string
		for _, p := range plugins {
			if _, ok := resolved[p.Name]; !ok {
				missing = append(missing, p.Name)
			}
		}
		sort.Strings(missing)
		return installs, fmt.Errorf("plugins: no release carries %s for %s", pin, strings.Join(missing, ", "))
	}
	return installs, nil
}

// pluginVersionNewer reports whether the version a zip ships is higher than the
// one in use, e.g. "1.4.0-rc.1" against "v1.4.0-rc.0" (ADR 0075, 0089).
func pluginVersionNewer(next, current string) bool {
	nextVersion, ok := semver.Parse(next)
	if !ok {
		slog.Warn("plugin version not understood", "version", next)
		return false
	}
	currentVersion, ok := semver.Parse(strings.TrimPrefix(current, "v"))
	if !ok {
		return true
	}
	return semver.Compare(nextVersion, currentVersion) > 0
}

// installPlugins unpacks the named programs of a release's plugin zip into the
// plugins directory, each under the version the zip names it with (ADR 0075),
// and then drops the previous zip of the cache (ADR 0090).
func (s *Server) installPlugins(ctx context.Context, cfg *Config, c *download.Client, rel download.Release, archive string, targets map[string]string) (map[string]string, error) {
	archive, err := c.Ensure(ctx, rel, download.PluginAsset(), archive)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cfg.PluginsDir, 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(cfg.PluginsDir, ".download-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	names, err := download.Extract(archive, tmp, func(name string) bool {
		plugin, version, ok := download.PluginEntry(name)
		return ok && targets[plugin] == version
	})
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	installed := map[string]string{}
	for _, name := range names {
		plugin, installedVersion, _ := download.PluginEntry(name)
		found[plugin] = true
		target := filepath.Join(cfg.PluginsDir, name)
		if _, err := os.Stat(target); err == nil {
			continue // never overwrite (ADR 0060)
		}
		if err := os.Rename(filepath.Join(tmp, name), target); err != nil {
			return installed, err
		}
		installed[plugin] = "v" + installedVersion
		slog.Info("plugin downloaded", "plugin", plugin, "version", "v"+installedVersion, "release", rel.Tag)
	}
	if len(found) < len(targets) {
		var absent []string
		for name := range targets {
			if !found[name] {
				absent = append(absent, name)
			}
		}
		sort.Strings(absent)
		slog.Warn("plugin not in the release zip", "plugins", strings.Join(absent, ", "), "release", rel.Tag)
	}
	s.download.installed(installed, nil)
	return installed, nil
}

// downloadFirmware installs the images of the release's bundle: all of them,
// because a display type's name says nothing about the hardware a device
// reports. It takes the newest bundle of the channel; a device pin selects the
// offered image, not the download (ADR 0188).
func (s *Server) downloadFirmware(ctx context.Context, cfg *Config) error {
	c := s.downloadClient(cfg, trainFirmware)
	channel := cfg.Download.FirmwareChannel
	releases, err := c.List(ctx)
	if err != nil {
		return err
	}
	var archive string
	defer func() { keepNewest(c, archive) }()
	rel, ok := newestRelease(releases, channel, func(a download.Asset) bool {
		return a.Name == download.FirmwareAsset
	})
	if !ok {
		return errors.New("firmware: no release with a bundle in channel " + channel)
	}
	s.download.usedBundle(trainFirmware, rel.Tag)
	entries, local, err := c.Bundle(ctx, rel)
	if err != nil {
		return err
	}
	archive = local
	if !bundleHas(entries) {
		return fmt.Errorf("%s: no images", rel.Tag)
	}
	return s.installFirmwareFiles(ctx, cfg, c, rel, archive, channel)
}

// bundleHas reports whether the bundle carries an image at all.
func bundleHas(entries []string) bool {
	for _, entry := range entries {
		if _, ok := parseFirmwareFileName(filepath.Base(entry)); ok {
			return true
		}
	}
	return false
}

// installFirmwareFiles extracts the images from the bundle into the firmware
// directory: all hardware types, with the versions the channel allows
// (ADR 0089). Existing files are never overwritten, and the previous bundle of
// the cache is dropped afterwards (ADR 0090). A device pin selects the offered
// image and does not change the download (ADR 0188).
func (s *Server) installFirmwareFiles(ctx context.Context, cfg *Config, c *download.Client, rel download.Release, archive, channel string) error {
	archive, err := c.Ensure(ctx, rel, download.FirmwareAsset, archive)
	if err != nil {
		return err
	}
	installed := map[string]string{}
	names, err := download.Extract(archive, cfg.FirmwareDir, func(name string) bool {
		if image, isManifest := parseFirmwareManifestName(name); isManifest {
			info, ok := parseFirmwareFileName(image)
			return ok && channelAllowsVersion(channel, info.Version)
		}
		info, ok := parseFirmwareFileName(name)
		return ok && channelAllowsVersion(channel, info.Version)
	})
	if err != nil {
		return err
	}
	for _, name := range names {
		if _, isManifest := parseFirmwareManifestName(name); isManifest {
			slog.Info("firmware manifest downloaded", "file", name)
			continue
		}
		info, ok := parseFirmwareFileName(name)
		if !ok {
			continue
		}
		installed[firmwareUnitKey(info.Hardware, info.Family)] = info.Version
		slog.Info("firmware downloaded", "hardware", info.Hardware, "family", info.Family, "version", info.Version)
	}
	s.download.installed(nil, installed)
	return nil
}

// keepNewest drops the previous archives of a train's cache, keeping the one
// this check touched: it was downloaded, verified and installed, so the older
// file is no longer needed (ADR 0090). Nothing is deleted when the check only
// answered from cache.json.
func keepNewest(c *download.Client, archive string) {
	if archive == "" {
		return
	}
	if _, err := os.Stat(archive); err != nil {
		return
	}
	c.Prune(archive)
}

// sortedKeys sorts the pins so that checks run in a stable order.
func sortedKeys(m map[string][]Plugin) []string {
	return slices.Sorted(maps.Keys(m))
}
