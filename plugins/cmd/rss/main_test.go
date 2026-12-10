package main

import (
	"context"
	"errors"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/design"
	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseRSS2(t *testing.T) {
	entries, err := parseFeed(fixture(t, "rss2.xml"), "Example")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3", len(entries))
	}
	if entries[0].ID != "urn:2" || entries[1].ID != "urn:1" {
		t.Errorf("order: got %q, %q", entries[0].ID, entries[1].ID)
	}
	if entries[1].Title != "First & best" {
		t.Errorf("CDATA title: %q", entries[1].Title)
	}
	if want := "A summary with & an entity."; entries[1].Summary != want {
		t.Errorf("summary: %q, want %q", entries[1].Summary, want)
	}
	if want := "Plain HTML body"; entries[0].Summary != want {
		t.Errorf("html summary: %q, want %q", entries[0].Summary, want)
	}
	if !entries[2].Time.IsZero() {
		t.Errorf("entry without a date got %v", entries[2].Time)
	}
	if got := entries[1].Time.UTC().Format(time.RFC3339); got != "2026-11-10T07:30:00Z" {
		t.Errorf("pubDate: %s", got)
	}
	if entries[0].Source != "Example" {
		t.Errorf("source: %q", entries[0].Source)
	}
}

func TestParseAtom(t *testing.T) {
	entries, err := parseFeed(fixture(t, "atom.xml"), "Atom")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	if entries[0].Title != "Content only" {
		t.Errorf("newest first: %q", entries[0].Title)
	}
	if entries[0].Summary != "The content" {
		t.Errorf("content falls back to summary: %q", entries[0].Summary)
	}
	if entries[0].Link != "https://example.org/a2" {
		t.Errorf("link: %q", entries[0].Link)
	}
	if entries[1].Title != "Atom title" || entries[1].Summary != "Short summary" {
		t.Errorf("html title/summary: %q / %q", entries[1].Title, entries[1].Summary)
	}
	if entries[1].Link != "https://example.org/a1" {
		t.Errorf("alternate link: %q", entries[1].Link)
	}
	if got := entries[1].Time.UTC().Format(time.RFC3339); got != "2026-11-10T10:00:00Z" {
		t.Errorf("published: %s", got)
	}
}

func TestParseRDF(t *testing.T) {
	entries, err := parseFeed(fixture(t, "rdf.xml"), "RDF")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	if entries[0].Title != "RDF two" {
		t.Errorf("dc:date order: newest is %q", entries[0].Title)
	}
	if got := entries[0].Time.UTC().Format(time.RFC3339); got != "2026-11-10T12:00:00Z" {
		t.Errorf("dc:date: %s", got)
	}
}

func TestParseLatin1(t *testing.T) {
	entries, err := parseFeed(fixture(t, "latin1.xml"), "Latin")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	if want := "Grüße aus Münster"; entries[0].Title != want {
		t.Errorf("title: %q, want %q", entries[0].Title, want)
	}
}

func TestParseFeedRejectsGarbage(t *testing.T) {
	if _, err := parseFeed([]byte("not xml"), "x"); err == nil {
		t.Fatal("want an error for a broken document")
	}
	if _, err := parseFeed([]byte(`<?xml version="1.0"?><rss><channel><title>t</title></channel></rss>`), "x"); err != nil {
		t.Fatalf("empty feed: %v", err)
	}
}

func TestParseFeeds(t *testing.T) {
	feeds, err := parseFeeds([]any{
		map[string]any{"name": "Alpha", "url": "https://alpha.example/feed"},
		"https://www.beta.example/rss",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(feeds) != 2 || feeds[0].Name != "Alpha" || feeds[1].Name != "beta.example" {
		t.Fatalf("feeds: %+v", feeds)
	}

	cases := []struct {
		name string
		in   any
	}{
		{"empty", []any{}},
		{"not a list", "https://example.org/feed"},
		{"missing url", []any{map[string]any{"name": "A"}}},
		{"bad scheme", []any{map[string]any{"name": "A", "url": "ftp://example.org/f"}}},
		{"unknown key", []any{map[string]any{"name": "A", "url": "https://example.org/f", "token": "x"}}},
		{"duplicate", []any{
			map[string]any{"name": "A", "url": "https://one.example/f"},
			map[string]any{"name": "A", "url": "https://two.example/f"},
		}},
	}
	for _, c := range cases {
		if _, err := parseFeeds(c.in); err == nil {
			t.Errorf("%s: want an error", c.name)
		}
	}
}

const rssOne = `<?xml version="1.0"?><rss version="2.0"><channel><title>t</title>
<item><title>One</title><link>https://example.org/1</link><guid>1</guid>
<pubDate>Mon, 10 Nov 2026 08:00:00 +0000</pubDate></item></channel></rss>`

const rssTwo = `<?xml version="1.0"?><rss version="2.0"><channel><title>t</title>
<item><title>One</title><link>https://example.org/1</link><guid>1</guid>
<pubDate>Mon, 10 Nov 2026 08:00:00 +0000</pubDate></item>
<item><title>Two</title><link>https://example.org/2</link><guid>2</guid>
<pubDate>Mon, 10 Nov 2026 09:00:00 +0000</pubDate></item></channel></rss>`

func TestFetchIsConditional(t *testing.T) {
	var bodies = []string{rssOne, rssTwo}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := min(calls, len(bodies)-1)
		etag := `"v` + string(rune('1'+i)) + `"`
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		io.WriteString(w, bodies[i])
	}))
	defer srv.Close()

	p := &rss{client: srv.Client()}
	fd := &feedData{spec: feedSpec{Name: "A", URL: srv.URL}}
	if err := p.fetch(context.Background(), fd); err != nil {
		t.Fatal(err)
	}
	if len(fd.entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(fd.entries))
	}

	calls = 1
	if err := p.fetch(context.Background(), fd); err != nil {
		t.Fatal(err)
	}
	if len(fd.entries) != 2 {
		t.Fatalf("changed feed: got %d entries, want 2", len(fd.entries))
	}

	// The same validators now answer 304, so the entries stay.
	if err := p.fetch(context.Background(), fd); err != nil {
		t.Fatal(err)
	}
	if len(fd.entries) != 2 {
		t.Fatalf("304 dropped entries: %d", len(fd.entries))
	}
}

func TestFetchKeepsEntriesOnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, rssOne)
	}))
	p := &rss{client: srv.Client()}
	fd := &feedData{spec: feedSpec{Name: "A", URL: srv.URL}}
	if err := p.fetch(context.Background(), fd); err != nil {
		t.Fatal(err)
	}
	srv.Close() // the next fetch fails
	if err := p.fetch(context.Background(), fd); err == nil {
		t.Fatal("want an error after the server closed")
	}
	if len(fd.entries) != 1 {
		t.Fatalf("a failed fetch dropped the entries")
	}
}

func TestReloadReportsChanges(t *testing.T) {
	bodies := []string{rssOne, rssOne, rssTwo}
	call := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := min(call, len(bodies)-1)
		io.WriteString(w, bodies[i])
	}))
	defer srv.Close()

	p := &rss{client: srv.Client(), refresh: time.Minute, feeds: []feedSpec{{Name: "A", URL: srv.URL}}}
	if changed, failed := p.reload(context.Background()); !changed || failed {
		t.Fatalf("first load: changed=%v failed=%v", changed, failed)
	}
	call = 1
	if changed, failed := p.reload(context.Background()); changed || failed {
		t.Fatalf("unchanged reload: changed=%v failed=%v", changed, failed)
	}
	call = 2
	if changed, _ := p.reload(context.Background()); !changed {
		t.Fatal("a new entry did not report a change")
	}
}

func TestSnapshotSelectsFeeds(t *testing.T) {
	data := []*feedData{
		{spec: feedSpec{Name: "A"}, entries: []entry{
			{Source: "A", Title: "old", Time: time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)},
		}},
		{spec: feedSpec{Name: "B"}, err: errors.New("boom")},
	}
	snap := buildSnapshot(data)

	all, err := snap.entries("all")
	if err != nil || len(all) != 1 {
		t.Fatalf("all: %v %v", all, err)
	}
	if got, err := snap.entries("A"); err != nil || len(got) != 1 {
		t.Fatalf("A: %v %v", got, err)
	}
	if _, err := snap.entries("B"); err == nil {
		t.Error("a failed feed without entries must report its error")
	}
	if _, err := snap.entries("nope"); err == nil {
		t.Error("an unknown feed must be an error")
	}
}

func testPlugin(t *testing.T) *rss {
	t.Helper()
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	entries := []entry{
		{Source: "A", Title: "Bundestag beschließt Reform des Klimageldes", Summary: "Die Entlastung soll ab Januar ausgezahlt werden.", ID: "1", Time: now.Add(-12 * time.Minute)},
		{Source: "A", Title: "Tarifrunde vertagt", ID: "2", Time: now.Add(-3 * time.Hour)},
		{Source: "B", Title: "Linux 6.14 freigegeben", ID: "3", Time: now.Add(-26 * time.Hour)},
	}
	return &rss{
		feeds:   []feedSpec{{Name: "A"}, {Name: "B"}},
		refresh: time.Minute,
		snap: snapshot{
			merged: sortEntries(entries),
			byFeed: map[string][]entry{"A": entries[:2], "B": entries[2:]},
			errs:   map[string]error{},
		},
	}
}

func renderWidget(t *testing.T, p *rss, w plugin.WidgetRequest, width, height, levels int) *image.Paletted {
	t.Helper()
	req := &plugin.Request{
		Version: plugin.Version, Action: plugin.ActionRender,
		Now: time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC), Language: "de", Timezone: "Europe/Berlin",
		Levels: levels,
	}
	img := render.NewCanvas(width, height, levels)
	if err := p.Render(req, w, img); err != nil {
		t.Fatal(err)
	}
	return img
}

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

func TestRenderFeed(t *testing.T) {
	p := testPlugin(t)
	for _, levels := range []int{4, 16} {
		img := renderWidget(t, p, plugin.WidgetRequest{
			Widget: "feed", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 240}, PaddingPx: 8, RulePx: 1, BodyPx: 20},
			Args: map[string]any{"feed": "all", "summary": true},
		}, 800, 240, levels)
		if ink(img) == 0 {
			t.Fatalf("%d levels: drew nothing", levels)
		}
	}

	// A two-level canvas must not lose its secondary text.
	req := &plugin.Request{Version: plugin.Version, Now: time.Now(), Language: "en"}
	mono := render.NewCanvas(400, 200, 2)
	if err := p.Render(req, plugin.WidgetRequest{
		Widget: "feed", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 200}, PaddingPx: 6, RulePx: 1, BodyPx: 18},
		Args: map[string]any{"feed": "A", "summary": true},
	}, mono); err != nil {
		t.Fatal(err)
	}
	if ink(mono) == 0 {
		t.Fatal("mono: drew nothing")
	}
}

func TestRenderUnknownFeed(t *testing.T) {
	p := testPlugin(t)
	img := render.NewCanvas(400, 200, 4)
	err := p.Render(&plugin.Request{Version: plugin.Version, Language: "de"}, plugin.WidgetRequest{
		Widget: "feed", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 200}, PaddingPx: 4, BodyPx: 16},
		Args: map[string]any{"feed": "nope"},
	}, img)
	if err == nil || !strings.Contains(err.Error(), "unknown feed") {
		t.Fatalf("got %v", err)
	}
}

func TestRenderHeadline(t *testing.T) {
	p := testPlugin(t)
	img := renderWidget(t, p, plugin.WidgetRequest{
		Widget: "headline", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 800, Height: 320}, PaddingPx: 8, RulePx: 1, BodyPx: 20},
		Args: map[string]any{"feed": "A"},
	}, 800, 320, 4)
	if ink(img) == 0 {
		t.Fatal("drew nothing")
	}

	// Too small for the summary, but the title still has to appear.
	small := renderWidget(t, p, plugin.WidgetRequest{
		Widget: "headline", Layout: plugin.Layout{Cell: plugin.CellSize{Width: 200, Height: 60}, PaddingPx: 4, BodyPx: 16},
	}, 200, 60, 4)
	if ink(small) == 0 {
		t.Fatal("small headline drew nothing")
	}
}

func TestValues(t *testing.T) {
	p := testPlugin(t)
	req := &plugin.Request{Now: time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC), Language: "de",
		Values: []string{"headline", "source", "summary", "published", "entries"}}
	p.req = req
	values, err := p.Values(req)
	if err != nil {
		t.Fatal(err)
	}
	if v := values["headline"]; v.Text == nil || *v.Text != "Bundestag beschließt Reform des Klimageldes" {
		t.Fatalf("headline = %+v", v)
	}
	if v := values["source"]; v.Text == nil || *v.Text != "A" {
		t.Fatalf("source = %+v", v)
	}
	if v := values["summary"]; v.Text == nil || *v.Text != "Die Entlastung soll ab Januar ausgezahlt werden." {
		t.Fatalf("summary = %+v", v)
	}
	if v := values["published"]; v.Timestamp == nil || *v.Timestamp != "2026-11-11T11:48:00Z" {
		t.Fatalf("published = %+v", v)
	}
	if v := values["entries"]; v.Text == nil {
		t.Fatalf("entries = %+v", v)
	} else {
		lines := strings.Split(*v.Text, "\n")
		if len(lines) != 3 {
			t.Fatalf("entries lines = %q", lines)
		}
		if !strings.HasPrefix(lines[0], "12m A: Bundestag") || !strings.Contains(lines[2], "B: Linux") {
			t.Fatalf("entries lines = %q", lines)
		}
	}
	if _, err := p.Values(&plugin.Request{Values: []string{"nope"}}); !errors.Is(err, plugin.ErrUnknownValue) {
		t.Fatalf("unknown value: %v", err)
	}
}

func TestRelativeTime(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, loc)
	cases := []struct {
		at   time.Time
		lang string
		want string
	}{
		{now.Add(-30 * time.Second), "de", "gerade eben"},
		{now.Add(-12 * time.Minute), "de", "vor 12 Min"},
		{now.Add(-12 * time.Minute), "en", "12 min ago"},
		{now.Add(-5 * time.Hour), "de", "vor 5 Std"},
		{time.Date(2026, 11, 10, 22, 0, 0, 0, loc), "de", "gestern"},
		{time.Date(2026, 11, 9, 10, 0, 0, 0, loc), "de", "Mo"},
		{time.Date(2026, 11, 9, 10, 0, 0, 0, loc), "en", "Mon"},
		{time.Date(2026, 10, 2, 10, 0, 0, 0, loc), "de", "02.10."},
		{time.Time{}, "de", ""},
	}
	for _, c := range cases {
		req := &plugin.Request{Language: c.lang, Timezone: "Europe/Berlin", Now: now}
		if got := relativeTime(c.at, now, req); got != c.want {
			t.Errorf("%v %s: got %q, want %q", c.at, c.lang, got, c.want)
		}
	}
}

func TestTimeModeRejectsUnknown(t *testing.T) {
	_, err := timeMode(plugin.WidgetRequest{Widget: "feed", Args: map[string]any{"time": "soon"}})
	if err == nil {
		t.Fatal("want an error")
	}
}

// A cell the padding eats up is reported for both widgets, so Paperboy draws
// its notice instead of an empty cell.
func TestTooSmallCell(t *testing.T) {
	p := testPlugin(t)
	req := &plugin.Request{Version: plugin.Version, Now: time.Now(), Language: "de", Levels: 2}
	layout := plugin.Layout{PaddingPx: 8, RulePx: 1, BodyPx: 20, Cell: plugin.CellSize{Width: 10, Height: 10}}
	for _, name := range []string{"feed", "headline"} {
		err := p.Render(req, plugin.WidgetRequest{Widget: name, Layout: layout},
			render.NewCanvas(10, 10, 2))
		if !errors.Is(err, plugin.ErrTooSmall) {
			t.Errorf("%s in a 10x10 cell: error = %v, want ErrTooSmall", name, err)
		}
	}
}

// feedRules counts the horizontal rules that span the inner width. One rule
// separates two feed rows.
func feedRules(img *image.Paletted, inner image.Rectangle) int {
	white := uint8(len(img.Palette) - 1)
	rules, band := 0, false
	for y := inner.Min.Y; y < inner.Max.Y; y++ {
		dark := 0
		for x := inner.Min.X; x < inner.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				dark++
			}
		}
		full := dark >= inner.Dx()-1
		if full && !band {
			rules++
		}
		band = full
	}
	return rules
}

// inkBands returns the first row and the height of every band of ink rows
// inside inner.
func inkBands(img *image.Paletted, inner image.Rectangle) [][2]int {
	white := uint8(len(img.Palette) - 1)
	var bands [][2]int
	start := -1
	for y := inner.Min.Y; y < inner.Max.Y; y++ {
		dark := false
		for x := inner.Min.X; x < inner.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				dark = true
				break
			}
		}
		if dark && start < 0 {
			start = y
		}
		if !dark && start >= 0 {
			bands = append(bands, [2]int{start, y - start})
			start = -1
		}
	}
	if start >= 0 {
		bands = append(bands, [2]int{start, inner.Max.Y - start})
	}
	return bands
}

// lineInk reports whether a title line leaves ink in the band above its
// baseline. The band sits below the descenders of the line above, so a line
// that is not drawn leaves it empty.
func lineInk(img *image.Paletted, x0, x1, baseline int, size float64) bool {
	white := uint8(len(img.Palette) - 1)
	top := max(baseline-int(size*0.6), 0)
	for y := top; y < baseline && y < img.Rect.Max.Y; y++ {
		for x := x0; x < x1; x++ {
			if img.ColorIndexAt(x, y) != white {
				return true
			}
		}
	}
	return false
}

// TestFeedMetaLineFollowsTheBody pins the meta line's ink position in one
// feed row at 100 % and 200 %. The meta line sits one Tiny step below the
// title: its top ink is 19 px below the title's top ink at 100 % and 38 px at
// 200 %. The former 25 px step failed the doubling.
func TestFeedMetaLineFollowsTheBody(t *testing.T) {
	p := testPlugin(t)
	var drops []int
	for _, pn := range []struct {
		name          string
		width, height int
		body          float64
		pad           int
	}{
		{"100 %", 800, 480, 16, 8},
		{"200 %", 1600, 960, 32, 16},
	} {
		inner := image.Rect(0, 0, pn.width, pn.height).Inset(pn.pad)
		img := renderWidget(t, p, plugin.WidgetRequest{
			Widget: "feed",
			Layout: plugin.Layout{Cell: plugin.CellSize{Width: pn.width, Height: pn.height}, PaddingPx: pn.pad, RulePx: 1, BodyPx: pn.body},
			Args:   map[string]any{"feed": "all", "limit": 1, "time": "none"},
		}, pn.width, pn.height, 4)
		bands := inkBands(img, inner)
		if len(bands) != 2 {
			t.Fatalf("%s: %d ink bands, want the title and the meta line: %v", pn.name, len(bands), bands)
		}
		drops = append(drops, bands[1][0]-bands[0][0])
	}
	if drops[0] != 19 || drops[1] != 38 {
		t.Errorf("meta line below the title at %v px, want [19 38]", drops)
	}
}

// TestFeedUsesTheDisplayRowRole keeps a long title at the display type's row
// size and shortens it instead of shrinking the text (ADR 0218).
func TestFeedUsesTheDisplayRowRole(t *testing.T) {
	p := testPlugin(t)
	inner := image.Rect(0, 0, 300, 200).Inset(4)
	draw := func(role float64) *image.Paletted {
		return renderWidget(t, p, plugin.WidgetRequest{
			Widget: "feed",
			Layout: plugin.Layout{Cell: plugin.CellSize{Width: 300, Height: 200},
				PaddingPx: 4, RulePx: 1, BodyPx: 48, RowPx: role},
			Args: map[string]any{"feed": "all", "limit": 1, "time": "none"},
		}, 300, 200, 4)
	}
	small, large := inkBands(draw(33.6), inner), inkBands(draw(48), inner)
	if len(small) == 0 || len(large) == 0 {
		t.Fatalf("bands: small %v, large %v", small, large)
	}
	if small[0][1] >= large[0][1] {
		t.Errorf("title ink %d px at 33.6 and %d px at 48, want the larger role", small[0][1], large[0][1])
	}
}

// TestHeadlineFourLinesAt189 renders a real headline cell at 100 % and 200 %.
// The 100 % cell is 197 px high with 4 px padding, so 189 px remain; at 200 %
// it is 394 px with 9 px padding, so 376 px remain. The meta line leaves 175
// and 347 px for a long title. The title must take four lines at both scales;
// the old 1.05 pitch dropped the fourth line at 200 %.
func TestHeadlineFourLinesAt189(t *testing.T) {
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	title := strings.Repeat("Bundestag beschließt Reform des Klimageldes ", 3)
	e := entry{Source: "A", Title: title, ID: "1", Time: now.Add(-12 * time.Minute)}
	p := &rss{
		feeds: []feedSpec{{Name: "A"}},
		snap: snapshot{
			merged: []entry{e},
			byFeed: map[string][]entry{"A": {e}},
			errs:   map[string]error{},
		},
	}
	cases := []struct {
		name          string
		width, height int
		pad           int
		body          float64
		room          int
	}{
		{"100 % on 800 × 197", 800, 197, 4, 16, 175},
		{"200 % on 1600 × 394", 1600, 394, 9, 32, 347},
	}
	var drawn []int
	var wrapped [][]string
	for _, tc := range cases {
		inner := image.Rect(0, 0, tc.width, tc.height).Inset(tc.pad)
		scale := design.NewScale(tc.body, inner.Dy())
		room := inner.Dy() - int(scale.Tiny*1.7)
		if room != tc.room {
			t.Fatalf("%s: room %d, want %d", tc.name, room, tc.room)
		}
		fit := fitHeadline(room, scale, false)
		if fit.maxLines != 4 {
			t.Errorf("%s: %d allowed lines, want 4", tc.name, fit.maxLines)
		}
		lines := wrapLines(title, fit.size, true, inner.Dx(), fit.maxLines)
		if len(lines) != 4 {
			t.Fatalf("%s: %d wrapped lines, want 4", tc.name, len(lines))
		}
		wrapped = append(wrapped, lines)

		img := renderWidget(t, p, plugin.WidgetRequest{
			Widget: "headline",
			Layout: plugin.Layout{Cell: plugin.CellSize{Width: tc.width, Height: tc.height}, PaddingPx: tc.pad, RulePx: 1, BodyPx: tc.body},
			Args:   map[string]any{"feed": "A", "summary": false},
		}, tc.width, tc.height, 2)
		top := inner.Min.Y + int(scale.Tiny*1.7)
		step := int(fit.size * headlineLead)
		n := 0
		for i := 1; i <= fit.maxLines; i++ {
			if lineInk(img, inner.Min.X, inner.Max.X, top+i*step, fit.size) {
				n++
			}
		}
		drawn = append(drawn, n)
	}
	if drawn[0] != 4 || drawn[1] != 4 {
		t.Errorf("drawn title lines %v, want [4 4]", drawn)
	}
	if strings.Join(wrapped[0], "\n") != strings.Join(wrapped[1], "\n") {
		t.Errorf("title lines at 100 %% %q and 200 %% %q", wrapped[0], wrapped[1])
	}
}

// TestLayoutParityAt100And200 renders the feed and the headline on 800 × 480
// at 100 % and on 1600 × 960 at 200 %. The feed shows every entry with its
// summary in both panels, and the headline title takes the same lines at twice
// the size.
func TestLayoutParityAt100And200(t *testing.T) {
	p := testPlugin(t)
	panels := []struct {
		name          string
		width, height int
		body          float64
		pad           int
	}{
		{"100 % on 800 × 480", 800, 480, 16, 8},
		{"200 % on 1600 × 960", 1600, 960, 32, 16},
	}

	type parity struct {
		rules int
		role  float64
		meta  int
		size  float64
		max   int
		lines []string
	}
	var got []parity
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	req := &plugin.Request{Now: now, Language: "de", Timezone: "Europe/Berlin"}
	for _, pn := range panels {
		inner := image.Rect(0, 0, pn.width, pn.height).Inset(pn.pad)
		scale := design.NewScale(pn.body, inner.Dy())
		layout := plugin.Layout{Cell: plugin.CellSize{Width: pn.width, Height: pn.height}, PaddingPx: pn.pad, RulePx: 1, BodyPx: pn.body}

		feed := renderWidget(t, p, plugin.WidgetRequest{Widget: "feed", Layout: layout,
			Args: map[string]any{"feed": "all", "summary": true}}, pn.width, pn.height, 2)
		if ink(feed) == 0 {
			t.Fatalf("%s: the feed drew nothing", pn.name)
		}
		rows := make([]design.Row, len(p.snap.merged))
		for i, e := range p.snap.merged {
			rows[i] = design.Row{Title: e.Title, TitleBold: true, Sub: e.Summary,
				Meta: p.entryMeta(e, now, "relative", req, true)}
		}
		st, ok := design.MeasureRows(inner, rows, scale, design.RowOptions{Rule: 1})
		if !ok {
			t.Fatalf("%s: the feed rows do not fit", pn.name)
		}

		room := inner.Dy() - int(scale.Tiny*1.7)
		headline := fitHeadline(room, scale, true)
		head := renderWidget(t, p, plugin.WidgetRequest{Widget: "headline", Layout: layout,
			Args: map[string]any{"feed": "A"}}, pn.width, pn.height, 2)
		if ink(head) == 0 {
			t.Fatalf("%s: the headline drew nothing", pn.name)
		}
		got = append(got, parity{
			rules: feedRules(feed, inner),
			role:  st.Role,
			meta:  st.MetaLines,
			size:  headline.size,
			max:   headline.maxLines,
			lines: wrapLines(p.snap.merged[0].Title, headline.size, true, inner.Dx(), headline.maxLines),
		})
	}

	small, large := got[0], got[1]
	// Three entries fill the cell at both scales, so two dividers separate
	// them. Every entry keeps its summary, and no title shrinks below the row
	// role.
	if small.rules != 2 || large.rules != small.rules {
		t.Errorf("feed rules %d at 100 %% and %d at 200 %%, want 2", small.rules, large.rules)
	}
	if small.role != 16 || large.role != 32 || small.meta != 2 || large.meta != 2 {
		t.Errorf("feed rows at %v/%d and %v/%d, want the body role and both meta lines", small.role, small.meta, large.role, large.meta)
	}
	if large.size != 2*small.size {
		t.Errorf("headline size %v at 100 %% and %v at 200 %%, want twice", small.size, large.size)
	}
	if small.max != 3 || large.max != small.max {
		t.Errorf("headline lines %d at 100 %% and %d at 200 %%, want 3", small.max, large.max)
	}
	if strings.Join(small.lines, "\n") != strings.Join(large.lines, "\n") {
		t.Errorf("headline title %q at 100 %% and %q at 200 %%", small.lines, large.lines)
	}
}
