package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// fake is a small Scryfall stand-in.
type fake struct {
	base string

	mu       sync.Mutex
	random   int
	search   int
	card     int
	queries  []string
	cardName string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/card.png":
		w.Header().Set("Content-Type", "image/png")
		png.Encode(w, cardPNG(63, 88))
	case r.URL.Path == "/art.png":
		w.Header().Set("Content-Type", "image/png")
		png.Encode(w, cardPNG(160, 90))
	case r.URL.Path == "/cards/random":
		f.mu.Lock()
		f.random++
		f.queries = append(f.queries, r.URL.Query().Get("q"))
		f.mu.Unlock()
		q := r.URL.Query().Get("q")
		id := "card-en"
		if strings.Contains(q, "lang:de") {
			id = "card-de"
		}
		f.writeCard(w, id, q)
	case r.URL.Path == "/cards/search":
		f.mu.Lock()
		f.search++
		f.queries = append(f.queries, r.URL.Query().Get("q"))
		f.mu.Unlock()
		name := f.cardName
		if name == "" {
			name = "Test Card"
		}
		fmt.Fprintf(w, `{"data":[%s]}`, f.cardJSON("card-search", name, "en"))
	case strings.HasPrefix(r.URL.Path, "/cards/"):
		f.mu.Lock()
		f.card++
		f.mu.Unlock()
		f.writeCard(w, strings.TrimPrefix(r.URL.Path, "/cards/"), "")
	default:
		http.NotFound(w, r)
	}
}

func (f *fake) writeCard(w http.ResponseWriter, id, q string) {
	lang := "en"
	if strings.Contains(q, "lang:de") {
		lang = "de"
	}
	fmt.Fprint(w, f.cardJSON(id, "Test Card", lang))
}

func (f *fake) cardJSON(id, name, lang string) string {
	printed := ""
	if lang == "de" {
		printed = "Testkarte"
	}
	return fmt.Sprintf(`{"id":%q,"name":%q,"printed_name":%q,"mana_cost":"{2}{G}","type_line":"Creature — Test","printed_type_line":"Kreatur — Test","oracle_text":"Trample.","printed_text":"Trampeln.","flavor_text":"A test.","power":"3","toughness":"4","rarity":"rare","set":"tst","set_name":"Test Set","collector_number":"1","lang":%q,"image_uris":{"normal":%q,"art_crop":%q}}`,
		id, name, printed, lang, f.base+"/card.png", f.base+"/art.png")
}

func cardPNG(w, h int) image.Image {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetGray(x, y, color.Gray{uint8((x*7 + y*3) % 200)})
		}
	}
	return img
}

func newFake(t *testing.T) *fake {
	t.Helper()
	f := &fake{}
	srv := httptest.NewServer(f)
	f.base = srv.URL
	t.Cleanup(srv.Close)
	return f
}

func configure(t *testing.T, m *magic, base string, cfg plugin.Values) {
	t.Helper()
	if cfg == nil {
		cfg = plugin.Values{}
	}
	cfg["base"] = base
	err := m.Configure(cfg, &plugin.Request{Version: 12, Timezone: "Europe/Berlin"})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
}

func layout(w, h int) plugin.Layout {
	return plugin.Layout{Cell: plugin.CellSize{Width: w, Height: h}, BodyPx: 16, PaddingPx: 8, RulePx: 2}
}

func prepare(t *testing.T, m *magic, lang string, widgets ...plugin.WidgetRequest) *plugin.Request {
	t.Helper()
	req := &plugin.Request{Version: 12, Language: lang, Widgets: widgets}
	if err := m.Prepare(req); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	return req
}

func darkPixels(img *image.Paletted) int {
	n := 0
	for _, p := range img.Pix {
		if p != uint8(len(img.Palette)-1) {
			n++
		}
	}
	return n
}

func TestRenderCardAndPanel(t *testing.T) {
	f := newFake(t)
	m := newMagic(http.DefaultClient)
	configure(t, m, f.base, plugin.Values{"mode": "cards", "cards": []any{"Test Card"}})

	widgets := []plugin.WidgetRequest{
		{Widget: "card", Args: map[string]any{"seed": "küche"}, Layout: layout(400, 300)},
		{Widget: "panel", Args: map[string]any{"seed": "küche"}, Layout: layout(400, 300)},
	}
	req := prepare(t, m, "de", widgets...)
	for i, w := range widgets {
		img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
		if err := m.Render(req, w, img); err != nil {
			t.Fatalf("widget %d: Render: %v", i, err)
		}
		if darkPixels(img) < 100 {
			t.Errorf("widget %d drew almost nothing", i)
		}
	}
}

func TestPanelShapes(t *testing.T) {
	f := newFake(t)
	m := newMagic(http.DefaultClient)
	configure(t, m, f.base, plugin.Values{"mode": "cards", "cards": []any{"Test Card"}})
	for _, size := range [][2]int{{240, 240}, {400, 300}, {800, 240}, {300, 500}, {700, 800}} {
		w := plugin.WidgetRequest{Widget: "panel", Args: map[string]any{"seed": "a"}, Layout: layout(size[0], size[1])}
		req := prepare(t, m, "en", w)
		img := render.NewCanvas(size[0], size[1], 4)
		if err := m.Render(req, w, img); err != nil {
			t.Fatalf("%dx%d: %v", size[0], size[1], err)
		}
		if darkPixels(img) < 200 {
			t.Errorf("%dx%d drew almost nothing", size[0], size[1])
		}
	}
}

func TestUnknownWidget(t *testing.T) {
	f := newFake(t)
	m := newMagic(http.DefaultClient)
	configure(t, m, f.base, plugin.Values{"mode": "cards", "cards": []any{"Test Card"}})
	w := plugin.WidgetRequest{Widget: "nope", Layout: layout(300, 300)}
	img := render.NewCanvas(300, 300, 4)
	if err := m.Render(&plugin.Request{Version: 12}, w, img); err == nil {
		t.Fatal("Render accepted an unknown widget")
	}
}

func TestRandomPickIsStableAcrossRestart(t *testing.T) {
	f := newFake(t)
	m := newMagic(http.DefaultClient)
	configure(t, m, f.base, plugin.Values{"mode": "random"})
	w := plugin.WidgetRequest{Widget: "card", Args: map[string]any{"seed": "a"}, Layout: layout(400, 300)}
	prepare(t, m, "de", w)
	if f.random != 1 {
		t.Fatalf("first Prepare made %d random requests, want 1", f.random)
	}
	state := m.State()
	if len(state) == 0 {
		t.Fatal("the random pick did not reach the state")
	}

	second := newMagic(http.DefaultClient)
	configure(t, second, f.base, plugin.Values{"mode": "random"})
	if err := second.LoadState(state, nil); err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	prepare(t, second, "de", w)
	if f.random != 1 {
		t.Fatalf("a restart fetched again: %d random requests", f.random)
	}
}

func TestRandomQueryUsesTheLanguage(t *testing.T) {
	f := newFake(t)
	m := newMagic(http.DefaultClient)
	configure(t, m, f.base, plugin.Values{"mode": "random"})
	w := plugin.WidgetRequest{Widget: "card", Args: map[string]any{"seed": "a"}, Layout: layout(400, 300)}
	prepare(t, m, "de", w)
	prepare(t, m, "en", w)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.queries) < 2 {
		t.Fatalf("only %d queries", len(f.queries))
	}
	if !strings.Contains(f.queries[0], "lang:de") || !strings.Contains(f.queries[1], "lang:en") {
		t.Fatalf("queries do not name the language: %q", f.queries)
	}
}

func TestFiltersBuildTheQuery(t *testing.T) {
	f := newFake(t)
	m := newMagic(http.DefaultClient)
	configure(t, m, f.base, plugin.Values{
		"mode": "random", "formats": []any{"modern"}, "rarities": []any{"rare"},
		"types": []any{"creature"}, "sets": []any{"RIX"},
	})
	w := plugin.WidgetRequest{Widget: "card", Args: map[string]any{"seed": "a"}, Layout: layout(400, 300)}
	prepare(t, m, "en", w)
	f.mu.Lock()
	q := f.queries[0]
	f.mu.Unlock()
	for _, part := range []string{"game:paper", "-is:funny", "f:modern", "r:rare", "t:creature", "s:rix", "lang:en"} {
		if !strings.Contains(q, part) {
			t.Errorf("query %q lacks %q", q, part)
		}
	}
}

func TestCardsPickIsStable(t *testing.T) {
	f := newFake(t)
	m := newMagic(http.DefaultClient)
	configure(t, m, f.base, plugin.Values{"mode": "cards", "cards": []any{"Alpha", "Beta", "Gamma"}})
	w := plugin.WidgetRequest{Widget: "card", Args: map[string]any{"seed": "a"}, Layout: layout(400, 300)}
	prepare(t, m, "en", w)
	first := m.current["a\x00en"].card.ID
	prepare(t, m, "en", w)
	if got := m.current["a\x00en"].card.ID; got != first {
		t.Fatalf("the pick changed from %q to %q", first, got)
	}
}

func TestSlotFollowsRotation(t *testing.T) {
	f := newFake(t)
	m := newMagic(http.DefaultClient)
	configure(t, m, f.base, plugin.Values{"mode": "random", "rotate": "24h"})
	t1 := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	if a, b := m.slot(t1), m.slot(t1.Add(6*time.Hour)); a != b {
		t.Fatalf("the slot changed within a day: %d != %d", a, b)
	}
	if a, b := m.slot(t1), m.slot(t1.Add(25*time.Hour)); a == b {
		t.Fatal("the slot did not change after a day")
	}
}

func TestCacheLastsOneRotation(t *testing.T) {
	f := newFake(t)
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	m := newMagic(http.DefaultClient)
	m.now = func() time.Time { return now }
	configure(t, m, f.base, plugin.Values{"mode": "random"})
	w := plugin.WidgetRequest{Widget: "card", Args: map[string]any{"seed": "a"}, Layout: layout(400, 300)}
	prepare(t, m, "de", w)
	prepare(t, m, "de", w)
	if f.random != 1 {
		t.Fatalf("a second render in the same rotation fetched again: %d random requests", f.random)
	}
	now = now.Add(25 * time.Hour)
	prepare(t, m, "de", w)
	if f.random != 2 {
		t.Fatalf("a new rotation reused the old pick: %d random requests", f.random)
	}
}

func TestListCacheLastsOneRotation(t *testing.T) {
	f := newFake(t)
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	m := newMagic(http.DefaultClient)
	m.now = func() time.Time { return now }
	configure(t, m, f.base, plugin.Values{"mode": "cards", "cards": []any{"Test Card"}})
	w := plugin.WidgetRequest{Widget: "card", Args: map[string]any{"seed": "a"}, Layout: layout(400, 300)}
	prepare(t, m, "en", w)
	prepare(t, m, "en", w)
	if f.search != 1 {
		t.Fatalf("a second render in the same rotation resolved the name again: %d searches", f.search)
	}
	now = now.Add(25 * time.Hour)
	prepare(t, m, "en", w)
	if f.search != 2 {
		t.Fatalf("a new rotation kept the old card: %d searches", f.search)
	}
}

func TestConfigureRejects(t *testing.T) {
	f := newFake(t)
	for name, cfg := range map[string]plugin.Values{
		"cards without a list": {"mode": "cards"},
		"random with cards":    {"mode": "random", "cards": []any{"A"}},
		"short rotation":       {"mode": "random", "rotate": "5m"},
		"bad set code":         {"mode": "random", "sets": []any{"r ix"}},
		"filter in cards mode": {"mode": "cards", "cards": []any{"A"}, "formats": []any{"modern"}},
		"unknown key":          {"mode": "random", "nope": true},
		"bad mode":             {"mode": "fixed"},
	} {
		m := newMagic(http.DefaultClient)
		cfg["base"] = f.base
		if err := m.Configure(cfg, &plugin.Request{Version: 12}); err == nil {
			t.Errorf("%s: Configure accepted the config", name)
		}
	}
}

func TestSetListNormalizes(t *testing.T) {
	got, err := setList([]any{"RIX", " fdn "})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "rix,fdn" {
		t.Fatalf("setList = %v", got)
	}
}

func TestCardURLsForDoubleFacedCards(t *testing.T) {
	raw := `{"id":"x","name":"A // B","card_faces":[{"name":"A","mana_cost":"{1}{U}","image_uris":{"normal":"n","art_crop":"a"}}]}`
	var c card
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(err)
	}
	s := c.shown("en")
	if s.name != "A" || s.mana != "{1}{U}" {
		t.Fatalf("shown = %+v, want the front face", s)
	}
}
