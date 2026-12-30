# 0282: A bounded wake event ring per device

- Status: Accepted
- Date: 2026-12-30
- Related: ADR 0080 (device state per MAC), ADR 0198 (the battery and wake history panel), ADR 0232 (the own firmware family), issue #995

## Context

The device state keeps daily and monthly wake counters: how many syncs happened, how many painted, and the reasons per bucket ([ADR 0198](../adr/0198-the-device-editor-shows-a-month-of-battery-history.md)). An operator cannot see when a display woke, what woke it, or how long it slept. A timeline of the last day needs the exact time of every sync and the gap before it.

Paperboy already knows the time of a sync, the reason the firmware sends, the served page and whether the device paints. The awake time is known only to the display: it runs from boot to deep sleep, which happens after the sync answer.

## Decision

1. `state/devices/<MAC>.json` carries `wake_events`, a bounded ring of the newest 600 syncs per device. One entry has `at`, `reason`, `sleep_ms`, `awake_ms`, `page`, `kind` and `redraw`.
2. Paperboy records the ring in the sync under the state lock, next to the daily counters. `sleep_ms` is the gap to the previous contact of that device. It stays 0 for a resync inside the listen window and for the first event. A virtual display and a stale session record nothing.
3. The daily and monthly buckets stay the long archive. The ring holds the detail, so the counters do not depend on it and an empty ring loses nothing that the archive owns.
4. The own ESP-IDF firmware measures the awake phase from boot to deep sleep, stores it in the RTC block and sends it as `awake_ms` with the next sync. Paperboy writes it to the event that started that phase; a resync inside the phase does not take it. ESPHome and older firmware omit the field, so their entries keep no awake time.
5. The ring is mobile: 600 events hold about 50 hours at a five-minute plan and about 12 days at thirty minutes. The oldest entry leaves the ring first.

## Consequences

- The operator UI can draw a timeline of when each display woke, why, and how long it slept, without a plugin or a separate history store.
- Time, reason, sleep, page and redraw need no firmware change. The awake time needs firmware 0.5.15 or newer; an older display shows only the sleep.
- The state file grows by about 60 KB at most and is rewritten on every sync. The daily buckets stay unchanged, so the archive keeps its year when the ring wraps.
- The RTC layout grows by one field. A firmware update resets the RTC block once, because the magic changes; the panel repaints on the first wake, like after any RTC layout change.
- A resync takes no awake time; the phase keeps the measurement of the wake that started it. A mains display that never deep-sleeps reports no awake time.
- The ring follows the MAC. A renamed device keeps its timeline. A forgotten state file loses it, like the cursor.
