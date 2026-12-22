# 0249: Confirm a new firmware image after the first sync

- Status: Accepted, implemented
- Date: 2026-12-22
- Amends: [ADR 0232](0232-own-idf-firmware-family.md), [ADR 0234](0234-signed-ota-manifests.md)
- Related: issue #838

## Context

ADR 0232 and ADR 0234 keep the ESP-IDF bootloader rollback and the pending
version in NVS. The firmware marked a healthy pending image valid during boot.
That health check covered only the panel and NVS, before Wi-Fi, TLS or the
first sync.

A signed image that boots but fails later could not be corrected over the air.
The bootloader still requires confirmation before a reset or deep sleep. A
reset during the trial rolls back to the previous image.

## Decision

1. **Boot checks health but does not confirm.** A new image still checks the
   panel and NVS at boot. A failed check restarts without confirmation, so the
   bootloader rolls back. A healthy pending image stays unconfirmed and waits
   for its first sync.
2. **The first successful sync confirms the image.** A valid sync answer
   followed by the sync acknowledgement calls
   `esp_ota_mark_app_valid_cancel_rollback()`. The firmware logs
   `firmware update to <v> ok` to the log ring and clears the pending version.
3. **Unconfirmed starts are bounded.** Before a sleep without a successful
   sync, the firmware counts one unconfirmed start and retries the cycle.
   After three unconfirmed starts it confirms the image without a sync. This
   keeps a pure Wi-Fi or server outage from rolling the update back. The log
   ring records `firmware update to <v> confirmed without sync` as a warning.
   The LCD2004 text loop counts failed connection, clock and sync attempts the
   same way.
4. **A reset before confirmation still rolls back.** A power loss, a crash, a
   watchdog reset or a manual restart during the trial ends the trial as the
   bootloader defines. A mark failure logs an error and clears the pending
   version as before.

## Consequences

- The firmware confirms a new image only after the device reached Paperboy
  and parsed a valid sync answer.
- A Wi-Fi outage during the first boot costs up to three cycle attempts before
  the image is confirmed and the device sleeps.
- A crash or power loss before confirmation or the three-start limit still
  rolls back to the previous image.
- The OTA protocol and the server stay unchanged.
