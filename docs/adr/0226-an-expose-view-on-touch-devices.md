# 0226: An expose view on touch devices

- Status: Accepted
- Date: 2026-12-17
- Amends: [ADR 0224](0224-remove-widget-actions.md) points 5 and 7
- Answers: issue #726

## Context

ADR 0224 removed widget actions and kept the `touch` device property for a
later expose feature. A touch device can page only with `next` and `previous`.
A short `home` only syncs the served page.

The firmware still reports touches and keeps the one-shot wake mechanism of
ADR 0064. A tap can reach Paperboy while the device is in its input window
after a button press. On e-paper the last image stays visible during deep
sleep, so an overlay must close itself when the input window ends.

A fresh render of every visible page would call the plugins of all pages on
every open. A small tile is enough to recognise a page. The last rendered
page in memory is therefore a good preview, even when it is old.

## Decision

1. **Only touch devices with a plan use the expose view.** The `touch`
   property of the device file, or the value the firmware reported, enables
   it. Text displays, non-touch devices and critical battery keep the plain
   sync. Non-touch operation with the keys follows in a later step.

2. **The tiles are the visible pages.** The view shows the effective rotation
   of the plan at this moment, without pages that do not fit the display type
   and without a trigger page that is not visible. Each tile has the page
   title.

3. **Previews come from the last rendered page in memory.** Paperboy looks up
   the newest cached render of that page for the device and display type. It
   does not compose the page again and calls no plugin. A page without a
   render shows its title over a shaded area.

4. **A short `home` opens the view and confirms the selection.** When the view
   is closed, a short `home` opens it on the visible current page. A tap on a
   tile selects that page. A tap outside a tile or a tap for another shown
   image changes nothing. A short `home` then sets the page cursor to the
   selected page, closes the view and serves the page in the same sync. The
   sync has button input, so `on_refresh` does not advance the cursor. Two
   short `home` presses therefore open and confirm the current page, which
   refreshes it. The confirmation drops a queued page, like a page button.

5. **The view lives for the input window.** Opening or input resets the
   deadline to 20 seconds. A timer sync, a power cycle, an expired deadline,
   `next` or `previous` closes the view. A long `home` does nothing. A tap or
   selection while the view is open changes no cursor, trigger or queued page.

6. **A one-shot wake closes the view.** The sync answer carries the optional
   `wake` field of ADR 0064 again, with reason `expose` and the remaining
   seconds. Paperboy shortens `listen_s` so that the wake fires at the
   deadline. Paperboy accepts `expose` as a wake reason and closes the view on
   it. The firmware does not change.

7. **The state keeps the session.** A device state gains an `expose` object
   with the selected page, the hash of the served overlay and the deadline.
   The overlay is a notice image with `last_page_kind: expose`. The overlay is
   full-screen and has no status bar.

8. **The view has one drawing.** Paperboy chooses a centered tile grid with
   the largest preview area for the panel and page aspect. Each tile has a
   one-pixel frame. The selected tile has a two-pixel frame and an inverted
   title strip. Tiles use the display's palette and text scale.

## Alternatives

- **Compose every page for a fresh preview.** Rejected. It calls all plugins
  of the plan on each open and slows the sync.
- **Show titles only.** Rejected. A preview makes a page recognisable at a
  glance, and the cached render costs no work.
- **Open on a long `home`.** Rejected. Long presses are unreliable through
  deep sleep. A short `home` also keeps double `home` as a refresh.
- **Keep the view open until the next timer sync.** Rejected. The e-paper
  keeps the overlay visible until that sync, which can be an hour away. The
  one-shot wake restores the page after the input window.
- **Use the key selection on touch devices too.** Deferred. The touch path is
  simpler and the keys already page.

## Consequences

- A touch device can jump to any visible page with two taps.
- The device state and the devices API gain `last_page_kind: expose` while the
  view is open.
- The one-shot wake field returns to the sync answer. Firmware that predates
  ADR 0224 already ignores an unknown field and supports `wake`; newer
  firmware kept the handler.
- The preview of a page that has not rendered since the server started is
  only a shaded tile with its title.
