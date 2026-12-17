package paperboy

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const exposePlan = `
pages: [eins, zwei, drei]
on_refresh: cycle
refresh:
  default: 10m
`

// exposeServer starts an instance with three visible pages, a hidden page and
// a device that has a digitiser when touch is true.
func exposeServer(t *testing.T, touch bool, planYAML string) (*Server, *testDevice, *time.Time) {
	t.Helper()
	dir := t.TempDir()
	pages := filepath.Join(dir, configDirName, pagesDirName)
	for name, title := range map[string]string{"eins": "Eins", "zwei": "Zwei", "drei": "Drei", "alarm": "Alarm"} {
		writePageFile(t, filepath.Join(pages, name+".yaml"), exposePageFile(title))
	}
	writePageFile(t, filepath.Join(dir, configDirName, plansDirName, "zimmer.yaml"), planYAML)
	writeDeviceFile(t, dir, "test", "display_type: small\nmac: \""+planDeviceMAC+"\"\nplan: zimmer\ntouch: true\n")
	dev := Device{ID: "test", MAC: planDeviceMAC, Profile: "small", Plan: "zimmer", Refresh: Duration(10 * time.Minute)}
	if touch {
		on := true
		dev.Touch = &on
	}
	cfg := &Config{Dir: dir, Language: "en", Timezone: time.UTC,
		Profiles: map[string]Profile{"small": {Width: 400, Height: 300, PPI: 125, Levels: 4}},
		Devices:  []Device{dev}}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.December, 17, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return s, planDevice(t, s), &now
}

func exposePageFile(title string) string {
	return "title: " + title + "\nkind: image\ngrid: [1, 1]\ncells:\n  - { widget: paperboy/text, args: { text: \"" + title + "\" } }\n"
}

// exposeBoxesNow computes the tile layout of the visible pages at the current
// time, as the server does for input.
func exposeBoxesNow(t *testing.T, s *Server) []exposeBox {
	t.Helper()
	cfg := s.config()
	d := devicesByID(cfg)["test"]
	res := s.resolvePlan(cfg, d, s.now(), nil)
	pages := res.effective("", s.now())
	return exposeLayout(cfg.Profiles[d.Profile], pages)
}

// tapExpose sends a touch at the centre of the named tile.
func tapExpose(t *testing.T, s *Server, dev *testDevice, page string) map[string]any {
	t.Helper()
	var box exposeBox
	for _, b := range exposeBoxesNow(t, s) {
		if b.page == page {
			box = b
		}
	}
	if box.page == "" {
		t.Fatalf("no tile for page %q", page)
	}
	dev.req.Reason = "touch"
	dev.req.Events = []syncEvent{{Type: "touch", X: (box.rect.Min.X + box.rect.Max.X) / 2, Y: (box.rect.Min.Y + box.rect.Max.Y) / 2}}
	out := displayPage(t, s, dev)
	dev.req.Reason = "timer"
	return out
}

func exposeStateOf(t *testing.T, s *Server) *exposeState {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.state["AABBCCDDEE01"]; st != nil {
		return st.Expose
	}
	return nil
}

func isBlack(t *testing.T, img image.Image, x, y int) bool {
	t.Helper()
	r, _, _, _ := img.At(x, y).RGBA()
	return r == 0
}

// TestExposeOpensSelectsAndConfirms checks the touch path: short home opens
// the overview, a tap selects a tile, home confirms the page in the same sync
// and the cursor moves only on that confirmation (ADR 0226).
func TestExposeOpensSelectsAndConfirms(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	first := displayPage(t, s, dev)
	if !strings.Contains(pagePath(first), "/eins/") {
		t.Fatalf("first page: %q", pagePath(first))
	}
	open := press(t, s, dev, buttonHome)
	if !strings.HasPrefix(pagePath(open), "/hints/") {
		t.Fatalf("short home must show the expose view: %q", pagePath(open))
	}
	w, ok := open["wake"].(map[string]any)
	if !ok || w["reason"] != wakeReasonExpose {
		t.Fatalf("the expose view must ask for its deadline wake: %v", open["wake"])
	}
	if got := open["listen_s"].(float64) + w["after_s"].(float64); got != exposeLifetime.Seconds() {
		t.Fatalf("listen and wake must cover the deadline: %v", got)
	}
	state := exposeStateOf(t, s)
	if state == nil || state.Selected != "eins" {
		t.Fatalf("expose state: %+v", state)
	}
	if st := s.state["AABBCCDDEE01"]; st.LastPageKind != "expose" || st.PageName != "eins" {
		t.Fatalf("opening the expose view must not move the cursor: %+v", st)
	}

	selected := tapExpose(t, s, dev, "zwei")
	if state := exposeStateOf(t, s); state == nil || state.Selected != "zwei" {
		t.Fatalf("the tap must select page zwei: %+v", state)
	}
	if pagePath(selected) == pagePath(open) {
		t.Fatal("the selected tile must change the overlay image")
	}
	if st := s.state["AABBCCDDEE01"]; st.PageName != "eins" {
		t.Fatalf("the tap must not move the cursor yet: %+v", st)
	}

	confirmed := press(t, s, dev, buttonHome)
	if !strings.Contains(pagePath(confirmed), "/pages/small/zwei/") {
		t.Fatalf("home must serve the selected page: %q", pagePath(confirmed))
	}
	if confirmed["wake"] != nil {
		t.Fatalf("the closed view schedules no wake: %v", confirmed["wake"])
	}
	if state := exposeStateOf(t, s); state != nil {
		t.Fatalf("the confirmed view must close: %+v", state)
	}
	if st := s.state["AABBCCDDEE01"]; st.PageName != "zwei" || st.Page != 1 {
		t.Fatalf("the cursor must hold the selected page: %+v", st)
	}
	// The next timed refresh cycles from the confirmed page, not before it.
	if next := displayPage(t, s, dev); !strings.Contains(pagePath(next), "/drei/") {
		t.Fatalf("the timer must continue from the confirmed page: %q", pagePath(next))
	}
}

// TestExposeSelectedTileIsMarked checks the selected tile frame in the image.
func TestExposeSelectedTileIsMarked(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev)
	open := press(t, s, dev, buttonHome)
	img := decodeImage(t, s, pagePath(open))
	boxes := exposeBoxesNow(t, s)
	for _, box := range boxes {
		marked := isBlack(t, img, box.rect.Min.X+1, box.rect.Min.Y+1)
		if box.page == "eins" && !marked {
			t.Fatalf("selected tile %s must have the thicker frame", box.page)
		}
		if box.page != "eins" && marked {
			t.Fatalf("unselected tile %s must keep the thin frame", box.page)
		}
	}
}

// TestExposeDoubleHomeRefreshesCurrentPage checks that two short home presses
// open and confirm the current page in one wake, also with on_refresh: cycle.
func TestExposeDoubleHomeRefreshesCurrentPage(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	first := displayPage(t, s, dev)
	out := press(t, s, dev, buttonHome, buttonHome)
	if pagePath(out) != pagePath(first) {
		t.Fatalf("double home must serve the current page: %q vs %q", pagePath(out), pagePath(first))
	}
	if out["wake"] != nil {
		t.Fatalf("double home must close the view: %v", out["wake"])
	}
	if state := exposeStateOf(t, s); state != nil {
		t.Fatalf("double home must close the expose view: %+v", state)
	}
	if st := s.state["AABBCCDDEE01"]; st.PageName != "eins" {
		t.Fatalf("double home must keep the cursor: %+v", st)
	}
}

// TestExposeShowsOnlyVisiblePages checks that a page outside its visibility
// window has no tile.
func TestExposeShowsOnlyVisiblePages(t *testing.T) {
	plan := `
pages:
  - eins
  - { page: zwei, visible: never }
  - drei
`
	s, dev, _ := exposeServer(t, true, plan)
	displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	boxes := exposeBoxesNow(t, s)
	var got []string
	for _, b := range boxes {
		got = append(got, b.page)
	}
	if strings.Join(got, ",") != "eins,drei" {
		t.Fatalf("visible tiles: %v", got)
	}
}

// TestExposeDeadlineWakeCloses checks that the one-shot wake returns to the
// plain page and closes the session.
func TestExposeDeadlineWakeCloses(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	first := displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	dev.req.Reason = wakeReasonExpose
	out := displayPage(t, s, dev)
	dev.req.Reason = "timer"
	if pagePath(out) != pagePath(first) {
		t.Fatalf("the deadline must serve the page: %q vs %q", pagePath(out), pagePath(first))
	}
	if out["wake"] != nil || out["listen_s"].(float64) != 0 {
		t.Fatalf("the closed view must be a plain sync: %v", out)
	}
	if state := exposeStateOf(t, s); state != nil {
		t.Fatalf("the deadline must close the view: %+v", state)
	}
}

// TestExposeExpiresAfterLifetime checks that a timer sync after the deadline
// closes the view and renders the plan page again.
func TestExposeExpiresAfterLifetime(t *testing.T) {
	s, dev, now := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	*now = now.Add(exposeLifetime + time.Second)
	dev.req.Reason = "timer"
	out := displayPage(t, s, dev)
	if strings.HasPrefix(pagePath(out), "/hints/") {
		t.Fatalf("an expired expose view must close on a timer sync: %q", pagePath(out))
	}
	if state := exposeStateOf(t, s); state != nil {
		t.Fatalf("the expired view must close: %+v", state)
	}
}

// TestExposeNeedsTouch keeps the plain home sync on devices without a
// digitiser (ADR 0161, 0226).
func TestExposeNeedsTouch(t *testing.T) {
	s, dev, _ := exposeServer(t, false, exposePlan)
	displayPage(t, s, dev)
	out := press(t, s, dev, buttonHome)
	if !strings.Contains(pagePath(out), "/pages/small/eins/") {
		t.Fatalf("home without touch must stay a plain sync: %q", pagePath(out))
	}
	if out["wake"] != nil || exposeStateOf(t, s) != nil {
		t.Fatalf("home without touch must not open the expose view: %v", out)
	}
}

// TestExposeIgnoresLongHomeAndClosesOnPageKeys checks the remaining button
// roles while the view is open.
func TestExposeIgnoresLongHomeAndClosesOnPageKeys(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev)
	pressHeld(t, s, dev, 800, buttonHome)
	if exposeStateOf(t, s) != nil {
		t.Fatal("a long home must not open the expose view")
	}
	press(t, s, dev, buttonHome)
	heldOut := pressHeld(t, s, dev, 800, buttonHome)
	if !strings.HasPrefix(pagePath(heldOut), "/hints/") || exposeStateOf(t, s) == nil {
		t.Fatalf("a long home must keep the open expose view: %q", pagePath(heldOut))
	}
	out := press(t, s, dev, buttonNext)
	if !strings.Contains(pagePath(out), "/pages/small/zwei/") || exposeStateOf(t, s) != nil {
		t.Fatalf("next must close the view and page: %q", pagePath(out))
	}
}

// TestExposeTapOutsideAndStaleTap checks that only a fresh tap on a tile
// changes the selection.
func TestExposeTapOutsideAndStaleTap(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	dev.req.Reason = "touch"
	dev.req.Events = []syncEvent{{Type: "touch", X: 0, Y: 0}}
	out := displayPage(t, s, dev)
	if state := exposeStateOf(t, s); state == nil || state.Selected != "eins" {
		t.Fatalf("a tap outside a tile must keep the selection: %+v", state)
	}
	dev.req.Reason = "touch"
	dev.req.Shown = "stale"
	box := exposeBoxesNow(t, s)[1]
	dev.req.Events = []syncEvent{{Type: "touch", X: (box.rect.Min.X + box.rect.Max.X) / 2, Y: (box.rect.Min.Y + box.rect.Max.Y) / 2}}
	displayPage(t, s, dev)
	dev.req.Reason = "timer"
	if state := exposeStateOf(t, s); state == nil || state.Selected != "eins" {
		t.Fatalf("a tap for another shown image must not select: %+v", state)
	}
	if !strings.HasPrefix(pagePath(out), "/hints/") {
		t.Fatalf("the overlay must stay open: %q", pagePath(out))
	}
}

// TestExposeConfirmDropsQueuedPage checks that confirming a tile is a page
// choice and does not let an operator-queued page replace it.
func TestExposeConfirmDropsQueuedPage(t *testing.T) {
	s, dev, now := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev)
	s.mu.Lock()
	s.state["AABBCCDDEE01"].PendingPage = &queuedPage{Name: "drei", At: *now, Until: now.Add(time.Hour)}
	s.mu.Unlock()
	open := press(t, s, dev, buttonHome)
	if pagePath(open) == "" {
		t.Fatal("home must open the expose view")
	}
	if st := s.state["AABBCCDDEE01"]; st.PendingPage == nil {
		t.Fatal("opening the expose view must keep the queued page")
	}
	out := press(t, s, dev, buttonHome)
	if !strings.Contains(pagePath(out), "/pages/small/eins/") {
		t.Fatalf("confirming must serve the selected page, not the queue: %q", pagePath(out))
	}
	if st := s.state["AABBCCDDEE01"]; st.PendingPage != nil {
		t.Fatalf("confirming must drop the queued page: %+v", st.PendingPage)
	}
}

// TestExposePreviewComesFromLastRender checks that the overlay reads the
// cached page image without composing a page again.
func TestExposePreviewComesFromLastRender(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev) // renders eins only
	if img := s.lastRenderedPage("small", "eins", "test", 4); img == nil || img.Bounds() != image.Rect(0, 0, 400, 300) {
		t.Fatalf("the rendered page must be available as a preview: %v", img)
	}
	if img := s.lastRenderedPage("small", "zwei", "test", 4); img != nil {
		t.Fatalf("a page never rendered has no preview: %v", img.Bounds())
	}
}
