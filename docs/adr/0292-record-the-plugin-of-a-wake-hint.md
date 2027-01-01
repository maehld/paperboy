# 0292: Record the plugin of a wake hint

- Status: Accepted, implemented
- Date: 2027-01-01
- Amends: [ADR 0287](0287-a-zoomable-wake-timeline.md) (timer source in the wake view), [ADR 0290](0290-battery-stats-and-operator-ui-follow-ups.md) (timer source labels)
- Related: [ADR 0265](0265-plugin-change-hints-bound-the-device-sleep.md), [ADR 0288](0288-a-daily-jsonl-metric-store.md), issue #1043

## Context

The wake timeline named the timer source `plugin hint` when a `next_change` hint shortened the sleep. It did not name the plugin or widget that gave the hint. An operator could only guess the source from the shown page and its plugins.

## Decision

1. **The sync keeps the source of the winning hint.** A widget hint from the shown page is named as `plugin/widget`. A hint from a trigger condition value is named as `plugin/value`. This reference is the same one that the page or plan configuration uses. The earliest hint wins, and the first hint wins a tie.
2. **A wake row carries the source as optional `hint_source`.** The field appears only for `plugin_hint` after a hint shortened the sleep above the floor. A hint that reaches the floor keeps `timer_source: floor` and has no source. Old rows without the field stay valid.
3. **The wake view shows the source after `plugin hint`.** The tooltip, the wide sleep bar and the *Next timer* column show text like `4 min · plugin hint · weather/current`. The Battery phase table shows the same timer text. The colour classes and the legend stay unchanged.

## Consequences

- An operator sees which plugin, widget or value shortened a device sleep.
- The wake event grows by one optional short string. No protocol change and no plugin version bump are needed.
- The hint source is lost when the floor sets the timer. The floor is the decision that set the sleep in that case.
