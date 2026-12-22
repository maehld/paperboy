package paperboy

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"time"
)

// A queued page asks one device to show one page at its next sync and then
// return to its plan (ADR 0214). The device drives every request, so the state
// keeps the page with its expiry, like the manual alert (ADR 0142). The page is
// not the cursor: the plan resolves it at consume time and may overrule it.

// queuedPageLifetime is how long a queued page waits for the device, the same
// hour as a manual alert. A page from yesterday would only confuse.
const queuedPageLifetime = time.Hour

// queuedPage is one page the operator queued for the next sync of a device.
// At is when the operator asked, Until when the request expires.
type queuedPage struct {
	Name  string    `json:"name"`
	At    time.Time `json:"at"`
	Until time.Time `json:"until"`
}

// queuedPageText names a page that waits for the next sync, for the card. An
// expired request is not shown: the next sync drops it.
func queuedPageText(p *queuedPage, now time.Time) string {
	if p == nil || now.After(p.Until) {
		return ""
	}
	return p.Name
}

// dropQueuedPage clears the request and logs why it did not reach the device.
// Callers hold s.mu.
func dropQueuedPage(d *Device, st *deviceState, now time.Time, reason string) {
	req := st.PendingPage
	if req == nil {
		return
	}
	st.PendingPage = nil
	if now.After(req.Until) {
		slog.Info("queued page expired", "device", d.ID, "page", req.Name, "requested", req.At)
		return
	}
	slog.Info("queued page dropped", "device", d.ID, "page", req.Name, "reason", reason)
}

// takeQueuedPage consumes the request of this device for one sync. An expired
// request is dropped. A page that left the rotation is resolved by the mode,
// like any page that left the list (ADR 0158, 0192). The answer is the page to
// show, or an empty string. Callers hold s.mu.
func takeQueuedPage(res planResolution, d *Device, st *deviceState, pages []string, now time.Time) string {
	req := st.PendingPage
	if req == nil {
		return ""
	}
	st.PendingPage = nil
	if now.After(req.Until) {
		slog.Info("queued page expired", "device", d.ID, "page", req.Name, "requested", req.At)
		return ""
	}
	if slices.Contains(pages, req.Name) {
		slog.Info("queued page shown", "device", d.ID, "page", req.Name)
		return req.Name
	}
	name := res.resolve(req.Name, pages, res.plan.ModeAt(now), "")
	slog.Info("queued page left the rotation", "device", d.ID, "page", req.Name, "resolved", name)
	return name
}

// Refusal codes for a queued page, next to those of the manual alert.
const (
	refusePlan = "plan" // the device has no plan to pick a page from
	refusePage = "page" // the page is not in the rotation or does not fit
	refuseMAC  = "mac"  // the device file has no MAC, so no sync can carry the request
)

// queuedPageRefusalText turns a refusal code into the line on the card.
func queuedPageRefusalText(code string) string {
	switch code {
	case refuseUnknown:
		return "no device file uses this id"
	case refuseProblem:
		return "the device cannot sync; its card names the reason"
	case refusePlan:
		return "the device has no valid plan to choose a page from"
	case refusePage:
		return "the page is not in the rotation or does not fit the display type"
	case refuseMAC:
		return "the device file has no MAC address"
	}
	return ""
}

// handleDeviceQueue queues one page for the next sync of one device. The card
// posts a form, so the answer is a redirect to the device editor; a refusal
// travels as a code in the query.
func (s *Server) handleDeviceQueue(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	id := r.PathValue("id")
	code := refuseUnknown
	if d := devicesByID(cfg)[id]; d != nil {
		code = s.queuePage(r.Context(), cfg, d, r.FormValue("page"))
	}
	target := "/ui/devices/" + url.PathEscape(id)
	if code != "" {
		target += "?queue-refused=" + url.QueryEscape(code)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// handleDeviceQueueClear removes the queued page of one device.
func (s *Server) handleDeviceQueueClear(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	id := r.PathValue("id")
	if d := devicesByID(cfg)[id]; d != nil {
		s.clearQueuedPage(d)
	}
	http.Redirect(w, r, "/ui/devices/"+url.PathEscape(id), http.StatusSeeOther)
}

// queuePage writes the request into the device state and answers an empty
// string on success, or a refusal code. The page must belong to the effective
// rotation at this moment and fit the display type, so the dialog and the
// handler agree. It takes the per-device state lock before the state lock and
// writes the snapshot before releasing both, so an older snapshot cannot
// overwrite a newer one on disk (ADR 0211).
func (s *Server) queuePage(ctx context.Context, cfg *Config, d *Device, page string) string {
	if d.Problem != "" {
		return refuseProblem
	}
	if d.Plan == "" {
		return refusePlan
	}
	key := d.stateKey()
	if key == "" {
		return refuseMAC
	}
	now := s.now()
	res := s.resolvePlan(cfg, d, now, s.planValues(ctx, cfg, d.Plan, d.Profile, d))
	if res.plan == nil {
		return refusePlan
	}
	if page == "" || !slices.Contains(res.effective("", now), page) {
		return refusePage
	}
	unlock := s.lockState(key)
	defer unlock()
	s.lock("queue.lock")
	st := s.stateLocked(key)
	until := now.Add(queuedPageLifetime)
	st.PendingPage = &queuedPage{Name: page, At: now, Until: until}
	data := s.stateSnapshotLocked(st)
	s.mu.Unlock()
	s.saveState(key, data)
	slog.Info("page queued", "device", d.ID, "page", page, "until", until.Format(time.RFC3339))
	return ""
}

// clearQueuedPage removes the request and writes the state outside the state
// lock, under the per-device state lock.
func (s *Server) clearQueuedPage(d *Device) {
	key := d.stateKey()
	unlock := s.lockState(key)
	defer unlock()
	s.lock("queue.lock")
	st := s.state[key]
	if st == nil || st.PendingPage == nil {
		s.mu.Unlock()
		return
	}
	st.PendingPage = nil
	data := s.stateSnapshotLocked(st)
	s.mu.Unlock()
	s.saveState(key, data)
	slog.Info("queued page cleared", "device", d.ID)
}
