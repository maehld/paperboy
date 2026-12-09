package main

import (
	"context"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// fixture serves recorded answers of both APIs, an application token and a
// recorded JPEG render. The picture stays a file so that a missing JPEG decoder
// in the plugin fails the tests.
func fixture(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	file := func(name string, replace string, w http.ResponseWriter) {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(strings.ReplaceAll(string(b), "RENDER", replace)))
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch {
		case r.URL.Path == "/token":
			if _, _, ok := r.BasicAuth(); !ok {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`{"access_token":"tok","expires_in":86399,"token_type":"bearer"}`))
		case r.URL.Path == "/render.jpg":
			b, err := os.ReadFile("testdata/render.jpg")
			if err != nil {
				t.Fatal(err)
			}
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(b)
		case r.URL.Path == "/api/v1/characters/profile":
			if r.URL.Query().Get("name") != "Thrall" || r.URL.Query().Get("region") != "eu" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.URL.Query().Get("realm") != "frostwolf" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			file("raiderio-thrall.json", srv.URL+"/render.jpg", w)
		case strings.HasSuffix(r.URL.Path, "/character-media"):
			file("blizzard-media.json", srv.URL+"/render.jpg", w)
		case r.URL.Path == "/api/v1/raiding/static-data":
			file("raiderio-raids.json", "", w)
		case strings.HasSuffix(r.URL.Path, "/equipment"):
			file("blizzard-equipment.json", "", w)
		case strings.Contains(r.URL.Path, "/profile/wow/character/"):
			if !strings.Contains(r.URL.Path, "frostwolf/thrall") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if r.URL.Query().Get("namespace") != "profile-eu" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			file("blizzard-profile.json", "", w)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

// started configures the plugin against the fixture.
func started(t *testing.T, cfg plugin.Values) (*armory, *httptest.Server) {
	t.Helper()
	srv, _ := fixture(t)
	base := plugin.Values{
		"base":       srv.URL,
		"api_base":   srv.URL,
		"oauth_base": srv.URL,
		"region":     "eu",
	}
	for k, v := range cfg {
		base[k] = v
	}
	a := &armory{}
	if err := a.Configure(base, &plugin.Request{Version: 10, Language: "de"}); err != nil {
		t.Fatal(err)
	}
	return a, srv
}

func fullConfig() plugin.Values {
	return plugin.Values{
		"characters":    []any{"Thrall@frostwolf"},
		"client_id":     "id",
		"client_secret": "secret",
		"refresh":       "30m",
	}
}

func widget(name string, w, h int, args plugin.Values) plugin.WidgetRequest {
	return plugin.WidgetRequest{Widget: name, Args: args,
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: w, Height: h},
			PaddingPx: 8, RulePx: 1, BodyPx: 28}}
}

func request(widgets ...plugin.WidgetRequest) *plugin.Request {
	return &plugin.Request{Version: 10, Language: "de", Now: time.Now(),
		Widgets: widgets, Levels: 4, Page: plugin.PageInfo{Width: 800, Height: 480}}
}

func TestParseName(t *testing.T) {
	cases := map[string]name{
		"Thrall@frostwolf": {char: "Thrall", realm: "frostwolf"},
		" Jaina ":          {char: "Jaina"},
		"Arthas@Lordaeron": {char: "Arthas", realm: "Lordaeron"},
	}
	for in, want := range cases {
		got, err := parseName(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if got != want {
			t.Fatalf("%q: got %+v, want %+v", in, got, want)
		}
	}
	for _, in := range []string{"", "@frostwolf", "   "} {
		if _, err := parseName(in); err == nil {
			t.Fatalf("%q: want an error", in)
		}
	}
}

func TestTierName(t *testing.T) {
	for slug, want := range map[string]string{
		"manaforge-omega":         "Manaforge Omega",
		"the-nexus-king":          "The Nexus King",
		"vault-of-the-incarnates": "Vault of the Incarnates",
	} {
		if got := tierName(slug); got != want {
			t.Fatalf("%q: got %q, want %q", slug, got, want)
		}
	}
}

func TestPickRaid(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	raids := map[string]raidInfo{
		"tier-mn-1":               {name: "MN Tier 1 (VS / DR / MQD)", start: time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC), end: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC)},
		"the-venomous-abyss":      {name: "The Venomous Abyss", start: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC), end: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)},
		"the-unbinding-of-kithix": {name: "The Unbinding of Kith'ix", start: time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC), end: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)},
		"the-next-tier":           {name: "The Next Tier", start: time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC), end: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)},
	}
	p := map[string]tierProgress{
		"tier-mn-1":               {ExpansionID: 11, TotalBosses: 9, Normal: 9, Heroic: 9, Summary: "9/9 H"},
		"the-venomous-abyss":      {ExpansionID: 11, TotalBosses: 8, Normal: 8, Heroic: 8, Summary: "8/8 H"},
		"the-unbinding-of-kithix": {ExpansionID: 11, TotalBosses: 1, Normal: 1, Heroic: 1, Summary: "1/1 H"},
		"the-next-tier":           {ExpansionID: 11, TotalBosses: 10},
	}
	slug, best := pickRaid(p, raids, now)
	if slug != "the-venomous-abyss" || best.TotalBosses != 8 {
		t.Fatalf("current raid: got %q with %d bosses", slug, best.TotalBosses)
	}

	// A broken catalog keeps the tier with the most bosses.
	if slug, _ := pickRaid(p, nil, now); slug != "the-next-tier" {
		t.Fatalf("without a catalog: got %q", slug)
	}
	// When every raid ended, the most bosses still name a tier.
	if slug, _ := pickRaid(p, raids, time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC)); slug != "the-next-tier" {
		t.Fatalf("after every raid ended: got %q", slug)
	}
}

func TestRaidProgressListsRunningRaids(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	a := &armory{region: "eu", raids: map[int]*raidCatalog{11: {
		fetched: now,
		raids: map[string]raidInfo{
			"tier-mn-1":               {name: "MN Tier 1 (VS / DR / MQD)", start: time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC), end: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC)},
			"the-venomous-abyss":      {name: "The Venomous Abyss", start: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC), end: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)},
			"the-tidebound-grotto":    {name: "The Tidebound Grotto", start: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC), end: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)},
			"the-unbinding-of-kithix": {name: "The Unbinding of Kith'ix", start: time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC), end: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)},
		},
	}}}
	c := &character{}
	a.raidProgress(context.Background(), c, map[string]tierProgress{
		"tier-mn-1":               {ExpansionID: 11, TotalBosses: 9, Normal: 9, Heroic: 9},
		"the-venomous-abyss":      {ExpansionID: 11, TotalBosses: 8, Normal: 8, Heroic: 8},
		"the-tidebound-grotto":    {ExpansionID: 11, TotalBosses: 1, Normal: 1, Heroic: 1},
		"the-unbinding-of-kithix": {ExpansionID: 11, TotalBosses: 1},
	})
	if len(c.raids) != 3 {
		t.Fatalf("raids: %+v", c.raids)
	}
	want := []string{"The Venomous Abyss", "The Tidebound Grotto", "The Unbinding of Kith'ix"}
	for i, name := range want {
		if c.raids[i].name != name {
			t.Fatalf("raid %d: got %q, want %q", i, c.raids[i].name, name)
		}
	}
	if got := raidSummary(c.raids); got != "9/10 H" {
		t.Fatalf("summary: %q", got)
	}
}

func TestRaidSummary(t *testing.T) {
	none := []raidProgress{
		{tiers: raidTiers(tierProgress{TotalBosses: 8})},
		{tiers: raidTiers(tierProgress{TotalBosses: 1})},
		{tiers: raidTiers(tierProgress{TotalBosses: 1})},
	}
	if got := raidSummary(none); got != "0/10 N" {
		t.Fatalf("without a kill: %q", got)
	}
	if got := raidSummary(nil); got != "" {
		t.Fatalf("without raids: %q", got)
	}
}

func TestRaidCatalog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/raiding/static-data" || r.URL.Query().Get("expansion_id") != "11" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Write([]byte(`{"raids":[{"slug":"tier-mn-1","name":"MN Tier 1 (VS / DR / MQD)",
			"starts":{"eu":"2026-03-18T04:00:00Z"},"ends":{"eu":"2026-08-19T04:00:00Z"}}]}`))
	}))
	defer srv.Close()
	a := &armory{region: "eu", base: srv.URL}
	raids := a.raidCatalog(context.Background(), 11)
	info, ok := raids["tier-mn-1"]
	if !ok || info.name != "MN Tier 1 (VS / DR / MQD)" || info.end.IsZero() {
		t.Fatalf("catalog: %+v", raids)
	}
}

func TestContextSlug(t *testing.T) {
	for in, want := range map[string]string{
		"raid-mythic":    "Raid · Mythic",
		"raid-heroic":    "Raid · Heroic",
		"dungeon-heroic": "Dungeon · Heroic",
		"dungeon-mythic": "Dungeon · Mythic",
		"challenge-mode": "Mythic+",
		"trade-skill":    "Crafted",
		"":               "",
	} {
		if got := contextSlug(in); got != want {
			t.Fatalf("%q: got %q, want %q", in, got, want)
		}
	}
	if got := originText([]byte(`5`)); got != "Raid · Heroic" {
		t.Fatalf("numeric context: got %q", got)
	}
	if got := originText([]byte(`"raid-mythic"`)); got != "Raid · Mythic" {
		t.Fatalf("string context: got %q", got)
	}
}

func TestConfigure(t *testing.T) {
	a := &armory{}
	cfg := plugin.Values{
		"characters": []any{"Thrall@frostwolf", "Jaina"},
		"client_id":  "id",
	}
	if err := a.Configure(cfg, &plugin.Request{Language: "de"}); err != nil {
		t.Fatal(err)
	}
	if a.region != "eu" || a.base != defaultBase || a.refresh != 30*time.Minute {
		t.Fatalf("defaults: %+v", a)
	}
	if len(a.chars) != 2 || a.chars[1].realm != "" {
		t.Fatalf("characters: %+v", a.chars)
	}

	bad := plugin.Values{"refresh": "10s"}
	if err := (&armory{}).Configure(bad, &plugin.Request{}); err == nil {
		t.Fatal("a refresh below a minute must fail")
	}
	if err := (&armory{}).Configure(plugin.Values{"colour": "red"}, &plugin.Request{}); err == nil {
		t.Fatal("an unknown key must fail")
	}
}

func TestDescribe(t *testing.T) {
	a := &armory{}
	a.Configure(plugin.Values{"characters": []any{"Thrall@frostwolf"}}, &plugin.Request{})
	d := a.Describe()
	if d.Version != version() || d.Title == "" {
		t.Fatalf("describe: %+v", d)
	}
	names := map[string]string{}
	for _, w := range d.Widgets {
		names[w.Widget] = w.Title
		if w.MinWidth == 0 || w.MinHeight == 0 {
			t.Fatalf("widget %q: no minimum size", w.Widget)
		}
	}
	for _, want := range []string{"character", "portrait", "stats", "mythic", "raid", "gear"} {
		if _, ok := names[want]; !ok {
			t.Fatalf("widget %q missing", want)
		}
	}
	if names["portrait"] != "Character render" || names["stats"] != "Character stats" {
		t.Fatalf("new widget titles: %+v", names)
	}
	if len(d.Values) != 10 {
		t.Fatalf("values: %d", len(d.Values))
	}
	arg := d.Widgets[0].Args["character"]
	if len(arg.Enum) != 1 || arg.Enum[0] != "Thrall@frostwolf" {
		t.Fatalf("character enum: %+v", arg.Enum)
	}
}

// ink counts the pixels that are not white.
func ink(img *image.Paletted) int {
	white := uint8(len(img.Palette) - 1)
	n := 0
	for _, px := range img.Pix {
		if px != white {
			n++
		}
	}
	return n
}

// inkIn counts the pixels that are not white inside r.
func inkIn(img *image.Paletted, r image.Rectangle) int {
	white := uint8(len(img.Palette) - 1)
	r = r.Intersect(img.Rect)
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				n++
			}
		}
	}
	return n
}

func TestRenderWidgets(t *testing.T) {
	a, _ := started(t, fullConfig())
	widgets := []plugin.WidgetRequest{
		widget("character", 533, 480, nil),
		widget("character", 480, 750, nil),
		widget("portrait", 400, 480, nil),
		widget("stats", 480, 280, nil),
		widget("mythic", 267, 240, nil),
		widget("raid", 267, 240, nil),
		widget("gear", 800, 480, nil),
	}
	if err := a.Prepare(request(widgets...)); err != nil {
		t.Fatal(err)
	}
	for _, w := range widgets {
		img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
		if err := a.Render(request(w), w, img); err != nil {
			t.Fatalf("%s: %v", w.Widget, err)
		}
		if ink(img) < 200 {
			t.Fatalf("%s: the widget drew almost nothing (%d pixels)", w.Widget, ink(img))
		}
	}
}

func TestRenderTooSmall(t *testing.T) {
	a, _ := started(t, fullConfig())
	small := widget("character", 60, 40, nil)
	if err := a.Prepare(request(small)); err != nil {
		t.Fatal(err)
	}
	img := render.NewCanvas(60, 40, 4)
	err := a.Render(request(small), small, img)
	if err == nil || !strings.Contains(err.Error(), "cell too small") {
		t.Fatalf("want ErrTooSmall, got %v", err)
	}
}

// layoutScale is one text scale of the parity tests. The cell, the body text,
// the padding and the rule grow together.
type layoutScale struct {
	name   string
	factor int
	body   float64
	pad    int
}

var layoutScales = []layoutScale{
	{"100 %", 1, 16, 8},
	{"200 %", 2, 32, 16},
}

// TestLayoutParity renders every widget on its cell at 100 % and on the
// doubled cell at 200 % and checks that both pick the same branch and show the
// same sections.
func TestLayoutParity(t *testing.T) {
	a, _ := started(t, fullConfig())
	type section struct {
		name           string
		x0, y0, x1, y1 int
	}
	cases := []struct {
		widget        string
		width, height int
		sections      []section
	}{
		{"character", 533, 480, []section{
			{"render", 2, 10, 50, 90},
			{"profile", 60, 2, 98, 40},
			{"item level", 60, 60, 98, 98},
		}},
		{"portrait", 400, 480, []section{{"render", 20, 5, 80, 95}}},
		{"stats", 480, 280, []section{
			{"profile", 2, 2, 98, 45},
			{"item level", 2, 55, 98, 98},
		}},
		{"mythic", 267, 240, []section{{"score", 10, 10, 90, 90}}},
		{"raid", 267, 240, []section{{"rows", 2, 5, 98, 98}}},
		{"gear", 800, 480, []section{
			{"left column", 2, 2, 45, 98},
			{"right column", 55, 2, 98, 98},
		}},
	}
	for _, tc := range cases {
		for _, sc := range layoutScales {
			t.Run(tc.widget+"/"+sc.name, func(t *testing.T) {
				w := plugin.WidgetRequest{
					Widget: tc.widget,
					Layout: plugin.Layout{
						Cell:      plugin.CellSize{Width: tc.width * sc.factor, Height: tc.height * sc.factor},
						PaddingPx: sc.pad, RulePx: sc.factor, BodyPx: sc.body,
					},
				}
				req := request(w)
				req.Page = plugin.PageInfo{Width: 800 * sc.factor, Height: 480 * sc.factor}
				if err := a.Prepare(req); err != nil {
					t.Fatal(err)
				}
				img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
				if err := a.Render(req, w, img); err != nil {
					t.Fatal(err)
				}
				for _, s := range tc.sections {
					if inkIn(img, part(img.Rect, s.x0, s.y0, s.x1, s.y1)) == 0 {
						t.Errorf("the %s section did not draw", s.name)
					}
				}
			})
		}
	}
	// The content gates show the same details and gear columns at both scales.
	t.Run("content gates", func(t *testing.T) {
		c, err := a.character(nil)
		if err != nil {
			t.Fatal(err)
		}
		req := request()
		for _, tc := range []struct {
			name    string
			width   int // at body 16
			details int
			columns int
		}{
			{"achievements below the gate", 199, 0, 1},
			{"achievements at the gate", 200, 1, 1},
			{"last seen below the gate", 239, 1, 1},
			{"last seen at the gate", 240, 2, 1},
			{"gear below the second column", 399, 2, 1},
			{"gear at the second column", 400, 2, 2},
		} {
			t.Run(tc.name, func(t *testing.T) {
				for _, sc := range layoutScales {
					width := tc.width * sc.factor
					if got := len(characterDetails(c, req, width, sc.body)); got != tc.details {
						t.Errorf("%s: %d details, want %d", sc.name, got, tc.details)
					}
					if got := gearColumns(width, sc.body); got != tc.columns {
						t.Errorf("%s: %d columns, want %d", sc.name, got, tc.columns)
					}
				}
			})
		}

		// A narrow gear cell keeps one column at both scales and fills the
		// height. Two columns at 200 % would leave the bottom empty.
		for _, sc := range layoutScales {
			w := plugin.WidgetRequest{
				Widget: "gear",
				Layout: plugin.Layout{
					Cell:      plugin.CellSize{Width: 266 * sc.factor, Height: 480 * sc.factor},
					PaddingPx: sc.pad, RulePx: sc.factor, BodyPx: sc.body,
				},
			}
			req := request(w)
			if err := a.Prepare(req); err != nil {
				t.Fatal(err)
			}
			img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
			if err := a.Render(req, w, img); err != nil {
				t.Fatal(err)
			}
			if inkIn(img, part(img.Rect, 2, 80, 98, 98)) == 0 {
				t.Errorf("%s: the items leave the bottom empty, so the cell uses two columns", sc.name)
			}
		}
	})
}

// part returns the rectangle that covers the given percentages of r.
func part(r image.Rectangle, x0, y0, x1, y1 int) image.Rectangle {
	return image.Rect(
		r.Min.X+r.Dx()*x0/100, r.Min.Y+r.Dy()*y0/100,
		r.Min.X+r.Dx()*x1/100, r.Min.Y+r.Dy()*y1/100)
}

// TestStickyCellsDraw renders every widget in the live Sticky cells at the
// page's text scale of 3.28. A large body text must not reject a cell that has
// room for the drawing.
func TestStickyCellsDraw(t *testing.T) {
	a, _ := started(t, fullConfig())
	all := []string{"character", "portrait", "stats", "mythic", "raid", "gear"}
	cells := []struct {
		width, height int
		widgets       []string
	}{
		{800, 421, all},
		{533, 480, all},
		// The wow page puts the hero widgets into 2x4 and 2x8 columns.
		{267, 240, []string{"mythic", "raid"}},
		{267, 480, []string{"mythic", "raid"}},
	}
	for _, cell := range cells {
		for _, name := range cell.widgets {
			t.Run(name+"/"+strconv.Itoa(cell.width)+"x"+strconv.Itoa(cell.height), func(t *testing.T) {
				w := plugin.WidgetRequest{Widget: name, Layout: plugin.Layout{
					Cell:      plugin.CellSize{Width: cell.width, Height: cell.height},
					PaddingPx: 15, RulePx: 2, BodyPx: 16 * 3.28,
				}}
				req := request(w)
				if err := a.Prepare(req); err != nil {
					t.Fatal(err)
				}
				img := render.NewCanvas(cell.width, cell.height, 4)
				if err := a.Render(req, w, img); err != nil {
					t.Fatalf("%s in %dx%d: %v", name, cell.width, cell.height, err)
				}
				if ink(img) < 200 {
					t.Fatalf("%s in %dx%d drew almost nothing (%d pixels)", name, cell.width, cell.height, ink(img))
				}
			})
		}
	}
}

// TestRaidShortCellRejects keeps the raid header clear: a cell whose inner
// area leaves no room for one row below the header answers ErrTooSmall instead
// of drawing the row over the header.
func TestRaidShortCellRejects(t *testing.T) {
	a, _ := started(t, fullConfig())
	w := plugin.WidgetRequest{Widget: "raid", Layout: plugin.Layout{
		Cell:      plugin.CellSize{Width: 267, Height: 60},
		PaddingPx: 15, RulePx: 2, BodyPx: 16 * 3.28,
	}}
	req := request(w)
	if err := a.Prepare(req); err != nil {
		t.Fatal(err)
	}
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	err := a.Render(req, w, img)
	if err == nil || !strings.Contains(err.Error(), "cell too small") {
		t.Fatalf("want ErrTooSmall, got %v", err)
	}
	if n := ink(img); n != 0 {
		t.Fatalf("the rejected cell left %d ink pixels on the canvas", n)
	}
}

// TestImagePixelFloor keeps the card and the portrait at a fixed pixel floor,
// independent of the text scale: 160 x 120 for the card and 80 x 80 for the
// portrait. One pixel below still answers ErrTooSmall.
func TestImagePixelFloor(t *testing.T) {
	a, _ := started(t, fullConfig())
	scales := append([]layoutScale{}, layoutScales...)
	scales = append(scales, layoutScale{"Sticky 3.28", 1, 16 * 3.28, 15})
	cases := []struct {
		widget        string
		width, height int
	}{
		{"character", cardMinWidth, cardMinHeight},
		{"portrait", portraitMinSize, portraitMinSize},
	}
	for _, tc := range cases {
		for _, sc := range scales {
			drawCell := func(t *testing.T, width, height int) (*image.Paletted, error) {
				w := plugin.WidgetRequest{
					Widget: tc.widget,
					Layout: plugin.Layout{
						Cell:      plugin.CellSize{Width: width + 2*sc.pad, Height: height + 2*sc.pad},
						PaddingPx: sc.pad, RulePx: 2, BodyPx: sc.body,
					},
				}
				req := request(w)
				if err := a.Prepare(req); err != nil {
					t.Fatal(err)
				}
				img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
				return img, a.Render(req, w, img)
			}
			prefix := tc.widget + "/" + sc.name
			t.Run(prefix+"/floor", func(t *testing.T) {
				img, err := drawCell(t, tc.width, tc.height)
				if err != nil {
					t.Fatalf("the pixel floor %dx%d was rejected: %v", tc.width, tc.height, err)
				}
				if ink(img) < 100 {
					t.Fatalf("the pixel floor %dx%d drew almost nothing (%d pixels)", tc.width, tc.height, ink(img))
				}
			})
			for _, below := range []struct {
				name          string
				width, height int
			}{
				{"narrow", tc.width - 1, tc.height},
				{"short", tc.width, tc.height - 1},
			} {
				t.Run(prefix+"/"+below.name, func(t *testing.T) {
					_, err := drawCell(t, below.width, below.height)
					if err == nil || !strings.Contains(err.Error(), "cell too small") {
						t.Fatalf("below the pixel floor: want ErrTooSmall, got %v", err)
					}
				})
			}
		}
	}
}

// TestTextWidgetsGiveUpInATinyCell checks that a text part still answers
// ErrTooSmall when even the smallest drawn text does not fit.
func TestTextWidgetsGiveUpInATinyCell(t *testing.T) {
	a, _ := started(t, fullConfig())
	for _, name := range []string{"stats", "mythic", "raid", "gear"} {
		t.Run(name, func(t *testing.T) {
			w := plugin.WidgetRequest{Widget: name, Layout: plugin.Layout{
				Cell:      plugin.CellSize{Width: 2*15 + 8, Height: 2*15 + 8},
				PaddingPx: 15, RulePx: 2, BodyPx: 16 * 3.28,
			}}
			req := request(w)
			if err := a.Prepare(req); err != nil {
				t.Fatal(err)
			}
			img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
			err := a.Render(req, w, img)
			if err == nil || !strings.Contains(err.Error(), "cell too small") {
				t.Fatalf("want ErrTooSmall, got %v", err)
			}
		})
	}
}

// TestContentGatesFollowTheBody keeps the former pixels at a body of 16 px and
// doubles them at 32 px, so a doubled cell picks the same branch.
func TestContentGatesFollowTheBody(t *testing.T) {
	cases := []struct {
		name  string
		share float64
		px    int
	}{
		{"card text column", cardTextMinShare, 60},
		{"card side strip", cardSideMinShare, 24},
		{"achievements width", achievementsMinShare, 200},
		{"last seen width", lastSeenMinShare, 240},
		{"gear columns width", gearColumnsMinShare, 400},
	}
	for _, tc := range cases {
		if got := bodyPx(16, tc.share); got != tc.px {
			t.Errorf("%s at body 16: %d px, want %d", tc.name, got, tc.px)
		}
		if got := bodyPx(32, tc.share); got != 2*tc.px {
			t.Errorf("%s at body 32: %d px, want %d", tc.name, got, 2*tc.px)
		}
	}
}

func TestCharacterCardLayout(t *testing.T) {
	art := image.NewRGBA(image.Rect(0, 0, 200, 400))
	padding := 8
	minSide := bodyPx(16, cardSideMinShare)

	tall := image.Rect(0, 0, 480, 750)
	drawn, col := characterColumns(render.NewCanvas(480, 750, 4), tall, padding, minSide, art)
	if drawn.Empty() || col.Empty() {
		t.Fatalf("tall card: render %v, text %v", drawn, col)
	}
	if drawn.Dy() > tall.Dy()*56/100 {
		t.Fatalf("tall card: render takes %d of %d rows", drawn.Dy(), tall.Dy())
	}
	if col.Min.Y <= drawn.Max.Y || col.Dx() != tall.Dx() {
		t.Fatalf("tall card did not stack: render %v, text %v", drawn, col)
	}

	landscape := image.Rect(0, 0, 800, 480)
	drawn, col = characterColumns(render.NewCanvas(800, 480, 4), landscape, padding, minSide, art)
	if drawn.Empty() || col.Empty() {
		t.Fatalf("landscape card: render %v, text %v", drawn, col)
	}
	if col.Min.X <= drawn.Max.X || col.Min.Y != landscape.Min.Y {
		t.Fatalf("landscape card did not stay side by side: render %v, text %v", drawn, col)
	}
	if drawn.Max.X > landscape.Dx()*55/100 {
		t.Fatalf("landscape card: render takes %d of %d columns", drawn.Dx(), landscape.Dx())
	}
}

func TestPortraitWidget(t *testing.T) {
	a, _ := started(t, fullConfig())
	w := widget("portrait", 400, 480, nil)
	if err := a.Prepare(request(w)); err != nil {
		t.Fatal(err)
	}
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	if err := a.Render(request(w), w, img); err != nil {
		t.Fatalf("portrait: %v", err)
	}
	if ink(img) < 1000 {
		t.Fatalf("portrait drew almost nothing (%d pixels)", ink(img))
	}

	small := widget("portrait", 60, 40, nil)
	if err := a.Prepare(request(small)); err != nil {
		t.Fatal(err)
	}
	err := a.Render(request(small), small, render.NewCanvas(60, 40, 4))
	if err == nil || !strings.Contains(err.Error(), "cell too small") {
		t.Fatalf("want ErrTooSmall, got %v", err)
	}
}

func TestPortraitWithoutRender(t *testing.T) {
	a, _ := started(t, plugin.Values{"characters": []any{"Thrall@frostwolf"}})
	w := widget("portrait", 400, 480, nil)
	if err := a.Prepare(request(w)); err != nil {
		t.Fatal(err)
	}
	c, err := a.character(w.Arg())
	if err != nil {
		t.Fatal(err)
	}
	if c.portrait != nil {
		t.Fatal("the fixture must answer without a render")
	}
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	if err := a.Render(request(w), w, img); err != nil {
		t.Fatalf("portrait without a render: %v", err)
	}
	if ink(img) < 100 {
		t.Fatalf("the notice did not draw (%d pixels)", ink(img))
	}
}

func TestStatsWidget(t *testing.T) {
	a, _ := started(t, fullConfig())
	w := widget("stats", 480, 280, nil)
	if err := a.Prepare(request(w)); err != nil {
		t.Fatal(err)
	}
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	if err := a.Render(request(w), w, img); err != nil {
		t.Fatalf("stats: %v", err)
	}
	if ink(img) < 200 {
		t.Fatalf("stats drew almost nothing (%d pixels)", ink(img))
	}
	// The name sits at the top, the item level hero below it.
	if inkIn(img, image.Rect(0, 0, w.Layout.Cell.Width, w.Layout.Cell.Height/2)) == 0 {
		t.Fatal("the name did not draw")
	}
	if inkIn(img, image.Rect(0, w.Layout.Cell.Height/2, w.Layout.Cell.Width, w.Layout.Cell.Height)) == 0 {
		t.Fatal("the item level did not draw")
	}
}

func TestStatsDeclaredMinimum(t *testing.T) {
	a, _ := started(t, fullConfig())
	var stats plugin.WidgetInfo
	for _, info := range a.Describe().Widgets {
		if info.Widget == "stats" {
			stats = info
		}
	}
	if stats.MinWidth == 0 || stats.MinHeight == 0 {
		t.Fatal("stats has no declared minimum")
	}
	w := widget("stats", stats.MinWidth, stats.MinHeight, nil)
	// The declared minimum is a pixel size at the 100 % body text; a larger
	// body needs a larger cell.
	w.Layout.BodyPx = 16
	if err := a.Prepare(request(w)); err != nil {
		t.Fatal(err)
	}
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	if err := a.Render(request(w), w, img); err != nil {
		t.Fatalf("stats at its declared minimum %dx%d: %v", w.Layout.Cell.Width, w.Layout.Cell.Height, err)
	}
	if ink(img) < 200 {
		t.Fatalf("stats at its declared minimum drew almost nothing (%d pixels)", ink(img))
	}
	// The item level hero sits in the lower half of the canvas.
	if inkIn(img, image.Rect(0, w.Layout.Cell.Height/2, w.Layout.Cell.Width, w.Layout.Cell.Height)) == 0 {
		t.Fatal("the item level hero did not draw at the declared minimum")
	}
}

func TestTrimTransparent(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 20, 20))
	for y := 5; y < 15; y++ {
		for x := 6; x < 14; x++ {
			img.Set(x, y, color.RGBA{A: 255})
		}
	}
	if got := trimTransparent(img).Bounds(); got != image.Rect(6, 5, 14, 15) {
		t.Fatalf("transparent border: %v", got)
	}

	opaque := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			opaque.Set(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	if got := trimTransparent(opaque).Bounds(); got != opaque.Bounds() {
		t.Fatalf("opaque image changed: %v", got)
	}
}

func TestLoadsCharacterRender(t *testing.T) {
	a, _ := started(t, fullConfig())
	w := widget("character", 533, 480, nil)
	if err := a.Prepare(request(w)); err != nil {
		t.Fatal(err)
	}
	c, err := a.character(w.Arg())
	if err != nil {
		t.Fatal(err)
	}
	if c.portrait == nil {
		t.Fatal("the character render did not decode")
	}
	if b := c.portrait.Bounds(); b.Dx() != 200 || b.Dy() != 400 {
		t.Fatalf("render is %v, want 200x400", b)
	}
}

func TestRenderDithersPortrait(t *testing.T) {
	a, _ := started(t, fullConfig())
	w := widget("character", 533, 480, nil)
	if err := a.Prepare(request(w)); err != nil {
		t.Fatal(err)
	}
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 2)
	if err := a.Render(request(w), w, img); err != nil {
		t.Fatal(err)
	}
	// The render is a dark disc on white; error diffusion keeps both tones.
	dark, light := 0, 0
	for _, px := range img.Pix {
		if px == 0 {
			dark++
		} else {
			light++
		}
	}
	if dark < 1000 || light < 1000 {
		t.Fatalf("the picture did not dither: %d dark, %d light", dark, light)
	}
}

func TestWithoutBlizzardCredentials(t *testing.T) {
	a, _ := started(t, plugin.Values{"characters": []any{"Thrall@frostwolf"}})
	w := widget("gear", 800, 480, nil)
	if err := a.Prepare(request(w)); err != nil {
		t.Fatal(err)
	}
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	if err := a.Render(request(w), w, img); err != nil {
		t.Fatalf("gear without credentials: %v", err)
	}
	if ink(img) < 100 {
		t.Fatal("the notice did not draw")
	}
	// The character card answers without a render and without a gear list.
	w = widget("character", 533, 480, nil)
	img = render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	if err := a.Render(request(w), w, img); err != nil {
		t.Fatal(err)
	}
	if ink(img) < 100 {
		t.Fatal("the card did not draw")
	}
}

func TestValues(t *testing.T) {
	a, _ := started(t, fullConfig())
	req := &plugin.Request{Version: 10, Language: "de",
		Values:    []string{"name", "level", "class", "spec", "guild", "item-level", "achievements", "mythic-score", "raid-progress", "last-login"},
		ValueArgs: plugin.Values{"character": "Thrall@frostwolf"}}
	if err := a.Prepare(req); err != nil {
		t.Fatal(err)
	}
	got, err := a.Values(req)
	if err != nil {
		t.Fatal(err)
	}
	if *got["name"].Text != "Thrall" || *got["class"].Text != "Schamane" || *got["spec"].Text != "Elementar" {
		t.Fatalf("text values: %+v", got)
	}
	if *got["level"].Number != 80 || *got["item-level"].Number != 623 {
		t.Fatalf("numbers: %+v", got)
	}
	if *got["mythic-score"].Number != 2847.4 {
		t.Fatalf("score: %v", *got["mythic-score"].Number)
	}
	if *got["raid-progress"].Text != "9/10 H" {
		t.Fatalf("raid progress: %v", *got["raid-progress"].Text)
	}
	if ts, err := got["last-login"].Time(time.UTC); err != nil || ts.Year() != 2025 {
		t.Fatalf("last login: %v %v", ts, err)
	}
}

func TestUnknownValue(t *testing.T) {
	a, _ := started(t, fullConfig())
	req := &plugin.Request{Version: 10, Values: []string{"colour"},
		ValueArgs: plugin.Values{"character": "Thrall@frostwolf"}}
	if err := a.Prepare(req); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Values(req); err == nil {
		t.Fatal("an unknown value must fail")
	}
}

func TestMissingCharacter(t *testing.T) {
	a, _ := started(t, fullConfig())
	w := widget("character", 533, 480, plugin.Values{"character": "Nobody@frostwolf"})
	if err := a.Prepare(request(w)); err != nil {
		t.Fatal(err)
	}
	img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
	if err := a.Render(request(w), w, img); err == nil {
		t.Fatal("a missing character must fail")
	}
}

func TestTokenIsCached(t *testing.T) {
	srv, calls := fixture(t)
	a := &armory{region: "eu", oauth: srv.URL, clientID: "id", secret: "secret"}
	ctx := context.Background()
	for range 3 {
		if _, err := a.accessToken(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("%d token requests, want 1", n)
	}
}
