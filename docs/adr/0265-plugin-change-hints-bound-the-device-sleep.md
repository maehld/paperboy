# 0265: Plugin change hints bound the device sleep

- Status: Accepted, implemented
- Date: 2026-12-25
- Related: [ADR 0042](0042-device-protocol.md) (device API), [ADR 0051](0051-power-source-refresh-policy.md) (refresh floor), [ADR 0126](0126-a-schedule-event-for-plugin-demand.md) (schedule and demand), [ADR 0127](0127-plan-conditions-are-values.md) (conditions are values), [ADR 0129](0129-align-timer-syncs.md) (timer alignment), [ADR 0158](0158-plans-are-pages-refresh-windows-and-triggers.md) (plans), [ADR 0192](0192-visible-windows-give-a-plan-its-rotation.md) (visibility edges), [ADR 0261](0261-a-split-layout-for-image-pages.md) (protocol 15)
- Answers: issue #959, option 2 of #739

## Context

A device sleeps until the `refresh_s` its last sync answers. The plan's
`refresh` and refresh windows are the ceiling. Plan edges for windows,
visibility and built-in trigger conditions shorten the sleep. Plugin values
in plan conditions and rendered widgets can change earlier at known moments:
a lesson ends at 08:45, a card rotates at midnight, the next departure leaves
at 10:15. Paperboy cannot know those moments, so it rechecks them only at the
plan interval.

Plugin `refresh` is the minimum interval between source reads, not a device
wake schedule. A condition-scoped ceiling (`every`) would cap every device of
the plan like the plan refresh, because all triggers evaluate on every sync.
Refresh windows already express a time-scoped ceiling.

## Decision

1. **An answer can carry a change hint.** Protocol 16 adds optional
   `next_change` to a widget result and to a value answer, as an RFC 3339
   timestamp. It names the earliest moment the answer may change. A missing
   field means no statement. Paperboy ignores a malformed hint and a hint from
   a stale result. A plugin sets a value hint with `Value.WithNextChange`; an
   optional `NextChanger` interface returns a widget's hint after a successful
   render.

2. **Hints only shorten the sleep.** The server takes the earliest hint over
   the non-stale widgets of the shown image and over the condition values
   read for the plan's triggers. It caps `refresh_s` at that moment, never
   below the power floor and never beyond the plan ceiling or its edges:

   `sleep = max(floor, min(ceiling, plan edges, earliest hint))`

   The hint behaves like an existing edge cap: it wins and is not stretched
   onto the interval grid. Text displays keep polling and ignore the hint for
   sleep. A hint at or before the sync caps the sleep at the floor.

3. **The cache honours the hint.** The hint is stored with the cached widget
   or value. Paperboy does not reuse the entry at or after it and counts the
   miss as expired. A refreshed result carries its own next hint. A reused
   pixel render takes the hint of the current composition. A stale result
   never contributes a hint.

4. **Demand follows the shorter sleep.** The last sync stores the capped
   `refresh_s`; the next expected contact, plugin demand, schedule event and
   warm pass use it as before. No protocol request changes.

5. **The plugin owns the moment; the operator owns the ceiling.** A hint
   describes deterministic changes from data the plugin has. Unpredictable
   source changes (a delayed bus, a moved appointment) stay bounded by the
   plan ceiling. A plugin does not send a hint to extend the sleep. The
   operator sets a long ceiling or a refresh window for a long rest.

6. **First consumers.** `magic` hints at the rotation slot, `timetable` at
   the next period boundary or local midnight of the selected child, and
   `pokedex` at the next rotation in random mode. Other plugins adopt the
   hint when their output has a known change moment; a widget that shows a
   per-minute countdown has a hint every minute or must present coarser
   buckets.

## Alternatives

- **A condition-scoped `every`.** Rejected: every trigger evaluates on each
  sync, so its minimum is the plan refresh for the whole device. Refresh
  windows already give a time-scoped ceiling. A second knob duplicates the
  same fact.
- **Let hints extend the sleep past the plan ceiling.** Rejected: the ceiling
  is the operator's staleness tolerance for external changes, failing plugins
  and the status bar clock. Trusting a plugin hint to sleep longer would drop
  that guarantee.
- **One hint per response.** Rejected: a page has several widgets and a plan
  several condition values with different moments. Per-item hints keep the
  earliest per page without a plugin guessing the page composition.
- **Require the hint or fail a malformed one.** Rejected: it is optional
  advice. An older plugin without a hint keeps the existing ceiling.

## Consequences

- A device wakes at a known plugin change instead of the plan ceiling. It
  never sleeps less often than the floor and never longer than the ceiling.
- An unknown source change can still wait up to the ceiling; the operator
  chooses that latency.
- Protocol 16 is additive. Every plugin rebuilds because `sdk/plugin`
  changed, and older plugins keep working without a hint.
- No firmware change. No plan syntax, editor field or data API change.
- A hint that passes during a render still needs a plugin call on that sync;
  clock-driven widgets cannot be composed before the moment they change.
