package paperboy

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/maehld/paperboy/server/internal/atomicfile"
)

// A v3 instance keeps every kind of file in one flat directory. Migration
// moves it to the role-based layout of ADR 0183 once and by hand: nothing is
// automatic, because a half-moved instance must never look complete.

// MigrationOptions configures one migration run.
type MigrationOptions struct {
	Dir    string // instance directory
	DryRun bool   // print the plan and write nothing
}

// MigrationReport says what a run moved, split, skipped and removed.
type MigrationReport struct {
	AlreadyV4 bool
	DryRun    bool
	Snapshot  string
	Moved     []string
	Split     []string
	Skipped   []string
	Battery   []string // devices whose battery block was removed
}

// Migrate converts a v3 instance directory to the v4 layout (ADR 0183). The
// command is idempotent: a second run says that the instance is already v4.
func Migrate(opts MigrationOptions) (*MigrationReport, error) {
	dir := opts.Dir
	if dir == "" {
		dir = "."
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%s: -instance expects the instance directory", dir)
	}
	l := layoutOf(dir)
	report := &MigrationReport{DryRun: opts.DryRun}
	if _, err := os.Stat(l.ManifestPath()); err == nil {
		report.AlreadyV4 = true
		return report, nil
	}
	oldManifest := filepath.Join(dir, configFileName)
	data, err := os.ReadFile(oldManifest)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: neither %s nor a v3 %s; nothing to migrate", dir, l.ManifestPath(), configFileName)
	}
	if err != nil {
		return nil, err
	}
	manifest, plugins, err := splitManifest(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", oldManifest, err)
	}
	report.Split = plugins
	// The battery blocks of the device files go, so the code profile applies.
	deviceFiles, battery, err := stripDeviceBatteries(filepath.Join(dir, devicesDirName))
	if err != nil {
		return nil, err
	}
	report.Battery = battery
	report.Moved = []string{"paperboy.yaml -> config/paperboy.yaml"}
	for _, m := range []struct{ from, to string }{
		{displaysDirName, "config/displays/"},
		{pagesDirName, "config/pages/"},
		{plansDirName, "config/plans/"},
		{devicesDirName, "config/devices/"},
		{pluginsDirName, "bin/plugins/"},
		{firmwareDirName, "bin/firmware/"},
		{stateDirName + "/editor", "state/history/"},
		{stateDirName + "/download", "cache/releases/"},
	} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(m.from))); err == nil {
			report.Moved = append(report.Moved, m.from+" -> "+m.to)
		}
	}
	if _, err := os.Stat(l.HistoryDir); err == nil {
		report.Skipped = append(report.Skipped, "state/history/ already exists")
	}
	if _, err := os.Stat(l.ReleasesDir); err == nil {
		report.Skipped = append(report.Skipped, "cache/releases/ already exists")
	}
	if opts.DryRun {
		return report, nil
	}
	stage, err := stageTree(dir, manifest, data, deviceFiles)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	// Validate before anything visible moves. The staged tree is a complete v4
	// instance, so the same loader that runs the server accepts it.
	if _, err := LoadConfig(stage); err != nil {
		return nil, fmt.Errorf("the staged configuration is not valid, nothing was changed: %w", err)
	}
	report.Snapshot = snapshotDir(l, time.Now())
	if err := copyFileIfExists(oldManifest, filepath.Join(report.Snapshot, configFileName)); err != nil {
		return nil, err
	}
	for _, name := range []string{displaysDirName, pagesDirName, plansDirName, devicesDirName} {
		if err := copyTree(filepath.Join(dir, name), filepath.Join(report.Snapshot, name), nil); err != nil {
			return nil, err
		}
	}
	// The snapshot names the old tree, so a rollback is a copy back.
	if err := os.WriteFile(filepath.Join(report.Snapshot, "README.txt"), []byte(migrationSnapshotNote), 0o644); err != nil {
		return nil, err
	}

	marker := filepath.Join(l.StateDir, migratingMarker)
	if err := os.MkdirAll(l.StateDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(marker, []byte("migration in progress\n"), 0o644); err != nil {
		return nil, err
	}
	if err := swapTree(dir, l, stage); err != nil {
		return nil, fmt.Errorf("%w; the snapshot is at %s, remove state/%s after a rollback", err, report.Snapshot, migratingMarker)
	}
	if err := os.Remove(marker); err != nil {
		return nil, err
	}
	return report, nil
}

const migrationSnapshotNote = `This is the v3 instance content before the migration to format 4 (ADR 0183).
Rollback: stop Paperboy, remove config/, bin/ and cache/ and copy the files of this
directory back to the instance root. The instance root is the parent of state/.
`

// snapshotDir names the snapshot directory of one run.
func snapshotDir(l Layout, now time.Time) string {
	return filepath.Join(l.MigrationsDir, "v3-"+now.Format("20060102-150405"))
}

// splitManifest builds config/paperboy.yaml with format 4 and one file per
// plugin, both as yaml.Node so comments and ${VAR} survive.
func splitManifest(data []byte) ([]byte, []string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, nil, errors.New("the configuration is not a YAML mapping")
	}
	root := doc.Content[0]
	var plugins []string
	if node := mappingValue(root, "plugins"); node != nil {
		if node.Kind != yaml.MappingNode {
			return nil, nil, errors.New("plugins: expected a mapping")
		}
		for i := 0; i+1 < len(node.Content); i += 2 {
			plugins = append(plugins, node.Content[i].Value)
		}
		sort.Strings(plugins)
		removeMappingKey(root, "plugins")
	}
	removeMappingKey(root, "defaults", "battery")
	removeMappingKey(root, "firmware", "min_battery_volts")
	setFormat(root, FormatVersion)
	out, err := marshalDocument(&doc)
	return out, plugins, err
}

// pluginDocuments writes one document per plugin from the v3 manifest.
func pluginDocuments(data []byte) (map[string][]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("the configuration is not a YAML mapping")
	}
	node := mappingValue(doc.Content[0], "plugins")
	files := map[string][]byte{}
	if node == nil || node.Kind != yaml.MappingNode {
		return files, nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		name := node.Content[i].Value
		value := node.Content[i+1]
		if value.Kind == 0 {
			value = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		}
		value.HeadComment = node.Content[i].HeadComment
		value.LineComment = node.Content[i].LineComment
		out, err := marshalDocument(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{value}})
		if err != nil {
			return nil, err
		}
		files[name+".yaml"] = out
	}
	return files, nil
}

func marshalDocument(doc *yaml.Node) ([]byte, error) {
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

// mappingValue returns the value of a key in a mapping node.
func mappingValue(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// removeMappingKey deletes a key, optionally below another mapping's key. It
// reports whether the key existed.
func removeMappingKey(m *yaml.Node, path ...string) bool {
	parent := m
	for _, key := range path[:len(path)-1] {
		parent = mappingValue(parent, key)
	}
	if parent == nil || parent.Kind != yaml.MappingNode {
		return false
	}
	key := path[len(path)-1]
	for i := 0; i+1 < len(parent.Content); i += 2 {
		if parent.Content[i].Value == key {
			parent.Content = append(parent.Content[:i], parent.Content[i+2:]...)
			return true
		}
	}
	return false
}

// setFormat puts "format: 4" into the manifest, at the top when it is new.
func setFormat(root *yaml.Node, format int) {
	value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprint(format)}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "format" {
			root.Content[i+1] = value
			return
		}
	}
	key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "format"}
	root.Content = append([]*yaml.Node{key, value}, root.Content...)
}

// stripDeviceBatteries removes the battery block from every device file and
// returns the new content by file name, plus the device IDs that had one.
func stripDeviceBatteries(dir string) (map[string][]byte, []string, error) {
	names, err := deviceFileNames(dir)
	if err != nil {
		return nil, nil, err
	}
	files := make(map[string][]byte, len(names))
	var removed []string
	for _, name := range names {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, err
		}
		var doc yaml.Node
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", path, err)
		}
		if len(doc.Content) > 0 && removeMappingKey(doc.Content[0], "battery") {
			removed = append(removed, deviceID(name))
			out, err := marshalDocument(&doc)
			if err != nil {
				return nil, nil, err
			}
			files[name] = out
		}
	}
	sort.Strings(removed)
	return files, removed, nil
}

// stageTree builds a complete v4 tree in a temporary directory below the
// instance, so the swap stays on one filesystem.
func stageTree(dir string, manifest, oldManifest []byte, deviceFiles map[string][]byte) (string, error) {
	stage, err := os.MkdirTemp(dir, ".migrate-")
	if err != nil {
		return "", err
	}
	stageLayout := layoutOf(stage)
	cleanup := func(err error) (string, error) {
		os.RemoveAll(stage)
		return "", err
	}
	if err := writeStagedFile(stageLayout.ManifestPath(), manifest); err != nil {
		return cleanup(err)
	}
	plugins, err := pluginDocuments(oldManifest)
	if err != nil {
		return cleanup(err)
	}
	for name, data := range plugins {
		if err := writeStagedFile(stageLayout.PluginConfigPath(strings.TrimSuffix(name, ".yaml")), data); err != nil {
			return cleanup(err)
		}
	}
	copies := []struct{ from, to string }{
		{filepath.Join(dir, displaysDirName), stageLayout.DisplaysDir},
		{filepath.Join(dir, pagesDirName), stageLayout.Pages},
		{filepath.Join(dir, plansDirName), stageLayout.Plans},
		{filepath.Join(dir, devicesDirName), stageLayout.DevicesDir},
		{filepath.Join(dir, pluginsDirName), stageLayout.PluginsDir},
		{filepath.Join(dir, firmwareDirName), stageLayout.FirmwareDir},
	}
	for _, c := range copies {
		if err := copyTree(c.from, c.to, nil); err != nil {
			return cleanup(err)
		}
	}
	for name, data := range deviceFiles {
		if err := writeStagedFile(filepath.Join(stageLayout.DevicesDir, name), data); err != nil {
			return cleanup(err)
		}
	}
	// An empty bin/ is still part of a complete v4 tree, and a rename needs the
	// directory to exist.
	for _, d := range []string{stageLayout.PluginsDir, stageLayout.FirmwareDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return cleanup(err)
		}
	}
	return stage, nil
}

func writeStagedFile(path string, data []byte) error {
	return atomicfile.WriteFileIn(path, data, 0o755, 0o644)
}

// copyTree copies a directory tree; filter may skip files by relative path.
func copyTree(from, to string, filter func(rel string) bool) error {
	info, err := os.Stat(from)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return copyFileIfExists(from, to)
	}
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if filter != nil && !filter(rel) {
			return nil
		}
		target := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFileIfExists(path, target)
	})
}

func copyFileIfExists(from, to string) error {
	data, err := os.ReadFile(from)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	return atomicfile.WriteFileIn(to, data, 0o755, info.Mode().Perm())
}

// swapTree replaces the old roots with the staged ones and moves the two state
// directories into their new roles.
func swapTree(dir string, l Layout, stage string) error {
	stageLayout := layoutOf(stage)
	if _, err := os.Stat(l.Config); err == nil {
		return fmt.Errorf("%s already exists; the instance is half migrated", l.Config)
	}
	if err := os.MkdirAll(filepath.Dir(l.Config), 0o755); err != nil {
		return err
	}
	// bin/ carries both staged roots, so it exists before the first rename.
	if err := os.MkdirAll(filepath.Dir(l.PluginsDir), 0o755); err != nil {
		return err
	}
	if err := os.Rename(stageLayout.Config, l.Config); err != nil {
		return err
	}
	if err := os.Rename(stageLayout.PluginsDir, l.PluginsDir); err != nil {
		return err
	}
	if err := os.Rename(stageLayout.FirmwareDir, l.FirmwareDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(l.CacheDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(l.TmpDir, 0o755); err != nil {
		return err
	}
	moveIfExists(filepath.Join(l.StateDir, "editor"), l.HistoryDir)
	moveIfExists(filepath.Join(l.StateDir, "download"), l.ReleasesDir)
	for _, old := range []string{configFileName, pagesDirName, plansDirName, displaysDirName, devicesDirName, pluginsDirName, firmwareDirName} {
		if err := os.RemoveAll(filepath.Join(dir, old)); err != nil {
			return err
		}
	}
	return nil
}

// moveIfExists renames a directory when it exists and the target does not.
func moveIfExists(from, to string) {
	if _, err := os.Stat(from); err != nil {
		return
	}
	if _, err := os.Stat(to); err == nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return
	}
	if err := os.Rename(from, to); err != nil {
		return
	}
}
