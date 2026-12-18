# 0229: Partial overlay updates on the E1003

- Status: Accepted, implemented; partial refresh timing still needs an on-device measurement
- Date: 2026-12-18
- Builds on: [ADR 0226](0226-an-expose-view.md) (expose view), [ADR 0227](0227-swipe-gestures-on-the-expose-view.md) (swipes), [ADR 0105](0105-sixteen-gray-levels.md) (16 gray levels)
- Answers: issue #747

## Context

The E1003 paint phase of the expose overlay takes about 5 s, including the
fixed wait for a full-screen GC16 refresh. Moving the selection inside one
window changes only two title strips: the old strip loses its inversion and the
new strip gains it. The server renders the overlay in about 100 ms, so the
panel update dominates the interaction.

ESPHome's `it8951` component supports dirty-rectangle updates. The driver
computes one bounding box from the draw calls and aligns X to 32 pixels. In
grayscale mode it keeps GC16 for partial areas. The reduced grayscale waveforms
render wrongly on these panels.

Three places in the firmware forced full updates: `it.fill(WHITE)` before every
paint, `auto_clear_enabled` before the lambda, and `full_update_every: 1`. The
framebuffer also persists between updates, so drawing must be opaque for a patch.

## Decision

1. **The sync request gains `partial` and `buffer`.** `partial` says the
   hardware can paint partial overlay patches. `buffer` says the local
   framebuffer still holds the image named by `shown` since boot. Older
   firmware omits both and gets the full overlay. Only the E1003 sets
   `partial`.

2. **The sync answer gains `patches` next to `image`.** An entry has `path`,
   `x`, `y`, `width` and `height`. Paperboy sends at most four entries, which
   fit the 1 KiB sync answer. `image` always carries the complete overlay as
   the fallback, so older firmware ignores the additive list.

3. **Paperboy sends only small patch unions.** It sends patches only when the
   expose view stays open, the selection moves inside the same window, the
   device sent `partial` and `buffer`, and `shown` equals the stored overlay
   hash. The patches are the old and new title strips, cropped from the new
   overlay. A long `next` or `previous` inside one window also sends patches.
   The expose state stores the visible page list of the shown overlay; a
   changed list sends the full overlay. More than four rectangles or a union
   above one third of the panel sends the full overlay. Opening, confirming,
   tapping a tile, a window change and a swipe send the full overlay.

4. **The E1003 paints patches opaquely without a fill.** It sets
   `auto_clear_enabled: false` and removes the fill for patch paints. The
   firmware writes every pixel of the patch into the persistent framebuffer.
   The driver then updates only the dirty rectangle with GC16. Full paints
   keep the fill and the full-screen refresh.

5. **A full GC16 cleans ghosting regularly.** `full_update_every: 30` makes
   every 30th update a full-area GC16 refresh of the current overlay.

6. **Patches stream into one display update.** The firmware accepts up to
   eight metadata entries as a safety bound. For each patch it fetches the QOI
   body, checks the complete stream and bounds, sets the display rotation and
   draws it opaquely into the persistent framebuffer. One `component.update`
   then refreshes the accumulated dirty box with GC16. The HTTP body is
   reused, so memory does not grow with the patch count.

7. **A failed patch falls back to the full image.** Download errors, a wrong
   QOI stream, an out-of-bounds rectangle or more than eight metadata entries
   discard the patch list and fetch `image.path`. Patch paints never run when
   `buffer` is false. A deep-sleep wake starts a fresh framebuffer, so it gets
   the full overlay. A failed draw leaves `buffer` false, so the next sync
   gets the full overlay.

8. **All firmware images rise.** The shared header changes. The E1003 is
   1.12.0, the Sticky 2.19.0, the E1001 2.20.0 and the LCD2004 2.13.0.

## Alternatives

- **Change the driver component.** Rejected for this step. The existing
  component supports partial areas with GC16. Only its fixed completion wait
  stays, which is handled separately.
- **Send one union image.** Rejected. The firmware draws the two patch
  rectangles in one update, so their dirty box is already the union. Sending
  the union image would also download the unchanged pixels between the strips.
- **Use two queued updates.** Rejected. The driver has one pending update slot.
  Two refreshes can exceed the fixed wait and show a missing title strip at the
  periodic full clean.
- **Use DU or a reduced grayscale waveform.** Rejected. These waveforms render
  wrongly on the panel.
- **Send patches for every overlay.** Rejected. Opening the view and window
  changes repaint the whole grid, so only selection moves benefit.

## Consequences

- Moving the expose selection on the E1003 updates the union of two title-strip
  areas in one GC16 refresh instead of the whole panel. Its visible refresh
  time still needs a measurement on the device.
- Older Servers ignore `partial` and `buffer`; they send the full overlay.
  Older firmware ignores `patches` and downloads `image`.
- Patch images are registered as hints and served under `/hints/` with the
  device key.
- Four patches per sync are a response-size limit; the firmware keeps metadata
  room for eight. More areas need a larger sync answer and a new protocol
  limit. The union cap of one third of the panel keeps far widgets on a full
  image.
- The 3 s paint wait also covers partial updates because one update stays
  below the measured full-screen refresh bound.
