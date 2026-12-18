package paperboy

import (
	"slices"
	"time"
)

// The expose view is a full-screen overview of the visible pages (ADR 0226).
// A short home opens it, a tap confirms a tile directly, next and previous
// move the selection, a short home confirms the selection, and the session
// closes itself after the input window.

// exposeLifetime is how long the expose view waits for input. It matches the
// firmware's input window after a button or touch.
const exposeLifetime = listenAfterInput

// exposeState is the persisted expose session of one device. A nil state is
// closed.
type exposeState struct {
	Selected string    `json:"selected,omitempty"` // page of the selected tile; empty keeps the current page
	Screen   string    `json:"screen,omitempty"`   // hash of the served overlay, guards a stale tap
	Pages    []string  `json:"pages,omitempty"`    // visible pages of the shown overlay, guards partial patches
	Deadline time.Time `json:"deadline,omitzero"`  // last input plus the input window
}

// exposeOverlay is the outcome of the input handling of one sync before the
// page is chosen.
type exposeOverlay struct {
	open        bool
	pages       []string // all visible pages of the plan at this moment
	selected    string
	pageButtons []string // page roles for buttons that did not operate the view
	confirmed   bool     // a tap confirmed a page; the plan must keep it like button input
}

// applyExpose folds the events of one wake into the expose session under the
// state lock. Image devices with a plan and at least one visible page open it.
// It returns whether the overlay must be rendered instead of the plan page,
// the confirmed page, and the page buttons left for the plan.
func (x *syncSession) applyExpose(cfg *Config, d *Device, st *deviceState, base []string) exposeOverlay {
	eligible := !x.textDisplay && !x.critical && x.plan.plan != nil && len(base) > 0
	touch := cfg.touch(d, st.TouchReported)
	if st.Expose != nil {
		// A timer, a power cycle, an expired deadline or a device that no
		// longer qualifies closes the session without input.
		if !eligible || x.req.Reason == "expose" || x.req.Reason == "timer" ||
			x.req.Reason == "powercycle" || !x.now.Before(st.Expose.Deadline) {
			st.Expose = nil
		} else if st.Expose.Selected != "" && !slices.Contains(base, st.Expose.Selected) {
			st.Expose.Selected = ""
		}
	}
	var pageButtons []string
	if !eligible {
		st.Expose = nil
		for _, e := range x.events {
			if e.Type != "button" {
				continue
			}
			if role, ok := buttonPageRole(e); ok {
				pageButtons = append(pageButtons, role)
			}
		}
		return exposeOverlay{pageButtons: pageButtons}
	}
	profile := cfg.Profiles[d.Profile]
	shown := st.Expose != nil && st.Expose.Screen != "" && x.req.Shown == st.Expose.Screen
	deadline := func() {
		if st.Expose != nil {
			st.Expose.Deadline = x.now.Add(exposeLifetime)
		}
	}
	confirmed := false
	for _, e := range x.events {
		if e.Type == "swipe" {
			if st.Expose == nil || !touch || !shown {
				continue
			}
			step := 0
			switch e.Direction {
			case swipeLeft:
				step = 1
			case swipeRight:
				step = -1
			}
			if step == 0 {
				continue
			}
			if next := moveExposeWindow(profile, base, st.Expose.Selected, step); next != st.Expose.Selected {
				st.Expose.Selected = next
			}
			deadline()
			continue
		}
		if e.Type == "touch" {
			if st.Expose == nil || !touch {
				continue
			}
			if shown {
				view := exposeLayout(profile, base, st.Expose.Selected)
				if box, ok := exposeHit(view.boxes, e.X, e.Y); ok {
					// A tap chooses the page directly, like the confirming home.
					st.PageName = box.page
					st.Expose = nil
					dropQueuedPage(d, st, x.now, "expose")
					confirmed = true
				}
			}
			continue
		}
		if e.Type != "button" {
			continue
		}
		long := held(e.HoldMS)
		switch e.Button {
		case buttonHome:
			if long {
				continue // a long home does nothing
			}
			if st.Expose == nil {
				st.Expose = &exposeState{
					Selected: initialExposeSelection(st, base),
					Deadline: x.now.Add(exposeLifetime),
				}
				continue
			}
			if st.Expose.Selected != "" && slices.Contains(base, st.Expose.Selected) {
				st.PageName = st.Expose.Selected
			}
			st.Expose = nil
			dropQueuedPage(d, st, x.now, "expose")
			confirmed = true
		default:
			role, ok := buttonPageRole(e)
			if !ok {
				continue
			}
			if st.Expose != nil {
				// next and previous move the selection inside the view; a
				// long press jumps to the first or last visible page.
				switch {
				case long && role == roleFirst:
					st.Expose.Selected = base[0]
				case long && role == roleLast:
					st.Expose.Selected = base[len(base)-1]
				case role == buttonNext:
					st.Expose.Selected = moveExposeSelection(base, st.Expose.Selected, 1)
				case role == buttonPrevious:
					st.Expose.Selected = moveExposeSelection(base, st.Expose.Selected, -1)
				}
				deadline()
				continue
			}
			pageButtons = append(pageButtons, role)
		}
	}
	if st.Expose != nil && !x.now.Before(st.Expose.Deadline) {
		st.Expose = nil
	}
	if st.Expose == nil {
		return exposeOverlay{pageButtons: pageButtons, confirmed: confirmed}
	}
	return exposeOverlay{open: true, pages: base, selected: st.Expose.Selected,
		pageButtons: pageButtons, confirmed: confirmed}
}

// buttonPageRole translates one page button event into the role that pages.
// A home press and a long home have no page role.
func buttonPageRole(e syncEvent) (string, bool) {
	if e.Type != "button" {
		return "", false
	}
	if held(e.HoldMS) {
		switch e.Button {
		case buttonPrevious:
			return roleFirst, true
		case buttonNext:
			return roleLast, true
		}
		return "", false
	}
	switch e.Button {
	case buttonNext, buttonPrevious:
		return e.Button, true
	}
	return "", false
}

// moveExposeSelection moves the selection by step visible pages and wraps.
// Without a selected visible page it starts at the first page for a forward
// step and at the last page for a backward step.
func moveExposeSelection(pages []string, selected string, step int) string {
	if len(pages) == 0 {
		return ""
	}
	idx := slices.Index(pages, selected)
	if idx < 0 {
		if step >= 0 {
			return pages[0]
		}
		return pages[len(pages)-1]
	}
	return pages[(idx+step+len(pages))%len(pages)]
}

// moveExposeWindow moves the selection by one page window in step direction
// and wraps around the windows. It keeps the tile position in the window, so
// a swipe changes the window without moving the selected spot inside it.
func moveExposeWindow(p Profile, pages []string, selected string, step int) string {
	view := exposeLayout(p, pages, selected)
	if view.viewports <= 1 || view.capacity <= 0 {
		return selected
	}
	idx := slices.Index(pages, selected)
	window := view.offset / view.capacity
	pos := 0
	if idx >= view.offset && idx < view.offset+view.capacity {
		pos = idx - view.offset
	}
	target := (window + step%view.viewports + view.viewports) % view.viewports
	offset := target * view.capacity
	count := min(view.capacity, len(pages)-offset)
	if pos >= count {
		pos = count - 1
	}
	if pos < 0 {
		pos = 0
	}
	return pages[offset+pos]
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
