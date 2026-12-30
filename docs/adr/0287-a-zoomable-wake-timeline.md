# 0287: A zoomable wake timeline in Stats

- Status: Accepted
- Date: 2026-12-30
- Related: ADR 0282 (the wake event ring), ADR 0104 (runtime stats in the web UI), ADR 0152 (the design system), issue #998, issue #1012

## Context

The Devices page of Stats showed a fixed window of 24 hours. It read the wake ring of [ADR 0282](../adr/0282-a-bounded-wake-event-ring.md) and drew one vertical mark per sync. The page also had two summary panels and a display filter with an Apply button. It had no way to inspect a short interval or move through time.

The ring holds 600 syncs per device. At a short interval that covers only a few hours. A fixed 24-hour window can therefore look complete while the ring ends early.

## Decision

1. `/ui/system/stats/devices` shows a selectable range over the wake ring. The default is the last hour. Presets are 5 minutes, 30 minutes, 1 hour, 6 hours and 24 hours. Explicit `from` and `to` Unix seconds name a custom range of at most 31 days.
2. The range row has earlier, later and now links. An earlier or later link shifts the window by its own length; later stops at now. Drag on the chart zooms to the selected interval. Shift-drag scrubs through time.
3. The display filter applies at once on a checkbox change. *All* and *None* remain links that keep the range. The form keeps a button inside `noscript` for browsers without JavaScript.
4. One lane per display shows the awake and sleep durations as horizontal bars. A phase starts at the first event or at an event whose gap to the previous contact is at least `wakeResyncGapMS`. The `awake_ms` of the phase start ends its awake bar. The next phase start and the awake end give the sleep duration.
5. A resync inside a phase is a small tick in its awake bar. A phase without `awake_ms` draws a hatched unknown segment between the contacts. It never counts as sleep.
6. The page removes the sleep-bucket and wake-reason panels. Five tiles show wakes, redraws, median sleep, longest sleep and awake time over the window. Median and longest sleep use the derived sleep durations. A table lists the newest notable wakes.
7. A lane draws a generic *no data before* band before its oldest event when the window starts earlier. The note names no storage source, so a later store can replace the ring without a UI change.
8. The local night band remains from 23:00 to 06:30 and appears only for windows up to 24 hours. Axis ticks adapt to the span. The page stays read-only and does not poll.
9. Each event keeps the `refresh_s` sent in that sync and its source: `floor`, `ceiling`, `plan_edge`, `plugin_hint` or `notice`. The timeline shows the timer value and source in the event tooltip, on wide sleep bars and in the *Next timer* column of the table. The sleep after a phase uses the last event of that phase, because a resync can replace the timer value. Old ring events carry no source and show none.

## Consequences

- An operator can inspect a single wake cycle at a 5-minute range and move back or forward through the day.
- The sleep calculation is honest: ESPHome firmware and older devices show unknown time, not sleep.
- The rings still bound history. A longer store replaces the reader later and keeps the page unchanged.
- Old events keep their existing fields. Their timer source stays empty until a new sync replaces them in the ring.
- The filter and range links work without JavaScript. Drag zoom, scrubbing and immediate filtering need JavaScript.
- The page reads and copies the rings under the state lock once per view. Rendering happens outside the lock.
