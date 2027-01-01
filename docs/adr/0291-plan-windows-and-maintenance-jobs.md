# 0291: Plan windows and maintenance jobs

- Status: Accepted, implemented
- Date: 2026-12-31
- Related: [ADR 0287](0287-a-zoomable-wake-timeline.md), [ADR 0290](0290-battery-stats-and-operator-ui-follow-ups.md), issue #1040

## Context

The wake timeline shaded a fixed local night from 23:00 to 06:30. Plans already know their named windows, which differ by device and can carry weekdays and spans across midnight. Maintenance listed the release checks only; retention ran implicitly when a new day file opened, and the server sampler was invisible.

## Decision

1. **Plan windows replace the fixed night band.** Each wake lane and battery lane shades the named windows of its device plan. Weekdays belong to the day the window starts, also across midnight. Overlapping windows keep their own tooltip. Devices with the same plan show aligned bands; devices with different plans show their own. Uncovered time stays neutral.
2. **Maintenance lists the background jobs.** One card holds the release checks, retention rows and the sampler in one table with one action column. The retention rows are server logs, device logs and metrics with Run Now. `POST /ui/system/maintenance/job` with `kind=server-logs`, `device-logs` or `metrics` prunes files older than the retention window and returns with a count. The server metric sampler row names its minute schedule and last run. Retention continues to run on its own when a new day file opens.

## Consequences

- The chart uses the schedule the device actually follows instead of a hard-coded night.
- An operator can prune old log and metric files without waiting for the next UTC day and sees the sampler state.
- A prune run follows the same retention constants as the automatic path.
