// Command magic is a Paperboy plugin (ADR 0049) that shows a Magic: The
// Gathering card from Scryfall (https://scryfall.com, no API key). It offers
// two widgets that share one config: "card" draws the complete printed scan,
// "panel" draws a responsive card with name, mana cost, type line, rules text
// and power/toughness. Cards come either from a configured list, picked at
// random, or from a curated Scryfall search.
//
// The scan is downloaded at runtime and never stored on disk or in the
// repository. The cards belong to Wizards of the Coast.
//
//	plugins:
//	  magic:
//	    command: [magic]
//	    config:
//	      mode: cards
//	      cards: [Lightning Bolt, "Serra Angel"]
//	      rotate: 24h
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/maehld/paperboy/plugins/internal/imagelimit"
	"github.com/maehld/paperboy/sdk/plugin"
)

const (
	defaultBase = "https://api.scryfall.com"
	// Scryfall asks for at most 10 requests per second.
	minGap        = 100 * time.Millisecond
	maxJSONBytes  = 1 << 20
	maxImageBytes = 16 << 20
)

func main() {
	plugin.Serve(newMagic(&http.Client{Timeout: 20 * time.Second}))
}

// formats, rarities and types are the curated filters of the random mode.
var (
	formats  = []any{"standard", "pioneer", "modern", "legacy", "vintage", "commander", "pauper", "brawl", "historic", "explorer", "alchemy", "timeless", "oathbreaker", "premodern"}
	rarities = []any{"common", "uncommon", "rare", "mythic"}
	types    = []any{"creature", "instant", "sorcery", "artifact", "enchantment", "land", "planeswalker", "battle"}
)

var configKeys = map[string]plugin.Arg{
	"mode":     {Type: "string", Enum: []any{"cards", "random"}, Description: "cards picks from the list, random asks Scryfall (default: cards with a list, else random)"},
	"cards":    {Type: "list", Description: "card names or Scryfall ids; one is picked at random"},
	"rotate":   {Type: "duration", Default: "24h", Description: "how often the card changes, at least 1h"},
	"formats":  {Type: "list", Enum: formats, Description: "random mode: only cards legal in these formats"},
	"rarities": {Type: "list", Enum: rarities, Description: "random mode: only cards of these rarities"},
	"types":    {Type: "list", Enum: types, Description: "random mode: only cards of these types"},
	"sets":     {Type: "list", Description: "random mode: only cards from these set codes"},
	"base":     {Type: "string", Default: defaultBase, Description: "another Scryfall address"},
}

var seedArg = plugin.Arg{Type: "string", Description: "a label such as a device name; every seed picks its own card"}

var cardArgs = map[string]plugin.Arg{"seed": seedArg}

var panelArgs = map[string]plugin.Arg{
	"seed":   seedArg,
	"art":    {Type: "bool", Default: true, Description: "draw the card art when the cell has room"},
	"flavor": {Type: "bool", Default: true, Description: "draw the flavor text when the cell has room"},
}

// face is one side of a double-faced card.
type face struct {
	Name        string `json:"name"`
	PrintedName string `json:"printed_name"`
	Mana        string `json:"mana_cost"`
	Type        string `json:"type_line"`
	PrintedType string `json:"printed_type_line"`
	Text        string `json:"oracle_text"`
	PrintedText string `json:"printed_text"`
	Flavor      string `json:"flavor_text"`
	Power       string `json:"power"`
	Toughness   string `json:"toughness"`
	Loyalty     string `json:"loyalty"`
	ImageURIs   uris   `json:"image_uris"`
}

type uris struct {
	Normal  string `json:"normal"`
	ArtCrop string `json:"art_crop"`
}

// card is the part of a Scryfall card the widgets use.
type card struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	PrintedName string `json:"printed_name"`
	Mana        string `json:"mana_cost"`
	Type        string `json:"type_line"`
	PrintedType string `json:"printed_type_line"`
	Text        string `json:"oracle_text"`
	PrintedText string `json:"printed_text"`
	Flavor      string `json:"flavor_text"`
	Power       string `json:"power"`
	Toughness   string `json:"toughness"`
	Loyalty     string `json:"loyalty"`
	Rarity      string `json:"rarity"`
	Set         string `json:"set"`
	SetName     string `json:"set_name"`
	Number      string `json:"collector_number"`
	Artist      string `json:"artist"`
	Lang        string `json:"lang"`
	ImageURIs   uris   `json:"image_uris"`
	Faces       []face `json:"card_faces"`

	scan *picture // the complete printed card
	art  *picture // the art crop
}

// picture is a downloaded picture. The plugin keeps only a copy at the size of
// the largest cell that shows the card, so the decoded full picture does not
// stay in memory. src is the downloaded pixel size: a later request with a
// larger cell sees that the copy is too small and fetches the picture again.
type picture struct {
	img image.Image
	src image.Point
}

// need is the largest cell that shows one picture in a request.
type need struct {
	on  bool
	box image.Point
}

// grow widens the need to one more cell.
func (n *need) grow(w, h int) {
	if !n.on {
		*n = need{on: true, box: image.Pt(w, h)}
		return
	}
	n.box.X = max(n.box.X, w)
	n.box.Y = max(n.box.Y, h)
}

// loaded is what Prepare fetched for one seed of the running request.
type loaded struct {
	card *card
	err  error
}

// stash is the plugin state: the random pick per seed and language, valid for
// one rotation slot.
type stash struct {
	Slot  int64                        `json:"slot"`
	Picks map[string]map[string]string `json:"picks,omitempty"`
}

type magic struct {
	client *http.Client
	now    func() time.Time
	gap    time.Duration

	base   string
	mode   string // cards or random
	list   []string
	rotate time.Duration
	offset int64 // seconds east of UTC, aligns the rotation to local midnight

	formats  []string
	rarities []string
	types    []string
	sets     []string

	netMu sync.Mutex // serializes requests to Scryfall
	last  time.Time

	mu        sync.Mutex
	stash     stash
	dirty     bool
	cacheSlot int64
	byID      map[string]*card
	entries   map[string]*card // "<entry>\x00<lang>" -> resolved card
	current   map[string]loaded
}

func newMagic(c *http.Client) *magic {
	return &magic{client: c, now: time.Now, gap: minGap,
		byID: map[string]*card{}, entries: map[string]*card{}, current: map[string]loaded{}}
}

func (m *magic) Describe() plugin.Description {
	return plugin.Description{
		Title:   "Magic",
		Version: version(),
		Config:  configKeys,
		Widgets: []plugin.WidgetInfo{
			{Widget: "card", Title: "Magic card", Kinds: []string{plugin.KindImage},
				MinWidth: 160, MinHeight: 224,
				Args: cardArgs},
			{Widget: "panel", Title: "Magic card panel", Kinds: []string{plugin.KindImage},
				MinWidth: 200, MinHeight: 200,
				Args: panelArgs},
		},
	}
}

func (m *magic) Configure(cfg plugin.Values, req *plugin.Request) error {
	if req.Version != 0 && req.Version < 12 {
		return fmt.Errorf("magic needs Paperboy protocol 12 or newer; this Paperboy reports %d", req.Version)
	}
	if err := cfg.Check(configKeys); err != nil {
		return err
	}
	base := strings.TrimRight(cfg.String("base", defaultBase), "/")
	if u, err := url.Parse(base); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("base: expected http(s)://host/path")
	}
	list, err := cardList(cfg["cards"])
	if err != nil {
		return err
	}
	mode := cfg.String("mode", "")
	if mode == "" {
		mode = "random"
		if len(list) > 0 {
			mode = "cards"
		}
	}
	switch mode {
	case "cards":
		if len(list) == 0 {
			return errors.New("mode cards needs cards")
		}
	case "random":
		if len(list) > 0 {
			return errors.New("mode random does not take cards")
		}
	default:
		return fmt.Errorf("mode %q: expected cards or random", mode)
	}
	rotate, err := cfg.Duration("rotate", 24*time.Hour)
	if err != nil {
		return err
	}
	if rotate < time.Hour {
		return errors.New("rotate must be at least 1h")
	}
	sets, err := setList(cfg["sets"])
	if err != nil {
		return err
	}
	if mode == "cards" {
		for _, k := range []string{"formats", "rarities", "types", "sets"} {
			if len(cfg.Strings(k)) > 0 {
				return fmt.Errorf("%s only applies to the random mode", k)
			}
		}
	}
	m.base, m.mode, m.list, m.rotate = base, mode, list, rotate
	m.formats = cfg.Strings("formats")
	m.rarities = cfg.Strings("rarities")
	m.types = cfg.Strings("types")
	m.sets = sets
	_, off := m.now().In(req.Location()).Zone()
	m.offset = int64(off)
	return nil
}

// cardList reads and validates the configured card names or ids.
func cardList(v any) ([]string, error) {
	raw := plugin.Values{"cards": v}.Strings("cards")
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" {
			return nil, errors.New("cards: empty entry")
		}
		if len(s) > 200 {
			return nil, fmt.Errorf("cards: %q is longer than 200 bytes", s)
		}
		out = append(out, s)
	}
	if len(out) > 200 {
		return nil, errors.New("cards: at most 200 entries")
	}
	return out, nil
}

var setCode = regexp.MustCompile(`^[a-z0-9]{2,6}$`)

// setList lowercases and validates Scryfall set codes.
func setList(v any) ([]string, error) {
	raw := plugin.Values{"sets": v}.Strings("sets")
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		s = strings.ToLower(strings.TrimSpace(s))
		if !setCode.MatchString(s) {
			return nil, fmt.Errorf("sets: %q is not a set code such as rix or fdn", s)
		}
		out = append(out, s)
	}
	return out, nil
}

// slot numbers the rotation interval that contains t.
func (m *magic) slot(t time.Time) int64 {
	return (t.Unix() + m.offset) / int64(m.rotate.Seconds())
}

// MaxAge ends with the rotation slot: the card changes only at the slot
// boundary, so Paperboy draws a magic cell once per rotation and reuses it.
func (m *magic) MaxAge(req *plugin.Request) time.Duration {
	now := req.Now
	if now.IsZero() {
		now = m.now()
	}
	// The same arithmetic as slot: the seconds into the current slot are
	// (unix+offset) % rotate, so the rest of the slot is rotate minus them.
	size := int64(m.rotate.Seconds())
	rest := size - (now.Unix()+m.offset)%size
	return max(time.Duration(rest)*time.Second, time.Minute)
}

// NextChange ends at the rotation slot boundary (ADR 0265), so a device
// showing the card wakes when the card can first differ. The MinAge floor of
// MaxAge does not move this exact moment.
func (m *magic) NextChange(req *plugin.Request, _ plugin.WidgetRequest) time.Time {
	now := req.Now
	if now.IsZero() {
		now = m.now()
	}
	size := int64(m.rotate.Seconds())
	if size <= 0 {
		return time.Time{}
	}
	rest := size - (now.Unix()+m.offset)%size
	if rest <= 0 {
		return time.Time{}
	}
	return time.Unix(now.Unix()+rest, 0).UTC()
}

// query builds the Scryfall search of the random mode.
func (m *magic) query(lang string) string {
	parts := []string{"game:paper", "-is:funny"}
	for _, f := range m.formats {
		parts = append(parts, "f:"+f)
	}
	for _, r := range m.rarities {
		parts = append(parts, "r:"+r)
	}
	for _, t := range m.types {
		parts = append(parts, "t:"+t)
	}
	for _, s := range m.sets {
		parts = append(parts, "s:"+s)
	}
	parts = append(parts, "lang:"+lang)
	return strings.Join(parts, " ")
}

// Prepare resolves the card of every seed the request draws and loads the
// pictures the widgets need. A seed that fails does not stop the others; the
// request fails only when no card can be drawn.
func (m *magic) Prepare(req *plugin.Request) error {
	m.beginSlot(m.slot(m.now()))
	lang := req.Lang()
	uses := map[string]*use{}
	for _, w := range req.Widgets {
		var scan, art bool
		switch w.Widget {
		case "card":
			scan = true
		case "panel":
			art = w.Arg().Bool("art", true)
		default:
			continue // Render answers an unknown widget itself
		}
		seed, err := seedOf(w)
		if err != nil {
			continue // Render reports the bad value in its cell
		}
		u := uses[seed]
		if u == nil {
			u = &use{seed: seed}
			uses[seed] = u
		}
		if scan {
			u.scan.grow(w.Layout.Cell.Width, w.Layout.Cell.Height)
		}
		if art {
			u.art.grow(w.Layout.Cell.Width, w.Layout.Cell.Height)
		}
	}
	if len(uses) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	current := make(map[string]loaded, len(uses))
	var firstErr error
	drawn := 0
	for _, u := range uses {
		c, err := m.load(ctx, u, lang)
		current[u.seed+"\x00"+lang] = loaded{card: c, err: err}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		drawn++
	}
	if drawn == 0 {
		return firstErr
	}
	m.mu.Lock()
	m.current = current
	m.mu.Unlock()
	return nil
}

// use is what one seed of a request draws.
type use struct {
	seed string
	scan need
	art  need
}

// load resolves the card of one seed and downloads the pictures it needs, each
// cut down to the largest cell that shows it.
func (m *magic) load(ctx context.Context, u *use, lang string) (*card, error) {
	c, err := m.pick(ctx, u.seed, lang)
	if err != nil {
		return nil, err
	}
	if u.scan.on {
		if err := m.loadImage(ctx, c, false, u.scan.box); err != nil {
			return nil, err
		}
	}
	if u.art.on {
		// The art is optional: a failed download leaves the panel without it.
		if err := m.loadImage(ctx, c, true, u.art.box); err != nil {
			fmt.Fprintln(os.Stderr, "magic: art:", err)
		}
	}
	return c, nil
}

// pick chooses the card of a seed: an entry of the list or a random card of
// the search, stable for the rotation slot.
func (m *magic) pick(ctx context.Context, seed, lang string) (*card, error) {
	if m.mode == "cards" {
		slot := uint64(m.slot(m.now()))
		start := int((fnv1a(seed) + slot) % uint64(len(m.list)))
		var firstErr error
		for i := 0; i < len(m.list); i++ {
			e := m.list[(start+i)%len(m.list)]
			c, err := m.resolve(ctx, e, lang)
			if err == nil {
				return c, nil
			}
			if firstErr == nil {
				firstErr = err
			}
		}
		return nil, firstErr
	}
	id := m.picked(seed, lang)
	if id != "" {
		return m.cardByID(ctx, id)
	}
	c, err := m.random(ctx, lang)
	if err != nil {
		return nil, err
	}
	m.remember(seed, lang, c.ID)
	return c, nil
}

// beginSlot starts the rotation slot: it forgets the picks and the cards of
// the previous slot, so one rotation keeps only its own pictures in memory.
func (m *magic) beginSlot(slot int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stash.Slot != slot {
		m.stash = stash{Slot: slot}
		m.dirty = true
	}
	if m.cacheSlot != slot {
		m.cacheSlot = slot
		m.byID = map[string]*card{}
		m.entries = map[string]*card{}
	}
}

// picked returns the stored random pick of the current slot.
func (m *magic) picked(seed, lang string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stash.Picks[seed][lang]
}

func (m *magic) remember(seed, lang, id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stash.Picks == nil {
		m.stash.Picks = map[string]map[string]string{}
	}
	if m.stash.Picks[seed] == nil {
		m.stash.Picks[seed] = map[string]string{}
	}
	m.stash.Picks[seed][lang] = id
	m.dirty = true
}

// resolve turns a list entry, a name or a Scryfall id into a card.
func (m *magic) resolve(ctx context.Context, entry, lang string) (*card, error) {
	key := entry + "\x00" + lang
	m.mu.Lock()
	c := m.entries[key]
	m.mu.Unlock()
	if c != nil {
		return c, nil
	}
	if uuid(entry) {
		return m.cardByID(ctx, entry)
	}
	c, err := m.searchCard(ctx, entry, lang)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.entries[key] = c
	m.mu.Unlock()
	return c, nil
}

// random asks Scryfall for a card of the curated search. A language without a
// print falls back to English.
func (m *magic) random(ctx context.Context, lang string) (*card, error) {
	u := m.base + "/cards/random?q=" + url.QueryEscape(m.query(lang))
	body, status, err := m.get(ctx, u, maxJSONBytes)
	if status == http.StatusNotFound && lang != "en" {
		u = m.base + "/cards/random?q=" + url.QueryEscape(m.query("en"))
		body, status, err = m.get(ctx, u, maxJSONBytes)
	}
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		if status == http.StatusNotFound {
			return nil, errors.New("no card matches the filter")
		}
		return nil, fmt.Errorf("Scryfall: HTTP %d", status)
	}
	return m.parseCard(body)
}

// searchCard finds the newest print of an exact card name in the language.
func (m *magic) searchCard(ctx context.Context, name, lang string) (*card, error) {
	q := `!"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `" lang:` + lang
	u := m.base + "/cards/search?q=" + url.QueryEscape(q) + "&order=released&dir=desc&unique=prints"
	body, status, err := m.get(ctx, u, maxJSONBytes)
	if status == http.StatusNotFound && lang != "en" {
		q = `!"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `" lang:en`
		u = m.base + "/cards/search?q=" + url.QueryEscape(q) + "&order=released&dir=desc&unique=prints"
		body, status, err = m.get(ctx, u, maxJSONBytes)
	}
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, fmt.Errorf("card %q not found", name)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("Scryfall: HTTP %d", status)
	}
	var res struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("Scryfall: invalid search: %w", err)
	}
	if len(res.Data) == 0 {
		return nil, fmt.Errorf("card %q not found", name)
	}
	return m.parseCard(res.Data[0])
}

// cardByID fetches one print and caches it.
func (m *magic) cardByID(ctx context.Context, id string) (*card, error) {
	m.mu.Lock()
	c := m.byID[id]
	m.mu.Unlock()
	if c != nil {
		return c, nil
	}
	body, status, err := m.get(ctx, m.base+"/cards/"+url.PathEscape(id), maxJSONBytes)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("Scryfall: HTTP %d for card %s", status, id)
	}
	return m.parseCard(body)
}

func (m *magic) parseCard(body []byte) (*card, error) {
	var c card
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, fmt.Errorf("Scryfall: invalid card: %w", err)
	}
	if c.ID == "" || c.Name == "" {
		return nil, errors.New("Scryfall: incomplete card")
	}
	m.mu.Lock()
	m.byID[c.ID] = &c
	if len(m.byID) > 256 {
		m.byID = map[string]*card{c.ID: &c}
	}
	m.mu.Unlock()
	return &c, nil
}

// loadImage downloads the complete scan or the art crop and keeps a copy at
// the size of the box. A stored copy that already has the pixels is kept; a
// larger box fetches the picture again instead of scaling the copy up.
func (m *magic) loadImage(ctx context.Context, c *card, art bool, box image.Point) error {
	p := c.scan
	if art {
		p = c.art
	}
	if p != nil && p.fits(box) {
		return nil
	}
	u := c.ImageURIs.Normal
	if art {
		u = c.ImageURIs.ArtCrop
	}
	if u == "" && len(c.Faces) > 0 {
		u = c.Faces[0].ImageURIs.Normal
		if art {
			u = c.Faces[0].ImageURIs.ArtCrop
		}
	}
	if u == "" {
		return errors.New("the card has no picture")
	}
	body, status, err := m.get(ctx, u, maxImageBytes)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("card picture: HTTP %d", status)
	}
	img, err := imagelimit.Decode(body)
	if err != nil {
		return fmt.Errorf("card picture: %w", err)
	}
	sb := img.Bounds()
	p = &picture{img: shrink(img, box), src: image.Pt(sb.Dx(), sb.Dy())}
	if art {
		c.art = p
	} else {
		c.scan = p
	}
	return nil
}

// fits reports whether the stored copy has the pixels that the box would
// store. A copy at a smaller cell can be too small for a later, larger one.
func (p *picture) fits(box image.Point) bool {
	to := fit(p.src, box)
	b := p.img.Bounds()
	return to.X <= b.Dx() && to.Y <= b.Dy()
}

// get reads one URL and returns the body and the status. A non-200 answer is
// not an error, so the caller can fall back to English.
func (m *magic) get(ctx context.Context, u string, limit int64) ([]byte, int, error) {
	m.netMu.Lock()
	if !m.last.IsZero() {
		if wait := m.gap - time.Since(m.last); wait > 0 {
			select {
			case <-ctx.Done():
				m.netMu.Unlock()
				return nil, 0, ctx.Err()
			case <-time.After(wait):
			}
		}
	}
	m.last = time.Now()
	m.netMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "paperboy-magic/"+version())
	req.Header.Set("Accept", "application/json;q=0.9,image/*;q=0.8")
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if int64(len(body)) > limit {
		return nil, resp.StatusCode, fmt.Errorf("%s: response larger than %d bytes", u, limit)
	}
	return body, resp.StatusCode, nil
}

func (m *magic) State() json.RawMessage {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.dirty {
		return nil
	}
	data, err := json.Marshal(m.stash)
	if err != nil {
		return nil
	}
	m.dirty = false
	return data
}

func (m *magic) LoadState(state json.RawMessage, _ map[string][]byte) error {
	if len(state) == 0 {
		return nil
	}
	var s stash
	if err := json.Unmarshal(state, &s); err != nil {
		fmt.Fprintln(os.Stderr, "magic: ignoring broken state:", err)
		return nil
	}
	m.mu.Lock()
	m.stash = s
	m.mu.Unlock()
	return nil
}

// current returns the card prepared for a widget's seed and language.
func (m *magic) currentCard(w plugin.WidgetRequest, lang string) (*card, error) {
	seed, err := seedOf(w)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	l, ok := m.current[seed+"\x00"+lang]
	m.mu.Unlock()
	switch {
	case !ok:
		return nil, fmt.Errorf("no card loaded for seed %q", seed)
	case l.err != nil:
		return nil, l.err
	}
	return l.card, nil
}

func seedOf(w plugin.WidgetRequest) (string, error) {
	switch v := w.Arg()["seed"].(type) {
	case nil:
		return "", nil
	case string:
		return strings.TrimSpace(v), nil
	default:
		return "", fmt.Errorf("seed: %v is not a string", v)
	}
}

// fnv1a hashes a label. It is stable across restarts and builds, so a list
// pick survives a restart.
func fnv1a(s string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(s))
	return h.Sum64()
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func uuid(s string) bool { return uuidRe.MatchString(s) }
