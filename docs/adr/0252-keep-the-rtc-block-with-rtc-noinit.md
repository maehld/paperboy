# 0252: Keep the RTC block with RTC_NOINIT

- Status: Accepted, implemented; hardware verification open
- Date: 2026-12-22
- Amends: point 1 of [ADR 0211](0211-a-device-session-identifies-a-restarted-event-counter.md) (reset retention)
- Related: [ADR 0064](0064-device-protocol-v4.md), [ADR 0171](0171-a-ring-buffer-of-device-log-lines.md), [ADR 0240](0240-wake-on-touch-on-the-sticky-and-e1003.md), [ADR 0244](0244-device-actions-and-wake-settings-in-the-device-web-ui.md)
- Answers: issue #887

## Context

ADR 0211 says a deep sleep or an ordinary software reset keeps the RTC
session and event counter. The block used `RTC_DATA_ATTR`, which places it in
`.rtc.data`.

ESP-IDF 5.5.3 reloads `.rtc.data` and zeroes `.rtc.bss` on every reset except
deep sleep. Its bootloader checks `RESET_REASON_CORE_DEEP_SLEEP` before it
loads the RTC segments. Its reset-reason test expects `s_rtc_data_val == 0`
after a panic, software restart and brownout, while `RTC_NOINIT_ATTR` retains
its value in the same tests. The old block therefore lost the event queue,
log ring, shown hash, rotation, Wi-Fi cache, setup window, session and wake
schedule on a software restart, panic or watchdog reset.

## Decision

1. **The RTC block uses `RTC_NOINIT_ATTR`.** The block and its magic move from
   `.rtc.data` to `.rtc_noinit`. The layout and magic `IDF6` do not change.
2. **A magic check guards cold start.** `RTC_NOINIT` is not initialized by the
   bootloader. A power-on, a brownout that loses RTC retention or a layout
   change fails the magic and reinitializes the block. That initialization
   advances the session counter in NVS and clears the shown hash.
3. **Digital resets keep the block.** A deep sleep, panic, watchdog, external
   reset and software restart retain the block when the RTC domain keeps its
   contents. The session and event counter stay one run. The diagnostics keep
   the reset reason.
4. **A reset that clears the block still changes the session.** If a brownout
   or power loss clears RTC retention, the block reinitializes and advances
   the NVS session. The server starts a new event run from the higher session,
   so either retention outcome is consistent.

## Alternatives

- **Store the whole RTC block in NVS.** Rejected. The log ring, event queue and
  cache change often; writing them to flash would cost endurance and add a
  persistence path to every input.
- **Keep `RTC_DATA_ATTR` and correct ADR 0211 only.** Rejected. A software
  restart or panic would still drop pending events, the log ring and the
  server rotation, and the restart action would not keep the RTC state that
  ADR 0244 promised.
- **Use `RTC_NOINIT` without the magic.** Rejected. Cold power-on bytes are
  not initialized and must never look like a valid block.

## Consequences

- Software restart, panic and watchdog resets keep the event queue, log ring,
  shown hash, rotation, Wi-Fi cache, setup window, session and wake schedule.
- Power-on and brownouts that lose RTC retention reinitialize the block and
  advance the session. A brownout with retained RTC keeps the session.
- The comment and ADR 0211 expectation now match the ESP-IDF behavior; ADR
  0211 keeps its decision text and this ADR amends the retention wording.
- Power loss never guarantees memory contents. The magic is the boundary, and
  a false magic match remains astronomically unlikely.
- The change follows ESP-IDF 5.5.3 source and its reset-reason test. A panic,
  watchdog and restart test on each board is still an operator check.
