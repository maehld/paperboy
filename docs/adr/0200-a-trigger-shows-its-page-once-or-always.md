# 0200: A trigger shows its page once or always

- Status: Accepted, implemented
- Date: 2026-12-04
- Builds on: [ADR 0158](0158-plans-are-pages-refresh-windows-and-triggers.md), [ADR 0131](0131-a-plan-rule-alerts-the-device.md), [ADR 0133](0133-the-page-cursor-holds-the-page.md), [ADR 0192](0192-visible-windows-give-a-plan-its-rotation.md)
- Answers: issue #573

## Context

A trigger pins its page on every sync without a button role while its conditions hold ([ADR 0158](0158-plans-are-pages-refresh-windows-and-triggers.md)). `alert: once` limits only the signal, not the page. An operator wants a completion notice (the printer reports `done`) to appear once and then give way to the rotation. The current model either keeps the page or needs `visible: never`, which is not the same as a one-shot.

The page is pulled. The device asks for a page and sleeps for `refresh_s`. "Once" therefore means one sync interval, not a fixed time. A page can stay an hour on a 1 h plan and a second on a text display.

## Decision

1. **A trigger has `show: always | once`.** The default is `always`, and `Encode` writes no key for it.
2. **`always` keeps the current behavior.** The page pins on every sync without a button role.
3. **`once` pins the page only on the sync that starts the trigger.** The next sync without a button role leaves the page. The cursor resolves as if the page left the rotation. `current` returns to the page before the trigger. `cycle` continues after its declared place. `first` shows the first page of the remaining rotation. The trigger page stays in the extended list while the trigger holds, so the buttons reach it. A page that is the only visible page stays.
4. **A button ends the one-shot.** After button input the page stays where the user leaves it, also in the action mode. The next sync without input does not pull it back. This refines the issue text: a button is an acknowledgement, not a pause.
5. **The device state carries `trigger_shown`.** It marks a `once` page that waits for its restore. A state file without the field reads false. The flag is cleared when the trigger ends, a button arrives, or the page is restored.
6. **`alert` stays independent.** It keeps `never`, `once` and `refresh`. `refresh` signals at the trigger start and on every `reason: timer` sync. `show: once` with `alert: refresh` shows the page once and keeps reminding. The two fields answer different questions: when the page appears, and when the device signals.
7. **`show` does not use `refresh` as a value.** `show: always` covers every wake without a button role while the action mode is closed. It covers timer, power cycle, touch, one-shot `menu` and `result`, and the action deadline. `alert: refresh` repeats only on `reason: timer`. One word must not name two sets.
8. **The target page stays the identity of a trigger.** A plan edit that changes the page starts a new run. Two triggers with the same page are one run. A missing or stale value ends the run and the next match starts it again. A stable trigger id and a grace period are later work.

## Alternatives

- **Reuse the alert modes for the page.** It couples two independent choices and loses "pin but signal once" and "pin and remind".
- **Name the page mode `on_refresh`.** The plan key `on_refresh` already means what a timed refresh shows.
- **An event trigger on a value edge.** It needs an end condition and does not solve the page that must leave after one interval.
- **Restore on the end of the trigger.** `visible: never` with `on_refresh: current` already does this for hidden pages. `show: once` leaves earlier, and a visible page must stay in the rotation.
- **An acknowledgement field.** A button input already ends the one-shot.

## Consequences

- A one-shot page lasts one sync interval. On a 1 h plan it is visible for 1 h; on a text display for 1 s. An operator cannot set a shorter time without a shorter refresh.
- The plan editor and the preview name the show mode. The plan API and `Encode` carry it. No plugin protocol or firmware changes.
- `trigger_shown` is additive. An old state file reads false. A trigger that is already active at the update does not restore its page; the refresh mode governs the cursor.
- A state loss or a plan edit that changes the trigger page starts the trigger again. Flapping values re-fire. The documentation names both limits.
- A `show: once` trigger with a visible page leaves the page in the rotation. The buttons still reach it after the one-shot.
- The docs: `docs/design/02-content.md`, `docs/content.md`, `docs/design/03-devices.md`, `docs/design/04-operator-ui.md`, `docs/runtime.md`, the glossary and the example plan.
