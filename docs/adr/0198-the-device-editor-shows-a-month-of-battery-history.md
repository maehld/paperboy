# 0198: The device editor shows a month of battery history

- Status: Accepted
- Date: 2026-12-03
- Related: [ADR 0080](0080-device-state-per-mac.md) (state per MAC), [ADR 0106](0106-self-updating-pages-with-htmx.md) (the poll), [ADR 0170](0170-a-battery-runtime-follows-the-measurable-series.md) (the sample history and the estimate), [ADR 0171](0171-a-ring-buffer-of-device-log-lines.md) (the recent log), [ADR 0191](0191-the-device-card-lives-in-the-device-editor.md) (the card in the editor), issue #558

## Context

The runtime estimate already stored one battery sample per hour for a week. The operator could see the value but not its course. A discharge that lasts days and a charge that resets the series stayed invisible.

Every sync logged its reason and whether the page changed. Nothing kept those numbers. The operator could not tell which wakes cost battery: timer wakes, button input or redraws.

A month shows the daily rhythm and a discharge. A year at hourly resolution would grow the state file and every state write.

## Decision

1. Keep one hourly battery sample for 30 days, at most 721.
2. Condense each local day into one battery average and keep a year of them.
3. Count wakes and redraws per local day for 30 days. Fold older days into monthly buckets and keep a year.
4. A redraw is an image page whose served hash differs from the hash the device reports as shown. A text display only counts its wakes.
5. The runtime estimate follows the last seven days of hourly samples.
6. The device editor draws the 30-day curve. A collapsed chart shows the daily averages of the last year.
7. The activity shows the totals, one row per day and one row per older month with the wake reasons.
8. The devices API keeps `battery_history` at the last week. The state holds the month, the daily averages and the wake counters, so the list stays small.
9. A charge stays in the hourly series. The runtime estimate follows the samples after the last charge.

## Consequences

- The state file grows by roughly 120 KB per device at full history. Paperboy writes it twice per sync.
- A mains device that syncs often rewrites the full state each time. That costs more than the history itself.
- A retried sync counts as another wake. The redraw count is only as precise as the `shown` hash.
- Daily averages lose the detail inside a day. A charge inside a day lifts that day's average.
- A monthly bucket can cover part of a month while its recent days remain daily.
- A timezone change leaves old buckets under their old labels. New samples use the new timezone.
- The protocol does not change. Old firmware works without an update.
- If the state writes become too large, the history can move to its own file. That needs a new ADR.
