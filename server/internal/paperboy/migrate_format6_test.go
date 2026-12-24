package paperboy

import (
	"errors"
	"os"
	"path/filepath"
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
	if dry.FromFormat != 5 || len(dry.Pages) != 2 || len(dry.Displays) != 1 {
		t.Fatalf("dry run report: %+v", dry)
	}
	if !format5Contains(dry.Pages, "config/pages/uebersicht.yaml") ||
		!format5Contains(dry.Pages, "config/pages/uebersicht.sticky.yaml") {
		t.Fatalf("dry run pages: %+v", dry.Pages)
	}
	if format5Contains(dry.Pages, "config/pages/notizen.yaml") {
		t.Fatalf("text page in format 6 report: %+v", dry.Pages)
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
	if strings.Contains(pageText, "grid:") || strings.Contains(pageText, "cells:") || !strings.Contains(pageText, "paperboy/blank") ||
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
	if tmpl.Layout == nil || tmpl.Layout.LeafCount() != 3 {
		t.Fatalf("split tree leaves: %+v", tmpl.Layout)
	}
	if got := readFormat5Text(t, filepath.Join(l.Pages, "notizen.yaml")); !strings.Contains(got, "cells:") {
		t.Fatalf("text page changed:\n%s", got)
	}

	second, err := Migrate(MigrationOptions{Dir: dir})
	if err != nil || !second.AlreadyCurrent || second.FromFormat != 6 {
		t.Fatalf("second run: %+v %v", second, err)
	}
}

func TestMigrateFormat6BlocksPinwheel(t *testing.T) {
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
	before, err := os.ReadFile(l.ManifestPath())
	if err != nil {
		t.Fatal(err)
	}
	_, err = Migrate(MigrationOptions{Dir: dir, DryRun: true})
	var blocked *migrationBlockedError
	if !errors.As(err, &blocked) || len(blocked.Pages) != 1 || !strings.HasSuffix(blocked.Pages[0], "config/pages/uebersicht.yaml") {
		t.Fatalf("blocked error: %v", err)
	}
	if _, err := Migrate(MigrationOptions{Dir: dir}); err == nil {
		t.Fatal("migration accepted a pinwheel")
	}
	after, err := os.ReadFile(l.ManifestPath())
	if err != nil || string(after) != string(before) {
		t.Fatalf("blocked migration changed the manifest: %v", err)
	}
}

func TestConvertPageFormat6RatiosAndBlank(t *testing.T) {
	in := []byte(`kind: image
grid: [3, 3]
cells:
  - { at: [0, 0], span: [2, 2], widget: a/b }
`)
	out, changed, err := convertPageFormat6(in)
	if err != nil || !changed {
		t.Fatalf("convert: %v %v", changed, err)
	}
	tmpl, err := page.Parse(strings.NewReader(string(out)))
	if err != nil {
		t.Fatalf("parse:\n%s\n%v", out, err)
	}
	root := tmpl.Layout
	if root.LeafCount() != 3 || root.Split != page.SplitRow || root.Ratio == nil || *root.Ratio != 67 {
		t.Fatalf("root = %+v, want row 0.67 with three leaves:\n%s", root, out)
	}
	if root.First == nil || root.First.Split != page.SplitColumn || root.First.Ratio == nil ||
		*root.First.Ratio != 67 || root.First.First.Widget != "a/b" || root.First.Second.Widget != "paperboy/blank" ||
		root.Second.Widget != "paperboy/blank" {
		t.Fatalf("children = %+v, want a 2/3 column split and a blank right column:\n%s", root.First, out)
	}

	thirds := []byte(`kind: image
grid: [3, 1]
cells:
  - { at: [1, 0], span: [2, 1], widget: a/b }
`)
	out, changed, err = convertPageFormat6(thirds)
	if err != nil || !changed {
		t.Fatalf("thirds convert: %v %v", changed, err)
	}
	tmpl, err = page.Parse(strings.NewReader(string(out)))
	if err != nil {
		t.Fatalf("thirds parse: %v\n%s", err, out)
	}
	if tmpl.Layout.Split != page.SplitRow || tmpl.Layout.Ratio == nil || *tmpl.Layout.Ratio != 33 ||
		tmpl.Layout.First.Widget != "paperboy/blank" || tmpl.Layout.Second.Widget != "a/b" {
		t.Fatalf("thirds tree = %+v, want row 0.33:\n%s", tmpl.Layout, out)
	}
}

func TestMigrateFormat6KeepsManifestPermissions(t *testing.T) {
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
