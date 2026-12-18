# 0226: An expose view for image devices

- Status: Accepted
- Date: 2026-12-17
- Amends: [ADR 0161](0161-home-syncs-and-the-menu-goes.md) points 1 and 3, [ADR 0224](0224-remove-widget-actions.md) points 5, 6 and 7, [ADR 0214](0214-a-queued-page-waits-for-the-next-sync.md) point 4
- Answers: issue #726

## Context

ADR 0224 removed widget actions and kept the `touch` device property for a
later expose feature. A device normally pages with `next` and `previous` only.
A short `home` only syncs the served page.

The firmware still reports touches and keeps the one-shot wake mechanism of
ADR 0064. A tap can reach Paperboy while the device is in its input window
after a button press. On e-paper the last image stays visible during deep
sleep, so an overlay must close itself when the input window ends.

A fresh render of every visible page would call the plugins of all pages on
every open. A small tile is enough to recognise a page. The last rendered
page in memory is therefore a good preview, even when it is old.

## Decision

1. **All image devices with a plan use the expose view.** The view needs a
   plan and at least one visible page. Text displays and critical battery keep
   the plain sync. The device property `touch` or the reported digitiser lets
   a tap choose a tile; without a digitiser the keys operate the view.

2. **The tiles are the visible pages.** The view shows the effective rotation
   of the plan at this moment, without pages that do not fit the display type
   and without a trigger page that is not visible. Each tile has the page
   title.

3. **The grid uses the display size.** Paperboy places as many columns and
   rows as fit tiles of at least six caption widths or about 0.8 inch at the
   panel density. The caption uses the `Tiny` role (0.55 × base text). Pages
   that fit share one balanced grid, so three pages share one row. More pages
   form windows of that capacity. The bottom of the view carries one square
   per window, with the current window filled.

4. **Previews come from the last rendered page in memory.** Paperboy looks up
   the newest cached render of that page for the device and its status bar
   position. A shared render is the fallback. It ignores renders of other
   devices and never composes the page again. A page without a render shows
   its title over a shaded frame. Paperboy scales a preview once per render
   and tile size and keeps the thumbnail in memory.

5. **A short `home` opens the view and confirms the selection.** When the view
   is closed, a short `home` opens it on the visible current page. A tap on a
   tile chooses that page directly. `next` and `previous` move the selection
   in reading order and wrap; a long `next` or `previous` jumps to the last or
   first visible page. The window follows the selection. A short `home` then
   sets the page cursor to the selected page, closes the view and serves the
   page in the same sync. The sync has button input, so `on_refresh` does not
   advance the cursor. Two short `home` presses therefore open and confirm the
   current page, which refreshes it. Confirmation drops a queued page, like a
   page button. A tap outside a tile or a tap for another shown image changes
   nothing.

6. **The view lives for the input window.** Opening or an input that changes
   the view resets the deadline to 20 seconds. A timer sync, a power cycle, an
   expired deadline or a confirming input closes the view. A long `home` does
   nothing and does not extend the deadline. While the view is open, `next`
   and `previous` never page and change no cursor, trigger or queued page.

7. **A one-shot wake closes the view.** The sync answer carries the optional
   `wake` field of ADR 0064 again, with reason `expose` and the remaining
   seconds. Paperboy shortens `listen_s` so that the wake fires at the
   deadline. Paperboy accepts `expose` as a wake reason and closes the view on
   it. The firmware does not change.

8. **The state keeps the session.** A device state gains an `expose` object
   with the selected page, the hash of the served overlay and the deadline.
   The overlay is a notice image with `last_page_kind: expose`. The overlay is
   full-screen and has no status bar.

9. **The view has one drawing.** Each tile is a framed preview with its title
   below in the `Tiny` role, without a box around the tile. The selected title
   strip is inverted. Tiles and captions use the display's palette; the
   caption stays small because the operator stands at the touch display.

10. **Swipe is a firmware step.** The firmware sends one tap per contact and
    drops later touch reports until the finger lifts. A swipe event needs
    firmware work and a separate issue. Until then the page keys scroll the
    windows on touch devices too.

## Alternatives

- **Compose every page for a fresh preview.** Rejected. It calls all plugins
  of the plan on each open and slows the sync.
- **Show titles only.** Rejected. A preview makes a page recognisable at a
  glance, and the cached render costs no work.
- **Use a square grid that wastes cells for three pages.** Rejected. The grid
  follows the panel and moves more pages into view on larger displays.
- **Open on a long `home`.** Rejected. Long presses are unreliable through
  deep sleep. A short `home` also keeps double `home` as a refresh.
- **Keep the view open until the next timer sync.** Rejected. The e-paper
  keeps the overlay visible until that sync, which can be an hour away. The
  one-shot wake restores the page after the input window.
- **Add swipe in the same change.** Rejected. It changes the firmware and the
  touch event protocol, which is a separate step.

## Consequences

- Any image device can reach a visible page with a short `home` and one keys
  or two taps.
- The device state and the devices API gain `last_page_kind: expose` while the
  view is open.
- The one-shot wake field returns to the sync answer. Firmware that predates
  ADR 0224 already ignores an unknown field and supports `wake`; newer
  firmware kept the handler.
- The preview of a page that has not rendered since the server started is
  only a shaded tile with its title.
- Swipe on touch devices needs a later firmware issue.
