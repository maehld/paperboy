# 0266: Pre-rendered page previews across the operator UI

- Status: Accepted, implemented
- Date: 2026-12-25
- Amends: [ADR 0054](0054-plan-preview-in-the-web-ui.md), [ADR 0123](0123-a-sample-device-in-previews.md), [ADR 0214](0214-a-queued-page-waits-for-the-next-sync.md), [ADR 0230](0230-cache-expose-previews-on-disk.md)
- Answers: issue #960

## Context

Saved previews under `cache/previews/` make the expose view independent of
plugin requests. ADR 0230 limited them to plan pages of image devices, refreshed
them at each startup and on shared device renders.

The pages list had no pictures. The Next page dialog and the plan preview
rendered every page live per request with the values of the device. A page save
left its saved preview stale until the next device render or restart.

## Decision

1. **Every page gets a saved preview per fitting display type.** Image pages
   save `cache/previews/<display type>/<page>.png`; text pages save their lines
   in `<page>.json`. Targets cover every page file and every configured display
   type of its kind and grid, including trigger-only pages and pages outside a
   plan. A preview uses the sample device of ADR 0123 and the header status bar.
   `cache/` stays disposable.

2. **Operator page previews read the saved file.** The pages list, the Next page
   dialog and the plan preview show saved previews. Overview and device cards
   keep the served device image and their live device preview fallback. The page
   editor draft, the Playground and the virtual display stay live. The Next page
   dialog and the plan preview therefore show sample-device values and the
   header bar. The `at` parameter of the plan preview selects the refresh window
   and not a render time.

3. **Freshness follows the source files and an age limit.** A preview is fresh
   when it is not older than its page file and display type file and its age is
   at most `preview_max_age`. The manifest key is a duration, defaults to 24h
   and accepts at least 1m. Startup loads saved previews and renders only
   missing, changed, invalid or expired targets. A configuration reload runs
   the same check for changed targets.

4. **Writes and reads keep previews current.** A page save invalidates its
   previews and queues background renders. Page copy, rename and delete and
   display type save, rename and delete drop or refresh affected files. A save
   waits for no render, survives render failures, holds no state lock and
   deduplicates queued targets. A read of a missing or stale preview queues a
   refresh and shows a placeholder.

5. **A UI route serves saved previews.** `GET /ui/previews/{display}/{page}` sits
   behind the UI password and serves a PNG or text lines. A missing or stale
   preview answers `404` and queues a refresh.

6. **The pages list shows small cards by default.** A card shows the base
   preview for the first fitting display type plus the four table values: name,
   kind, layout or rows, and title. It has no display type switch. `?view=list`
   keeps the table, and the browser remembers the chosen view. The Everything
   else cards on the overview show the rail icons of their destinations.

## Alternatives

- **Render previews live while the list opens.** Rejected. Every list load
  would call the plugins of every page.
- **Keep per-device saved previews.** Rejected. It multiplies the render cost,
  and the overview already shows the served device image.
- **Render every saved preview at startup.** Rejected. Persisted previews only
  need a source change or an age refresh.
- **One card per variant.** Rejected. The card stays small and uses the base
  preview of the first fitting display type. Full previews still exist for each
  display type.
- **Store separate thumbnails.** Rejected. The expose view already scales full
  previews, and its scaled cache stays bounded.

## Consequences

- One preview render serves the expose view, the pages list, the dialog and
  the plan preview.
- The Next page dialog and the plan preview lose device-specific status values
  and the footer status bar position.
- A saved preview is a snapshot at its render time. Page and display type
  changes refresh it, and `preview_max_age` bounds the age of value changes.
- `preview_max_age` sits in `config/paperboy.yaml`, and the manifest editor
  shows it.
- Text previews sit as JSON files next to the PNG files. Delete and rename
  remove them, while a hand deletion of a page or display type can leave files
  in `cache/`.
