package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
	xdraw "golang.org/x/image/draw"
)

// fake is a small Scryfall stand-in.
type fake struct {
	base string

	mu       sync.Mutex
	random   int
	search   int
	card     int
	images   int
	scanSize image.Point // the size of the card scan, zero = 63x88
	artSize  image.Point // the size of the art crop, zero = 160x90
	queries  []string
	cardName string
}

// picture counts one picture download and returns its size.
func (f *fake) picture(size image.Point, w, h int) (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.images++
	if size.X > 0 && size.Y > 0 {
		return size.X, size.Y
	}
	return w, h
}

// pictures returns the number of picture downloads so far.
func (f *fake) pictures() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.images
}

// setSizes sets the picture sizes the mock serves.
func (f *fake) setSizes(scan, art image.Point) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scanSize, f.artSize = scan, art
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/card.png":
		w.Header().Set("Content-Type", "image/png")
		png.Encode(w, cardPNG(f.picture(f.scanSize, 63, 88)))
	case r.URL.Path == "/art.png":
		w.Header().Set("Content-Type", "image/png")
		png.Encode(w, cardPNG(f.picture(f.artSize, 160, 90)))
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

func TestMaxAgeEndsWithTheRotation(t *testing.T) {
	f := newFake(t)
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	m := newMagic(http.DefaultClient)
	m.now = func() time.Time { return now }
	configure(t, m, f.base, plugin.Values{"mode": "random", "rotate": "24h"})

	// Europe/Berlin is one hour ahead in December, so the slot ends at local
	// midnight, 13 hours after 10:00 UTC.
	age := m.MaxAge(&plugin.Request{Now: now})
	if age != 13*time.Hour {
		t.Fatalf("MaxAge = %v, want 13h", age)
	}
	if got, want := m.slot(now.Add(age)), m.slot(now)+1; got != want {
		t.Errorf("MaxAge ends in slot %d, want %d", got, want)
	}

	// The last minute of the slot keeps the one-minute floor.
	late := time.Date(2026, 12, 13, 22, 59, 30, 0, time.UTC)
	if got := m.MaxAge(&plugin.Request{Now: late}); got != time.Minute {
		t.Errorf("MaxAge at the end of the slot = %v, want 1m", got)
	}
	// Without a request clock the plugin's own clock counts.
	m.now = func() time.Time { return late }
	if got := m.MaxAge(&plugin.Request{}); got != time.Minute {
		t.Errorf("MaxAge without req.Now = %v, want 1m", got)
	}

	// The change hint is the exact slot boundary, not raised to the one-minute
	// cache floor (ADR 0265).
	w := plugin.WidgetRequest{Widget: "card"}
	if got := m.NextChange(&plugin.Request{Now: now}, w); !got.Equal(now.Add(13 * time.Hour)) {
		t.Errorf("NextChange = %v, want %v", got, now.Add(13*time.Hour))
	}
	if got := m.NextChange(&plugin.Request{Now: late}, w); !got.Equal(time.Date(2026, 12, 13, 23, 0, 0, 0, time.UTC)) {
		t.Errorf("NextChange at the end of the slot = %v, want 23:00 UTC", got)
	}
}

func TestPrepareStoresASmallCopy(t *testing.T) {
	f := newFake(t)
	f.setSizes(image.Pt(488, 680), image.Pt(626, 457))
	m := newMagic(http.DefaultClient)
	configure(t, m, f.base, plugin.Values{"mode": "cards", "cards": []any{"Test Card"}})
	args := map[string]any{"seed": "a"}
	prepare(t, m, "en",
		plugin.WidgetRequest{Widget: "card", Args: args, Layout: layout(200, 300)},
		plugin.WidgetRequest{Widget: "panel", Args: args, Layout: layout(200, 300)})

	c := m.current["a\x00en"].card
	if c.scan == nil || c.scan.img == nil {
		t.Fatal("the scan is missing")
	}
	b := c.scan.img.Bounds()
	if b.Dx() > 200 || b.Dy() > 300 {
		t.Errorf("the scan copy is %dx%d, larger than the 200x300 cell", b.Dx(), b.Dy())
	}
	if b.Dx() != 200 {
		t.Errorf("the scan copy is %dx%d, want the cell width", b.Dx(), b.Dy())
	}
	if got, want := float64(b.Dx())/float64(b.Dy()), 488.0/680.0; math.Abs(got-want) > 0.01 {
		t.Errorf("the scan copy keeps the ratio %.3f, want %.3f", got, want)
	}

	if c.art == nil || c.art.img == nil {
		t.Fatal("the art is missing")
	}
	a := c.art.img.Bounds()
	if a.Dx() > 200 || a.Dy() > 300 {
		t.Errorf("the art copy is %dx%d, larger than the 200x300 cell", a.Dx(), a.Dy())
	}
	if got, want := float64(a.Dx())/float64(a.Dy()), 626.0/457.0; math.Abs(got-want) > 0.02 {
		t.Errorf("the art copy keeps the ratio %.3f, want %.3f", got, want)
	}
}

func TestPrepareFetchesALargerCopyForALargerCell(t *testing.T) {
	f := newFake(t)
	f.setSizes(image.Pt(488, 680), image.Point{})
	m := newMagic(http.DefaultClient)
	configure(t, m, f.base, plugin.Values{"mode": "cards", "cards": []any{"Test Card"}})
	args := map[string]any{"seed": "a"}
	card := func(w, h int) plugin.WidgetRequest {
		return plugin.WidgetRequest{Widget: "card", Args: args, Layout: layout(w, h)}
	}

	prepare(t, m, "en", card(200, 300))
	c := m.current["a\x00en"].card
	small := c.scan.img.Bounds()
	fetched := f.pictures()

	// A cell that fits the stored copy keeps it.
	prepare(t, m, "en", card(100, 150))
	if got := f.pictures(); got != fetched {
		t.Fatalf("a smaller cell fetched again: %d pictures", got)
	}
	if got := c.scan.img.Bounds(); got != small {
		t.Fatalf("a smaller cell replaced the copy: %v != %v", got, small)
	}

	// A larger cell fetches the picture again and stores the larger copy.
	prepare(t, m, "en", card(400, 600))
	if got := f.pictures(); got != fetched+1 {
		t.Fatalf("a larger cell fetched %d pictures, want %d", got, fetched+1)
	}
	big := c.scan.img.Bounds()
	if big.Dx() <= small.Dx() || big.Dy() <= small.Dy() {
		t.Fatalf("the copy did not grow: %v <= %v", big, small)
	}
	if big.Dx() > 400 || big.Dy() > 600 {
		t.Fatalf("the copy %v is larger than the 400x600 cell", big)
	}

	// A cell beyond the download never enlarges the source.
	prepare(t, m, "en", card(1000, 1400))
	if got := c.scan.img.Bounds(); got.Dx() != 488 || got.Dy() != 680 {
		t.Fatalf("the copy is %v, want the 488x680 source", got)
	}
}

func TestDrawCoverFillsTheDestination(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 300, 300))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.Gray{0}), image.Point{}, draw.Src)
	for _, r := range []image.Rectangle{image.Rect(20, 10, 140, 90), image.Rect(20, 5, 100, 145)} {
		img := render.NewCanvas(200, 160, 4)
		white := img.ColorIndexAt(0, 0)
		drawCover(img, r, src, 4)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if img.ColorIndexAt(x, y) == white {
					t.Fatalf("%v: the destination pixel %d,%d stayed empty", r, x, y)
				}
			}
		}
		if img.ColorIndexAt(r.Max.X, r.Min.Y) != white {
			t.Errorf("%v: drawCover painted outside the destination", r)
		}
	}
}

func TestDrawCoverShowsTheCentre(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 300, 300))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(src, image.Rect(0, 120, 300, 180), image.NewUniform(color.Black), image.Point{}, draw.Src)

	img := render.NewCanvas(100, 50, 4)
	white := img.ColorIndexAt(0, 0)
	drawCover(img, img.Bounds(), src, 4)

	// The black band covers the centre rows of the source, so the middle of
	// the destination shows it. A crop from the top left moves the band to the
	// bottom edge and leaves the middle white.
	for x := 0; x < 100; x++ {
		if img.ColorIndexAt(x, 25) == white {
			t.Fatalf("the destination row 25 is white at x=%d, want the centre band", x)
		}
		if img.ColorIndexAt(x, 2) != white || img.ColorIndexAt(x, 47) != white {
			t.Fatalf("the destination edge at x=%d is dark, want white", x)
		}
	}
}

func TestInterpolatorFollowsTheDirection(t *testing.T) {
	for _, tc := range []struct {
		scale float64
		want  xdraw.Scaler
	}{
		{0.25, xdraw.ApproxBiLinear},
		{0.5, xdraw.ApproxBiLinear},
		{1, xdraw.ApproxBiLinear},
		{1.5, xdraw.CatmullRom},
		{2, xdraw.CatmullRom},
	} {
		if got := interpolator(tc.scale); got != tc.want {
			t.Errorf("interpolator(%v) = %T, want %T", tc.scale, got, tc.want)
		}
	}
}

func TestDrawScanAndDrawCoverUseTheInterpolator(t *testing.T) {
	var scales []float64
	orig := interpolator
	interpolator = func(scale float64) xdraw.Scaler {
		scales = append(scales, scale)
		return orig(scale)
	}
	t.Cleanup(func() { interpolator = orig })

	img := render.NewCanvas(200, 200, 4)
	if err := drawScan(img, &card{scan: &picture{img: cardPNG(400, 400)}}); err != nil {
		t.Fatalf("drawScan: %v", err)
	}
	drawCover(img, image.Rect(0, 0, 200, 100), cardPNG(400, 400), 4)
	drawCover(img, image.Rect(0, 0, 200, 100), cardPNG(100, 50), 4)

	want := []float64{0.5, 0.5, 2}
	if len(scales) != len(want) {
		t.Fatalf("the drawing paths asked the interpolator %d times, want %d: %v", len(scales), len(want), scales)
	}
	for i, scale := range want {
		if scales[i] != scale {
			t.Errorf("call %d used the scale %v, want %v", i, scales[i], scale)
		}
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
