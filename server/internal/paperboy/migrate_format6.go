package paperboy

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/maehld/paperboy/server/internal/atomicfile"
	"github.com/maehld/paperboy/server/internal/page"
)

// Format 6 replaces the image page grid with a split tree (ADR 0261). The
// conversion works on yaml.Node, so comments and ${VAR} survive. A grid tiling
// converts when a full cut separates its cells recursively; empty grid cells
// become paperboy/blank leaves. A non-slicing tiling cannot become a split
// tree and stops the migration with the page names.

const format5Version = 5

// format6Conversion is the converted content of one config tree.
type format6Conversion struct {
	Files    map[string][]byte
	Pages    []string
	Displays []string
	Notes    []string
}

// migrationBlockedError lists the page files that cannot become split trees.
type migrationBlockedError struct {
	Pages []string
}

func (e *migrationBlockedError) Error() string {
	return "non-slicing page layout; convert these pages by hand and run the migration again: " + strings.Join(e.Pages, ", ")
}

// convertFormat6Config converts the display type and page files of one config
// tree from format 5 to format 6 in memory and writes nothing.
func convertFormat6Config(configDir string) (*format6Conversion, error) {
	conv := &format6Conversion{Files: map[string][]byte{}}
	if err := conv.addDisplays(filepath.Join(configDir, displaysDirName)); err != nil {
		return nil, err
	}
	blocked, err := conv.addPages(filepath.Join(configDir, pagesDirName))
	if err != nil {
		return nil, err
	}
	if len(blocked) > 0 {
		sort.Strings(blocked)
		return conv, &migrationBlockedError{Pages: blocked}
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

func (c *format6Conversion) addPages(dir string) ([]string, error) {
	var blocked []string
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
			var nonSlicing *nonSlicingError
			if errors.As(err, &nonSlicing) {
				blocked = append(blocked, filepath.ToSlash(filepath.Join(configDirName, key)))
				return nil
			}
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
		return blocked, nil
	}
	return blocked, err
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

type pageCell6 struct {
	x, y, w, h int
	cell       legacyCell6
}

type nonSlicingError struct{}

func (e *nonSlicingError) Error() string { return "grid layout has no full cut line" }

// convertPageFormat6 converts one format 5 image page or variant to a split
// tree. A text page stays byte for byte.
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
	cols, rows, cells, err := legacyGrid6(&old)
	if err != nil {
		return nil, false, err
	}
	layout, err := buildLayout6(cols, rows, cells)
	if err != nil {
		return nil, false, err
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

func legacyGrid6(old *legacyPage6) (int, int, []pageCell6, error) {
	if len(old.Grid) != 2 || old.Grid[0] < 1 || old.Grid[1] < 1 || old.Grid[0] > 80 || old.Grid[1] > 80 {
		return 0, 0, nil, fmt.Errorf("grid %v: expected [columns, rows] between 1 and 80", old.Grid)
	}
	cols, rows := old.Grid[0], old.Grid[1]
	if len(old.Cells) == 0 {
		return 0, 0, nil, errors.New("cells missing")
	}
	taken := make([]int, cols*rows)
	cells := make([]pageCell6, len(old.Cells))
	for i := range old.Cells {
		c := &old.Cells[i]
		at := []int{0, 0}
		if len(c.At) > 0 {
			at = c.At
		}
		span := []int{1, 1}
		if len(c.Span) > 0 {
			span = c.Span
		}
		if len(at) != 2 || len(span) != 2 || at[0] < 0 || at[1] < 0 || span[0] < 1 || span[1] < 1 ||
			at[0]+span[0] > cols || at[1]+span[1] > rows {
			return 0, 0, nil, fmt.Errorf("cell %d (%s): at %v span %v leaves the %dx%d grid", i+1, c.Widget, at, span, cols, rows)
		}
		for y := at[1]; y < at[1]+span[1]; y++ {
			for x := at[0]; x < at[0]+span[0]; x++ {
				if other := taken[y*cols+x]; other != 0 {
					return 0, 0, nil, fmt.Errorf("cell %d (%s) overlaps cell %d at [%d, %d]", i+1, c.Widget, other, x, y)
				}
				taken[y*cols+x] = i + 1
			}
		}
		cells[i] = pageCell6{x: at[0], y: at[1], w: span[0], h: span[1], cell: *c}
	}
	return cols, rows, cells, nil
}

type gridRect6 struct{ x0, y0, x1, y1 int }

// buildLayout6 finds a slicing tree for the tiling. Before a cut, cells keep
// their grid rectangles; empty grid cells are blank units.
func buildLayout6(cols, rows int, cells []pageCell6) (*page.LayoutNode, error) {
	owner := make([][]int, rows)
	for y := range owner {
		owner[y] = make([]int, cols)
		for x := range owner[y] {
			owner[y][x] = -1
		}
	}
	for i, c := range cells {
		for y := c.y; y < c.y+c.h; y++ {
			for x := c.x; x < c.x+c.w; x++ {
				owner[y][x] = i
			}
		}
	}
	memo := map[gridRect6]*page.LayoutNode{}
	failed := map[gridRect6]bool{}
	var build func(gridRect6) (*page.LayoutNode, bool)
	build = func(r gridRect6) (*page.LayoutNode, bool) {
		if n, ok := memo[r]; ok {
			return n, true
		}
		if failed[r] {
			return nil, false
		}
		first := owner[r.y0][r.x0]
		same := true
		for y := r.y0; y < r.y1 && same; y++ {
			for x := r.x0; x < r.x1; x++ {
				if owner[y][x] != first {
					same = false
					break
				}
			}
		}
		if same {
			var n *page.LayoutNode
			if first < 0 {
				n = &page.LayoutNode{Widget: "paperboy/blank"}
			} else {
				c := cells[first].cell
				n = &page.LayoutNode{Widget: c.Widget, Args: c.Args}
			}
			memo[r] = n
			return n, true
		}
		type cut6 struct {
			row     bool
			pos     int
			balance int
		}
		var cuts []cut6
		w, h := r.x1-r.x0, r.y1-r.y0
		for x := r.x0 + 1; x < r.x1; x++ {
			valid := true
			for y := r.y0; y < r.y1; y++ {
				if owner[y][x-1] >= 0 && owner[y][x-1] == owner[y][x] {
					valid = false
					break
				}
			}
			if valid {
				cuts = append(cuts, cut6{row: true, pos: x, balance: absInt(2*(x-r.x0) - w)})
			}
		}
		for y := r.y0 + 1; y < r.y1; y++ {
			valid := true
			for x := r.x0; x < r.x1; x++ {
				if owner[y-1][x] >= 0 && owner[y-1][x] == owner[y][x] {
					valid = false
					break
				}
			}
			if valid {
				cuts = append(cuts, cut6{row: false, pos: y, balance: absInt(2*(y-r.y0) - h)})
			}
		}
		sort.SliceStable(cuts, func(i, j int) bool { return cuts[i].balance < cuts[j].balance })
		for _, cut := range cuts {
			var a, b gridRect6
			var size, firstSize int
			if cut.row {
				a = gridRect6{r.x0, r.y0, cut.pos, r.y1}
				b = gridRect6{cut.pos, r.y0, r.x1, r.y1}
				size, firstSize = w, cut.pos-r.x0
			} else {
				a = gridRect6{r.x0, r.y0, r.x1, cut.pos}
				b = gridRect6{r.x0, cut.pos, r.x1, r.y1}
				size, firstSize = h, cut.pos-r.y0
			}
			left, okLeft := build(a)
			if !okLeft {
				continue
			}
			right, okRight := build(b)
			if !okRight {
				continue
			}
			ratio := page.Ratio(int(math.Round(100 * float64(firstSize) / float64(size))))
			if ratio < 1 {
				ratio = 1
			}
			if ratio > 99 {
				ratio = 99
			}
			node := &page.LayoutNode{Ratio: &ratio, First: left, Second: right}
			if cut.row {
				node.Split = page.SplitRow
			} else {
				node.Split = page.SplitColumn
			}
			memo[r] = node
			return node, true
		}
		failed[r] = true
		return nil, false
	}
	n, ok := build(gridRect6{0, 0, cols, rows})
	if !ok {
		return nil, &nonSlicingError{}
	}
	return n, nil
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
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
		notes = append(notes, fmt.Sprintf("split tree created on %d image page file(s); empty grid cells became paperboy/blank", pages))
	}
	return notes
}
