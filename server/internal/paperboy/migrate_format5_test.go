package paperboy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/maehld/paperboy/server/internal/page"
)

// writeV4Instance builds a format 4 instance with the three example panels and
// a text display, so the migration has image and text files to separate.
func writeV4Instance(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	l := layoutOf(dir)
	writePageFile(t, l.ManifestPath(), `# the instance manifest
format: 4 # layout of ADR 0183
language: en
`)
	// A format 4 display file has no text_scale: the format 4 loader rejects it.
	writePageFile(t, filepath.Join(l.DisplaysDir, "sticky.yaml"), `# the sticky panel
kind: image
size: [800, 480]
ppi: 236 # hardware density
grid: [6, 8]
`)
	writePageFile(t, filepath.Join(l.DisplaysDir, "e1001.yaml"), `# the e1001 panel
kind: image
size: [800, 480]
ppi: 125
`)
	writePageFile(t, filepath.Join(l.DisplaysDir, "e1003.yaml"), `# the e1003 panel
kind: image
size: [1872, 1404]
ppi: 227
`)
	writePageFile(t, filepath.Join(l.DisplaysDir, "lcd2004.yaml"), `# a text display stays untouched
kind: text
size: [20, 4]
charset: hd44780
`)
	writePageFile(t, filepath.Join(l.Pages, "uebersicht.yaml"), `# the overview
title: Overview
kind: image
grid: [2, 2]
style: { padding: 4.5, divider: 0.6 } # the page look
cells:
  - { at: [0, 0], span: [1, 1], widget: weather/now, style: { text_size: 12, padding: 1, rule: 0.5 } }
  - { at: [1, 0], span: [1, 1], widget: weather/now }
`)
	writePageFile(t, filepath.Join(l.Pages, "uebersicht.sticky.yaml"), `# the sticky variant
kind: image
grid: [1, 1]
style: { padding: 3, rule: 0.5 }
cells:
  - { at: [0, 0], span: [1, 1], widget: weather/now }
`)
	return dir
}

type format5Display struct {
	PPI       float64 `yaml:"ppi"`
	TextScale float64 `yaml:"text_scale"`
}

func readFormat5Display(t *testing.T, path string) format5Display {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f format5Display
	if err := yaml.Unmarshal(data, &f); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return f
}

func readFormat5Text(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func format5Snapshots(t *testing.T, dir string) []string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, stateDirName, migrationsName, "v4-*"))
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// TestMigrateV3ConvertsToFormat5 keeps the v3 tree conversion and adds the
// format 5 display and page conversion before validation (ADR 0208).
func TestMigrateV3ConvertsToFormat5(t *testing.T) {
	dir := writeV3Instance(t)
	report, err := Migrate(MigrationOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if report.FromFormat != 3 || report.AlreadyCurrent {
		t.Fatalf("report: %+v", report)
	}
	l := layoutOf(dir)
	if format, err := manifestFormat(l.ManifestPath()); err != nil || format != 6 {
		t.Fatalf("manifest format %d: %v", format, err)
	}
	display := readFormat5Display(t, filepath.Join(l.DisplaysDir, "e1001.yaml"))
	if display.PPI != 125 || display.TextScale != 1.74 {
		t.Fatalf("display after the v3 migration: %+v", display)
	}
	page := readFormat5Text(t, filepath.Join(l.Pages, "eins.yaml"))
	if strings.Contains(page, "padding") || strings.Contains(page, "rule:") || strings.Contains(page, "text_size") || !strings.Contains(page, "divider: true") {
		t.Fatalf("the v3 page was not converted to the format 5 style:\n%s", page)
	}
	for _, want := range []string{"config/displays/e1001.yaml", "config/pages/eins.yaml"} {
		var list []string
		if strings.HasPrefix(want, "config/displays/") {
			list = report.Displays
		} else {
			list = report.Pages
		}
		if !format5Contains(list, want) {
			t.Fatalf("report lacks %s: %+v", want, report)
		}
	}
	if len(report.Notes) == 0 || !strings.Contains(strings.Join(report.Notes, " "), "text scale converted") {
		t.Fatalf("notes: %+v", report.Notes)
	}
}

// TestMigrateV4ToFormat5 keeps the text pixels, removes the point fields and
// snapshots the old config. A second run is a no-op.
func TestMigrateV4ToFormat5(t *testing.T) {
	dir := writeV4Instance(t)
	l := layoutOf(dir)
	textDisplay := filepath.Join(l.DisplaysDir, "lcd2004.yaml")
	textBefore := readFormat5Text(t, textDisplay)
	report, err := Migrate(MigrationOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if report.AlreadyCurrent || report.FromFormat != 4 {
		t.Fatalf("report: %+v", report)
	}
	for name, want := range map[string]struct{ ppi, scale float64 }{
		"sticky": {236, 3.28},
		"e1001":  {125, 1.74},
		"e1003":  {227, 3.15},
	} {
		display := readFormat5Display(t, filepath.Join(l.DisplaysDir, name+".yaml"))
		if display.PPI != want.ppi || display.TextScale != want.scale {
			t.Errorf("%s: ppi %g text_scale %g, want %g and %g",
				name, display.PPI, display.TextScale, want.ppi, want.scale)
		}
	}
	if len(report.Displays) != 3 {
		t.Fatalf("display files in the report: %+v", report.Displays)
	}
	sticky := readFormat5Text(t, filepath.Join(l.DisplaysDir, "sticky.yaml"))
	for _, want := range []string{"# the sticky panel", "# hardware density"} {
		if !strings.Contains(sticky, want) {
			t.Fatalf("sticky display lacks %q:\n%s", want, sticky)
		}
	}
	if strings.Contains(sticky, "grid:") {
		t.Fatalf("format 6 kept the display grid:\n%s", sticky)
	}
	if got := readFormat5Text(t, textDisplay); got != textBefore {
		t.Fatalf("the text display changed:\n%s", got)
	}
	page := readFormat5Text(t, filepath.Join(l.Pages, "uebersicht.yaml"))
	for _, gone := range []string{"padding", "text_size", "rule"} {
		if strings.Contains(page, gone) {
			t.Fatalf("the page keeps %q:\n%s", gone, page)
		}
	}
	if !strings.Contains(page, "divider: true") || !strings.Contains(page, "# the overview") {
		t.Fatalf("the page lost its divider or its comment:\n%s", page)
	}
	variant := readFormat5Text(t, filepath.Join(l.Pages, "uebersicht.sticky.yaml"))
	if strings.Contains(variant, "style") {
		t.Fatalf("the variant keeps its empty style block:\n%s", variant)
	}
	if format, err := manifestFormat(l.ManifestPath()); err != nil || format != 6 {
		t.Fatalf("manifest format %d: %v", format, err)
	}
	if !strings.Contains(readFormat5Text(t, l.ManifestPath()), "# the instance manifest") {
		t.Fatal("the manifest lost its comment")
	}
	snapshots := format5Snapshots(t, dir)
	if len(snapshots) != 1 {
		t.Fatalf("snapshots: %v", snapshots)
	}
	if format, err := manifestFormat(filepath.Join(snapshots[0], configFileName)); err != nil || format != 4 {
		t.Fatalf("snapshot manifest format %d: %v", format, err)
	}
	if note := readFormat5Text(t, filepath.Join(snapshots[0], "README.txt")); !strings.Contains(note, "Rollback") {
		t.Fatalf("snapshot README:\n%s", note)
	}
	if _, err := os.Stat(filepath.Join(l.StateDir, migratingMarker)); !os.IsNotExist(err) {
		t.Fatalf("marker after the migration: %v", err)
	}
	second, err := Migrate(MigrationOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !second.AlreadyCurrent || second.FromFormat != 6 {
		t.Fatalf("second run: %+v", second)
	}
	if got := len(format5Snapshots(t, dir)); got != 1 {
		t.Fatalf("the second run wrote a snapshot: %d", got)
	}
	if got := readFormat5Text(t, filepath.Join(l.Pages, "uebersicht.yaml")); got != page {
		t.Fatalf("the second run changed the page:\n%s", got)
	}
}

// TestMigrateClampsTextScale keeps every valid ppi migratable: ppi accepts 20
// to 1000, text_scale only 0.5 to 10 (ADR 0208). The dry run names the clamp.
func TestMigrateClampsTextScale(t *testing.T) {
	t.Run("v4", func(t *testing.T) {
		dir := writeV4Instance(t)
		l := layoutOf(dir)
		writePageFile(t, filepath.Join(l.DisplaysDir, "minimum.yaml"), "kind: image\nsize: [800, 480]\nppi: 20\n")
		writePageFile(t, filepath.Join(l.DisplaysDir, "maximum.yaml"), "kind: image\nsize: [800, 480]\nppi: 800\n")
		dry, err := Migrate(MigrationOptions{Dir: dir, DryRun: true})
		if err != nil {
			t.Fatalf("the dry run rejects a valid ppi: %v", err)
		}
		notes := strings.Join(dry.Notes, "\n")
		for _, want := range []string{
			"display type minimum: text scale clamped from 0.28 to 0.5",
			"display type maximum: text scale clamped from 11.11 to 10",
		} {
			if !strings.Contains(notes, want) {
				t.Fatalf("the dry-run notes lack %q: %+v", want, dry.Notes)
			}
		}
		report, err := Migrate(MigrationOptions{Dir: dir})
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]struct{ ppi, scale float64 }{
			"minimum": {20, 0.5},
			"maximum": {800, 10},
			"sticky":  {236, 3.28},
		} {
			display := readFormat5Display(t, filepath.Join(l.DisplaysDir, name+".yaml"))
			if display.PPI != want.ppi || display.TextScale != want.scale {
				t.Errorf("%s: ppi %g text_scale %g, want %g and %g",
					name, display.PPI, display.TextScale, want.ppi, want.scale)
			}
		}
		if notes := strings.Join(report.Notes, "\n"); !strings.Contains(notes, "clamped from 11.11 to 10") {
			t.Fatalf("the report does not name the clamp: %+v", report.Notes)
		}
	})

	t.Run("v3", func(t *testing.T) {
		dir := writeV3Instance(t)
		writePageFile(t, filepath.Join(dir, displaysDirName, "minimum.yaml"), "kind: image\nsize: [800, 480]\nppi: 20\n")
		writePageFile(t, filepath.Join(dir, displaysDirName, "maximum.yaml"), "kind: image\nsize: [800, 480]\nppi: 800\n")
		dry, err := Migrate(MigrationOptions{Dir: dir, DryRun: true})
		if err != nil {
			t.Fatalf("the dry run rejects a valid ppi: %v", err)
		}
		if notes := strings.Join(dry.Notes, "\n"); !strings.Contains(notes, "clamped from 0.28 to 0.5") ||
			!strings.Contains(notes, "clamped from 11.11 to 10") {
			t.Fatalf("the dry-run notes lack the clamps: %+v", dry.Notes)
		}
		if _, err := Migrate(MigrationOptions{Dir: dir}); err != nil {
			t.Fatal(err)
		}
		l := layoutOf(dir)
		for name, want := range map[string]struct{ ppi, scale float64 }{
			"minimum": {20, 0.5},
			"maximum": {800, 10},
			"e1001":   {125, 1.74},
		} {
			display := readFormat5Display(t, filepath.Join(l.DisplaysDir, name+".yaml"))
			if display.PPI != want.ppi || display.TextScale != want.scale {
				t.Errorf("%s: ppi %g text_scale %g, want %g and %g",
					name, display.PPI, display.TextScale, want.ppi, want.scale)
			}
		}
	})
}

// TestMigrateV4PagesParseAfterMigration parses the migrated pages with the
// page parser and checks the status bar height and a removed divider.
func TestMigrateV4PagesParseAfterMigration(t *testing.T) {
	dir := writeV4Instance(t)
	l := layoutOf(dir)
	writePageFile(t, filepath.Join(l.Pages, "ohne.yaml"), `kind: image
grid: [1, 1]
style: { divider: 0 }
cells:
  - { at: [0, 0], span: [1, 1], widget: weather/now }
`)
	if _, err := Migrate(MigrationOptions{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("the migrated instance does not load: %v", err)
	}
	p := cfg.Profiles["sticky"]
	if p.StatusBar == nil || p.StatusBar.Height != page.DefaultStatusBarBasePx {
		t.Fatalf("status bar after the migration: %+v", p.StatusBar)
	}
	display := page.Display{Width: p.Width, Height: p.Height, Levels: p.Levels, TextScale: p.TextScale, StatusBar: p.StatusBar}
	if display.TextScale != 3.28 {
		t.Fatalf("text scale after the migration: %g", display.TextScale)
	}
	for name, want := range map[string]bool{"uebersicht": true, "ohne": false} {
		data, err := os.ReadFile(filepath.Join(l.Pages, name+".yaml"))
		if err != nil {
			t.Fatal(err)
		}
		tmpl, err := page.Parse(strings.NewReader(string(data)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if tmpl.Style.Divider.On != want {
			t.Errorf("%s: divider %v, want %v", name, tmpl.Style.Divider.On, want)
		}
		if got := tmpl.StatusBarHeight(display); got != 79 {
			t.Errorf("%s: status bar %d px, want 79", name, got)
		}
	}
}

// TestMigrateRejectsNonFiniteDisplayValues fails the conversion on a factor or
// a density that no plugin request can carry.
func TestMigrateRejectsNonFiniteDisplayValues(t *testing.T) {
	for _, tc := range []struct {
		name    string
		display string
	}{
		{"ppi NaN", "kind: image\nsize: [800, 480]\nppi: .nan\n"},
		{"ppi infinity", "kind: image\nsize: [800, 480]\nppi: .inf\n"},
		{"text_scale NaN", "kind: image\nsize: [800, 480]\nppi: 125\ntext_scale: .nan\n"},
		{"text_scale infinity", "kind: image\nsize: [800, 480]\nppi: 125\ntext_scale: .inf\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeV4Instance(t)
			writePageFile(t, filepath.Join(layoutOf(dir).DisplaysDir, "broken.yaml"), tc.display)
			_, err := Migrate(MigrationOptions{Dir: dir, DryRun: true})
			if err == nil || !strings.Contains(err.Error(), "finite") {
				t.Fatalf("dry run: %v", err)
			}
		})
	}
}

// TestMigrateV4DryRunValidatesTheConvertedConfig reports an invalid staged
// configuration, so the dry run cannot promise a migration that the real run
// rejects.
func TestMigrateV4DryRunValidatesTheConvertedConfig(t *testing.T) {
	dir := writeV4Instance(t)
	l := layoutOf(dir)
	writePageFile(t, filepath.Join(l.DevicesDir, "eins.yaml"), "display_type: sticky\nmac: \"AA:BB:CC:DD:EE:01\"\n")
	writePageFile(t, filepath.Join(l.DevicesDir, "zwei.yaml"), "display_type: sticky\nmac: \"AA:BB:CC:DD:EE:01\"\n")
	_, err := Migrate(MigrationOptions{Dir: dir, DryRun: true})
	if err == nil || !strings.Contains(err.Error(), "duplicate device") {
		t.Fatalf("dry run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(l.StateDir, migrationsName)); !os.IsNotExist(err) {
		t.Fatalf("the dry run wrote a snapshot: %v", err)
	}
}

// TestMigrateV3DryRunValidatesTheConvertedConfig does the same for the flat v3
// tree.
func TestMigrateV3DryRunValidatesTheConvertedConfig(t *testing.T) {
	dir := writeV3Instance(t)
	writePageFile(t, filepath.Join(dir, devicesDirName, "doppelt.yaml"),
		"display_type: e1001\nmac: \"AA:BB:CC:DD:EE:01\"\n")
	_, err := Migrate(MigrationOptions{Dir: dir, DryRun: true})
	if err == nil || !strings.Contains(err.Error(), "duplicate device") {
		t.Fatalf("dry run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, configDirName)); !os.IsNotExist(err) {
		t.Fatal("the dry run created config/")
	}
}

// TestMigrateV4CleansPageStyles removes the point fields from page and cell
// styles, keeps a numeric divider as true and leaves a plain text page alone.
func TestMigrateV4CleansPageStyles(t *testing.T) {
	dir := writeV4Instance(t)
	l := layoutOf(dir)
	if err := os.RemoveAll(l.Pages); err != nil {
		t.Fatal(err)
	}
	writePageFile(t, filepath.Join(l.Pages, "alle.yaml"), `kind: image
grid: [1, 1]
style:
  text_size: 12
  padding: 2
  rule: 0.5
cells:
  - { at: [0, 0], span: [1, 1], widget: weather/now, style: { text_size: 14, padding: 0 } }
`)
	writePageFile(t, filepath.Join(l.Pages, "numerisch.yaml"), `kind: image
grid: [1, 1]
style: { divider: 0.6 }
cells:
  - { at: [0, 0], span: [1, 1], widget: weather/now }
`)
	writePageFile(t, filepath.Join(l.Pages, "gemischt.yaml"), `kind: image
grid: [1, 1]
style: { padding: 4.5, divider: 0.6 }
cells:
  - { at: [0, 0], span: [1, 1], widget: weather/now }
`)
	writePageFile(t, filepath.Join(l.Pages, "null.yaml"), `kind: image
grid: [1, 1]
style: { divider: null }
cells:
  - { at: [0, 0], span: [1, 1], widget: weather/now }
`)
	writePageFile(t, filepath.Join(l.Pages, "nullwert.yaml"), `kind: image
grid: [1, 1]
style: { padding: 2, divider: null }
cells:
  - { at: [0, 0], span: [1, 1], widget: weather/now }
`)
	writePageFile(t, filepath.Join(l.Pages, "nullbreite.yaml"), `kind: image
grid: [1, 1]
style: { divider: 0 }
cells:
  - { at: [0, 0], span: [1, 1], widget: weather/now }
`)
	writePageFile(t, filepath.Join(l.Pages, "bool.yaml"), `kind: image
grid: [1, 1]
style: { divider: true }
cells:
  - { at: [0, 0], span: [1, 1], widget: weather/now }
`)
	writePageFile(t, filepath.Join(l.Pages, "boolfalsch.yaml"), `kind: image
grid: [1, 1]
style: { divider: false }
cells:
  - { at: [0, 0], span: [1, 1], widget: weather/now }
`)
	writePageFile(t, filepath.Join(l.Pages, "zelle.yaml"), `kind: image
grid: [1, 1]
cells:
  - { at: [0, 0], span: [1, 1], widget: weather/now, style: { divider: true } }
`)
	const textPage = `# a text page without style
kind: text
overflow: wrap
cells:
  - { at: [0, 0], span: [20, 1], text: hello }
`
	writePageFile(t, filepath.Join(l.Pages, "text.yaml"), textPage)
	report, err := Migrate(MigrationOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	cleaned := readFormat5Text(t, filepath.Join(l.Pages, "alle.yaml"))
	if strings.Contains(cleaned, "style") || strings.Contains(cleaned, "text_size") ||
		strings.Contains(cleaned, "padding") || strings.Contains(cleaned, "rule") {
		t.Fatalf("the page and cell styles survived:\n%s", cleaned)
	}
	numeric := readFormat5Text(t, filepath.Join(l.Pages, "numerisch.yaml"))
	if !strings.Contains(numeric, "divider: true") || strings.Contains(numeric, "0.6") {
		t.Fatalf("the numeric divider:\n%s", numeric)
	}
	mixed := readFormat5Text(t, filepath.Join(l.Pages, "gemischt.yaml"))
	if strings.Contains(mixed, "padding") || !strings.Contains(mixed, "divider: true") {
		t.Fatalf("the mixed style:\n%s", mixed)
	}
	for _, name := range []string{"null", "nullwert", "nullbreite"} {
		page := readFormat5Text(t, filepath.Join(l.Pages, name+".yaml"))
		if strings.Contains(page, "style") || strings.Contains(page, "divider") {
			t.Fatalf("%s keeps a divider without a positive width:\n%s", name, page)
		}
	}
	for name, want := range map[string]string{"bool": "divider: true", "boolfalsch": "divider: false"} {
		page := readFormat5Text(t, filepath.Join(l.Pages, name+".yaml"))
		if !strings.Contains(page, want) {
			t.Fatalf("%s lost its boolean divider:\n%s", name, page)
		}
	}
	cell := readFormat5Text(t, filepath.Join(l.Pages, "zelle.yaml"))
	if strings.Contains(cell, "style") || strings.Contains(cell, "divider") {
		t.Fatalf("the cell style block survived:\n%s", cell)
	}
	if got := readFormat5Text(t, filepath.Join(l.Pages, "text.yaml")); got != textPage {
		t.Fatalf("the text page changed:\n%s", got)
	}
	for _, name := range []string{"alle", "numerisch", "gemischt", "null", "nullwert", "nullbreite", "zelle"} {
		if !format5Contains(report.Pages, "config/pages/"+name+".yaml") {
			t.Fatalf("report lacks %s: %+v", name, report.Pages)
		}
	}
	if !strings.Contains(strings.Join(report.Notes, " "), "cell style") {
		t.Fatalf("the report note does not name the cell style blocks: %+v", report.Notes)
	}
	if format5Contains(report.Pages, "config/pages/text.yaml") {
		t.Fatalf("the unchanged text page is in the report: %+v", report.Pages)
	}
}

func TestMigrateV4DryRunWritesNothing(t *testing.T) {
	dir := writeV4Instance(t)
	l := layoutOf(dir)
	manifestBefore := readFormat5Text(t, l.ManifestPath())
	displayBefore := readFormat5Text(t, filepath.Join(l.DisplaysDir, "sticky.yaml"))
	pageBefore := readFormat5Text(t, filepath.Join(l.Pages, "uebersicht.yaml"))
	report, err := Migrate(MigrationOptions{Dir: dir, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if report.FromFormat != 4 || report.Snapshot != "" || len(report.Displays) != 3 || len(report.Pages) != 2 {
		t.Fatalf("dry run report: %+v", report)
	}
	if got := readFormat5Text(t, l.ManifestPath()); got != manifestBefore {
		t.Fatalf("dry run wrote the manifest:\n%s", got)
	}
	if got := readFormat5Text(t, filepath.Join(l.DisplaysDir, "sticky.yaml")); got != displayBefore {
		t.Fatalf("dry run wrote the display:\n%s", got)
	}
	if got := readFormat5Text(t, filepath.Join(l.Pages, "uebersicht.yaml")); got != pageBefore {
		t.Fatalf("dry run wrote the page:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(l.StateDir, migrationsName)); !os.IsNotExist(err) {
		t.Fatalf("dry run created the snapshot directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(l.StateDir, migratingMarker)); !os.IsNotExist(err) {
		t.Fatalf("dry run wrote the marker: %v", err)
	}
	if stages, _ := filepath.Glob(filepath.Join(dir, ".migrate-*")); len(stages) != 0 {
		t.Fatalf("dry run left a stage: %v", stages)
	}
}

func TestMigrateV4ValidationFailureKeepsSnapshot(t *testing.T) {
	dir := writeV4Instance(t)
	l := layoutOf(dir)
	writePageFile(t, filepath.Join(l.DevicesDir, "eins.yaml"), "display_type: sticky\nmac: \"AA:BB:CC:DD:EE:01\"\n")
	writePageFile(t, filepath.Join(l.DevicesDir, "zwei.yaml"), "display_type: sticky\nmac: \"AA:BB:CC:DD:EE:01\"\n")
	manifestBefore := readFormat5Text(t, l.ManifestPath())
	displayBefore := readFormat5Text(t, filepath.Join(l.DisplaysDir, "sticky.yaml"))
	pageBefore := readFormat5Text(t, filepath.Join(l.Pages, "uebersicht.yaml"))
	if _, err := Migrate(MigrationOptions{Dir: dir}); err == nil {
		t.Fatal("a duplicate MAC must fail the migration")
	}
	if got := readFormat5Text(t, l.ManifestPath()); got != manifestBefore {
		t.Fatalf("the manifest changed:\n%s", got)
	}
	if got := readFormat5Text(t, filepath.Join(l.DisplaysDir, "sticky.yaml")); got != displayBefore {
		t.Fatalf("the display changed:\n%s", got)
	}
	if got := readFormat5Text(t, filepath.Join(l.Pages, "uebersicht.yaml")); got != pageBefore {
		t.Fatalf("the page changed:\n%s", got)
	}
	snapshots := format5Snapshots(t, dir)
	if len(snapshots) != 1 {
		t.Fatalf("snapshot after a validation failure: %v", snapshots)
	}
	if format, err := manifestFormat(filepath.Join(snapshots[0], configFileName)); err != nil || format != 4 {
		t.Fatalf("snapshot manifest format %d: %v", format, err)
	}
	if _, err := os.Stat(filepath.Join(l.StateDir, migratingMarker)); !os.IsNotExist(err) {
		t.Fatalf("the failed migration left the marker: %v", err)
	}
	if stages, _ := filepath.Glob(filepath.Join(dir, ".migrate-*")); len(stages) != 0 {
		t.Fatalf("the failed migration left a stage: %v", stages)
	}
}

func format5Contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
