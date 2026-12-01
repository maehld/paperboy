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
	Dir       string // instance directory
	DryRun    bool   // print the plan and write nothing
	WithState bool   // also snapshot state/devices/ and state/plugins/
}

// MigrationReport says what a run moved, split, skipped and removed.
type MigrationReport struct {
	AlreadyV4 bool
	DryRun    bool
	WithState bool
	Snapshot  string
	Moved     []string
	Split     []string
	Skipped   []string
	Battery   []BatteryMigration
}

// BatteryMigration names one device whose battery block the migration removed.
// Hardware is the type the device last reported, so the report can name the
// profile that now applies.
type BatteryMigration struct {
	Device   string
	Hardware string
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
	report := &MigrationReport{DryRun: opts.DryRun, WithState: opts.WithState}
	marker := filepath.Join(l.StateDir, migratingMarker)
	if _, err := os.Stat(marker); err == nil {
		return nil, fmt.Errorf("%s: %w (state/%s); restore the snapshot or remove the marker after a manual rollback", dir, ErrMigrating, migratingMarker)
	}
	if _, err := os.Stat(l.ManifestPath()); err == nil {
		format, err := manifestFormat(l.ManifestPath())
		if err != nil {
			return nil, err
		}
		if format != FormatVersion {
			return nil, fmt.Errorf("%s: %w: config/paperboy.yaml has format %d, not %d; this instance needs a newer Paperboy or a repair", dir, ErrLayout, format, FormatVersion)
		}
		report.AlreadyV4 = true
		return report, nil
	}
	if _, err := os.Stat(l.Config); err == nil {
		return nil, fmt.Errorf("%s: config/ exists without config/paperboy.yaml; remove or restore it before a migration", dir)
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
	// The instance-wide firmware pin moves to every device without one
	// (ADR 0188).
	pin := manifestFirmwarePin(data)
	devices, err := migrateDeviceFiles(filepath.Join(dir, devicesDirName), pin)
	if err != nil {
		return nil, err
	}
	deviceFiles := map[string][]byte{}
	states, _ := loadDeviceStates(filepath.Join(l.StateDir, devicesStateDirName))
	for _, d := range devices {
		deviceFiles[d.File] = d.Data
		if !d.Battery {
			continue
		}
		key, _ := deviceStateKey(d.MAC)
		hardware := ""
		if st := states[key]; st != nil {
			hardware = st.Hardware
		}
		report.Battery = append(report.Battery, BatteryMigration{Device: d.ID, Hardware: hardware})
	}
	report.Moved = []string{"paperboy.yaml -> config/paperboy.yaml"}
	for _, m := range []struct{ from, to string }{
		{displaysDirName, "config/displays/"},
		{pagesDirName, "config/pages/"},
		{plansDirName, "config/plans/"},
		{devicesDirName, "config/devices/"},
		{pluginsDirName, "bin/plugins/"},
		{firmwareDirName, "bin/firmware/"},
		{stateDirName + "/editor", "state/history/ (converted)"},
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
	// The snapshot comes first: a validation failure keeps it, and it is the
	// only way back (ADR 0183).
	report.Snapshot = snapshotDir(l, time.Now())
	if err := snapshot(l, dir, report.Snapshot, data, opts.WithState); err != nil {
		return nil, err
	}
	stage, err := stageTree(dir, manifest, data, deviceFiles)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	// Validate without the runtime secrets: moving files must not need them.
	// The staged tree is a complete v4 instance, so the same loader that runs
	// the server accepts it.
	if _, err := loadConfigInstance(stage, false); err != nil {
		return nil, fmt.Errorf("the staged configuration is not valid, the instance is unchanged (snapshot: %s): %w", report.Snapshot, err)
	}
	if err := os.MkdirAll(l.StateDir, 0o755); err != nil {
		return nil, err
	}
	if err := atomicfile.WriteFile(marker, []byte("migration in progress\n"), 0o644); err != nil {
		return nil, err
	}
	if err := swapTree(dir, l, stage); err != nil {
		return nil, fmt.Errorf("%w; the snapshot is at %s, remove state/%s after a rollback", err, report.Snapshot, migratingMarker)
	}
	// Old editor copies and the migration's own writes become history versions
	// (ADR 0183).
	if err := convertLegacyHistory(l); err != nil {
		return nil, fmt.Errorf("history conversion failed, the snapshot is at %s: %w", report.Snapshot, err)
	}
	if err := recordMigrationHistory(l, manifest, data, devices); err != nil {
		return nil, fmt.Errorf("history recording failed, the snapshot is at %s: %w", report.Snapshot, err)
	}
	if err := os.Remove(marker); err != nil {
		return nil, err
	}
	return report, nil
}

func migrationSnapshotNote(withState bool) string {
	state := ""
	if withState {
		state = " and the state directories state/devices/ and state/plugins/"
	}
	return `This is the v3 instance content before the migration to format 4 (ADR 0183):
the config content` + state + `.
Rollback: stop Paperboy, remove config/, bin/, cache/ and state/history/, then
copy the files of this directory back to the instance root.
`
}

// snapshotDir names the snapshot directory of one run.
func snapshotDir(l Layout, now time.Time) string {
	return filepath.Join(l.MigrationsDir, "v3-"+now.Format("20060102-150405"))
}

// manifestFormat reads the format of an existing manifest.
func manifestFormat(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	var f struct {
		Format int `yaml:"format"`
	}
	if err := yaml.Unmarshal(data, &f); err != nil {
		return 0, fmt.Errorf("%s: %w", path, err)
	}
	return f.Format, nil
}

// snapshot copies the v3 config content below state/migrations/ before the
// first visible change. With withState it adds state/devices/ and
// state/plugins/, which the migration does not touch. It never copies cache/
// or the v3 editor and download directories (ADR 0183).
func snapshot(l Layout, dir, dest string, manifest []byte, withState bool) error {
	if err := atomicfile.WriteFileIn(filepath.Join(dest, configFileName), manifest, 0o755, 0o644); err != nil {
		return err
	}
	for _, name := range []string{displaysDirName, pagesDirName, plansDirName, devicesDirName} {
		if err := copyTree(filepath.Join(dir, name), filepath.Join(dest, name), nil); err != nil {
			return err
		}
	}
	if withState {
		for _, name := range []string{devicesStateDirName, pluginsDirName} {
			if err := copyTree(filepath.Join(dir, stateDirName, name), filepath.Join(dest, stateDirName, name), nil); err != nil {
				return err
			}
		}
	}
	return atomicfile.WriteFileIn(filepath.Join(dest, "README.txt"), []byte(migrationSnapshotNote(withState)), 0o755, 0o644)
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
		switch {
		case isNullNode(node):
			// A bare "plugins:" declares no plugin and loads none.
			removeMappingKey(root, "plugins")
		case node.Kind != yaml.MappingNode:
			return nil, nil, errors.New("plugins: expected a mapping")
		default:
			for i := 0; i+1 < len(node.Content); i += 2 {
				plugins = append(plugins, node.Content[i].Value)
			}
			sort.Strings(plugins)
			removeMappingKey(root, "plugins")
		}
	}
	removeMappingKey(root, "defaults", "battery")
	removeMappingKey(root, "firmware", "min_battery_volts")
	removeMappingKey(root, "firmware", "version")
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
		if value.Kind == 0 || isNullNode(value) {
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

// isNullNode reports a key written without a value, e.g. "config:" or a plugin
// name alone. Such a key still loads the plugin in v3, so the migration writes
// an empty mapping instead of "null" (ADR 0183).
func isNullNode(n *yaml.Node) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.Tag == "!!null"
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

// migrateDeviceFiles removes the battery block from every device file and adds
// the instance-wide firmware pin where a device has none (ADR 0183, 0188). It
// returns the new content by file name.
type strippedDevice struct {
	ID      string
	MAC     string
	File    string
	Data    []byte
	Battery bool // the file had a battery block
	Pinned  bool // the file received the instance pin
}

func migrateDeviceFiles(dir, pin string) ([]strippedDevice, error) {
	names, err := deviceFileNames(dir)
	if err != nil {
		return nil, err
	}
	var out []strippedDevice
	for _, name := range names {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var doc yaml.Node
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if len(doc.Content) == 0 {
			continue
		}
		battery := removeMappingKey(doc.Content[0], "battery")
		changed, pinned := battery, false
		if pin != "" {
			// A key without a value pins nothing, so it takes the instance pin.
			if fw := mappingValue(doc.Content[0], "firmware"); fw == nil || isNullNode(fw) {
				changed = setScalar(doc.Content[0], "firmware", pin) || changed
				pinned = true
			}
		}
		if !changed {
			continue
		}
		encoded, err := marshalDocument(&doc)
		if err != nil {
			return nil, err
		}
		mac := ""
		if node := mappingValue(doc.Content[0], "mac"); node != nil {
			mac = normalizeMAC(node.Value)
		}
		out = append(out, strippedDevice{ID: deviceID(name), MAC: mac, File: name, Data: encoded,
			Battery: battery, Pinned: pinned})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// manifestFirmwarePin reads the instance-wide pin of a v3 manifest. An invalid
// version pins nothing, so the migration never writes a file the loader rejects.
func manifestFirmwarePin(data []byte) string {
	var f struct {
		Firmware struct {
			Version string `yaml:"version"`
		} `yaml:"firmware"`
	}
	if err := yaml.Unmarshal(data, &f); err != nil {
		return ""
	}
	v := strings.TrimSpace(f.Firmware.Version)
	if _, ok := pinVersion(v); !ok {
		return ""
	}
	return "v" + strings.TrimPrefix(v, "v")
}

// withoutBattery removes the battery block from one YAML document; it reports
// whether the block was there. The migration uses it for the old device
// backups, so a restored version passes the v4 loader (ADR 0183).
func withoutBattery(data []byte) ([]byte, bool, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, false, err
	}
	if len(doc.Content) == 0 || !removeMappingKey(doc.Content[0], "battery") {
		return data, false, nil
	}
	out, err := marshalDocument(&doc)
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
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
	// state/editor becomes state/history in convertLegacyHistory, which adds
	// the metadata of the old copies (ADR 0183).
	if err := moveIfExists(filepath.Join(l.StateDir, "download"), l.ReleasesDir); err != nil {
		return err
	}
	for _, old := range []string{configFileName, pagesDirName, plansDirName, displaysDirName, devicesDirName, pluginsDirName, firmwareDirName} {
		if err := os.RemoveAll(filepath.Join(dir, old)); err != nil {
			return err
		}
	}
	return nil
}

// moveIfExists renames a directory when it exists and the target does not.
func moveIfExists(from, to string) error {
	if _, err := os.Stat(from); err != nil {
		return nil
	}
	if _, err := os.Stat(to); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return os.Rename(from, to)
}

// convertLegacyHistory turns the flat state/editor copies of v3 into history
// versions with metadata, so dedupe, retention and a manual restore work for
// them too (ADR 0183).
func convertLegacyHistory(l Layout) error {
	src := filepath.Join(l.StateDir, "editor")
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	cfg := &Config{Layout: l}
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".yaml") {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) != 3 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		stamp := strings.TrimSuffix(parts[2], ".yaml")
		if _, err := os.Stat(filepath.Join(l.HistoryDir, parts[0], parts[1], stamp+".json")); err == nil {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if parts[0] == historyDevices {
			if stripped, _, err := withoutBattery(data); err != nil {
				return err
			} else {
				data = stripped
			}
		}
		return writeHistoryVersion(cfg, parts[0], parts[1], stamp, data, historySourceUI, info.ModTime())
	})
	if err != nil {
		return err
	}
	return os.RemoveAll(src)
}

// recordMigrationHistory keeps the files the migration wrote, with the source
// migration, so the history names that write too (ADR 0183). The snapshot
// keeps the v3 originals for a rollback.
func recordMigrationHistory(l Layout, manifest, oldManifest []byte, devices []strippedDevice) error {
	cfg := &Config{Layout: l}
	when := time.Now()
	if err := recordHistoryTo(cfg, historyConfig, "", manifest, historySourceMigration, when); err != nil {
		return err
	}
	plugins, err := pluginDocuments(oldManifest)
	if err != nil {
		return err
	}
	for name, data := range plugins {
		if err := recordHistoryTo(cfg, historyPlugins, strings.TrimSuffix(name, ".yaml"), data, historySourceMigration, when); err != nil {
			return err
		}
	}
	for _, device := range devices {
		if err := recordHistoryTo(cfg, historyDevices, device.ID, device.Data, historySourceMigration, when); err != nil {
			return err
		}
	}
	return nil
}
