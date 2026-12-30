package paperboy

import (
	"os"
	"path/filepath"
)

// Instance directory names (ADR 0183). Every kind of file has its own root,
// and the root says what a loss means: config/ is a decision, state/ is
// continuity, bin/ is function and cache/ is time.
const (
	// FormatVersion is the instance format this server reads and writes:
	// format 6, split image pages (ADR 0261) on top of format 5 (ADR 0208).
	FormatVersion = 6

	configDirName   = "config"
	configFileName  = "paperboy.yaml"
	pagesDirName    = "pages"
	plansDirName    = "plans"
	displaysDirName = "displays"
	devicesDirName  = "devices"
	pluginsDirName  = "plugins"
	stateDirName    = "state"
	historyDirName  = "history"
	logsDirName     = "logs"
	serverLogsName  = "server"
	migrationsName  = "migrations"
	migratingMarker = "migrating"
	binDirName      = "bin"
	firmwareDirName = "firmware"
	cacheDirName    = "cache"
	releasesDirName = "releases"
	previewsDirName = "previews"
	tmpDirName      = "tmp"
)

// Layout is the fixed tree of one instance directory. LoadConfig, the server
// and the migration build their paths from it, so a wrong layout shows up in
// one place (ADR 0183).
type Layout struct {
	Dir         string // instance directory from -instance
	Config      string // config/: the manifest and the hand-editable content
	Pages       string
	Plans       string
	DisplaysDir string
	DevicesDir  string
	// PluginConfigDir holds one YAML file per plugin: config/plugins.
	PluginConfigDir string
	PluginsDir      string // bin/plugins: plugin programs
	FirmwareDir     string // bin/firmware: downloaded images
	StateDir        string
	HistoryDir      string // state/history: Paperboy's own writes (ADR 0183)
	MigrationsDir   string // state/migrations: snapshots of a migration
	CacheDir        string
	ReleasesDir     string // cache/releases/<train>
	PreviewsDir     string // cache/previews/<display type>/<page>.png (ADR 0230)
	TmpDir          string // cache/tmp: download staging
}

// layoutOf builds the role-based tree of an instance directory.
func layoutOf(dir string) Layout {
	config := filepath.Join(dir, configDirName)
	state := filepath.Join(dir, stateDirName)
	bin := filepath.Join(dir, binDirName)
	cache := filepath.Join(dir, cacheDirName)
	return Layout{
		Dir:             dir,
		Config:          config,
		Pages:           filepath.Join(config, pagesDirName),
		Plans:           filepath.Join(config, plansDirName),
		DisplaysDir:     filepath.Join(config, displaysDirName),
		DevicesDir:      filepath.Join(config, devicesDirName),
		PluginConfigDir: filepath.Join(config, pluginsDirName),
		PluginsDir:      filepath.Join(bin, pluginsDirName),
		FirmwareDir:     filepath.Join(bin, firmwareDirName),
		StateDir:        state,
		HistoryDir:      filepath.Join(state, historyDirName),
		MigrationsDir:   filepath.Join(state, migrationsName),
		CacheDir:        cache,
		ReleasesDir:     filepath.Join(cache, releasesDirName),
		PreviewsDir:     filepath.Join(cache, previewsDirName),
		TmpDir:          filepath.Join(cache, tmpDirName),
	}
}

// useDefaultLayout fills every path a caller did not set. The loader sets all
// of them; tests and callers that build a configuration in code get the tree of
// their directory (ADR 0183).
func (c *Config) useDefaultLayout() {
	l := layoutOf(c.Dir)
	fill := func(dst *string, want string) {
		if *dst == "" {
			*dst = want
		}
	}
	fill(&c.Config, l.Config)
	fill(&c.Pages, l.Pages)
	fill(&c.Plans, l.Plans)
	fill(&c.DisplaysDir, l.DisplaysDir)
	fill(&c.DevicesDir, l.DevicesDir)
	fill(&c.PluginConfigDir, l.PluginConfigDir)
	fill(&c.PluginsDir, l.PluginsDir)
	fill(&c.FirmwareDir, l.FirmwareDir)
	fill(&c.StateDir, l.StateDir)
	fill(&c.HistoryDir, l.HistoryDir)
	fill(&c.MigrationsDir, l.MigrationsDir)
	fill(&c.CacheDir, l.CacheDir)
	fill(&c.ReleasesDir, l.ReleasesDir)
	fill(&c.PreviewsDir, l.PreviewsDir)
	fill(&c.TmpDir, l.TmpDir)
}

// clearTmpDir empties the download staging at startup: a half-written archive
// from a crash is worth nothing, and a fresh run writes its own (ADR 0183).
func clearTmpDir(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.MkdirAll(dir, 0o755)
}

// ManifestPath is the instance manifest, config/paperboy.yaml.
func (l Layout) ManifestPath() string { return filepath.Join(l.Config, configFileName) }

// ServerLogDir is the daily server log directory, state/logs/server (ADR 0288).
func (l Layout) ServerLogDir() string {
	return filepath.Join(l.StateDir, logsDirName, serverLogsName)
}

// PluginConfigPath is the configuration file of one plugin.
func (l Layout) PluginConfigPath(name string) string {
	return filepath.Join(l.PluginConfigDir, name+".yaml")
}
