# 0289: Awake time travels with the next wake row

- Status: Accepted, implemented
- Date: 2026-12-30
- Related: [ADR 0282](0282-a-bounded-wake-event-ring.md), [ADR 0288](0288-a-daily-jsonl-metric-store.md), issue #1013

## Context

The firmware measures the awake phase before deep sleep and sends that time with the next sync. The wake ring of ADR 0282 attached it to the earlier event in memory and rewrote the state file. The wake stream of ADR 0288 is append-only: a sync must not rewrite an earlier row.

## Decision

1. A new wake row stores the reported awake time of the previous phase as `prev_awake_ms`. It carries `awake_ms` only when it was migrated from an old ring row that already had the awake time.
2. On read, the store attaches `prev_awake_ms` to the start of the last phase that woke from sleep, skipping resyncs. The returned event has `awake_ms` set and no `prev_awake_ms`.
3. A negative, too long or resync awake value stays empty, as in ADR 0282. A row remains one append per sync.

## Consequences

- The writer appends one row per sync and never edits an earlier row.
- A reader sees the same events and awake times as the old ring.
- Old migrated rows and new rows mix without a migration flag.
