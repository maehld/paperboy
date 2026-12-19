package paperboy

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/render"
)

const exposePlan = `
pages: [eins, zwei, drei]
on_refresh: cycle
refresh:
  default: 10m
`

// exposeServer starts an instance with small text pages, a contact sheet of
// plan pages and a device that has a digitiser when touch is true.
func exposeServer(t *testing.T, touch bool, planYAML string) (*Server, *testDevice, *time.Time) {
	t.Helper()
	dir := t.TempDir()
	pages := filepath.Join(dir, configDirName, pagesDirName)
	titles := map[string]string{
		"eins": "Eins", "zwei": "Zwei", "drei": "Drei", "vier": "Vier",
		"fuenf": "Fuenf", "sechs": "Sechs", "sieben": "Sieben", "acht": "Acht",
		"neun": "Neun", "zehn": "Zehn", "elf": "Elf", "zwoelf": "Zwoelf",
		"alarm": "Alarm",
	}
	for name, title := range titles {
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

// exposeViewNow computes the visible viewport of the expose view as the server
// does for input and rendering.
func exposeViewNow(t *testing.T, s *Server) exposeView {
	t.Helper()
	cfg := s.config()
	d := devicesByID(cfg)["test"]
	res := s.resolvePlan(cfg, d, s.now(), nil)
	pages := res.effective("", s.now())
	selected := ""
	if state := exposeStateOf(t, s); state != nil {
		selected = state.Selected
	}
	return exposeLayout(cfg.Profiles[d.Profile], pages, selected)
}

// tapExpose sends a touch at the centre of the named tile.
func tapExpose(t *testing.T, s *Server, dev *testDevice, page string) map[string]any {
	t.Helper()
	var box exposeBox
	for _, b := range exposeViewNow(t, s).boxes {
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

// swipeExpose sends one horizontal swipe in the open expose view.
func swipeExpose(t *testing.T, s *Server, dev *testDevice, direction string) map[string]any {
	t.Helper()
	dev.req.Reason = "touch"
	dev.req.Swipes = append(dev.req.Swipes, syncSwipe{Direction: direction})
	out := displayPage(t, s, dev)
	dev.req.Reason = "timer"
	return out
}

// TestExposeTapConfirmsPage checks the touch path: short home opens the
// overview, a tap chooses the page directly, and the cursor moves only then
// (ADR 0226).
func TestExposeTapConfirmsPage(t *testing.T) {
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

	chosen := tapExpose(t, s, dev, "zwei")
	if !strings.Contains(pagePath(chosen), "/pages/small/zwei/") {
		t.Fatalf("the tap must serve the selected page: %q", pagePath(chosen))
	}
	if chosen["wake"] != nil {
		t.Fatalf("the closed view schedules no wake: %v", chosen["wake"])
	}
	if state := exposeStateOf(t, s); state != nil {
		t.Fatalf("the tap must close the expose view: %+v", state)
	}
	if st := s.state["AABBCCDDEE01"]; st.PageName != "zwei" || st.Page != 1 {
		t.Fatalf("the cursor must hold the selected page: %+v", st)
	}
	// The next timed refresh cycles from the chosen page, not before it.
	if next := displayPage(t, s, dev); !strings.Contains(pagePath(next), "/drei/") {
		t.Fatalf("the timer must continue from the chosen page: %q", pagePath(next))
	}
}

// TestExposeSelectedTitleIsInverted checks that the selected tile has the
// inverted title strip and no tile has an outer box.
func TestExposeSelectedTitleIsInverted(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev)
	open := press(t, s, dev, buttonHome)
	img := decodeImage(t, s, pagePath(open))
	view := exposeViewNow(t, s)
	for _, box := range view.boxes {
		// The title strip sits at the bottom edge of the tile.
		r, _, _, _ := img.At(box.rect.Min.X+1, box.rect.Max.Y-1).RGBA()
		black := r == 0
		if box.page == "eins" && !black {
			t.Fatalf("the selected title strip of %s must be inverted", box.page)
		}
		if box.page != "eins" && black {
			t.Fatalf("the title strip of %s must stay plain", box.page)
		}
	}
}

// TestExposeHomeConfirmsSelection checks that next and previous move the
// selected tile and that a second short home confirms it.
func TestExposeHomeConfirmsSelection(t *testing.T) {
	s, dev, _ := exposeServer(t, false, exposePlan)
	displayPage(t, s, dev)
	open := press(t, s, dev, buttonHome)
	if !strings.HasPrefix(pagePath(open), "/hints/") {
		t.Fatalf("non-touch home must open the expose view too: %q", pagePath(open))
	}
	next := press(t, s, dev, buttonNext)
	if state := exposeStateOf(t, s); state == nil || state.Selected != "zwei" {
		t.Fatalf("next must move the selection: %+v", state)
	}
	if !strings.HasPrefix(pagePath(next), "/hints/") {
		t.Fatalf("next inside the view must keep it open: %q", pagePath(next))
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
}

// TestExposeKeysWrapAndJump checks next, previous and their long presses inside
// the view.
func TestExposeKeysWrapAndJump(t *testing.T) {
	s, dev, _ := exposeServer(t, false, exposePlan)
	displayPage(t, s, dev)
	pressHeld(t, s, dev, 800, buttonHome)
	if exposeStateOf(t, s) != nil {
		t.Fatal("a long home must not open the expose view")
	}
	press(t, s, dev, buttonHome)
	press(t, s, dev, buttonPrevious)
	if state := exposeStateOf(t, s); state == nil || state.Selected != "drei" {
		t.Fatalf("previous must wrap to the last page: %+v", state)
	}
	press(t, s, dev, buttonNext)
	if state := exposeStateOf(t, s); state == nil || state.Selected != "eins" {
		t.Fatalf("next must wrap to the first page: %+v", state)
	}
	pressHeld(t, s, dev, 800, buttonNext)
	if state := exposeStateOf(t, s); state == nil || state.Selected != "drei" {
		t.Fatalf("a long next must jump to the last page: %+v", state)
	}
	pressHeld(t, s, dev, 800, buttonPrevious)
	if state := exposeStateOf(t, s); state == nil || state.Selected != "eins" {
		t.Fatalf("a long previous must jump to the first page: %+v", state)
	}
	// next and home in one sync move the selection and confirm it.
	out := press(t, s, dev, buttonNext, buttonHome)
	if !strings.Contains(pagePath(out), "/pages/small/zwei/") {
		t.Fatalf("next and home in one sync must serve the moved selection: %q", pagePath(out))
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

// TestExposeSwipeMovesBetweenWindows checks that a horizontal swipe moves the
// expose view to the next or previous page window and wraps around, keeping
// the tile position and extending the deadline (ADR 0227).
func TestExposeSwipeMovesBetweenWindows(t *testing.T) {
	twelve := []string{"eins", "zwei", "drei", "vier", "fuenf", "sechs", "sieben", "acht", "neun", "zehn", "elf", "zwoelf"}
	plan := "pages: [" + strings.Join(twelve, ", ") + "]\n"
	s, dev, now := exposeServer(t, true, plan)
	displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	first := exposeViewNow(t, s)
	if first.viewports != 2 || first.page != 1 || first.capacity <= 0 {
		t.Fatalf("first window: %+v", first)
	}
	deadline := exposeStateOf(t, s).Deadline
	*now = now.Add(5 * time.Second)
	out := swipeExpose(t, s, dev, swipeLeft)
	if state := exposeStateOf(t, s); state == nil || state.Selected != twelve[first.capacity] {
		t.Fatalf("swipe left must select the first tile of the next window: %+v", state)
	}
	if view := exposeViewNow(t, s); view.page != 2 || view.offset != first.capacity {
		t.Fatalf("swipe left must show window two: %+v", view)
	}
	if !strings.HasPrefix(pagePath(out), "/hints/") {
		t.Fatalf("swipe inside the view must keep it open: %q", pagePath(out))
	}
	if got := exposeStateOf(t, s).Deadline; !got.After(deadline) || got.Sub(deadline) != 5*time.Second {
		t.Fatalf("swipe must extend the deadline: %v -> %v", deadline, got)
	}
	// The next tile in the window stays the selected position.
	press(t, s, dev, buttonNext)
	if state := exposeStateOf(t, s); state == nil || state.Selected != twelve[first.capacity+1] {
		t.Fatalf("next must move inside the second window: %+v", state)
	}
	if out := swipeExpose(t, s, dev, swipeRight); !strings.HasPrefix(pagePath(out), "/hints/") {
		t.Fatalf("swipe right must keep the view open: %q", pagePath(out))
	}
	if state := exposeStateOf(t, s); state == nil || state.Selected != twelve[1] {
		t.Fatalf("swipe right must keep the tile position in window one: %+v", state)
	}
	// A swipe right in the first window wraps to the last window.
	swipeExpose(t, s, dev, swipeRight)
	if view := exposeViewNow(t, s); view.page != first.viewports {
		t.Fatalf("swipe right must wrap to the last window: %+v", view)
	}
	// A swipe left in the last window wraps back to the first window.
	swipeExpose(t, s, dev, swipeLeft)
	if view := exposeViewNow(t, s); view.page != 1 {
		t.Fatalf("swipe left must wrap to the first window: %+v", view)
	}
}

// TestExposeSwipeSingleWindowKeepsSelection checks that a swipe in a view
// with one window changes nothing but still extends the deadline.
func TestExposeSwipeSingleWindowKeepsSelection(t *testing.T) {
	s, dev, now := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	if view := exposeViewNow(t, s); view.viewports != 1 {
		t.Fatalf("the plan must fit in one window: %+v", view)
	}
	deadline := exposeStateOf(t, s).Deadline
	*now = now.Add(5 * time.Second)
	swipeExpose(t, s, dev, swipeLeft)
	if state := exposeStateOf(t, s); state == nil || state.Selected != "eins" {
		t.Fatalf("a swipe with one window must keep the selection: %+v", state)
	}
	if got := exposeStateOf(t, s).Deadline; got.Sub(deadline) != 5*time.Second {
		t.Fatalf("a swipe with one window must extend the deadline: %v -> %v", deadline, got)
	}
}

// TestExposeSwipeAndHomeApplyInIDOrder checks that a swipe and a button in
// one sync keep the order of their event IDs.
func TestExposeSwipeAndHomeApplyInIDOrder(t *testing.T) {
	twelve := []string{"eins", "zwei", "drei", "vier", "fuenf", "sechs", "sieben", "acht", "neun", "zehn", "elf", "zwoelf"}
	s, dev, _ := exposeServer(t, true, "pages: ["+strings.Join(twelve, ", ")+"]\n")
	displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	capacity := exposeViewNow(t, s).capacity
	dev.req.Reason = "touch"
	dev.req.Swipes = []syncSwipe{{ID: 1, Direction: swipeLeft}}
	dev.req.Events = []syncEvent{{ID: 2, Type: "button", Button: buttonHome}}
	out := displayPage(t, s, dev)
	dev.req.Reason = "timer"
	if !strings.Contains(pagePath(out), "/pages/small/"+twelve[capacity]+"/") {
		t.Fatalf("swipe then home must confirm the next window selection: %q", pagePath(out))
	}
	if exposeStateOf(t, s) != nil {
		t.Fatal("home must close the expose view")
	}
}

// TestExposeSwipeOutsideViewDoesNothing checks that a swipe outside the expose
// view neither changes the page nor the cursor (ADR 0227).
func TestExposeSwipeOutsideViewDoesNothing(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	first := displayPage(t, s, dev)
	out := swipeExpose(t, s, dev, swipeLeft)
	if pagePath(out) != pagePath(first) {
		t.Fatalf("a swipe outside the expose view must keep the page: %q vs %q", pagePath(out), pagePath(first))
	}
	if exposeStateOf(t, s) != nil {
		t.Fatal("a swipe outside the expose view must not open it")
	}
	if st := s.state["AABBCCDDEE01"]; st.Page != 0 || st.PageName != "eins" {
		t.Fatalf("a swipe outside the expose view must not move the cursor: %+v", st)
	}
}

// TestExposeSwipeNeedsTouchAndShown checks that a device without enabled touch
// ignores swipes and a swipe for a stale overlay changes nothing.
func TestExposeSwipeNeedsTouchAndShown(t *testing.T) {
	s, dev, _ := exposeServer(t, false, exposePlan)
	displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	swipeExpose(t, s, dev, swipeLeft)
	if state := exposeStateOf(t, s); state == nil || state.Selected != "eins" {
		t.Fatalf("a device without touch controls must ignore a swipe: %+v", state)
	}
	if view := exposeViewNow(t, s); view.page != 1 {
		t.Fatalf("a device without touch controls must stay in window one: %+v", view)
	}

	s2, dev2, _ := exposeServer(t, true, "pages: [eins, zwei, drei, vier, fuenf, sechs, sieben, acht, neun, zehn, elf, zwoelf]\n")
	displayPage(t, s2, dev2)
	press(t, s2, dev2, buttonHome)
	dev2.req.Shown = "stale"
	dev2.req.Reason = "touch"
	dev2.req.Swipes = []syncSwipe{{Direction: swipeLeft}}
	displayPage(t, s2, dev2)
	dev2.req.Reason = "timer"
	if state := exposeStateOf(t, s2); state == nil || state.Selected != "eins" {
		t.Fatalf("a swipe for a stale overlay must not move the selection: %+v", state)
	}
}

// TestExposeSwipeDeduplicatesByID checks that a repeated swipe ID is ignored
// like every other input event.
func TestExposeSwipeDeduplicatesByID(t *testing.T) {
	s, dev, _ := exposeServer(t, true, "pages: [eins, zwei, drei, vier, fuenf, sechs, sieben, acht, neun, zehn, elf, zwoelf]\n")
	displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	dev.req.Reason = "touch"
	dev.req.Swipes = []syncSwipe{{ID: 7, Direction: swipeLeft}}
	displayPage(t, s, dev)
	dev.req.Reason = "timer"
	first := stateOfExposeSelected(t, s)
	if first == "eins" {
		t.Fatalf("the first swipe must move the selection: %q", first)
	}
	dev.req.Reason = "touch"
	dev.req.Swipes = []syncSwipe{{ID: 7, Direction: swipeLeft}}
	displayPage(t, s, dev)
	dev.req.Reason = "timer"
	if got := stateOfExposeSelected(t, s); got != first {
		t.Fatalf("a repeated swipe ID moved the selection: %q -> %q", first, got)
	}
}

// stateOfExposeSelected returns the selected page of the expose state.
func stateOfExposeSelected(t *testing.T, s *Server) string {
	t.Helper()
	state := exposeStateOf(t, s)
	if state == nil {
		t.Fatal("the expose view is closed")
	}
	return state.Selected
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
	var got []string
	for _, b := range exposeViewNow(t, s).boxes {
		got = append(got, b.page)
	}
	if strings.Join(got, ",") != "eins,drei" {
		t.Fatalf("visible tiles: %v", got)
	}
}

// TestExposeLayoutFillsTheWidth checks that three pages share one row and that
// a narrow panel pages through more than it can show at once.
func TestExposeLayoutFillsTheWidth(t *testing.T) {
	p := Profile{Width: 400, Height: 300, PPI: 125, Levels: 4}
	three := exposeLayout(p, []string{"eins", "zwei", "drei"}, "eins")
	if three.cols != 3 || three.rows != 1 || three.viewports != 1 {
		t.Fatalf("three pages must share one row: %+v", three)
	}
	// The Sticky at text scale 3.0 still holds four columns and two rows.
	sticky := Profile{Width: 800, Height: 480, PPI: 236, Levels: 4, TextScale: 3}
	stickyView := exposeLayout(sticky, []string{"eins", "zwei", "drei", "vier", "fuenf", "sechs", "sieben", "acht"}, "eins")
	if stickyView.cols != 4 || stickyView.rows != 2 || stickyView.capacity != 8 || stickyView.viewports != 1 {
		t.Fatalf("Sticky at text scale 3.0: %+v", stickyView)
	}
	twelve := []string{"eins", "zwei", "drei", "vier", "fuenf", "sechs", "sieben", "acht", "neun", "zehn", "elf", "zwoelf"}
	first := exposeLayout(p, twelve, "eins")
	if first.viewports != 2 || len(first.boxes) != first.capacity || first.page != 1 {
		t.Fatalf("twelve pages must page on 400x300: %+v", first)
	}
	nextOfFirst := twelve[first.capacity]
	second := exposeLayout(p, twelve, nextOfFirst)
	if second.page != 2 || len(second.boxes) != 12-first.capacity || second.offset != first.capacity {
		t.Fatalf("selected page must show its window: %+v", second)
	}
	if second.boxes[0].page != nextOfFirst {
		t.Fatalf("second window starts at %s: %+v", nextOfFirst, second.boxes)
	}
}

// TestExposePagingFollowsSelection checks that next and previous move through
// the windows when the visible pages do not fit.
func TestExposePagingFollowsSelection(t *testing.T) {
	plan := "pages: [eins, zwei, drei, vier, fuenf, sechs, sieben, acht, neun, zehn, elf, zwoelf]\n"
	s, dev, _ := exposeServer(t, false, plan)
	twelve := []string{"eins", "zwei", "drei", "vier", "fuenf", "sechs", "sieben", "acht", "neun", "zehn", "elf", "zwoelf"}
	displayPage(t, s, dev)
	firstOut := press(t, s, dev, buttonHome)
	first := exposeViewNow(t, s)
	if first.viewports != 2 || first.page != 1 {
		t.Fatalf("first window: %+v", first)
	}
	lastOfFirst := twelve[first.capacity-1]
	nextOfFirst := twelve[first.capacity]
	for i := 0; i < first.capacity-1; i++ {
		press(t, s, dev, buttonNext)
	}
	if state := exposeStateOf(t, s); state == nil || state.Selected != lastOfFirst {
		t.Fatalf("selection before the window edge: %+v", state)
	}
	sameWindow := exposeViewNow(t, s)
	if sameWindow.page != 1 {
		t.Fatalf("the last tile of the window must stay in window one: %+v", sameWindow)
	}
	edge := press(t, s, dev, buttonNext)
	if view := exposeViewNow(t, s); view.page != 2 {
		t.Fatalf("crossing the edge must switch the window: %+v", view)
	}
	if state := exposeStateOf(t, s); state == nil || state.Selected != nextOfFirst {
		t.Fatalf("selection in window two: %+v", state)
	}
	if pagePath(edge) == pagePath(firstOut) {
		t.Fatal("the second window must draw a different image")
	}
	// The indicator sits in the bottom band: the current square is filled.
	img := decodeImage(t, s, pagePath(edge))
	bandY := s.config().Profiles["small"].Height - exposeIndicatorHeight(s.config().Profiles["small"])/2
	black := 0
	for x := 0; x < s.config().Profiles["small"].Width; x++ {
		if r, _, _, _ := img.At(x, bandY).RGBA(); r == 0 {
			black++
		}
	}
	if black == 0 {
		t.Fatal("the window indicator must be drawn")
	}
	press(t, s, dev, buttonPrevious)
	if view := exposeViewNow(t, s); view.page != 1 {
		t.Fatalf("going back must return to window one: %+v", view)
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

// TestExposeLongHomeKeepsDeadline checks that a long home does nothing, also
// not extend the deadline.
func TestExposeLongHomeKeepsDeadline(t *testing.T) {
	s, dev, now := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	deadline := exposeStateOf(t, s).Deadline
	*now = now.Add(5 * time.Second)
	pressHeld(t, s, dev, 800, buttonHome)
	if state := exposeStateOf(t, s); state == nil || !state.Deadline.Equal(deadline) {
		t.Fatalf("a long home must not change the deadline: %+v, want %v", state, deadline)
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

// TestExposePowercycleCloses checks that a power cycle closes the view.
func TestExposePowercycleCloses(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	dev.req.Reason = "powercycle"
	out := displayPage(t, s, dev)
	dev.req.Reason = "timer"
	if strings.HasPrefix(pagePath(out), "/hints/") || exposeStateOf(t, s) != nil {
		t.Fatalf("a power cycle must close the view: %q", pagePath(out))
	}
}

// TestExposeIgnoresTapOutsideAndStaleTap checks that only a fresh tap on a
// tile confirms a page.
func TestExposeIgnoresTapOutsideAndStaleTap(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	dev.req.Reason = "touch"
	dev.req.Events = []syncEvent{{Type: "touch", X: 0, Y: 0}}
	outside := displayPage(t, s, dev)
	if state := exposeStateOf(t, s); state == nil || state.Selected != "eins" {
		t.Fatalf("a tap outside a tile must keep the selection: %+v", state)
	}
	if !strings.HasPrefix(pagePath(outside), "/hints/") {
		t.Fatalf("a tap outside must keep the view open: %q", pagePath(outside))
	}
	dev.req.Reason = "touch"
	dev.req.Shown = "stale"
	box := exposeViewNow(t, s).boxes[1]
	dev.req.Events = []syncEvent{{Type: "touch", X: (box.rect.Min.X + box.rect.Max.X) / 2, Y: (box.rect.Min.Y + box.rect.Max.Y) / 2}}
	stale := displayPage(t, s, dev)
	dev.req.Reason = "timer"
	if state := exposeStateOf(t, s); state == nil || state.Selected != "eins" {
		t.Fatalf("a tap for another shown image must not choose: %+v", state)
	}
	if !strings.HasPrefix(pagePath(stale), "/hints/") {
		t.Fatalf("a stale tap must keep the view open: %q", pagePath(stale))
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
	if !strings.HasPrefix(pagePath(open), "/hints/") {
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

// TestExposeTapDropsQueuedPage checks that a choosing tap also drops a queued
// page.
func TestExposeTapDropsQueuedPage(t *testing.T) {
	s, dev, now := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev)
	s.mu.Lock()
	s.state["AABBCCDDEE01"].PendingPage = &queuedPage{Name: "drei", At: *now, Until: now.Add(time.Hour)}
	s.mu.Unlock()
	press(t, s, dev, buttonHome)
	out := tapExpose(t, s, dev, "zwei")
	if !strings.Contains(pagePath(out), "/pages/small/zwei/") {
		t.Fatalf("the tap must serve the chosen page: %q", pagePath(out))
	}
	if st := s.state["AABBCCDDEE01"]; st.PendingPage != nil {
		t.Fatalf("the tap must drop the queued page: %+v", st.PendingPage)
	}
}

// TestExposeNeedsVisiblePlanPage checks that a plan without a page for the
// display type keeps the notice page.
func TestExposeNeedsVisiblePlanPage(t *testing.T) {
	s, _ := planServer(t, "pages: [textseite]\n")
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	out := press(t, s, dev, buttonHome)
	if out["wake"] != nil || exposeStateOf(t, s) != nil {
		t.Fatalf("a plan without a visible page must not open the view: %v", out)
	}
	if strings.HasPrefix(pagePath(out), "/pages/small/") {
		t.Fatalf("the device must keep the notice page: %q", pagePath(out))
	}
}

// TestExposeTextDisplayStaysPlain checks that text displays never open the
// image overlay.
func TestExposeTextDisplayStaysPlain(t *testing.T) {
	s, _ := textServer(t, "pages: [eins, zwei]\n")
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	out := press(t, s, dev, buttonHome)
	if out["wake"] != nil || out["text"] == nil {
		t.Fatalf("a text display must keep its text sync: %v", out)
	}
	if exposeStateOf(t, s) != nil {
		t.Fatal("a text display must not open the expose view")
	}
}

// TestExposeCriticalBatteryKeepsTheWarning checks that the critical battery
// page is never replaced by the expose view.
func TestExposeCriticalBatteryKeepsTheWarning(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev)
	s.mu.Lock()
	s.state["AABBCCDDEE01"].BatteryLevel = batteryCritical
	s.mu.Unlock()
	out := press(t, s, dev, buttonHome)
	if strings.Contains(pagePath(out), "/pages/small/") || out["wake"] != nil || exposeStateOf(t, s) != nil {
		t.Fatalf("critical battery must keep its warning: %q %v", pagePath(out), out["wake"])
	}
}

// TestExposeTriggerPageOutsideRotation checks that a trigger page does not
// produce a tile and that confirming keeps the current page.
func TestExposeTriggerPageOutsideRotation(t *testing.T) {
	plan := `
pages: [eins, zwei, {page: alarm, visible: never}]
triggers:
  - when: { value: fake/state, is: low }
    page: alarm
`
	s, dev, _ := exposeServer(t, false, plan)
	withTriggerValue(t, s, "low")
	if got := pagePath(displayPage(t, s, dev)); !strings.Contains(got, "/alarm/") {
		t.Fatalf("trigger page: %q", got)
	}
	open := press(t, s, dev, buttonHome)
	if !strings.HasPrefix(pagePath(open), "/hints/") {
		t.Fatalf("home must open the expose view: %q", pagePath(open))
	}
	if state := exposeStateOf(t, s); state == nil || state.Selected != "" {
		t.Fatalf("the trigger page has no visible tile: %+v", state)
	}
	if got := pagePath(press(t, s, dev, buttonHome)); !strings.Contains(got, "/alarm/") {
		t.Fatalf("confirming without a visible selection must keep the trigger page: %q", got)
	}
}

// TestExposeAnswerCarriesExposeFlag checks that the sync answer marks the open
// expose overlay and leaves the field out on a normal page.
func TestExposeAnswerCarriesExposeFlag(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	normal := displayPage(t, s, dev)
	if _, ok := normal["expose"]; ok {
		t.Fatalf("a normal page must not carry expose: %v", normal["expose"])
	}
	open := press(t, s, dev, buttonHome)
	if got, _ := open["expose"].(bool); !got {
		t.Fatalf("the open overlay must answer expose: true: %v", open["expose"])
	}
	closed := press(t, s, dev, buttonHome)
	if _, ok := closed["expose"]; ok {
		t.Fatalf("a closed overlay page must not carry expose: %v", closed["expose"])
	}
}

// TestExposeSelectionUsesPartialPatches checks that moving the selection in
// one window sends two title-strip patches next to the full overlay fallback
// (ADR 0229).
func TestExposeSelectionUsesPartialPatches(t *testing.T) {
	s, dev, _ := exposeServer(t, false, exposePlan)
	displayPage(t, s, dev)
	open := press(t, s, dev, buttonHome)
	oldHash := imageOf(open)["hash"].(string)
	dev.req.Partial = true
	dev.req.Buffer = true
	next := press(t, s, dev, buttonNext)
	if state := exposeStateOf(t, s); state == nil || state.Selected != "zwei" {
		t.Fatalf("next must move the selection: %+v", state)
	}
	if got := imageOf(next)["hash"].(string); got == oldHash {
		t.Fatal("the overlay hash must change with the selection")
	}
	patches, ok := next["patches"].([]any)
	if !ok || len(patches) != 2 {
		t.Fatalf("a selection move must send two title patches: %v", next["patches"])
	}
	profile := s.config().Profiles["small"]
	pages := []string{"eins", "zwei", "drei"}
	boxOf := func(view exposeView, page string) exposeBox {
		for _, box := range view.boxes {
			if box.page == page {
				return box
			}
		}
		t.Fatalf("no tile for %s", page)
		return exposeBox{}
	}
	oldRect, _ := exposeTitleRect(profile, boxOf(exposeLayout(profile, pages, "eins"), "eins").rect)
	newRect, _ := exposeTitleRect(profile, boxOf(exposeLayout(profile, pages, "zwei"), "zwei").rect)
	wantRects := map[image.Rectangle]bool{oldRect: true, newRect: true}
	full := decodeImage(t, s, pagePath(next))
	for _, raw := range patches {
		patch := raw.(map[string]any)
		rect := image.Rect(int(patch["x"].(float64)), int(patch["y"].(float64)),
			int(patch["x"].(float64))+int(patch["width"].(float64)),
			int(patch["y"].(float64))+int(patch["height"].(float64)))
		if !wantRects[rect] {
			t.Fatalf("unexpected patch rectangle %v, want %v and %v", rect, oldRect, newRect)
		}
		delete(wantRects, rect)
		path, ok := patch["path"].(string)
		if !ok || !strings.HasPrefix(path, "/hints/") {
			t.Fatalf("patch path: %q", path)
		}
		qoiRec := fetchImage(t, s, path+"?format=qoi")
		if qoiRec.Code != 200 || qoiRec.Header().Get("Content-Type") != "image/qoi" ||
			!strings.HasPrefix(qoiRec.Body.String(), "qoif") {
			t.Fatalf("patch QOI download %q: %d %q", path, qoiRec.Code, qoiRec.Header().Get("Content-Type"))
		}
		img := decodeImage(t, s, path)
		if img.Bounds() != image.Rect(0, 0, rect.Dx(), rect.Dy()) {
			t.Fatalf("patch %v has bounds %v", rect, img.Bounds())
		}
		for y := 0; y < rect.Dy(); y++ {
			for x := 0; x < rect.Dx(); x++ {
				wr, wg, wb, wa := full.At(rect.Min.X+x, rect.Min.Y+y).RGBA()
				gr, gg, gb, ga := img.At(x, y).RGBA()
				if wr != gr || wg != gg || wb != gb || wa != ga {
					t.Fatalf("patch %v differs at %d,%d", rect, x, y)
				}
			}
		}
	}
	if len(wantRects) != 0 {
		t.Fatalf("missing patches for rectangles: %v", wantRects)
	}
	if got := exposeStateOf(t, s).Screen; got != imageOf(next)["hash"].(string) {
		t.Fatalf("expose screen hash %q, want %q", got, imageOf(next)["hash"])
	}
}

// TestExposePatchesNeedBufferAndShown checks that a missing partial capability,
// an invalid framebuffer or a stale shown hash falls back to the full overlay.
func TestExposePatchesNeedBufferAndShown(t *testing.T) {
	cases := []struct {
		name    string
		partial bool
		buffer  bool
		stale   bool
		layout  bool
	}{
		{"no partial capability", false, true, false, false},
		{"framebuffer lost", true, false, false, false},
		{"stale shown hash", true, true, true, false},
		{"changed visible pages", true, true, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, dev, _ := exposeServer(t, false, exposePlan)
			displayPage(t, s, dev)
			press(t, s, dev, buttonHome)
			dev.req.Partial, dev.req.Buffer = tc.partial, tc.buffer
			if tc.stale {
				dev.req.Shown = "stale"
			}
			if tc.layout {
				s.mu.Lock()
				s.state["AABBCCDDEE01"].Expose.Pages = []string{"eins", "zwei"}
				s.mu.Unlock()
			}
			out := press(t, s, dev, buttonNext)
			if _, ok := out["patches"]; ok {
				t.Fatalf("fallback must not carry patches: %v", out["patches"])
			}
			if !strings.HasPrefix(pagePath(out), "/hints/") {
				t.Fatalf("fallback must still serve the overlay: %q", pagePath(out))
			}
		})
	}
}

// TestExposeWindowChangeStaysFull checks that crossing a window boundary has
// no title patch because the whole grid changes.
func TestExposeWindowChangeStaysFull(t *testing.T) {
	plan := "pages: [eins, zwei, drei, vier, fuenf, sechs, sieben, acht, neun, zehn, elf, zwoelf]\n"
	s, dev, _ := exposeServer(t, false, plan)
	displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	view := exposeViewNow(t, s)
	dev.req.Partial = true
	dev.req.Buffer = true
	for i := 0; i < view.capacity; i++ {
		out := press(t, s, dev, buttonNext)
		got := exposeViewNow(t, s)
		crossed := i == view.capacity-1
		if got.page != view.page+1 {
			if crossed {
				t.Fatalf("the last press must cross the window: %+v", got)
			}
			continue
		}
		if !crossed {
			t.Fatalf("unexpected window change after %d presses: %+v", i+1, got)
		}
		if _, ok := out["patches"]; ok {
			t.Fatalf("a window change must send no patches: %v", out["patches"])
		}
		return
	}
	t.Fatal("expected a window change")
}

// TestExposePatchLimits checks the count and union-area fallback bounds.
func TestExposePatchLimits(t *testing.T) {
	p := Profile{Width: 1000, Height: 1000, Levels: 4}
	small := image.Rect(0, 0, 10, 10)
	four := []image.Rectangle{small, image.Rect(20, 0, 31, 10), image.Rect(40, 0, 51, 10), image.Rect(60, 0, 71, 10)}
	if !exposePatchesFit(p, four) {
		t.Fatal("four nearby small patches must fit")
	}
	five := append(append([]image.Rectangle(nil), four...), image.Rect(80, 0, 91, 10))
	if exposePatchesFit(p, five) {
		t.Fatal("more than four patches must fall back")
	}
	if exposePatchesFit(p, []image.Rectangle{small, image.Rect(990, 990, 1000, 1000)}) {
		t.Fatal("a union above one third of the panel must fall back")
	}
	if exposePatchesFit(p, nil) {
		t.Fatal("an empty patch list is not a partial update")
	}
}

// TestExposeLongJumpAcrossRowsStaysFull checks that two title strips in far
// rows exceed the union-area bound and download the full overlay instead.
func TestExposeLongJumpAcrossRowsStaysFull(t *testing.T) {
	plan := "pages: [eins, zwei, drei, vier, fuenf, sechs]\n"
	s, dev, _ := exposeServer(t, false, plan)
	displayPage(t, s, dev)
	press(t, s, dev, buttonHome)
	dev.req.Partial = true
	dev.req.Buffer = true
	out := pressHeld(t, s, dev, 800, buttonNext)
	if state := exposeStateOf(t, s); state == nil || state.Selected != "sechs" {
		t.Fatalf("long next must jump to the last visible page: %+v", state)
	}
	if view := exposeViewNow(t, s); view.page != 1 || view.viewports != 1 {
		t.Fatalf("the jump must stay in one window: %+v", view)
	}
	if _, ok := out["patches"]; ok {
		t.Fatalf("a union above one third of the panel must send no patches: %v", out["patches"])
	}
}

// TestExposeThumbnailCache checks that a scaled preview is cached for its
// render and size, and that the box average keeps black and white areas.
func TestExposeThumbnailCache(t *testing.T) {
	s := &Server{now: time.Now}
	src := render.NewCanvas(4, 4, 4)
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			src.SetColorIndex(x, y, 0)
		}
	}
	first := s.exposeThumbnail("render-1", 2, 2, 4, src)
	if first == nil || first.Bounds() != image.Rect(0, 0, 2, 2) {
		t.Fatalf("thumbnail: %v", first)
	}
	if first.Pix[0] != 0 || first.Pix[1] != 3 || first.Pix[2] != 3 || first.Pix[3] != 3 {
		t.Fatalf("box averaged pixels: %v", first.Pix)
	}
	second := s.exposeThumbnail("render-1", 2, 2, 4, src)
	if second != first {
		t.Fatal("the same render and size must reuse the thumbnail")
	}
	if other := s.exposeThumbnail("render-2", 2, 2, 4, src); other == first {
		t.Fatal("a different render must not reuse the thumbnail")
	}
}

// TestExposePreviewComesFromLastRender checks that the overlay reads the
// cached page image without composing a page again and ranks own renders above
// shared ones and ignores other devices.
func TestExposePreviewComesFromLastRender(t *testing.T) {
	s, dev, _ := exposeServer(t, true, exposePlan)
	displayPage(t, s, dev) // renders eins only
	if img := s.lastRenderedPage("small", "eins", "test", false, 4); img == nil || img.Bounds() != image.Rect(0, 0, 400, 300) {
		t.Fatalf("the rendered page must be available as a preview: %v", img)
	}
	if img := s.lastRenderedPage("small", "zwei", "test", false, 4); img != nil {
		t.Fatalf("a page never rendered has no preview: %v", img.Bounds())
	}
	rp := func(at time.Time, index byte) *renderedPage {
		pix := make([]byte, 4)
		for i := range pix {
			pix[i] = index
		}
		return &renderedPage{pix: pix, rect: image.Rect(0, 0, 2, 2), at: at}
	}
	base := time.Date(2026, time.December, 17, 12, 0, 0, 0, time.UTC)
	own := rp(base.Add(time.Minute), 1)
	shared := rp(base, 2)
	other := rp(base.Add(2*time.Hour), 3)
	ownMessage := rp(base.Add(3*time.Hour), 2)
	ownFooter := rp(base.Add(4*time.Hour), 3)
	indexOf := func(img image.Image) byte {
		t.Helper()
		if p, ok := img.(*image.Paletted); ok {
			return p.Pix[0]
		}
		return 255
	}
	s.mu.Lock()
	s.rendered = map[string]*renderedPage{
		"large/page":                 shared,
		"large/page/test":            own,
		"large/page/other":           other,
		"large/page/test/message/m1": ownMessage,
		"large/page/footer/test":     ownFooter,
	}
	s.mu.Unlock()
	if img := s.lastRenderedPage("large", "page", "test", false, 4); img == nil || indexOf(img) != 1 {
		t.Fatalf("the clean own render must win: %v", img)
	}
	if img := s.lastRenderedPage("large", "page", "test", true, 4); img == nil || indexOf(img) != 3 {
		t.Fatalf("the footer render must be found: %v", img)
	}
	// A shared render with the right bar position beats an own render with
	// the wrong one.
	s.mu.Lock()
	s.rendered = map[string]*renderedPage{
		"large/page":        shared,
		"large/page/test":   own,
		"large/page/footer": rp(base.Add(5*time.Hour), 0),
	}
	s.mu.Unlock()
	if img := s.lastRenderedPage("large", "page", "test", true, 4); img == nil || indexOf(img) != 0 {
		t.Fatalf("the shared footer render must beat the wrong own render: %v", img)
	}
	// Only another device's render is not used as a preview.
	s.mu.Lock()
	s.rendered = map[string]*renderedPage{"large/page/other": other}
	s.mu.Unlock()
	if img := s.lastRenderedPage("large", "page", "test", false, 4); img != nil {
		t.Fatal("another device's render must not be a preview")
	}
	// A shared render is the fallback when the device has no render.
	s.mu.Lock()
	s.rendered = map[string]*renderedPage{"large/page": shared}
	s.mu.Unlock()
	if img := s.lastRenderedPage("large", "page", "test", false, 4); img == nil || indexOf(img) != 2 {
		t.Fatalf("the shared render must be the fallback: %v", img)
	}
}
