package paperboy

import (
	"image"
	"slices"
	"time"
)

// The expose view is a full-screen overview of the visible pages on a device
// with a digitiser (ADR 0226). A short home opens it, a tap selects a tile, a
// short home confirms the selection, and the session closes itself after the
// input window.

// exposeLifetime is how long the expose view waits for input. It matches the
// firmware's input window after a button or touch.
const exposeLifetime = listenAfterInput

// exposeState is the persisted expose session of one device. A nil state is
// closed.
type exposeState struct {
	Selected string    `json:"selected,omitempty"` // page of the selected tile; empty keeps the current page
	Screen   string    `json:"screen,omitempty"`   // hash of the served overlay, guards a stale tap
	Deadline time.Time `json:"deadline,omitzero"`  // last input plus the input window
}

// exposeOverlay is the outcome of the input handling of one sync before the
// page is chosen.
type exposeOverlay struct {
	open     bool
	pages    []string // visible pages of the plan at this moment
	selected string
}

// applyExpose folds the events of one wake into the expose session under the
// state lock. Only image devices with touch enabled and a visible plan page can
// open it; every other device keeps the plain home sync. It returns whether the
// overlay must be rendered instead of the plan page.
func (x *syncSession) applyExpose(cfg *Config, d *Device, st *deviceState, base []string) exposeOverlay {
	eligible := cfg.touch(d, st.TouchReported) && !x.textDisplay && !x.critical && x.plan.plan != nil && len(base) > 0
	if st.Expose != nil {
		// A timer, a power cycle, an expired deadline or a device that no
		// longer qualifies closes the session without a tap.
		if !eligible || x.req.Reason == "expose" || x.req.Reason == "timer" ||
			x.req.Reason == "powercycle" || !x.now.Before(st.Expose.Deadline) {
			st.Expose = nil
		} else if st.Expose.Selected != "" && !slices.Contains(base, st.Expose.Selected) {
			st.Expose.Selected = ""
		}
	}
	if !eligible && st.Expose == nil {
		return exposeOverlay{}
	}
	profile := cfg.Profiles[d.Profile]
	boxes := exposeLayout(profile, base)
	shown := st.Expose != nil && st.Expose.Screen != "" && x.req.Shown == st.Expose.Screen
	deadline := func() {
		if st.Expose != nil {
			st.Expose.Deadline = x.now.Add(exposeLifetime)
		}
	}
	for _, e := range x.events {
		if e.Type == "touch" {
			if st.Expose == nil || !shown {
				continue
			}
			if box, ok := exposeHit(boxes, e.X, e.Y); ok {
				st.Expose.Selected = box.page
			}
			deadline()
			continue
		}
		if e.Type != "button" {
			continue
		}
		if held(e.HoldMS) {
			// A long home does nothing (ADR 0161). A long page key still
			// pages and leaves the overlay.
			if st.Expose != nil && (e.Button == buttonNext || e.Button == buttonPrevious) {
				st.Expose = nil
			}
			continue
		}
		switch e.Button {
		case buttonHome:
			if st.Expose == nil {
				if eligible {
					st.Expose = &exposeState{
						Selected: initialExposeSelection(st, base),
						Deadline: x.now.Add(exposeLifetime),
					}
				}
				continue
			}
			if st.Expose.Selected != "" && slices.Contains(base, st.Expose.Selected) {
				st.PageName = st.Expose.Selected
			}
			st.Expose = nil
			// Confirming a page is a page choice: a queued page does not
			// replace it on this sync.
			dropQueuedPage(d, st, x.now, "expose")
		case buttonNext, buttonPrevious:
			if st.Expose != nil {
				st.Expose = nil
			}
		}
	}
	if st.Expose != nil && len(x.events) > 0 {
		deadline()
	}
	if st.Expose == nil || !eligible || !x.now.Before(st.Expose.Deadline) {
		st.Expose = nil
		return exposeOverlay{}
	}
	return exposeOverlay{open: true, pages: base, selected: st.Expose.Selected}
}

// initialExposeSelection picks the current page when it is one of the visible
// pages. A page shown by a trigger or queued overlay that is not visible leaves
// the selection empty, so confirming keeps the cursor on that page.
func initialExposeSelection(st *deviceState, base []string) string {
	if st.LastPageKind == "page" && slices.Contains(base, st.LastPage) {
		return st.LastPage
	}
	if slices.Contains(base, st.PageName) {
		return st.PageName
	}
	return ""
}

// exposeHit returns the tile under a page point.
func exposeHit(boxes []exposeBox, x, y int) (exposeBox, bool) {
	for _, box := range boxes {
		if image.Pt(x, y).In(box.rect) {
			return box, true
		}
	}
	return exposeBox{}, false
}

// exposeWake names the one-shot wake that closes an open expose view.
func exposeWake(e *exposeState, now time.Time, critical bool) *syncWake {
	if e == nil || critical {
		return nil
	}
	left := e.Deadline.Sub(now)
	if left < time.Second {
		left = time.Second
	}
	return &syncWake{Reason: wakeReasonExpose, AfterS: int(left.Seconds())}
}

// fitWakeToListen shortens a listen window that would swallow a one-shot wake:
// the firmware listens before it sleeps, so a wake after after_s seconds would
// arrive listen_s too late. The time it moves out of the window goes into the
// wake, which then fires when it was meant to (ADR 0078, 0226).
func fitWakeToListen(listen time.Duration, wake *syncWake) (time.Duration, *syncWake) {
	if wake == nil || wake.AfterS < 1 {
		return listen, wake
	}
	room := int(listen.Seconds())
	if room > wake.AfterS-1 {
		room = wake.AfterS - 1
	}
	if room < 0 {
		room = 0
	}
	wake.AfterS -= room
	return time.Duration(room) * time.Second, wake
}
