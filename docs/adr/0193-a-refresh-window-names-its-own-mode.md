# 0193: A refresh window names its own on_refresh

- Status: Accepted, implemented
- Date: 2026-12-02
- Amends: point 2 of [ADR 0158](0158-plans-are-pages-refresh-windows-and-triggers.md) (the plan-wide mode), point 3 of [ADR 0158](0158-plans-are-pages-refresh-windows-and-triggers.md) (the cursor resolves by the mode), point 9 of [ADR 0192](0192-visible-windows-give-a-plan-its-rotation.md) (the refresh row of the editor)
- Related: [ADR 0130](0130-what-a-plan-refresh-does.md) (what a refresh does), [ADR 0133](0133-the-page-cursor-holds-the-page.md) (the cursor), [ADR 0054](0054-plan-preview-in-the-web-ui.md) (the plan preview), issue #544

## Context

`on_refresh` was a plan value (ADR 0158). It decided what every timed refresh
showed for the whole day. The refresh schedule already divided the day into
windows with their own intervals. An operator who wanted `cycle` during the
day and `current` at night needed two plans, or accepted one mode all day.

The key has no per-window form, so a window could change the cadence but not
the paging. The sleep cap followed the interval only, so a mode change at an
edge would also have waited for the next normal sync.

## Decision

1. **A refresh entry may carry `on_refresh`.** It takes `cycle`, `first` or
   `current`. Without the key the entry inherits the plan value. The plan value
   stays the mode outside every window and the default of every entry.

2. **`ModeAt(now)` answers the mode of the moment.** It returns the mode of the
   refresh window that contains the moment, else the plan value. Refresh
   windows must not overlap (ADR 0192), so at most one entry answers.

3. **The runtime reads the mode at the moment.** Cursor resolution, a timed
   refresh and a trigger end use `ModeAt(now)`. The plan value remains the
   single field for the whole day.

4. **A refresh edge caps the sleep on a mode change too.** The device wakes
   when the interval or the mode changes at an edge. That wake is a timed sync,
   so the new mode applies at the edge. An edge that changes neither does not
   wake the device.

5. **The editor gives a refresh row a third field.** *On refresh* offers
   `default`, `cycle`, `first` and `current`. `default` writes no key and
   inherits the plan value. A row without a mode reads as `default`.

6. **The plan preview names the mode.** It names the mode at the selected time
   and a mode change at the next change, next to an interval change.

7. **The key stays `on_refresh`.** `mode` would be a second word for a known
   thing (glossary). An entry and the plan use the same key and the same
   values.

## Alternatives

- **A separate `mode` key in a refresh entry.** It is a second word for
  `on_refresh` and needs a second validation path. Rejected.
- **Two refresh entries with the same window and different modes.** Refresh
  windows must not overlap, and the schedule would carry two answers for one
  moment. Rejected.
- **Drop the plan-level `on_refresh`.** A plan without windows, and the time
  outside every window, would have no mode. The plan value stays.
- **A mode per page.** The mode belongs to the schedule, not to a page, and
  the interval does not depend on the shown page (ADR 0192). Out of scope.
- **Let a mode change wait for the next normal sync.** The night interval
  could be hours, so the operator would not see the intended mode at the edge.
  Rejected.

## Consequences

- A plan can cycle through its pages during the day and hold the page at night
  without a second plan.
- The mode and the interval change at the same edges, so the device has one
  reason to wake.
- The plan file gains one optional key per refresh entry. An older plan stays
  valid.
- The editor and the preview show the effective mode, so an operator can read
  why a page did or did not advance.
- The documentation owns the plan model in `02-content.md`, the sleep and the
  cursor in `03-devices.md`, the editor and the preview in `04-operator-ui.md`,
  the operator view in `content.md` and the terms in the glossary.
