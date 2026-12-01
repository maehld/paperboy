# 0192: Visible windows give a plan its rotation

- Status: Accepted, implemented
- Date: 2026-12-01
- Supersedes: points 1 and 7 of [ADR 0158](0158-plans-are-pages-refresh-windows-and-triggers.md) (the hidden page and the trigger that lifts it)
- Amends: points 3, 4 and 11 of [ADR 0158](0158-plans-are-pages-refresh-windows-and-triggers.md) (the lost cursor, the refresh windows and the sleep boundaries), [ADR 0130](0130-what-a-plan-refresh-does.md) (what a refresh does), [ADR 0133](0133-the-page-cursor-holds-the-page.md) (the cursor)
- Related: [ADR 0066](0066-page-and-plan-api.md) (the plan API), [ADR 0069](0069-plan-editor-ui.md) (the plan editor), [ADR 0054](0054-plan-preview-in-the-web-ui.md) (the plan preview), [ADR 0033](0033-global-language-and-timezone.md) (the timezone), [ADR 0188](0188-a-firmware-pin-per-device.md) (the pattern of a deprecated key), issue #529

## Context

A plan page was visible or hidden (ADR 0158). A page that should appear only in
the morning needed `hidden: true` and a trigger with a `time` condition. That
pinned the page to the front for the whole window and made it the only trigger
page. The page was not part of the rotation, so `cycle` and `first` never
reached it.

The operator wants a page in the rotation only during a window. The refresh
schedule already has windows, but they carry `from`, `to` and `interval` inline,
so the day/night boundary was written twice. `weekday` existed only as a
trigger condition, so a weekend-only page also had to be a trigger.

## Decision

1. **Windows are named at the top level.** `windows` maps a name to `from`, `to`
   and optional `weekdays`. `from` is inclusive and `to` exclusive; a later
   `to` than `from` crosses midnight. A name follows the rules of a page name;
   `always` and `never` are reserved.

2. **`weekdays` names the weekday of the moment.** This is the rule of the
   `time` and `weekday` trigger conditions (ADR 0158). A window that crosses
   midnight is a set of minutes per weekday, so `[fri, sat]` covers a Friday
   night and `[fri]` alone does not.

3. **A page entry carries `visible`.** It is `always` (the default), `never`,
   one window or a list of windows. `always` is never written; a name-only
   entry keeps its short form. `hidden` stays readable for one release and
   becomes `visible: never`.

4. **The rotation follows the moment.** A page outside its windows and a `never`
   page are not in the rotation. They stay pages of the plan, keep their demand
   and a trigger still shows them. A trigger lifts both alike.

5. **The parser proves a visible page at every moment.** Without a page that is
   `always`, the union of the visible windows must cover every minute of the
   week. A gap is an error that names the first gap. Two visibility windows may
   overlap.

6. **A refresh entry names a window and its interval.** Two refresh entries must
   not overlap; visibility windows may. The inline form `{from, to, interval}`
   stays readable for one release: the parser adopts it as a window whose name
   is its edges, such as `0730-2200`.

7. **The cursor keeps its position.** A page that time removed from the
   rotation hands the cursor to the next declared page that is visible, also
   under `current`. A plan edit that makes the shown page invisible counts as
   such a removal, because `visible: never` replaces `hidden`. A page the plan
   no longer lists keeps the `pages[0]` fallback. `first` stays the first page
   of the current rotation.

8. **A visibility edge wakes the device only when it removes the shown page.**
   A page that joins the rotation waits for the next sync. Under
   `on_refresh: first` the edge also wakes when it changes the first page of
   the device's rotation. A
   refresh window with weekdays wakes at local midnight too, because the
   interval changes there.

9. **The editor declares the windows.** A page row picks `always`, `never` or
   windows. A refresh row names a window and its interval. A window rename
   moves every reference. The preview marks the visibility of a page and names
   the pages that join and leave the rotation at the next change.

## Alternatives

- **An inline list per page (`show: [{from, to}, …]`).** That was the first
  proposal. It leaves the day/night boundary in two places and needs a second
  shape for `refresh.windows`. Rejected by the operator.
- **`show` as the key.** The plan documentation already says "visible page",
  and `show` is the verb of a trigger. A second word for one thing breaks the
  glossary.
- **Anchor `weekdays` to the start day of a crossing window.** `[fri]` would
  then cover Friday 22:00 to Saturday 06:00. That is nicer for a night page,
  but it is a second reading of the same shape; the trigger conditions keep the
  weekday of the moment. Rejected to keep one rule.
- **Cap the sleep at every window edge.** The device would wake and, under
  `cycle`, page for a page that merely joined. A wake must have a reason on the
  screen.
- **Per-page refresh (`refresh: {every, window}` on a page).** It would make the
  interval depend on the shown page and needs its own ADR. Out of scope.
- **Keep `hidden` as a silent alias.** Two spellings of one thing, and a
  `hidden: false` next to `visible` would be ambiguous. The alias warns
  instead, like `firmware.version` (ADR 0188).

## Consequences

- A plan declares its day once. Pages and the refresh schedule name it.
- A plan can no longer be all-hidden. The parser rejects a plan that has no page
  at some moment of the week.
- A cutover from `hidden` costs no edit: the key keeps its meaning, the loader
  logs a warning once and the editor shows a note. The next save writes
  `visible` and named windows.
- A window edge that only adds a page arrives with the next scheduled sync, at
  most one interval later.
- The plan editor gets a Windows panel, and the page row loses its hide switch.
- The plan preview names the rotation, so an operator can read why a page is
  missing at a time.
- The windows are a map, so `Encode` writes them sorted by name and the file
  order of a hand-written list does not survive a save.
- The documentation owns the plan model in `02-content.md`, the sleep and the
  cursor in `03-devices.md`, the editor and the preview in `04-operator-ui.md`,
  the operator view in `content.md` and the terms in the glossary.
