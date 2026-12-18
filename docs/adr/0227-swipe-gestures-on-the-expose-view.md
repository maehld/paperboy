# 0227: Swipe gestures on the expose view

- Status: Accepted, implemented
- Date: 2026-12-18
- Amends: [ADR 0226](0226-an-expose-view.md) point 10
- Answers: issue #728

## Context

The firmware turned a touch contact into one tap with the first report. It
dropped all later reports until the finger lifted (ADR 0226 point 10). The
digitiser reports a stream of points. The firmware can therefore tell a contact
without movement from a horizontal swipe. The expose view shows pages that do
not fit in one window as several windows. A touch user needs a gesture to move
between them.

The device API rejects an unknown event type with `400`. An event of a new
type in `events` would stay in the RTC queue on an older server and fail every
later sync. The JSON decoder ignores unknown top-level fields, which gives an
additive path for older servers.

## Decision

1. **The firmware decides one event at release.** `on_touch` starts a contact
   with `pb_touch` and `on_update` feeds movement to `pb_touch_update`. Both
   use page coordinates after the existing rotation ([ADR 0102](0102-rotate-pages-onto-the-panel.md)).
   `pb_touch_release` queues a tap or one swipe. A tap is at most 800 ms
   without movement of 48 pixels and sends the existing `touch` event. A
   horizontal movement of at least 48 pixels with a larger horizontal than
   vertical part is a swipe `left` or `right`. A vertical movement above the
   threshold sends no event. Update or release drops a contact without reports
   for ten seconds.

2. **Swipes travel in a top-level `swipes` list.** Each entry has an `id` from
   the shared event counter and a `direction` of `left` or `right`. The
   firmware keeps swipes out of `events`, so an older server ignores the unknown
   field and accepts the rest of the sync. Paperboy validates the direction,
   merges events and swipes by `id`, and deduplicates them together.

3. **Paperboy moves between page windows.** A swipe `left` moves to the next
   window and a swipe `right` moves to the previous window. The windows wrap,
   and the selected tile keeps its position in the window. A swipe needs an
   open, shown expose view and an enabled digitiser. It extends the deadline.
   A swipe outside the view changes no page, cursor or view.

4. **The shared header raises all firmware images.** The touch tracking lives
   in `paperboy.h`, which every image includes. All four `fw_version` values
   rise.

## Alternatives

- **Send `type: swipe` inside `events`.** Rejected. Older servers answer `400`
  and keep the queued event, so the device cannot sync again.
- **Send a touch event together with a swipe.** Rejected. An older server would
  treat the touch as a tap and could confirm a tile while the finger moves.
- **Emit a swipe as soon as the threshold is crossed.** Rejected. A single
  contact could then produce a swipe and a tap, and one release event is
  simpler to keep in the queue.
- **Select the first tile of the target window.** Rejected. Keeping the tile
  position makes repeated swipes through windows predictable.

## Consequences

- Touch devices can swipe between expose windows, also while the page keys
  remain available.
- Updated firmware works with older Paperboy servers: they ignore the `swipes`
  field, so the gesture does nothing until the server is updated.
- A tap is sent on release instead of the first report, which adds no visible
  delay.
- The Sticky and the E1003 use the gesture. The E1001 and the LCD2004 have no
  digitiser.
