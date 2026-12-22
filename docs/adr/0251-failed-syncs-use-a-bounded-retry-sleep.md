# 0251: Failed syncs use a bounded retry sleep

- Status: Accepted, implemented; hardware verification open
- Date: 2026-12-22
- Builds on: [ADR 0042](0042-device-protocol.md), [ADR 0051](0051-power-source-refresh-policy.md), [ADR 0226](0226-an-expose-view.md)
- Answers: issue #886

## Context

A successful sync stores `refresh_s` and an optional one-shot wake delay in
the RTC block. A failed sync did not change either value.

An open expose view sets a one-shot wake as short as one second. Its timer
wakes the device, but Wi-Fi can fail before the cycle consumes the one-shot
reason. The device then slept with the old one-second delay and repeated the
wake. A failed sync after consuming the reason also kept an old small
`refresh_s`.

## Decision

1. **The wake consumes its one-shot delay.** `pb_init` clears `next_s` on every
   boot. A non-deep-sleep reset also clears `next_reason`. A deep-sleep wake
   keeps `next_reason` so the successful sync still reports it.
2. **A failed wake records one failure and backs off.** Wi-Fi connection
   failure, clock failure and a sync without a valid answer call
   `pb_note_sync_failure`. It clears `next_s`, raises the RTC failure counter
   and sets `refresh_s` to a bounded delay.
3. **The delay starts at 60 seconds and doubles to 900 seconds.** Failures
   zero and one sleep 60 seconds. Further consecutive failures double the
   sleep until the 15-minute cap. A successful sync sets the counter to zero
   and applies the server's `refresh_s` and wake again.
4. **The reason survives a failed wake.** `pb_note_sync_failure` keeps
   `next_reason`. When a later sync answers, it still carries the one-shot
   reason of the wake that was delayed.
5. **Setup and post-sync failures keep their schedules.** Missing
   configuration and registration use their 15-minute and five-minute setup
   windows. A failed download or paint after a valid sync answer keeps the
   server's schedule.

## Alternatives

- **Clamp only `pb_sleep_seconds`.** Rejected. It hides a stale wake reason and
  does not grow the delay during a long outage.
- **Use the last `refresh_s` only.** Rejected. A one-second or ten-second
  main's refresh would still wake repeatedly during an outage.
- **Clear the one-shot reason on failure.** Rejected. A delayed expose wake
  would lose its reason and report `timer` instead.
- **Retry in a tight loop while Wi-Fi is down.** Rejected. A battery device
  drains its pack and a mains device writes flash and logs without new data.

## Consequences

- A Wi-Fi outage during an open expose view wakes no faster than every 60
  seconds and backs off to 15 minutes.
- The next successful sync reports the preserved one-shot reason and closes
  the view as before.
- The RTC block gains `sync_failures`; magic `IDF6` resets the old layout and
  advances the session on the next firmware update.
- The max delay is 15 minutes and the minimum is 60 seconds. A future plan may
  tune it, but a very short server refresh does not bypass it after a failure.
- The host test covers the backoff values. A Wi-Fi outage with an open expose
  view on real hardware is still an operator check.
