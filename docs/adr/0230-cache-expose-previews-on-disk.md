# 0230: Cache expose previews on disk and warm them at startup

- Status: Accepted, implemented
- Date: 2026-12-19
- Amends: [ADR 0226](0226-an-expose-view.md) point 4, [ADR 0139](0139-bound-the-page-caches.md) (adds a third bounded page cache)
- Answers: issue #757

## Context

The expose view reads previews from the rendered-page cache. That cache holds
only pages a device requested, stays in memory and expires. After a restart the
cache is empty, so most tiles show a shaded placeholder until each page was
shown once.

A thumbnail may be stale. A full render of a plan page is small enough to keep
and is useful across restarts.

## Decision

1. **Paperboy saves one preview per page and display type.** The file is
   `cache/previews/<display type>/<page>.png`. It holds the shared render with
   the sample device of ADR 0123 and the header status bar. `cache/` is time,
   so a cleanup may remove the files.

2. **Startup loads saved previews first.** A background pass reads the files
   for the pages that can appear in an expose view. A restart therefore shows
   saved previews before any rendering starts.

3. **The startup pass renders each eligible page once.** Eligible pages come
   from plans of image devices and fit their display type. A page with
   `visible: never` is a trigger target only and never gets a tile. The pass
   runs outside the state lock, never blocks startup and logs failures at debug
   level. A failed page keeps its previous preview. The pass runs once with the
   startup configuration and does not repeat on a reload.

4. **The preview store is separate from the rendered-page cache.** It uses its
   own lock, keeps at most 32 pages in memory and drops the least recently used
   entry. Reading a page checks the rendered-page cache first, then the preview
   store and then the saved file. A dropped preview is read from its file
   again. A live render of the device still wins over a preview.

5. **A shared device render refreshes the saved preview.** It writes the PNG
   only when its hash changed. Operator previews write no cache. A footer
   render, a device-scoped render and a status message variant leave the shared
   preview alone. A preview never enters the rendered-page cache.

## Alternatives

- **Keep previews only in memory.** Rejected. A restart before the warm pass
  completes shows placeholders even when the installation rendered before.
- **Render a page whenever the expose view opens.** Rejected. It calls the
  plugins of every visible page during input handling (ADR 0226).
- **Save only scaled thumbnails.** Rejected. One page can fill the whole
  expose view, and the view caches scaled thumbnails per tile size itself.
- **Store device-scoped renders as the preview.** Rejected. Another device
  would see the readings or battery of the first device.

## Consequences

- The expose view shows a preview after a restart, also before plugins start.
- The first start without saved previews and a running plugin still shows
  placeholders for those pages until a render succeeds.
- The startup pass runs once. A page added by a configuration reload gets its
  saved preview after its first device render or the next start.
- `cache/previews/` grows with page variants that existed while the instance
  ran. It is not backed up and may be deleted at any time.
- A page edited while Paperboy is down keeps its old preview until the warm
  pass renders it again.
