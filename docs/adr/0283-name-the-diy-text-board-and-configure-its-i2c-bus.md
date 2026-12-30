# 0283: Name the DIY text board and configure its I2C bus

- Status: Accepted, implemented
- Date: 2026-12-30
- Amends: [ADR 0243](0243-port-lcd2004-to-the-own-idf-firmware.md) (hardware name and pin map)
- Related: [ADR 0044](0044-text-displays-on-the-device-api.md), [ADR 0087](0087-panel-settings-live-on-the-device.md), [ADR 0232](0232-own-idf-firmware-family.md), [ADR 0254](0254-harden-writes-to-the-device-web-ui.md)
- Answers: issue #1003

## Context

ADR 0243 ported the LCD2004 text display to the own ESP-IDF family with the
hardware name `lcd2004`. That name describes the 20 x 4 HD44780 panel, not the
device. The other hardware types (`sticky`, `e1001`, `e1003`) are finished
devices. This device is a self-assembled classic ESP32 dev board with a
PCF8574 backpack and a 20 x 4 HD44780 module. The installed ESPHome image
confirmed the default wiring SDA GPIO21, SCL GPIO22 and address 0x27 on this
build.

The I2C pins and address were compile-time constants in
`src/boards/lcd2004/board_config.h`. A DIY build can use another free GPIO
pair or the 0x3F variant of the backpack. A recompile for a wiring change does
not fit a device with its own web UI.

## Decision

1. The own-family hardware type is `esp32-lcd2004`. The firmware reports
   `hardware: esp32-lcd2004`, `family: idf` and `power: mains`. The board
   directory, PlatformIO environments, partition and SDK config files, macros,
   firmware images and factory images use the same name. The build targets a
   classic ESP32 with at least 4 MB flash and no PSRAM; it does not target
   ESP32-S2, ESP32-S3 or ESP32-C3.
2. The installed ESPHome image keeps the legacy hardware name `lcd2004` and
   image name `lcd2004-esphome-v<version>.bin` until the USB factory flash.
   Paperboy keeps the mains battery profile for both hardware names. Device
   state follows the MAC, so the USB flash keeps the state and changes the
   hardware field. The ESPHome build stays unchanged.
3. The text board stores its I2C bus settings in the `paperboy` NVS namespace:
   `lcd_sda` and `lcd_scl` (GPIO number) and `lcd_addr` (7-bit address). The
   defaults are GPIO21, GPIO22 and 0x27. A stored value that fails validation
   falls back to the defaults.
4. Valid pins are classic ESP32 output GPIOs without flash pins 6-11, UART0
   pins 1 and 3, and strapping pins 0, 2, 12 and 15. Pins 34-39 are input only.
   SDA and SCL must differ. A valid address is 0x08 to 0x77.
5. The device web UI shows a *Display settings* card on this board only. It
   posts to `/display` and validates the three values with the same rules. The
   write uses the web code as HTTP Basic auth, a CSRF token and a same-origin
   header ([ADR 0254](0254-harden-writes-to-the-device-web-ui.md)). The web
   task stores the values in NVS and marks an apply request. The main task
   reloads the panel bus and redraws the current text. A failed init logs a
   warning and leaves the web UI reachable.
6. The panel geometry (20 x 4), the PCF8574 bit map (RS P0, RW P1, EN P2,
   backlight P3, D4-D7 P4-P7) and the 100 kHz bus clock stay fixed. The device
   web UI shows the active pins, address and panel state in the diagnostics.
   The device file does not carry these settings, because they belong to the
   local wiring.

## Consequences

- The own firmware reports `esp32-lcd2004`. The version stays 0.5.15, because
  the own LCD2004 image was never installed. The release bundle carries the
  legacy `lcd2004-esphome-v<version>.bin` and `esp32-lcd2004-idf-v<version>.bin`.
- The first USB factory flash of an ESPHome LCD2004 changes its hardware name
  from `lcd2004` to `esp32-lcd2004`. It needs a new pairing as before.
- A wiring change on the built device needs no recompile. The operator changes
  the pins or address in the device web UI and the text panel re-initialises.
- A wrong new setting breaks the display but not the web UI. The operator can
  correct it on the device page.
- Hardware verification of the own port, the backlight blink and the signed
  OTA remains an operator step outside this change.
