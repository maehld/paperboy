package paperboy

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/maehld/paperboy/server/internal/page"
)

// writeFormat5Instance builds a complete format 5 instance for the format 6
// migration: an image display with a grid, a text display, an image page with
// a gap, a variant and a text page.
func writeFormat5Instance(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	l := layoutOf(dir)
	writePageFile(t, l.ManifestPath(), `format: 5
language: en
timezone: UTC
ui: {password: secret}
`)
	writePageFile(t, filepath.Join(l.DisplaysDir, "sticky.yaml"), `# the sticky panel
kind: image
size: [800, 480]
ppi: 125
grid: [6, 8]
`)
	writePageFile(t, filepath.Join(l.DisplaysDir, "lcd.yaml"), `kind: text
size: [20, 4]
charset: ascii
`)
	writePageFile(t, filepath.Join(l.Pages, "uebersicht.yaml"), `# overview
title: Overview
kind: image
grid: [2, 2]
variants: {sticky: sticky, lcd: lcd}
style: { divider: true }
cells:
  - { at: [0, 0], span: [2, 1], widget: paperboy/text, args: { text: top } }
  - { at: [0, 1], span: [1, 1], widget: weather/now }
`)
	writePageFile(t, filepath.Join(l.Pages, "uebersicht.sticky.yaml"), `kind: image
grid: [1, 1]
cells:
  - { widget: paperboy/text, args: { text: sticky } }
`)
	writePageFile(t, filepath.Join(l.Pages, "uebersicht.lcd.yaml"), `kind: text
cells:
  - { at: [0, 0], span: [20, 1], text: lcd }
`)
	writePageFile(t, filepath.Join(l.Pages, "notizen.yaml"), `kind: text
cells:
  - { at: [0, 0], span: [20, 1], text: hello }
`)
	return dir
}

func TestMigrateFormat5ToFormat6(t *testing.T) {
	dir := writeFormat5Instance(t)
	l := layoutOf(dir)
	declared := map[string]string{}
	for _, path := range []string{l.ManifestPath(), filepath.Join(l.Pages, "uebersicht.yaml")} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		declared[path] = string(data)
	}

	dry, err := Migrate(MigrationOptions{Dir: dir, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if dry.FromFormat != 5 || len(dry.Displays) != 1 {
		t.Fatalf("dry run report: %+v", dry)
	}
	if !format5Contains(dry.Pages, "config/pages/uebersicht.yaml") ||
		!format5Contains(dry.Pages, "config/pages/uebersicht-sticky.yaml") {
		t.Fatalf("dry run pages: %+v", dry.Pages)
	}
	if format5Contains(dry.Pages, "config/pages/notizen.yaml") {
		t.Fatalf("unchanged text page in format 6 report: %+v", dry.Pages)
	}
	for path, before := range declared {
		now, err := os.ReadFile(path)
		if err != nil || string(now) != before {
			t.Fatalf("dry run changed %s: %v", path, err)
		}
	}

	report, err := Migrate(MigrationOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if report.Snapshot == "" || !strings.Contains(report.Snapshot, filepath.Join("state", "migrations", "v5-")) {
		t.Fatalf("snapshot: %q", report.Snapshot)
	}
	if !strings.Contains(readFormat5Text(t, filepath.Join(report.Snapshot, "README.txt")), "format 6") {
		t.Fatalf("snapshot README missing")
	}
	if format, err := manifestFormat(l.ManifestPath()); err != nil || format != 6 {
		t.Fatalf("manifest format %d: %v", format, err)
	}
	display := readFormat5Text(t, filepath.Join(l.DisplaysDir, "sticky.yaml"))
	if strings.Contains(display, "grid") || !strings.Contains(display, "# the sticky panel") {
		t.Fatalf("display after format 6:\n%s", display)
	}
	pageText := readFormat5Text(t, filepath.Join(l.Pages, "uebersicht.yaml"))
	if strings.Contains(pageText, "grid:") || strings.Contains(pageText, "cells:") ||
		strings.Contains(pageText, "variants:") || !strings.Contains(pageText, "children:") ||
		!strings.Contains(pageText, "# overview") {
		t.Fatalf("page after format 6:\n%s", pageText)
	}
	data, err := os.ReadFile(filepath.Join(l.Pages, "uebersicht.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := page.Parse(strings.NewReader(string(data)))
	if err != nil {
		t.Fatalf("migrated page: %v\n%s", err, data)
	}
	if tmpl.Layout == nil || tmpl.Layout.LeafCount() != 2 || tmpl.Layout.Split != page.SplitRow {
		t.Fatalf("layout leaves: %+v\n%s", tmpl.Layout, data)
	}
	// The old variants are separate pages now, with the title of their parent.
	for _, name := range []string{"uebersicht-sticky.yaml", "uebersicht-lcd.yaml"} {
		got := readFormat5Text(t, filepath.Join(l.Pages, name))
		if !strings.Contains(got, "title: Overview") {
			t.Fatalf("%s lacks the inherited title:\n%s", name, got)
		}
		if _, err := page.Parse(strings.NewReader(got)); err != nil {
			t.Fatalf("%s does not parse: %v\n%s", name, err, got)
		}
	}
	if _, err := os.Stat(filepath.Join(l.Pages, "uebersicht.sticky.yaml")); !os.IsNotExist(err) {
		t.Fatalf("old variant file still exists: %v", err)
	}
	if got := readFormat5Text(t, filepath.Join(l.Pages, "notizen.yaml")); !strings.Contains(got, "cells:") {
		t.Fatalf("text page changed:\n%s", got)
	}

	second, err := Migrate(MigrationOptions{Dir: dir})
	if err != nil || !second.AlreadyCurrent || second.FromFormat != 6 {
		t.Fatalf("second run: %+v %v", second, err)
	}
}

func TestMigrateFormat6SimplifiesPinwheel(t *testing.T) {
	dir := writeFormat5Instance(t)
	l := layoutOf(dir)
	writePageFile(t, filepath.Join(l.Pages, "uebersicht.yaml"), `kind: image
grid: [6, 6]
cells:
  - { at: [0, 0], span: [4, 2], widget: a/a }
  - { at: [4, 0], span: [2, 4], widget: a/b }
  - { at: [2, 4], span: [4, 2], widget: a/c }
  - { at: [0, 2], span: [2, 4], widget: a/d }
  - { at: [2, 2], span: [2, 2], widget: a/e }
`)
	if _, err := Migrate(MigrationOptions{Dir: dir, DryRun: true}); err != nil {
		t.Fatalf("pinwheel dry run: %v", err)
	}
	if _, err := Migrate(MigrationOptions{Dir: dir}); err != nil {
		t.Fatalf("pinwheel migration: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(l.Pages, "uebersicht.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := page.Parse(strings.NewReader(string(data)))
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, data)
	}
	if tmpl.Layout.Split != page.SplitRow || len(tmpl.Layout.Children) != 5 {
		t.Fatalf("layout = %+v, want one row of five:\n%s", tmpl.Layout, data)
	}
	want := []string{"a/a", "a/b", "a/d", "a/e", "a/c"}
	for i, child := range tmpl.Layout.Children {
		if child.Widget != want[i] {
			t.Fatalf("child %d = %s, want %s", i, child.Widget, want[i])
		}
	}
}

func TestConvertPageFormat6Row(t *testing.T) {
	in := []byte(`kind: image
grid: [3, 2]
cells:
  - { at: [2, 1], span: [1, 1], widget: a/c }
  - { at: [0, 0], span: [1, 1], widget: a/a }
  - { at: [1, 0], span: [1, 1], widget: a/b }
`)
	out, changed, err := convertPageFormat6(in, "")
	if err != nil || !changed {
		t.Fatalf("convert: %v %v", changed, err)
	}
	tmpl, err := page.Parse(strings.NewReader(string(out)))
	if err != nil {
		t.Fatalf("parse:\n%s\n%v", out, err)
	}
	root := tmpl.Layout
	if root.Split != page.SplitRow || len(root.Children) != 3 ||
		root.Children[0].Widget != "a/a" || root.Children[1].Widget != "a/b" || root.Children[2].Widget != "a/c" {
		t.Fatalf("root = %+v, want row a/a, a/b, a/c:\n%s", root, out)
	}
}

func TestMigrateFormat6KeepsManifestPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix file permission bits")
	}
	dir := writeFormat5Instance(t)
	l := layoutOf(dir)
	if err := os.Chmod(l.ManifestPath(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(MigrationOptions{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(l.ManifestPath())
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("manifest mode = %o, want 600", got)
	}
}

func TestVariantPageNameFitsLimit(t *testing.T) {
	used := map[string]bool{}
	name := strings.Repeat("a", 40)
	label := strings.Repeat("b", 40)
	first := variantPageName(used, name, label)
	if len(first) > 40 || !page.ValidName(first) {
		t.Fatalf("long variant name %q (%d)", first, len(first))
	}
	second := variantPageName(used, name, label)
	if second == first || len(second) > 40 || !page.ValidName(second) {
		t.Fatalf("long variant collision %q (%d)", second, len(second))
	}
}

func TestMigrateFormat6RenamesUnchangedVariant(t *testing.T) {
	dir := writeFormat5Instance(t)
	l := layoutOf(dir)
	writePageFile(t, filepath.Join(l.Pages, "ohne.yaml"), `kind: text
variants: {lcd: lcd}
cells:
  - { at: [0, 0], span: [20, 1], text: top }
`)
	writePageFile(t, filepath.Join(l.Pages, "ohne.lcd.yaml"), `kind: text
cells:
  - { at: [0, 0], span: [20, 1], text: lcd }
`)
	if _, err := Migrate(MigrationOptions{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	got := readFormat5Text(t, filepath.Join(l.Pages, "ohne-lcd.yaml"))
	if !strings.Contains(got, "text: lcd") {
		t.Fatalf("renamed text variant lost its content:\n%s", got)
	}
	if _, err := page.Parse(strings.NewReader(got)); err != nil {
		t.Fatalf("renamed text variant does not parse: %v\n%s", err, got)
	}
	if _, err := os.Stat(filepath.Join(l.Pages, "ohne.lcd.yaml")); !os.IsNotExist(err) {
		t.Fatalf("old text variant still exists: %v", err)
	}
}
