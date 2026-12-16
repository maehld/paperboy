# 0225: Per-page demand and warm pages before contact

- Status: Accepted, implemented
- Date: 2026-12-16
- Amends: [ADR 0126](0126-a-schedule-event-for-plugin-demand.md) (demand per plugin becomes demand per page), [ADR 0158](0158-plans-are-pages-refresh-windows-and-triggers.md) (the static page set is narrowed to the pages the next sync can select)
- Related: [ADR 0049](0049-plugin-widgets.md), [ADR 0138](0138-resolve-plans-outside-the-state-lock.md), [ADR 0192](0192-visible-windows-give-a-plan-its-rotation.md), [ADR 0200](0200-a-trigger-shows-its-page-once-or-always.md), [ADR 0214](0214-a-queued-page-waits-for-the-next-sync.md), issues #711, #717, #719

## Context

ADR 0158 promised that every page of a plan is warm. The cache only keeps
pages that a display showed or a preview rendered. The background loop
refreshed every cached entry of a demanded plugin. Production logs showed the
cost: 430 background creations in 96 minutes, 228 for preview keys or unshown
pages, and 135 for `departures` every 5 seconds. A cold plugin start in a plan
condition value blocked two syncs for 3.16 and 1.27 seconds.

Option 1 corrects the documentation. Option 2 warms every page and pays for
unused pages. Option 3 warms only the pages the next sync can select. The
logs supported a refined option 3.

## Decision

1. **The demand is per page.** The server computes one warm set per device for
   its next expected contact. It contains the page the next timed sync selects
   under the plan's `on_refresh`, the page of a predictable trigger and a
   valid queued page. A trigger is predictable with the time, date and weekday
   at the contact and the last known plugin values. A page that only a button
   can reach stays cold.
2. **The server runs a warm pass every 5 seconds.** It works on devices on
   schedule within 30 seconds of their contact. It reads plan values first,
   so a cold condition plugin starts before the device asks. It then selects
   the warm pages on a copy of the device state and publishes their demand
   keyed by an internal warm key. The key names profile, page, title, position
   and count, and the device for text values.
3. **A warm page requests cells or values, not a composed page.** From 25
   seconds before the contact the pass sends the cell batches of an image
   page or the value batch of a text page through the normal plugin cache.
   It skips built-in widgets, never encodes a page and never touches the
   rendered-page cache. A page is warmed once per expected contact.
4. **The widget host refreshes only warm pages.** An entry carries its warm
   key. With per-page demand the background loop refreshes only entries whose
   key names the next contact. Preview keys, unselected pages and pages outside
   every trigger stay untouched. It refreshes at most once per contact and
   only when the result stays fresh at the contact (issue #719).
5. **Plugin data demand covers candidate pages and condition values.** The
   plugin schedule considers the pages that can be next without asking plugin
   values: the cursor page, the cycle successor or first page, trigger targets
   and a valid queued page. It also covers every plugin of a trigger condition.
   The warm pass narrows the widget set with the current values.
6. **The promise is what the warm set guarantees.** The pages the next timed
   sync can select are warm before the contact. A button page can be cold. A
   trigger whose plugin value changes between the warm pass and the contact
   can also leave its page cold for that sync.

## Alternatives

- **Correct only the documentation.** Rejected: a cold condition plugin still
  blocks the hot path for seconds after a restart.
- **Warm every page of every plan.** Rejected: it pays for pages that never
  appear and for preview-like keys that no sync uses.
- **Keep plugin-wide demand.** Rejected: the logs showed 89% background
  creations and refreshes of entries no sync selected.
- **Warm the composed page with its status bar.** Rejected: the status bar is
  dynamic and internal chrome, and a composed page wastes CPU and memory.
- **Warm every trigger page regardless of its conditions.** Rejected: it costs
  a request for triggers that cannot match at the contact.

## Consequences

- A cold condition plugin or page plugin starts in the warm pass. The next
  sync finds its data and cells ready.
- The widget cache no longer refreshes preview entries or unshown pages in the
  background. They expire and are evicted after an hour without use.
- A button-only page keeps the cold path of its plugin. A late enum change can
  make a trigger page cold for one sync. Both are normal cache misses.
- The warm pass adds one batch per warm page per contact. Plugin calls and
  plan values run outside the state lock; selection uses a short lock on a
  state copy. It reads plan values through the normal value cache.
- A `max_age` shorter than the warm lead can expire before the contact. Issue
  #719 limits its refresh to once near the contact; the sync can still ask
  the plugin from memory.
- No protocol change. No plugin version rises.
