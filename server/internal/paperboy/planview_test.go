package paperboy

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPlanViewShowsPagesAndInterval checks that the plan view names the
// effective interval, the next window edge and previews every page without
// touching the device state.
func TestPlanViewShowsPagesAndInterval(t *testing.T) {
	s, _ := planServer(t, testPlan)
	s.warmExposePreviews(context.Background())
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	s.mu.Lock()
	before := *s.state["AABBCCDDEE01"]
	s.mu.Unlock()

	rec := htmlRequest(t, s, "/ui/devices/test/plan")
	if rec.Code != http.StatusOK {
		t.Fatalf("plan view: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"refresh <strong>every 5 min</strong>",
		"next change Wed 19:00 → every 30 min",
		`src="/ui/previews/small/eins"`,
		"alarm",
		"never",
		"not in the rotation",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("plan view misses %q: %s", want, body)
		}
	}

	body = htmlRequest(t, s, "/ui/devices/test/plan?at=2026-10-21T20%3A30").Body.String()
	if !strings.Contains(body, "refresh <strong>every 30 min</strong>") || !strings.Contains(body, "next change Thu 07:00 → every 5 min") {
		t.Fatalf("plan view at 20:30: %s", body)
	}

	s.mu.Lock()
	after := *s.state["AABBCCDDEE01"]
	s.mu.Unlock()
	if after.Trigger != before.Trigger || after.Page != before.Page || after.PageName != before.PageName || after.LastSeen != before.LastSeen {
		t.Fatalf("plan view changed the device state: %+v -> %+v", before, after)
	}

	if rec := htmlRequest(t, s, "/ui/devices/test/plan?at=tomorrow"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad time: %d", rec.Code)
	}
	if rec := preview(t, s, "/api/preview/small/eins?at=2026-10-21T20:30"); rec.Code != http.StatusOK {
		t.Fatalf("preview at a time: %d %s", rec.Code, rec.Body)
	}
}

// TestPlanViewShowsRefreshMode names the mode at the selected time and a mode
// change at the next refresh edge (ADR 0193).
func TestPlanViewShowsRefreshMode(t *testing.T) {
	s, _ := planServer(t, `
windows:
  day: { from: "07:00", to: "19:00" }
pages: [eins, zwei]
on_refresh: current
refresh:
  default: 30m
  windows:
    - { window: day, interval: 30m, on_refresh: cycle }
`)
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	body := htmlRequest(t, s, "/ui/devices/test/plan").Body.String()
	for _, want := range []string{
		"on_refresh <strong>cycle</strong>",
		"next change Wed 19:00 → on_refresh current",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("plan view misses %q: %s", want, body)
		}
	}
	body = htmlRequest(t, s, "/ui/devices/test/plan?at=2026-10-21T20%3A30").Body.String()
	for _, want := range []string{
		"on_refresh <strong>current</strong>",
		"next change Thu 07:00 → on_refresh cycle",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("plan view at 20:30 misses %q: %s", want, body)
		}
	}
}

// TestPlanViewShowsTrigger marks the page a trigger shows and its condition.
func TestPlanViewShowsTrigger(t *testing.T) {
	s, _ := planServer(t, testPlan)
	withTriggerValue(t, s, "low")
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	body := htmlRequest(t, s, "/ui/devices/test/plan").Body.String()
	for _, want := range []string{
		"trigger <strong>alarm</strong>",
		`<span class="badge active">triggered</span>`,
		`<span class="badge active">active</span>`,
		`<span class="badge match">matches</span>`,
		"alert refresh",
		"fake/state is low, urgent · now low",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("plan view misses %q: %s", want, body)
		}
	}
}

// TestPlanViewShowsShowOnce names a one-shot trigger (ADR 0200).
func TestPlanViewShowsShowOnce(t *testing.T) {
	s, _ := planServer(t, `
pages: [eins, {page: alarm, visible: never}]
triggers:
  - when: { value: fake/state, is: low }
    page: alarm
    show: once
`)
	withTriggerValue(t, s, "low")
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	body := htmlRequest(t, s, "/ui/devices/test/plan").Body.String()
	if !strings.Contains(body, "show once") {
		t.Fatalf("plan view misses the show mode: %s", body)
	}
}

// TestPlanViewSkippedAndBrokenPages shows why a page is not drawn.
func TestPlanViewSkippedAndBrokenPages(t *testing.T) {
	s, _ := planServer(t, "pages: [eins, fehlt, kaputt]\n")
	if err := os.WriteFile(filepath.Join(s.config().Pages, "kaputt.yaml"), []byte("kind: image\nlayout: {widget: paperboy/text, nope: 1}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.warmExposePreviews(context.Background())
	body := htmlRequest(t, s, "/ui/devices/test/plan").Body.String()
	for _, want := range []string{
		"Skipped: no page for this display type",
		`<p class="error">`,
		"kaputt.yaml",
		`src="/ui/previews/small/eins"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("plan view misses %q: %s", want, body)
		}
	}
	if strings.Contains(body, "/ui/previews/small/kaputt") || strings.Contains(body, "/ui/previews/small/fehlt") {
		t.Fatalf("skipped or broken pages must not be previewed: %s", body)
	}
}

func TestPlanViewUnknownDevice(t *testing.T) {
	s, _ := planServer(t, testPlan)
	if rec := htmlRequest(t, s, "/ui/devices/nope/plan"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown device: %d", rec.Code)
	}
	if rec := htmlRequest(t, s, "/ui/plan"); rec.Code != http.StatusNotFound {
		t.Fatalf("the old plan route: %d, want it gone", rec.Code)
	}
}

// TestPlanViewShowsWindows marks the visibility of a page and names the
// rotation change at the next edge (ADR 0192).
func TestPlanViewShowsWindows(t *testing.T) {
	s, _ := planServer(t, `
windows:
  day: { from: "07:00", to: "19:00" }
pages: [eins, {page: zwei, visible: day}, drei]
`)
	dev := planDevice(t, s)
	displayPage(t, s, dev)
	body := htmlRequest(t, s, "/ui/devices/test/plan").Body.String()
	for _, want := range []string{
		`<span class="badge">day</span>`,
		"next change Wed 19:00 → rotation out zwei",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("plan view misses %q: %s", want, body)
		}
	}
	// At 20:30 the page is outside its window and the next edge adds it again.
	body = htmlRequest(t, s, "/ui/devices/test/plan?at=2026-10-21T20%3A30").Body.String()
	for _, want := range []string{
		`<span class="badge off">not in the rotation</span>`,
		"next change Thu 07:00 → rotation in zwei",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("plan view at 20:30 misses %q: %s", want, body)
		}
	}
}
