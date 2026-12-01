# 0190: Check the release trains separately

- Status: Accepted
- Date: 2026-12-01
- Supersedes: the one-check part of [ADR-0154](0154-split-the-release-trains-and-add-maintenance.md)
- Amends: [ADR-0062](0062-plugin-updates-and-download-control.md) (the interval and the on-demand check)
- Answers: issue #532

## Context

[ADR-0154](0154-split-the-release-trains-and-add-maintenance.md) gave the plugin and firmware trains a page each but kept one check. That check installed both trains in one run. Both pages showed the same state and the same *Check now* button.

This coupling had three costs:

- A broken plugin release failed the whole check, so the firmware page looked broken too.
- A slow plugin download delayed the firmware train, although the two trains do not depend on each other.
- One `download.interval` set the cadence of both trains, although firmware changes rarely and plugins change often.

The Paperboy hint ran after both halves and had no state or schedule of its own.

## Decision

Each train checks on its own.

- One state per train: running, last check, last success, last error and the bundle the check used. Each train has its own lock, so two checks of the same train never overlap and a check of another train never waits.
- The background loop wakes every minute and starts each train whose own interval has passed. `download.plugin_interval` and `download.firmware_interval` set the intervals of the two installable trains. Both default to `download.interval`, which is 24 hours and at least 1 hour. A manifest with only `interval` keeps working.
- The Paperboy hint is a third, read-only train. It runs on `download.interval`, records its last check and never installs anything.
- A train with nothing to install still reads its release list and records the check and the bundle it would use. Its page then names a result instead of staying blank.
- `POST /ui/download` names the train: `train=plugins` or `train=firmware`. It starts only that train's check and returns to that train's page. A request without a known train answers `400`.
- Each page shows only its own source, channel, interval, bundle, last check, error and button. The Paperboy hint stays a read-only row on both pages and on the overview.
- The overview names each failing train with its error and a link to its page. A running check links both pages.
- A check still installs in the same run. There is no two-phase flow that checks first and installs later.

## Consequences

- A failure in one train no longer hides or fails the other. An operator sees which train broke and why.
- Each train can keep its own cadence: plugins daily, firmware weekly, for example.
- The overview can show two errors at once instead of one joined error.
- The instance holds three timers and more state. The tour through the code gains a train parameter, and every page reads one train.
- There is no migration and no new required key: the shared `interval` remains the default for both trains and the hint.
- The tests cover independent intervals, independent failures, the per-train button and the overview status.
