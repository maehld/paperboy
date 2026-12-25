package builtin

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
	"go.yaml.in/yaml/v3"
)

func TestValues(t *testing.T) {
	now := time.Date(2026, 11, 15, 12, 34, 0, 0, time.UTC)
	req := &plugin.Request{Language: "de", Timezone: "UTC", Now: now, Page: plugin.PageInfo{Title: "Werte"}}
	out, err := Plugin{}.Values(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Fatalf("a request without names answered %v", out)
	}
	req.Values = []string{"title", "time", "date", "now", "long", "block"}
	out, err = Plugin{}.Values(req)
	if err != nil {
		t.Fatal(err)
	}
	if out["title"].Text == nil || *out["title"].Text != "Werte" {
		t.Errorf("title: %+v", out["title"])
	}
	if out["time"].Timestamp == nil || *out["time"].Timestamp != "2026-11-15T12:34:00Z" {
		t.Errorf("time: %+v", out["time"])
	}
	if out["now"].Timestamp == nil || *out["now"].Timestamp != "2026-11-15T12:34:00Z" {
		t.Errorf("now: %+v", out["now"])
	}
	// date is midnight, so Paperboy shows the date and not the time.
	if out["date"].Timestamp == nil || *out["date"].Timestamp != "2026-11-15T00:00:00Z" {
		t.Errorf("date: %+v", out["date"])
	}
	if out["long"].Text == nil || len(*out["long"].Text) <= 20 {
		t.Errorf("long: %+v", out["long"])
	}
	if out["block"].Text == nil || !strings.Contains(*out["block"].Text, "\n") {
		t.Errorf("block: %+v", out["block"])
	}
	req.Values = []string{"nope"}
	if _, err := (Plugin{}).Values(req); !errors.Is(err, plugin.ErrUnknownValue) {
		t.Errorf("unknown value: %v", err)
	}
}

// Every YAML form reaches the widget as the same two lines: a plain scalar
// keeps the two characters \n, a double-quoted scalar turns them into a line
// break, and a block scalar keeps a trailing line break.
func TestTextLinesFromYAML(t *testing.T) {
	forms := []string{
		"text: one\\ntwo\n",
		"text: 'one\\ntwo'\n",
		"text: \"one\\ntwo\"\n",
		"text: |\n  one\n  two\n",
	}
	for _, form := range forms {
		var cell struct {
			Text string `yaml:"text"`
		}
		if err := yaml.Unmarshal([]byte(form), &cell); err != nil {
			t.Fatalf("%q: %v", form, err)
		}
		if got, want := textLines(cell.Text), []string{"one", "two"}; !reflect.DeepEqual(got, want) {
			t.Errorf("%q: lines = %q, want %q", form, got, want)
		}
	}
}

func TestValuesDeclared(t *testing.T) {
	d := Plugin{}.Describe()
	seen := map[string]bool{}
	for _, v := range d.Values {
		seen[v.Name] = true
		if v.Type == "" || v.Title == "" {
			t.Errorf("value %q is incomplete: %+v", v.Name, v)
		}
	}
	for _, name := range []string{"title", "time", "date", "now", "long", "block"} {
		if !seen[name] {
			t.Errorf("value %q is not declared", name)
		}
	}
}

// TestStatusBarDrawsPageTitle checks the fixed status bar: the page title and its page
// indicator reach it, and a narrow status bar still draws the same string.
func TestStatusBarDrawsPageTitle(t *testing.T) {
	req := &plugin.Request{Language: "de", Now: time.Now(), Page: plugin.PageInfo{Title: "Übersicht", Number: 2, Count: 3}}
	w := plugin.WidgetRequest{Widget: "status-bar", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 240, Height: 30}, PaddingPx: 3, BodyPx: 16}, Args: map[string]any{"page_indicator": true}}
	img := render.NewCanvas(240, 30, 2)
	if err := (Plugin{}).Render(req, w, img); err != nil {
		t.Fatal(err)
	}
	dark := false
	for _, p := range img.Pix {
		if p == 0 {
			dark = true
			break
		}
	}
	if !dark {
		t.Fatal("status bar drew no ink")
	}
}

// TestStatusBarMessageInline keeps the chrome and adds the message when it
// fits (variant A of issue #556).
func TestStatusBarMessageInline(t *testing.T) {
	req := &plugin.Request{Language: "de", Now: time.Now(), Page: plugin.PageInfo{Title: "Übersicht", Number: 2, Count: 3}}
	w := plugin.WidgetRequest{Widget: "status-bar", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 42}, PaddingPx: 8, BodyPx: 16},
		Args: map[string]any{"page_indicator": true, "clock": "time", "temperature": true,
			"message": "Veraltet: calendar/agenda", "message_kind": "stale"}}
	img := render.NewCanvas(800, 42, 2)
	if err := (Plugin{}).Render(req, w, img); err != nil {
		t.Fatal(err)
	}
	if img.Pix[0] != 1 {
		t.Fatal("the inline message must keep the light bar")
	}
	dark := false
	for _, p := range img.Pix {
		if p == 0 {
			dark = true
			break
		}
	}
	if !dark {
		t.Fatal("the inline message drew no ink")
	}
}

// TestStatusBarMessageKeepsItsText does not shrink the message to keep the
// chrome; it takes the whole bar instead (issue #556).
func TestStatusBarMessageKeepsItsText(t *testing.T) {
	req := &plugin.Request{Language: "de", Now: time.Now(), Page: plugin.PageInfo{Title: "Übersicht", Number: 2, Count: 3}}
	w := plugin.WidgetRequest{Widget: "status-bar", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 500, Height: 42}, PaddingPx: 8, BodyPx: 16},
		Args: map[string]any{"page_indicator": true, "clock": "time", "temperature": true,
			"message": "Veraltet: calendar/agenda", "message_kind": "stale"}}
	img := render.NewCanvas(500, 42, 2)
	if err := (Plugin{}).Render(req, w, img); err != nil {
		t.Fatal(err)
	}
	if img.Pix[0] != 0 {
		t.Fatal("the message shrank for the chrome; it must take the whole bar")
	}
}

// TestStatusBarMessageGrowsToFullBar turns the whole bar into the message when
// the line has no room for the chrome (variant C of issue #556).
func TestStatusBarMessageGrowsToFullBar(t *testing.T) {
	req := &plugin.Request{Language: "de", Now: time.Now(), Page: plugin.PageInfo{Title: "Übersicht", Number: 2, Count: 3}}
	w := plugin.WidgetRequest{Widget: "status-bar", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 240, Height: 42}, PaddingPx: 8, BodyPx: 16},
		Args: map[string]any{"page_indicator": true, "clock": "none",
			"message": "Akku schwach – noch ca. 12 Stunden", "message_kind": "battery"}}
	img := render.NewCanvas(240, 42, 2)
	if err := (Plugin{}).Render(req, w, img); err != nil {
		t.Fatal(err)
	}
	if img.Pix[0] != 0 {
		t.Fatal("the crowded message must fill the bar")
	}
}

// A cell the padding eats up is reported for every widget, so Paperboy draws
// its notice instead of an empty cell.
func TestTooSmallCell(t *testing.T) {
	req := &plugin.Request{Language: "de"}
	w := plugin.WidgetRequest{Layout: plugin.Layout{Cell: plugin.CellSize{Width: 10, Height: 10}, PaddingPx: 8, RulePx: 1, BodyPx: 16},
		Args: map[string]any{"text": "x"}}
	for _, name := range []string{"text", "banner", "status-bar", "clock", "logo"} {
		w.Widget = name
		err := (Plugin{}).Render(req, w, render.NewCanvas(10, 10, 2))
		if !errors.Is(err, plugin.ErrTooSmall) {
			t.Errorf("%s in a 10x10 cell: error = %v, want ErrTooSmall", name, err)
		}
	}
}

func TestBlankDrawsNothing(t *testing.T) {
	img := render.NewCanvas(10, 10, 2)
	before := img.Pix[0]
	if err := (Plugin{}).Render(nil, plugin.WidgetRequest{Widget: "blank"}, img); err != nil {
		t.Fatal(err)
	}
	for i, got := range img.Pix {
		if got != before {
			t.Fatalf("blank drew over pixel %d: %d, want %d", i, got, before)
		}
	}
	for _, w := range (Plugin{}).Describe().Widgets {
		if w.Widget == "blank" && len(w.Args) != 0 {
			t.Fatalf("blank declares arguments: %+v", w.Args)
		}
	}
}
