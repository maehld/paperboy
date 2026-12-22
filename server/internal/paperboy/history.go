package paperboy

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/maehld/paperboy/server/internal/atomicfile"
)

// Config history is what Paperboy itself wrote (ADR 0183). It replaces the
// editor-only backups of ADR 0073 and lives in state/history/, because a lost
// version costs a decision, not continuity. Hand edits stay the operator's
// business; Git is the tool for those.
const (
	// historyRetention is the number of versions a history directory keeps.
	historyRetention = 10

	historySourceUI        = "ui"
	historySourceMigration = "migration"
	historySourceImport    = "import"
)

// History kinds. The kind is the first directory level below state/history/.
const (
	historyConfig   = "config"
	historyPlugins  = "plugins"
	historyPages    = "pages"
	historyPlans    = "plans"
	historyDevices  = "devices"
	historyDisplays = "displays"
)

// historyMeta is the metadata of one version. It sits next to the content, so a
// manual restore needs no tool: read the JSON, copy the YAML file back.
type historyMeta struct {
	Time   time.Time `json:"time"`
	Source string    `json:"source"`
	Path   string    `json:"path"` // relative to the instance directory
	Hash   string    `json:"hash"`
}

// historyPath names the file a kind and label stand for, relative to the
// instance directory.
func historyPath(kind, label string) string {
	switch kind {
	case historyPages:
		return filepath.ToSlash(filepath.Join(configDirName, pagesDirName, label+".yaml"))
	case historyPlans:
		return filepath.ToSlash(filepath.Join(configDirName, plansDirName, label+".yaml"))
	case historyDevices:
		return filepath.ToSlash(filepath.Join(configDirName, devicesDirName, label+".yaml"))
	case historyDisplays:
		return filepath.ToSlash(filepath.Join(configDirName, displaysDirName, label+".yaml"))
	case historyPlugins:
		return filepath.ToSlash(filepath.Join(configDirName, pluginsDirName, label+".yaml"))
	case historyConfig:
		return filepath.ToSlash(filepath.Join(configDirName, configFileName))
	}
	return label
}

// recordHistory keeps one version of a file Paperboy is about to write. An
// identical newest version is not kept again, so a save that changes nothing
// costs no history entry (ADR 0183).
func (s *Server) recordHistory(cfg *Config, kind, label string, data []byte, source string) error {
	return recordHistoryTo(cfg, kind, label, data, source, time.Now())
}

// historyDir names the directory of one object's versions. The manifest has no
// object name: its versions sit directly under state/history/config/, which is
// the layout the v3 migration wrote (ADR 0183, 0184).
func historyDir(cfg *Config, kind, label string) string {
	if kind == historyConfig {
		return filepath.Join(cfg.HistoryDir, kind)
	}
	return filepath.Join(cfg.HistoryDir, kind, label)
}

// recordHistoryTo is recordHistory without a Server, for the migration.
func recordHistoryTo(cfg *Config, kind, label string, data []byte, source string, when time.Time) error {
	dir := historyDir(cfg, kind, label)
	hash := fileHash(data)
	if last, ok := newestHistoryMeta(dir); ok && last.Hash == hash {
		return nil
	}
	return writeHistoryVersion(cfg, kind, label, nextHistoryStamp(dir), data, source, when)
}

// writeHistoryVersion writes one content file and its metadata under a known
// stamp. The migration uses it for the old editor backups, whose stamp is the
// file name (ADR 0183).
func writeHistoryVersion(cfg *Config, kind, label, stamp string, data []byte, source string, when time.Time) error {
	dir := historyDir(cfg, kind, label)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	meta := historyMeta{Time: when, Source: source, Path: historyPath(kind, label), Hash: fileHash(data)}
	encoded, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	// History can hold the manifest and plugin files with credentials, so
	// every version file is readable by the owner only.
	if err := atomicfile.WriteFile(filepath.Join(dir, stamp+".yaml"), data, 0o600); err != nil {
		return err
	}
	if err := atomicfile.WriteFile(filepath.Join(dir, stamp+".json"), encoded, 0o600); err != nil {
		return err
	}
	pruneHistoryVersions(dir, historyRetention)
	return nil
}

// newestHistoryMeta reads the metadata of the highest version.
func newestHistoryMeta(dir string) (historyMeta, bool) {
	var meta historyMeta
	names, err := historyMetas(dir)
	if err != nil || len(names) == 0 {
		return meta, false
	}
	data, err := os.ReadFile(filepath.Join(dir, names[len(names)-1]))
	if err != nil {
		return meta, false
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return meta, false
	}
	return meta, true
}

// historyMetas lists the metadata files of one history directory, oldest first.
func historyMetas(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// nextHistoryStamp returns a file stem above every existing version, so the
// order stays correct even when the wall clock stands still.
func nextHistoryStamp(dir string) string {
	stamp := time.Now().UnixNano()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return strconv.FormatInt(stamp, 10)
	}
	for _, e := range entries {
		base := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if n, err := strconv.ParseInt(base, 10, 64); err == nil && n >= stamp {
			stamp = n + 1
		}
	}
	return strconv.FormatInt(stamp, 10)
}

// pruneHistoryVersions drops the oldest versions of one object: content and
// metadata go together.
func pruneHistoryVersions(dir string, keep int) {
	names, err := historyMetas(dir)
	if err != nil {
		return
	}
	for len(names) > keep {
		stem := strings.TrimSuffix(names[0], ".json")
		os.Remove(filepath.Join(dir, names[0]))
		os.Remove(filepath.Join(dir, stem+".yaml"))
		names = names[1:]
	}
}
