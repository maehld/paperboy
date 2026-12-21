# 0244: Device actions and wake settings in the device web UI

- Status: Accepted, implemented
- Date: 2026-12-21
- Builds on: [ADR 0131](0131-a-plan-rule-alerts-the-device.md), [ADR 0183](0183-a-role-based-instance-layout-and-the-v3-migration.md), [ADR 0232](0232-own-idf-firmware-family.md), issue #823

## Context

The device web UI serves the station network on the device itself. Operators
use it without Paperboy for panel calibration, wake settings and local
diagnostics. It already offers Sleep now and Wi-Fi forget.

An operator also needs local bench actions. A display must signal on demand
while it is open. A firmware restart must work without unplugging the device.
A factory reset must clear every local setting, not only Wi-Fi. The device
has no server connection for these actions.

## Decision

1. **The actions share one card.** The device web UI shows a *Device Actions*
   card with Sleep now, Signal, Restart and Factory reset. The card replaces
   the separate Sleep card.
2. **Each action posts to its own route.** The routes are `/sleep`, `/signal`,
   `/restart` and `/reset`. All require a same-origin POST like the other
   device routes.
3. **Signal runs the local outputs at once.** It calls `board_beep()` and
   `board_blink()`. Each board uses what it has: the Sticky beeps, the E1001
   and E1003 beep and blink. The action ignores `alert_methods`, because it is
   a local hardware test and not a server alert.
4. **Restart keeps the settings.** The cycle stops the web server, sleeps the
   panel, waits briefly for the response and calls `esp_restart()`. NVS and
   the RTC block stay intact.
5. **Factory reset clears all device settings.** The browser asks for
   confirmation before the post. The button uses the danger style. The cycle
   erases every key in the `paperboy` NVS namespace and clears the RTC block,
   then restarts into the setup hotspot. This also removes panel, touch and
   motion settings, the key, the session and a pending OTA marker.
6. **The actions act from the wake cycle.** The HTTP handlers store a request
   flag and return the response page. The cycle polls the flags with the sleep
   request, so the reset and restart paths stop the server and sleep the panel
   first. Signal runs in the cycle task and completes before the next sleep.
7. **Wake settings share one card.** The touch and motion switches sit in a
   *Wake settings* card with one save route, `/wake`. The card shows only the
   switches the board supports and saves only those fields.
8. **The device pages show no long hints.** Labels and control values carry
   the meaning. The pages omit explanatory hint paragraphs and per-field help
   text. Error and confirmation text stays.

## Alternatives

- **Forget Wi-Fi as factory reset.** Rejected. It leaves the Paperboy URL,
  key, panel, touch and motion settings in NVS.
- **Factory reset through the server API.** Rejected. The device must reset
  without a server and without a registered key.
- **Signal through the manual alert queue.** Rejected. The server queue waits
  for the next sync, and the local action must work without Paperboy.
- **Restart by watchdog timeout.** Rejected. It skips the panel sleep and
  loses the response page.

## Consequences

- The device UI has one consistent place for local actions.
- Factory reset returns the device to the setup hotspot and clears all
  local tuning, including panel waveforms.
- Signal is available on every board, but a board without an LED only beeps.
- Restart reports the boot reason `software restart` and keeps the session.
