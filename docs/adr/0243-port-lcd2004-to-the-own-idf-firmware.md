# 0243: Port the LCD2004 to the own ESP-IDF firmware

- Status: Accepted, implemented; hardware verification open
- Date: 2026-12-21
- Amends: [ADR 0232](0232-own-idf-firmware-family.md) (the board list and the LCD2004 transition scope)
- Related: [ADR 0044](0044-text-displays-on-the-device-api.md), [ADR 0045](0045-text-poll-interval-from-the-plan.md), [ADR 0117](0117-text-cells-name-their-column.md), [ADR 0118](0118-text-boxes-and-overflow.md), [ADR 0131](0131-a-plan-rule-alerts-the-device.md), [ADR 0155](0155-cgram-glyphs-on-hd44780-text-displays.md), [ADR 0171](0171-a-ring-buffer-of-device-log-lines.md), [ADR 0235](0235-build-and-release-the-own-idf-firmware.md), [ADR 0237](0237-factory-images-from-the-firmware-build.md)
- Answers: issue #811

## Context

ADR 0232 kept the LCD2004 on ESPHome during the port of the image boards.
The LCD2004 is a 20 × 4 HD44780 text display behind a PCF8574 I2C expander
on a classic ESP32 dev board. It runs on mains power and has no battery,
buttons, touch controller, sensors or deep sleep.

The ESPHome text cycle never called `pb_time()` or `pb_note_boot()`. Normal
operation therefore sent no log ring entries to Paperboy. The own firmware
must close that gap and keep the text protocol, provisioning, pairing, signed
OTA and state behavior of the shared core.

The image cycle and display layer assume QOI pages and an image panel. A text
display has a different answer shape and polling path. The port must add the
text path without a second copy of register, protocol, OTA or provisioning.

## Decision

### 1. Text mode is a board capability in the shared core

The board config sets `BOARD_TEXT_DISPLAY` and the text geometry. The shared
core adds `src/core/text.*` for text parsing, scroll boxes, rows and the
HD44780 mapping. `src/text_display.cpp` implements the shared `display.h`
interface for the text board. The shared cycle branches to a text loop that
reuses provisioning, registration, sync, signed OTA, log ring and timing lines.
The image boards keep the image cycle and image display layer.

The text loop stays awake on mains power. It syncs at boot and every
`max(refresh_s, 60)` seconds. It polls `GET /api/device/text?shown=<hash>`
every `refresh_s` and accepts both 204 and 304 as unchanged. It keeps scroll
offsets while `scroll_changed` is false and resets them when it is true. It
ticks scroll boxes without blocking Wi-Fi, the web UI or OTA.

The HD44780 mapping includes the A00 characters and the five CGRAM glyphs of
ADR 0155. The board uploads the glyph bitmaps at init. It draws four 20-column
rows and blinks the backlight for `blink`; `beep` stays a no-op. Setup, pairing
and firmware-update screens are wrapped text on the panel.

### 2. One classic ESP32 board layer

`src/boards/lcd2004/` holds the pin map, the PCF8574/HD44780 driver and the
no-op sensor, touch and button stubs. The display uses I²C address 0x27, SDA
GPIO21 and SCL GPIO22. The firmware reports `hardware: lcd2004`, `family: idf`
and `power: mains`.

The `lcd2004` environment uses the `esp32dev` board, a 4 MB flash config and
`partitions_lcd2004.csv` with two 1.9 MB OTA slots. The family still uses one
`VERSION` line and one source tree. `extra_env.py`, the CMake board selection,
the CI matrix and the factory-image script learn the board. The factory script
handles both ESP32-S3 and ESP32. It reads the MCU and partition file of the
selected environment. ESP32-S3 uses bootloader offset 0x0 and ESP32 uses
0x1000.

### 3. Log ring and timing lines

The text cycle calls `pb_note_boot()` and emits timing lines for boot, Wi-Fi,
sync, poll and text updates. `pb_note_boot()` records the reset reason in the
ring on every boot except a deep-sleep wake. The device editor therefore shows
fresh timing and reset lines during normal text operation.

### 4. ESPHome stays until the USB flash

The ESPHome LCD2004 image stays buildable. Installed LCD2004 displays keep
working on ESPHome until an operator flashes the own factory image over USB.
That first flash changes the partition table and loses Wi-Fi settings and
pairing, as ADR 0232 describes. Paperboy offers own-family images only to
devices that report `family: idf`.

## Alternatives

- **Keep a separate text firmware tree.** Rejected: it duplicates register,
  protocol, provisioning, OTA and the log ring.
- **Treat text as a panel mode of the image cycle.** Rejected: text displays
  never sleep and poll instead of downloading QOI pages.
- **Use one 4 MB partition table for every board.** Rejected: the ESP32-S3
  boards use 32 MB flash and 4 MB OTA slots.

## Consequences

- `lcd2004` and `lcd2004-selftest` build in the own family and in CI.
- Paperboy offers `lcd2004-idf-v<version>.bin` only to own-family LCD2004
  devices and keeps ESPHome images refused.
- The factory zip includes `lcd2004-idf-v<version>-factory.bin`.
- The LCD2004 stays on ESPHome until a USB factory flash.
- The text cycle keeps its own non-blocking loop; hardware verification of
  the PCF8574 wiring, backlight blink and signed OTA on the installed `lcd1`
  remains an operator step.
