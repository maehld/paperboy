# Third-party sources and licences

This directory contains code copied from Seeed Studio's public reTerminal Sticky repository and adapted helpers from Paperboy's own `firmware/esphome/paperboy.h`. No ESPHome GPL code was copied; `firmware/esphome/sticky.yaml`, `e1001.yaml`, `common.yaml`, `paperboy.h` and the README were used only as behaviour references (except the plain C++ helpers from `paperboy.h` noted below, which are Paperboy's own MIT-licensed code).

## Seeed reTerminal Sticky repository

- Repository: https://github.com/Seeed-Projects/OSHW-reTerminal-Sticky.git
- Commit: `53b67d8536bb187f5a456912ef1a6912155e01d3`
- Licence: MIT, Copyright (c) 2026 Seeed Studio (root `LICENSE`)

### Vendored files

Copied from `examples/esp-idf/components/` into `firmware/idf/components/`. `components/seeed_epaper/epaper_panel.c` has one local modification, documented below; all other files are unmodified copies.

| Vendored file | Source path in Seeed repository |
|---|---|
| `components/seeed_epaper/CMakeLists.txt` | `examples/esp-idf/components/seeed_epaper/CMakeLists.txt` |
| `components/seeed_epaper/README.md` | `examples/esp-idf/components/seeed_epaper/README.md` |
| `components/seeed_epaper/epaper_panel.c` | `examples/esp-idf/components/seeed_epaper/epaper_panel.c` |
| `components/seeed_epaper/epaper_panel.h` | `examples/esp-idf/components/seeed_epaper/epaper_panel.h` |
| `components/seeed_epaper/epaper_panel_priv.h` | `examples/esp-idf/components/seeed_epaper/epaper_panel_priv.h` |
| `components/seeed_epaper/driver/ssd1677.c` | `examples/esp-idf/components/seeed_epaper/driver/ssd1677.c` |
| `components/seeed_epaper/driver/ssd2677.c` | `examples/esp-idf/components/seeed_epaper/driver/ssd2677.c` |
| `components/seeed_epaper/driver/uc8179.c` | `examples/esp-idf/components/seeed_epaper/driver/uc8179.c` |
| `components/gt911/CMakeLists.txt` | `examples/esp-idf/components/gt911/CMakeLists.txt` |
| `components/gt911/gt911.cpp` | `examples/esp-idf/components/gt911/gt911.cpp` |
| `components/gt911/include/gt911.h` | `examples/esp-idf/components/gt911/include/gt911.h` |
| `components/bq27220/CMakeLists.txt` | `examples/esp-idf/components/bq27220/CMakeLists.txt` |
| `components/bq27220/bq27220.cpp` | `examples/esp-idf/components/bq27220/bq27220.cpp` |
| `components/bq27220/include/bq27220.h` | `examples/esp-idf/components/bq27220/include/bq27220.h` |
| `components/bq27220/priv_include/bq27220_reg.h` | `examples/esp-idf/components/bq27220/priv_include/bq27220_reg.h` |
| `components/debug_logging/CMakeLists.txt` | `examples/esp-idf/components/debug_logging/CMakeLists.txt` |
| `components/debug_logging/Kconfig` | `examples/esp-idf/components/debug_logging/Kconfig` |
| `components/debug_logging/include/app_debug_log.h` | `examples/esp-idf/components/debug_logging/include/app_debug_log.h` |

The Seeed `button` component (Apache-2.0) and `pcf8563` component are not used by the firmware and are not vendored. The E1001 uses the same vendored `seeed_epaper` component, including `driver/uc8179.c` and the `epaper_panel.c` gray4 path, unmodified.

### Local modification to a vendored file

| File | Original source | Change |
|---|---|---|
| `components/seeed_epaper/epaper_panel.c` | Seeed reTerminal Sticky repository, commit `53b67d8536bb187f5a456912ef1a6912155e01d3`, `examples/esp-idf/components/seeed_epaper/epaper_panel.c`, MIT, Copyright (c) 2026 Seeed Studio | On partial refreshes with `mirror_x = true`, the component used the mirrored IO rectangle for both the hardware window and its software framebuffer bookkeeping. The software framebuffers now use model-dependent coordinates in `write_bitmap`, `write_bitmap_diff` and the post-refresh previous/current plane sync. SSD1677 uses the logical aligned rectangle because its driver mirrors the window and keeps native pixels logical. SSD2677 and other locally mirrored models use the mirrored `io_area` coordinates. The mirrored `io_area` stays for the driver `set_window` calls on all models. Comments at the changed lines mark the local fix. |

### Borrowed/adapted functions in `src/`

| File | Function/section | Source in Seeed repository | Change |
|---|---|---|---|
| `src/boards/sticky/touch.cpp` | `scale_coordinate`, `transform_touch_coordinate` | `examples/esp-idf/dashboard/main/devices/sticky_touch.cpp` | Kept the formulas, adapted constants to `board.h`; called from the input polling task instead of a Seeed FreeRTOS touch task |
| `src/display.cpp` | `rotate_page_buffer_to_panel` 180-degree byte/pixel reversal | `examples/esp-idf/dashboard/main/devices/sticky_display.cpp` (`reverse_pixel_order`, `rotate_framebuffer_180`) | Reused convention; added general 0/90/180/270 rotation and QOI decode |
| `src/boards/sticky/panel.cpp` | Panel initialisation structure | `examples/esp-idf/dashboard/main/devices/sticky_display.cpp` (`initialize_display`) | Reused pin/SPI configuration; added gray4 and mono partial panel calls |
| `src/boards/sticky/board.cpp` | Power-latch preload, deep-sleep pin holds, wake button release check | `examples/esp-idf/dashboard/main/board/board.cpp`, `examples/esp-idf/dashboard/main/devices/sticky_power.cpp` | Added BQ25616 charge enable hold and GPIO4/5/6 EXT1 wake; removed SD/mic/IMU handling |
| `src/boards/sticky/board.cpp` | Buzzer LEDC pattern structure | `examples/esp-idf/dashboard/main/devices/sticky_buzzer.cpp` | Uses the Paperboy triple-tone 90/70 ms pattern at 2700 Hz |
| `src/boards/sticky/sensors.cpp` | BQ27220 reads | Uses the vendored `components/bq27220` public functions (`bq27220_probe`, `read_voltage_mv`, `read_current_ma`, `read_remaining_capacity_mah`, `read_state_of_charge`) | Applies the `sticky.yaml` /10 scaling for current and capacity |
| `src/boards/sticky/sensors.cpp` | SHT40 command 0xFD, CRC-8 and conversion | Same Sensorion formula as `sticky.yaml` and `examples/esp-idf/dashboard/main/devices/sticky_sht40.cpp` | Reimplemented against ESP-IDF `i2c_master` device handle |
| `src/boards/sticky/board_config.h` | Pin constants | `examples/esp-idf/dashboard/main/pin_config.h` | Renamed and documented; values match |
| `src/boards/e1001/panel.cpp` | Panel initialisation structure | `examples/esp-idf/dashboard/main/devices/sticky_display.cpp` (`initialize_display`) via `src/boards/sticky/panel.cpp` | Adapted the pin and SPI setup for the write-only UC8179 bus; selects UC8179, adds the BUSY pull-up and uses the fixed gray4 path |
| `src/boards/e1001/board_config.h`, `src/boards/e1001/board.cpp`, `src/boards/e1001/sensors.cpp`, `src/boards/e1001/touch.cpp` | E1001 pin map, ADC battery curve, SHT4x read, button, buzzer, LED, sleep parks and no-op touch stubs | Hardware facts and behaviour from Paperboy's `firmware/esphome/e1001.yaml`, `firmware/esphome/README.md` and `docs/design/03-devices.md`; GPIO38 microphone rail note from Tesserae `boards/seeed_reterminal_e1001.h` (behaviour reference only) | New own MIT code: board selection header, ADC averaging and E10xx curve, E1001 power/button/LED/buzzer/deep-sleep handling; no AGPL code or LUT tables copied |

### E1001 behaviour references (no code copied)

- Tesserae device firmware (`dmellok/tesserae-device-firmware`, commit `0b75050`, AGPL-3.0) was read only as a behaviour reference for the E1001 board rails and sleep notes, including the GPIO38 microphone rail. No AGPL code, LUT tables or waveform data were copied.
- `formorer/uc8179_gray4_esphome` (the pinned ESPHome component in `firmware/esphome/e1001.yaml`) was consulted only as a behaviour reference for the E1001 panel settings; no code was copied because the repository has no license file. The firmware uses the vendored MIT Seeed UC8179 backend instead.

## Paperboy own code

- Repository: https://github.com/maehld/paperboy
- Licence: MIT, Copyright (c) 2026 Dominik Mähl (repository `LICENSE`)
- Reference used: `firmware/esphome/paperboy.h` (plain C++ protocol/helpers, not ESPHome code)

Adapted into `firmware/idf/src/` (ESP-IDF/POSIX port without ESPHome):

| ESP-IDF file | Function/behaviour from `paperboy.h` | Change |
|---|---|---|
| `src/core/proto.cpp` | `pb_init_rtc`, session counter in NVS, `pb_json_string`, `pb_queue_event`, `pb_button`, `pb_touch_release` event JSON, `pb_sync_body`, `pb_events_drop_sent`, `pb_sync_done`, `pb_set_wake`/`pb_sleep_seconds`/`pb_take_reason`, `pb_unchanged`/`pb_remember`, `pb_log`/log ring, timing line format, `pb_note_boot`, `pb_clock_valid`/`pb_set_clock`/`pb_needs_clock`, `pb_read_sht4x` CRC/formula | Single `RTC_DATA_ATTR` struct with magic; FreeRTOS recursive mutex around event queue/log ring/time for the input task; `pb_time` uses `esp_timer_get_time()`; cJSON from ESP-IDF parses register/sync answers; no ESPHome globals or string allocations |
| `src/core/qoi.cpp`, `src/core/qoi.h` | `pb_qoi_each` byte loop, `pb_qoi_level`/`pb_level`, gray4 level threshold mapping | Stream decoder validated by iteration; the callback maps pixels into the panel layer |
| `src/display.cpp` | `pb_qoi_fits` dimension check, dither and text rendering; `pb_logo_ink`, `pb_draw_logo`, `pb_draw_lockup`, `pb_draw_splash` and `pb_draw_update` geometry | Decodes directly into the rotated panel buffer (no ESPHome `DisplayBuffer`/`Color`); rotation 0/90/180/270 applied to the panel buffer; status screens use generated Go Mono Bold and Inter glyphs |
| `src/boards/sticky/touch.cpp` | `pb_touch`, `pb_touch_update`, `pb_touch_release`, `pb_touch_page`, swipe thresholds (48 px), tap max (800 ms), stale gap (10 s) | State kept in touch.cpp; coordinates transformed from GT911/Seeed transform before `pb_touch_page`; events go through the shared RTC queue |
| `src/core/cycle.cpp` | Cycle structure from `common.yaml`/`sticky.yaml` (register, sync retries, 401 re-register, unchanged, timed steps, beep, listen, deep sleep, one-shot wake) | Rewritten as ESP-IDF state machine with serial provisioning and diagnostic screens; OTA uses ESP-IDF `esp_ota` API |
| `src/boards/sticky/board.cpp` | Reset-reason strings and wake reason names | Names follow `paperboy.h`; extra deep-sleep pin holds |
| `src/core/ota.cpp` | `pb_draw_update` behaviour (install screen, pending failure note) | New ESP-IDF OTA implementation; the update screen uses the shared lockup fonts |

New own files with no third-party code: `src/core/ed25519.*` (RFC 8032 Ed25519 verification and SHA-512), `src/core/ota_manifest.*`, `src/core/ota_keys.h` (pinned public keys) and the signed OTA verification in `src/core/ota.cpp` ([ADR 0234](../../docs/adr/0234-signed-ota-manifests.md)). Tesserae was a behaviour reference only; no code was copied.

`src/core/font5x7.h` is Paperboy's own file (no third-party font data) and stays for the selftest headings.

## Status-screen fonts

`src/core/font_go_mono_bold.h` holds rasterized glyphs of Go Mono Bold from `golang.org/x/image` v0.24.0 (BSD-3-Clause; `fonts/Go-Fonts-LICENSE`). `src/core/font_inter_medium.h` holds rasterized glyphs of Inter 4.001 at weight 500 and optical size 24 (SIL OFL 1.1; `fonts/Inter-OFL.txt`). `scripts/gen-idf-fonts.py` generates both headers and `fonts/README.md` names the pinned sources.

## MIT License text (Seeed Studio)

```text
MIT License

Copyright (c) 2026 Seeed Studio

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

Paperboy's root `LICENSE` carries the same MIT terms with `Copyright (c) 2026 Dominik Mähl`.
