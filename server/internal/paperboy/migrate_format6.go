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
	"github.com/maehld/paperboy/server/internal/page"
)

// Format 6 replaces the image page grid with a weighted split layout (ADR 0261,
// 0262). The conversion works on yaml.Node, so comments and ${VAR} survive. An
// image page and its variants put their widgets in reading order into one row;
// empty grid cells disappear. Variants and their map stay unchanged.

const format5Version = 5

// format6Conversion is the converted content of one config tree.
type format6Conversion struct {
	Files    map[string][]byte
	Pages    []string
	Displays []string
	Notes    []string
}

// migrationBlockedError lists page files that cannot convert. The simple row
// migration converts every grid, so the list stays empty.
type migrationBlockedError struct {
	Pages []string
}

func (e *migrationBlockedError) Error() string {
	return "pages that cannot become split layouts: " + strings.Join(e.Pages, ", ")
}

// convertFormat6Config converts the display type and page files of one config
// tree from format 5 to format 6 in memory and writes nothing.
func convertFormat6Config(configDir string) (*format6Conversion, error) {
	conv := &format6Conversion{Files: map[string][]byte{}}
	if err := conv.addDisplays(filepath.Join(configDir, displaysDirName)); err != nil {
		return nil, err
	}
	if err := conv.addPages(filepath.Join(configDir, pagesDirName)); err != nil {
		return nil, err
	}
	return conv, nil
}

func (c *format6Conversion) addDisplays(dir string) error {
	names, err := displayFileNames(dir)
	if err != nil {
		return err
	}
	for _, name := range names {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out, changed, err := convertDisplayFormat6(data)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if !changed {
			continue
		}
		rel := filepath.ToSlash(filepath.Join(displaysDirName, name))
		c.Files[rel] = out
		c.Displays = append(c.Displays, filepath.ToSlash(filepath.Join(configDirName, rel)))
	}
	return nil
}

func (c *format6Conversion) addPages(dir string) error {
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".yaml") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		key := filepath.ToSlash(filepath.Join(pagesDirName, rel))
		out, changed, err := convertPageFormat6(data)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if !changed {
			return nil
		}
		c.Files[key] = out
		c.Pages = append(c.Pages, filepath.ToSlash(filepath.Join(configDirName, key)))
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// convertDisplayFormat6 removes the grid key of an image display type.
func convertDisplayFormat6(data []byte) ([]byte, bool, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, false, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return data, false, nil
	}
	root := doc.Content[0]
	if !removeMappingKey(root, "grid") {
		return data, false, nil
	}
	out, err := marshalDocument(&doc)
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

// legacyCell6 is one cell of a format 5 image page.
type legacyCell6 struct {
	At     []int          `yaml:"at"`
	Span   []int          `yaml:"span"`
	Widget string         `yaml:"widget"`
	Args   map[string]any `yaml:"args"`
}

type legacyPage6 struct {
	Kind  string        `yaml:"kind"`
	Grid  []int         `yaml:"grid"`
	Cells []legacyCell6 `yaml:"cells"`
}

// convertPageFormat6 converts one format 5 image page or variant to one row of
// widgets in reading order. A text page stays byte for byte.
func convertPageFormat6(data []byte) ([]byte, bool, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, false, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return data, false, nil
	}
	root := doc.Content[0]
	var kind string
	if node := mappingValue(root, "kind"); node != nil && !isNullNode(node) {
		if err := node.Decode(&kind); err != nil {
			return nil, false, fmt.Errorf("kind: %w", err)
		}
	}
	if kind != kindImage && kind != "" {
		return data, false, nil
	}
	if mappingValue(root, "layout") != nil {
		return data, false, nil
	}
	var old legacyPage6
	if err := yaml.Unmarshal(data, &old); err != nil {
		return nil, false, err
	}
	if len(old.Cells) == 0 {
		return nil, false, errors.New("cells missing")
	}
	cells := append([]legacyCell6(nil), old.Cells...)
	sort.SliceStable(cells, func(i, j int) bool {
		xi, yi := 0, 0
		xj, yj := 0, 0
		if len(cells[i].At) > 1 {
			xi, yi = cells[i].At[0], cells[i].At[1]
		}
		if len(cells[j].At) > 1 {
			xj, yj = cells[j].At[0], cells[j].At[1]
		}
		if yi != yj {
			return yi < yj
		}
		return xi < xj
	})
	leaves := make([]*page.LayoutNode, 0, len(cells))
	for _, c := range cells {
		leaves = append(leaves, &page.LayoutNode{Widget: c.Widget, Args: c.Args})
	}
	var layout *page.LayoutNode
	if len(leaves) == 1 {
		layout = leaves[0]
	} else {
		layout = &page.LayoutNode{Split: page.SplitRow, Children: leaves}
	}
	removeMappingKey(root, "grid")
	removeMappingKey(root, "cells")
	root.Content = append(root.Content, yamlScalar("layout"), page.LayoutNodeYAML(layout))
	out, err := marshalDocument(&doc)
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

func yamlScalar(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
}

// format6ManifestFile reads and sets the manifest format to 6.
func format6ManifestFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("the configuration is not a YAML mapping")
	}
	setFormat(doc.Content[0], FormatVersion)
	return marshalDocument(&doc)
}

// migrateFormat6 converts an existing format 5 instance to format 6
// (ADR 0261). It snapshots config/ first, converts a staged copy and swaps it
// in only after the loader accepts it.
func migrateFormat6(l Layout, report *MigrationReport, opts MigrationOptions) (*MigrationReport, error) {
	if opts.DryRun {
		stage, err := stageFormat5Config(os.TempDir(), l.Config)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", l.Dir, err)
		}
		defer os.RemoveAll(stage)
		conv, err := convertFormat6Stage(stage)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", l.Dir, err)
		}
		report.Pages, report.Displays = conv.Pages, conv.Displays
		report.Notes = conv.notes()
		return report, nil
	}
	report.Snapshot = snapshotFormat5Dir(l, time.Now())
	if err := snapshotFormat5(l, report.Snapshot); err != nil {
		return nil, err
	}
	stage, err := stageFormat5Config(l.Dir, l.Config)
	if err != nil {
		return nil, fmt.Errorf("the format 6 conversion failed, the instance is unchanged (snapshot: %s): %w", report.Snapshot, err)
	}
	defer os.RemoveAll(stage)
	conv, err := convertFormat6Stage(stage)
	if err != nil {
		return nil, fmt.Errorf("the format 6 conversion failed, the instance is unchanged (snapshot: %s): %w", report.Snapshot, err)
	}
	report.Pages, report.Displays = conv.Pages, conv.Displays
	report.Notes = conv.notes()
	marker := filepath.Join(l.StateDir, migratingMarker)
	if err := os.MkdirAll(l.StateDir, 0o755); err != nil {
		return nil, err
	}
	if err := atomicfile.WriteFile(marker, []byte("migration in progress\n"), 0o644); err != nil {
		return nil, err
	}
	if err := swapFormat5Config(l, stage); err != nil {
		return nil, fmt.Errorf("%w; the snapshot is at %s, remove state/%s after a rollback", err, report.Snapshot, migratingMarker)
	}
	if err := os.Remove(marker); err != nil {
		return nil, err
	}
	return report, nil
}

// stageFormat5Config copies the config tree of a format 5 instance below parent,
// so the real run stays on the same filesystem for the swap.
func stageFormat5Config(parent, configDir string) (string, error) {
	stage, err := os.MkdirTemp(parent, ".migrate-")
	if err != nil {
		return "", err
	}
	if err := copyTree(configDir, layoutOf(stage).Config, nil); err != nil {
		os.RemoveAll(stage)
		return "", err
	}
	return stage, nil
}

// snapshotFormat5Dir names the snapshot directory of a format 5 run.
func snapshotFormat5Dir(l Layout, now time.Time) string {
	return filepath.Join(l.MigrationsDir, "v5-"+now.Format("20060102-150405"))
}

// snapshotFormat5 copies the complete config tree before the format 6 change.
func snapshotFormat5(l Layout, dest string) error {
	if err := copyTree(l.Config, dest, nil); err != nil {
		return err
	}
	return atomicfile.WriteFileIn(filepath.Join(dest, "README.txt"), []byte(migrationFormat6SnapshotNote()), 0o755, 0o644)
}

func migrationFormat6SnapshotNote() string {
	return `This is the format 5 configuration before the migration to format 6 (ADR 0261):
the content of config/ with the manifest, display types, pages, plans, devices and plugin files.
The migration removes grid from display types and converts image pages to split trees.
state/, bin/ and cache/ are not part of this copy.
Rollback: stop Paperboy, remove config/, then copy the files of this directory
back to config/.
`
}

// notes names what the conversion did, so the CLI and the UI can explain it.
func (c *format6Conversion) notes() []string {
	return format6Notes(len(c.Displays), len(c.Pages))
}

// convertFormat6Stage converts a staged format 5 config tree to format 6 and
// validates it with the loader.
func convertFormat6Stage(stage string) (*format6Conversion, error) {
	stageLayout := layoutOf(stage)
	conv, err := convertFormat6Config(stageLayout.Config)
	if err != nil {
		return conv, err
	}
	keys := make([]string, 0, len(conv.Files))
	for key := range conv.Files {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		path := filepath.Join(stageLayout.Config, filepath.FromSlash(key))
		if err := atomicfile.WriteFileInKeepMode(path, conv.Files[key], 0o755, 0o644); err != nil {
			return nil, err
		}
	}
	manifest, err := format6ManifestFile(stageLayout.ManifestPath())
	if err != nil {
		return nil, err
	}
	if err := writeStagedFile(stageLayout.ManifestPath(), manifest); err != nil {
		return nil, err
	}
	if _, err := loadConfigInstance(stage, false); err != nil {
		return nil, fmt.Errorf("the staged configuration is not valid: %w", err)
	}
	return conv, nil
}

func format6Notes(displays, pages int) []string {
	var notes []string
	if displays > 0 {
		notes = append(notes, fmt.Sprintf("grid removed from %d display type(s)", displays))
	}
	if pages > 0 {
		notes = append(notes, fmt.Sprintf("%d image page file(s) converted; their widgets start in one row", pages))
	}
	return notes
}
