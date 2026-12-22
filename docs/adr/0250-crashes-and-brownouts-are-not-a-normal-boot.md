# 0250: Crashes and brownouts are not a normal boot

- Status: Accepted, implemented; crash injection on hardware is open
- Date: 2026-12-22
- Builds on: [ADR 0095](0095-the-logo-on-pages-and-devices.md), [ADR 0171](0171-a-ring-buffer-of-device-log-lines.md), [ADR 0211](0211-a-device-session-identifies-a-restarted-event-counter.md)
- Answers: issue #885

## Context

The board layers map every wake that is not a button, touch, motion or timer
wake to `powercycle`. A panic, a watchdog reset, a brownout and a software
restart all reached the same path as a normal power-on.

The cycle showed the power-on splash and stayed awake for three minutes for
the web UI on every one of those boots. It also had no crash-loop guard. A
firmware that crashed during startup reset and repeated the same three-minute
awake cycle.

## Decision

1. **The shared core classifies the reset reason.** `ESP_RST_POWERON` is a
   normal power-on. `ESP_RST_DEEPSLEEP` is a wake. Software and external resets
   are clean resets. Panic, interrupt watchdog, task watchdog, watchdog and
   brownout are crash resets.
2. **Only a normal power-on gets the long awake period.** The splash and the
   180-second web UI window require `ESP_RST_POWERON`. Every other reset runs
   the normal sync and sleep cycle without the splash or extra awake time.
3. **A bounded crash counter lives in NVS.** Crash resets increment
   `crash_count` up to three. A clean or power-on reset clears it. A successful
   sync clears it. A deep-sleep wake keeps it until a sync succeeds.
4. **Three consecutive crash resets sleep first.** When a crash reset finds
   the counter at the limit, the firmware logs the crash loop, sleeps the
   panel and enters deep sleep for its normal interval, with at least 60
   seconds. The next timer wake attempts one cycle again. The counter stays at
   the limit during the loop, so the loop does not write NVS on every boot.
5. **The LCD2004 text cycle waits instead of sleeping.** It has no deep sleep.
   At the crash limit it logs the loop and waits up to 60 seconds before it
   retries the cycle.

## Alternatives

- **Keep the three-minute window for crashes.** Rejected. A crash loop stays
  awake and drains the battery.
- **Reset only on the first crash and never sleep.** Rejected. Repeated crashes
  still reboot without bound.
- **Keep the crash counter in RAM or RTC memory only.** Rejected. A brownout
  can lose RTC retention, so the counter must survive the reset that it
  measures. The NVS counter stops writing at the limit, which bounds wear.
- **Sleep forever after the limit.** Rejected. A transient fault must recover
  at the next timer wake.

## Consequences

- Crashes, watchdogs, brownouts and software restarts skip the splash and the
  three-minute window.
- A crash loop retries once per normal sleep interval and writes NVS only while
  the counter rises to the limit.
- The NVS namespace gains `crash_count`; factory reset erases it.
- The diagnostics still show the reset reason and the log ring keeps the crash
  loop warning.
- The classification uses the ESP-IDF 5.5.3 reset reasons. The host test covers
  the rules; a real panic, watchdog and brownout injection on every board is
  still an operator check.
