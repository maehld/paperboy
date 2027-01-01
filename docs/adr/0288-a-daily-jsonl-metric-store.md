# 0288: A daily JSONL metric store outside the device state

- Status: Accepted, decision only; implementation follows issues #1013, #1014, #1015, #1016 and #1017; the point 5 source list is amended by [ADR 0293](0293-charge-rows-carry-reported-sources-only.md)
- Date: 2026-12-30
- Supersedes: the `wake_events` ring and its timer fields in the device state of [ADR 0282](0282-a-bounded-wake-event-ring.md) and [ADR 0287](0287-a-zoomable-wake-timeline.md) (issue #1013). It also supersedes the `log` ring in the device state of [ADR 0171](0171-a-ring-buffer-of-device-log-lines.md) (issue #1015). The firmware RTC ring of ADR 0171 stays.
- Related: [ADR 0080](0080-device-state-per-mac.md), [ADR 0171](0171-a-ring-buffer-of-device-log-lines.md), [ADR 0183](0183-a-role-based-instance-layout-and-the-v3-migration.md), [ADR 0198](0198-the-device-editor-shows-a-month-of-battery-history.md), [ADR 0282](0282-a-bounded-wake-event-ring.md) and [ADR 0287](0287-a-zoomable-wake-timeline.md).
- Answers: issue #997

## Context

The device state keeps the operational continuity of a display and its history. The history grew with the battery samples, the daily averages, the wake counters, the device log lines and the 600-event wake ring of ADR 0282. The zoomable wake timeline of ADR 0287 also keeps the timer value and source in that ring. Every sync selects the whole state twice and writes the whole JSON file twice, also when only one field changed.

A five-minute plan writes 576 times a day per device. The file is roughly 250 KB at full history, so one device writes about 150 MB a day. Four weeks of exact wake events do not fit this model: they are 8,064 rows at five minutes and 40,320 rows at the one-minute floor. In the state that is several megabytes rewritten on every sync.

The operator UI also needs history that does not exist today. Plugin host counts leave the process only when the Stats page calls `Host.Stats`, and the CPU share depends on the operator opening the page. The server log goes only to stderr; journald keeps it, a container loses it on restart.

## Decision

1. **The store lives under `state/`.** History and metrics are continuity of the instance's comfort. Their loss does not stop a display, but it loses long-term history like the cursor. The backup includes `state/`, so it includes the store. Fixed retention bounds its size. Its files use mode `0600` and its directories `0700`, never broader than the device state, and no secret is copied into it. There is no new dependency.

2. **The layout is one JSONL file per UTC day per stream.** The paths are:

   ```text
   state/metrics/devices/<MAC>/wake/<YYYY-MM-DD>.jsonl            28 days
   state/metrics/devices/<MAC>/battery/hours/<YYYY-MM-DD>.jsonl   30 days
   state/metrics/devices/<MAC>/battery/days/<YYYY-MM-DD>.jsonl    366 days
   state/metrics/devices/<MAC>/battery/charges/<YYYY-MM-DD>.jsonl 366 days
   state/metrics/server/minutes/<YYYY-MM-DD>.jsonl                7 days
   state/metrics/server/five-minutes/<YYYY-MM-DD>.jsonl           28 days
   state/metrics/server/hours/<YYYY-MM-DD>.jsonl                  366 days
   state/logs/devices/<MAC>/<YYYY-MM-DD>.jsonl                    28 days
   state/logs/server/<YYYY-MM-DD>[.<part>].log                    7 days, 8 MiB per day
   ```

   `<MAC>` is the device state key in upper-case hex without separators, the same key that names `state/devices/<MAC>.json`. The stream directory names the metric class; the file name is the UTC day of the row's `at` timestamp.

3. **Metric files are compact JSON Lines.** One row is one compact JSON object with a line feed, without indentation or a header. Every row carries `at` as an RFC 3339 UTC timestamp. Fields are additive; a reader ignores an unknown field. Rows whose meaning is a local day also carry `day`. A window in local time converts to its UTC range before it selects files.

4. **The server log is plain text in the same daily-chunk layout.** Each line is the existing `slog` text format. It carries time, level, message, source and structured attributes. `grep device=living-room` therefore still works. The log uses the daily directory, append rule, rotation and retention of the metrics, but no JSON encoding and no metric reader. It opens at startup before the configuration loads, from the `-instance` directory. A failure falls back to stderr and logs once. Stderr and the file have separate log levels, both `info` by default. The Stats page sets each with its own switch. The levels live in the top-level `log` block of `config/paperboy.yaml` as `console` and `file`. A missing block or a missing key means `info` for that destination. The Stats page writes them with the manifest write rules. The log writer opens before the configuration loads at `info`; the loaded levels apply after. The log page reads the file behind the UI password.

5. **Each metric class has a fixed record and retention.**

   - **Wake events.** One row per real sync: `at`, `reason`, `sleep_ms`, `awake_ms`, `page`, `kind`, `redraw`, `refresh_s` and `timer_source`. The store keeps exact rows for 28 days. The daily and monthly counters `wake_days` and `wake_months` stay in the state as the long archive. The ring `wake_events` leaves the state. Migrated ring rows keep missing timer fields empty. A virtual display and a stale session record nothing. This class comes first.
   - **Wake timeline.** The page of ADR 0287 reads its selected range from the store outside the state lock. Its presets and custom range stay as they are. The custom range remains capped at 31 days, and the no-data band starts at the oldest stored day. The timeline shows no timer when the stored row has no timer source.
   - **Battery.** An hourly row carries `at`, `volts`, `percent`, `mah`, `ma` and `charging` for 30 days. A daily average row carries `at` at the start of its local day in UTC. It also carries `day` as the local date, plus `percent` and `volts`, for 366 days. The sync appends it once after that local day ends. The state keeps the last closed local day so a crash does not repeat the row. The current day's average comes from the hourly rows. A migrated daily row uses the start of its `day` in the timezone of the instance. A finished charging row carries `at` as its end, `start`, `end`, start and end values and its source (charger, gauge or series) for 366 days. The state keeps the last reading, the current charge episode and the last charge.
   - **Device log.** A row carries `at` (receipt time), `time` (device clock), `level`, `message`, `source` and `id`. One row per delivered firmware line with its deduplication, kept for 28 days. The device editor reads the newest 100 lines from the store. The `log` ring in the state is removed after its seed.
   - **Server and plugin samples.** One row per minute with process, storage, work and event counters. The `plugins` object carries per-plugin data. It holds cumulative counters, `started_at`, starts and restarts, last exit, latency p50 and p95, memory, CPU and cache hits, misses and miss reasons. A generation or `started_at` makes a restart visible instead of looking like negative traffic. One-minute rows stay 7 days, roll up to five-minute rows for 28 days and hourly rows for 366 days. Five-minute and hourly rows carry the same fields with `at` at the start of their interval. The sampler closes them from its buffered minute rows when the interval ends. One sampler ticker buffers one interval and flushes once. It reads a snapshot like `Host.Stats` without the host lock or state lock, logs a sampling error once and never stops the server. A gap in the samples is a signal of its own.

   The state keeps only the continuity fields, the last values and the aggregates. These are the cursor, key, readings, battery level, pending alert, queued page, expose view, firmware state, wake counters and device identity.

6. **A sync appends rows and never rewrites history.** The sync collects the metric rows under the state lock. It appends them after releasing the lock, like the state snapshot. The per-device state lock still serializes the requests of one MAC. The writer holds a small per-stream append handle, writes one complete line per call with `O_APPEND` and without per-row fsync. On open it truncates a torn trailing line without a newline. A crash or power loss loses at most the last buffered row, never an earlier line or the file. String fields have limits and are truncated before encoding. The server log uses the same append rule.

7. **Readers do not block a sync.** A reader opens the covering day files read-only, scans them in time order and filters `[from, to)`. It takes no writer lock and no state lock. A missing directory or file reads as empty. A malformed or truncated line is skipped. An unreadable file logs once and reads as empty. A read is bounded by the retention window. The server log page reads the newest lines by seeking backwards in bounded chunks from the newest part; it never loads the whole file.

8. **Retention deletes whole day files.** The pruner matches file names against the cutoff day of each stream and unlinks older files. It runs only when a writer opens a new UTC day file, never at server startup. It runs outside all locks. A failed unlink logs and retries with the next new day file. No metric file is rewritten. The server log rotates within a day into 1 MiB files. The base file counts among at most eight files per UTC day. The writer drops the oldest file of that day first. The log therefore stays within 56 MiB, also during a long debug session.

9. **`forget` removes the store of a device.** `forgetDeviceState` deletes `state/metrics/devices/<MAC>/` and `state/logs/devices/<MAC>/` with `state/devices/<MAC>.json`. A missing store directory is success. The maintenance cleanup for orphaned state uses the same path. Maintenance also lists and deletes orphan metric and device log directories without a state file. A device rename keeps its history because the directories follow the MAC.

10. **Migration seeds the store from the existing state.** At startup, each class moves its old state fields into a temporary directory for that MAC. The server does this before it serves requests. The writer renames the directory into place. It then saves the state atomically without the moved fields. The moved fields leave only after a successful seed. The wake counters, last values and continuity fields stay. A crash after the rename repeats the seed from the intact state on the next start, because no request has appended new rows yet. A partial seed is replaced, so the seed is idempotent. The state file remains the only source for the migration and no secret is copied. The instance format does not change.

11. **Secrets stay out of the log file.** A redacting handler replaces registered secret literals with `***` for both stderr and the file. The configuration registers the UI password, `download.token` and expanded plugin secrets. It repeats this on every reload. The state registers device keys. Startup lines before the configuration load carry no secrets. The log page sits behind the UI password.

## Measurement

Measured with the current `deviceState` and `wakeEvent` JSON shapes on representative data. The sample holds 600 wake events, 720 hourly battery samples and 365 daily averages. It also holds 30 daily and 12 monthly wake buckets, 100 log lines and the continuity fields.

| Case | Size | Writes per day at 5 minutes |
|---|---|---|
| Current state, indented | 282.8 KB | 576 rewrites, 166.8 MB |
| New state, indented | 7.2 KB | 576 rewrites, 4.22 MB |
| New store append | 162 B per sync | 288 appends, 0.05 MB |
| New state plus append | 14.5 KB per sync | 4.27 MB total |

The new format reduces state and append traffic by about 39 times. A metric file is rewritten zero times; retention deletes one old day file per stream per day. Four weeks of wake events are 8,064 rows or 1.31 MB at five minutes, and 40,320 rows or 6.55 MB at the one-minute floor. An hourly battery row is about 99 B (71 KB for 30 days). A daily average row is about 49 B (18 KB for a year).

## Consequences

- A sync no longer carries history in the state file. The state stays small and keeps its atomic replace rules.
- Exact wake events, battery samples, device logs, server samples and the server log survive a restart without a second database, dependency or schema.
- A read opens at most the days of its window. A missing or broken file degrades to an empty window or a shortened log page.
- Retention is by whole UTC day. A timezone change moves new rows to the new local day label; old rows keep their label.
- The server sampler runs continuously, so plugin and server series no longer depend on an open Stats page. Cumulative counters need `started_at` to read a restart.
- The log file adds at most 56 MiB on disk. A long debug session rotates parts and keeps the newest lines of the day.
- The store lives in `state/` and is part of the backup. Fixed retention bounds it: wake events are at most 6.6 MB per device over 28 days, and the server log 56 MiB.
- The migration is one-way. The state fields leave after a successful seed; the store reader is the only reader of the moved history.
- Follow-up work has one issue per metric class. The classes are store and wakes (#1013), battery (#1014), device log (#1015), sampler (#1016) and server log with its page (#1017).
