package page

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestEncodeExamplesRoundTrip reads every example page, writes it back and
// verifies that the result parses to the same template (ADR 0066).
func TestEncodeExamplesRoundTrip(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "examples", "pages", "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("example pages: %v (%d files)", err, len(files))
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			want, err := Parse(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			data, err := Encode(want)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			got, err := Parse(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("reparse: %v\n%s", err, data)
			}
			if !reflect.DeepEqual(want, got) {
				t.Fatalf("round trip changed the template\nwant %+v\ngot  %+v\nyaml:\n%s", want, got, data)
			}
		})
	}
}

// TestEncodeKeepsLayout verifies the readable layout: fixed keys, an indented
// split tree and normalized ratios, with defaults left out.
func TestEncodeKeepsLayout(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(previewYAML))
	if err != nil {
		t.Fatal(err)
	}
	data, err := Encode(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	for _, want := range []string{
		"title: Preview\n",
		"kind: image\n",
		"layout:\n",
		"  split: row\n",
		"  children:\n",
		"    - weight: 0.4\n",
		"      widget: paperboy/text\n",
		"      args: {text: x}\n",
		"    - weight: 0.6\n",
		"      widget: calendar/week\n",
		"      args: {days: 3, start: today}",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"grid:", "cells:", "notices: show", "actions:"} {
		if strings.Contains(out, unwanted) {
			t.Fatalf("unexpected %q in:\n%s", unwanted, out)
		}
	}
}

// TestEncodeStatusBarKeepsTheLine checks the readable order and the defaults of
// a display type's status bar (ADR 0168).
func TestEncodeStatusBarKeepsTheLine(t *testing.T) {
	h := testStatusBar()
	if err := h.Validate(); err != nil {
		t.Fatal(err)
	}
	data, err := yaml.Marshal(StatusBarNode(*h))
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	for _, want := range []string{
		"height: 24\n",
		"temperature: true\n",
		"humidity: false\n",
		"clock: time\n",
		"battery: true\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "parts:") || strings.Contains(out, "page_indicator:") {
		t.Fatalf("the encoded status bar carries an old or default key:\n%s", out)
	}
}

// TestEncodePageStatusBarSwitch writes status_bar: false only when the page hides
// the display type's line.
func TestEncodePageStatusBarSwitch(t *testing.T) {
	show := ShowStatusBar(false)
	tmpl := &Template{Kind: KindImage, StatusBar: &show,
		Layout: &LayoutNode{Widget: "a/b"}}
	data, err := Encode(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "status_bar: false\n") {
		t.Fatalf("hidden status bar missing:\n%s", data)
	}
	tmpl.StatusBar = nil
	data, err = Encode(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "status_bar:") {
		t.Fatalf("shown status bar written:\n%s", data)
	}
}

func TestWeightRoundTrip(t *testing.T) {
	for _, raw := range []string{"0.01", "0.4", "0.50", "1", "2.5", "1.25"} {
		var w Weight
		if err := json.Unmarshal([]byte(raw), &w); err != nil {
			t.Fatalf("json %s: %v", raw, err)
		}
		out, err := json.Marshal(w)
		if err != nil {
			t.Fatal(err)
		}
		var back Weight
		if err := json.Unmarshal(out, &back); err != nil || back != w {
			t.Fatalf("weight round trip %s -> %s: %v", raw, out, err)
		}
	}
	for _, bad := range []string{"0", "-0.2", "1.234", `"0.4"`, ""} {
		var w Weight
		if err := json.Unmarshal([]byte(bad), &w); err == nil {
			t.Errorf("weight accepted %s", bad)
		}
	}
	if got := Weight(50).String(); got != "0.5" {
		t.Fatalf("weight string = %q", got)
	}
	if got := Weight(5).String(); got != "0.05" {
		t.Fatalf("weight string = %q", got)
	}
	if got := Weight(200).String(); got != "2" {
		t.Fatalf("weight string = %q", got)
	}
}

// TestDividerBooleanRoundTrip keeps `divider: true` in YAML and in the editor
// JSON; a number stays the old width in points (ADR 0202).
func TestDividerBooleanRoundTrip(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: image
style: { divider: true }
layout: { widget: a/b }
`))
	if err != nil {
		t.Fatal(err)
	}
	data, err := Encode(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "divider: true\n") {
		t.Fatalf("boolean divider missing:\n%s", data)
	}
	got, err := Parse(bytes.NewReader(data))
	if err != nil || !reflect.DeepEqual(tmpl, got) {
		t.Fatalf("boolean divider round trip: %v\n%s", err, data)
	}

	var style Style
	if err := json.Unmarshal([]byte(`{"divider": true}`), &style); err != nil || !style.Divider.On {
		t.Fatalf("JSON boolean divider: %+v %v", style.Divider, err)
	}
	if out, err := json.Marshal(style); err != nil || string(out) != `{"divider":true}` {
		t.Fatalf("JSON boolean divider writes %s %v", out, err)
	}
	if err := json.Unmarshal([]byte(`{"divider": 0.6}`), &style); err == nil || !strings.Contains(err.Error(), "format 5") {
		t.Fatalf("JSON numeric divider: %+v %v", style.Divider, err)
	}
	if out, err := json.Marshal(Style{}); err != nil || string(out) != `{}` {
		t.Fatalf("empty style writes %s %v", out, err)
	}
}

const previewYAML = `
title: Preview
kind: image
layout:
  split: row
  children:
    - weight: 0.4
      widget: paperboy/text
      args: {text: x}
    - weight: 0.6
      widget: calendar/week
      args: { days: 3, start: today }
`

// TestEncodeRejectsInvalidTemplate verifies that nothing is written for a
// template Parse would reject as well.
func TestEncodeRejectsInvalidTemplate(t *testing.T) {
	w0 := Weight(0)
	for name, tmpl := range map[string]*Template{
		"one child":  {Kind: KindImage, Layout: &LayoutNode{Split: SplitRow, Children: []*LayoutNode{{Widget: "a/b"}}}},
		"bad weight": {Kind: KindImage, Layout: &LayoutNode{Split: SplitRow, Children: []*LayoutNode{{Widget: "a/b", Weight: &w0}, {Widget: "a/c"}}}},
		"bad widget": {Kind: KindImage, Layout: &LayoutNode{Widget: "nope"}},
		"old grid":   {Kind: KindImage, LegacyGrid: &removedKey{}, Layout: &LayoutNode{Widget: "a/b"}},
		"variants":   {Kind: KindImage, LegacyVariants: &removedKey{}, Layout: &LayoutNode{Widget: "a/b"}},
	} {
		if _, err := Encode(tmpl); err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}
}

// TestEncodeArgsKeepTheirTypes verifies that numbers, booleans and lists read
// back as the types an operator wrote.
func TestEncodeArgsKeepTheirTypes(t *testing.T) {
	tmpl := &Template{Kind: KindImage, Layout: &LayoutNode{
		Widget: "calendar/agenda",
		Args:   map[string]any{"days": 3.0, "empty": true, "lines": []any{"a", 2.0}, "city": "Münster: Mitte"},
	}}
	data, err := Encode(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("reparse: %v\n%s", err, data)
	}
	args := got.Layout.Args
	if args["city"] != "Münster: Mitte" {
		t.Fatalf("string arg: %#v\n%s", args["city"], data)
	}
	if args["empty"] != true {
		t.Fatalf("bool arg: %#v", args["empty"])
	}
	list, ok := args["lines"].([]any)
	if !ok || len(list) != 2 || list[0] != "a" || list[1] != 2 {
		t.Fatalf("list arg: %#v", args["lines"])
	}
}

func TestEncodeSizeAndAspect(t *testing.T) {
	tmpl, err := Parse(strings.NewReader(`
kind: image
layout:
  split: column
  children:
    - aspect: 1.78
      widget: weather/current
    - size: 120
      widget: paperboy/battery
    - widget: calendar/agenda
`))
	if err != nil {
		t.Fatal(err)
	}
	data, err := Encode(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	for _, want := range []string{"aspect: 1.78\n", "size: 120\n", "widget: calendar/agenda\n"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "weight:") {
		t.Fatalf("default weight written with fixed children:\n%s", out)
	}
	got, err := Parse(bytes.NewReader(data))
	if err != nil || !reflect.DeepEqual(tmpl, got) {
		t.Fatalf("size/aspect round trip: %v\n%s", err, data)
	}
}
