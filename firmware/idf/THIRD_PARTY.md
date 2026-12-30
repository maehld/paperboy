# Third-party sources and licences

This directory contains code copied from Seeed Studio's public reTerminal Sticky repository, an independent ESP-IDF IT8951 driver adapted from bitbank2/FastEPD, and adapted helpers from Paperboy's former `firmware/esphome/paperboy.h` (removed in ADR 0286). No ESPHome GPL code was copied; `firmware/esphome/sticky.yaml`, `e1001.yaml`, `e1003.yaml`, `lcd2004.yaml`, `text-common.yaml`, `common.yaml`, `paperboy.h` and the README were used only as behaviour references (except the plain C++ helpers from `paperboy.h` noted below, which are Paperboy's own MIT-licensed code). Tesserae device firmware is AGPL-3.0 and was read as a behaviour reference only; no code from it was copied. ESPHome's `it8951` component is a GPL behaviour reference only; with other ESPHome code, it was not copied.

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

The Seeed `button` component (Apache-2.0) and `pcf8563` component are not used by the firmware and are not vendored. The E1001 uses the same vendored `seeed_epaper` component, with local modifications in `epaper_panel.c`, `epaper_panel.h`, `epaper_panel_priv.h` and `driver/uc8179.c` for the runtime panel settings and partial overlay paths below.

### Local modification to a vendored file

| File | Original source | Change |
|---|---|---|
| `components/seeed_epaper/epaper_panel.c` | Seeed reTerminal Sticky repository, commit `53b67d8536bb187f5a456912ef1a6912155e01d3`, `examples/esp-idf/components/seeed_epaper/epaper_panel.c`, MIT, Copyright (c) 2026 Seeed Studio | On partial refreshes with `mirror_x = true`, the component used the mirrored IO rectangle for both the hardware window and its software framebuffer bookkeeping. The software framebuffers now use model-dependent coordinates in `write_bitmap`, `write_bitmap_diff` and the post-refresh previous/current plane sync. SSD1677 uses the logical aligned rectangle because its driver mirrors the window and keeps native pixels logical. SSD2677 and other locally mirrored models use the mirrored `io_area` coordinates. The mirrored `io_area` stays for the driver `set_window` calls on all models. Comments at the changed lines mark the local fix. The panel options also complement the two gray4 data planes or mono plane bytes when `invert_colors` is set (`ADR 0087` behaviour: both planes swapped give the full negative). The mono path compensates the gray4 plane polarity convention so the panel setting applies equally to both. |
| `components/seeed_epaper/epaper_panel.h`, `epaper_panel_priv.h`, `epaper_panel.c` | Seeed repository above | Added the `seeed_epaper_uc8179_lut_mode_t` / `seeed_epaper_panel_set_uc8179_options` API and the panel fields for runtime invert polarity plus separate Gray4 and mono UC8179 waveform modes. |
| `components/seeed_epaper/driver/uc8179.c` | Seeed repository above for the binary register-LUT path; OTP init order and register values follow the `uc8179_gray4_esphome` behaviour reference (`formorer/uc8179_gray4_esphome`, commit `61f881b7e970e454a2e8ee503a003276cb0c1b6f`, no licence file, no code copied) | Added `uc8179_init_gray_otp` for panel setting `0x1F` (LUT from OTP), cascade `0xE0=0x02`, forced temperature `0xE5=0x5F` and the matching power/booster sequence. The existing binary LUT path stays the register mono waveform. The five `LUT_*_GRAY` tables and the register gray4 init sequence come from Seeed_GFX (below). |

### Seeed_GFX UC8179 grayscale tables

- Repository: https://github.com/Seeed-Studio/Seeed_GFX.git
- Commit: `0dfdd7135425be82b5bb4b4b58d74dd51ab29a59`
- Source: `TFT_Drivers/UC8179_Defines.h` (`LUT_VCOM_GRAY`, `LUT_WW_GRAY`, `LUT_KW_GRAY`, `LUT_WK_GRAY`, `LUT_KK_GRAY`, `CMD_USER_GRAY`)
- Licence: the repository's `license.txt` carries the MIT terms of the original Adafruit ILI9341/TFT_eSPI lineage and the BSD terms of Adafruit_GFX and Bodmer's TFT_eSPI additions. These tables are copied verbatim into `driver/uc8179.c` and the register Gray4 init sequence follows `UC8179_Defines.h`'s `EPD_INIT_GRAY` non-OTP branch; the copyright notices remain in the upstream `license.txt`. Seeed_GFX also probes the panel OTP over bidirectional SPI; our E1001 panel has no MISO connection, so the firmware keeps the runtime register/OTP choice instead.

### Borrowed/adapted functions in `src/`

| File | Function/section | Source in Seeed repository | Change |
|---|---|---|---|
| `src/boards/sticky/touch.cpp` | `scale_coordinate`, `transform_touch_coordinate` | `examples/esp-idf/dashboard/main/devices/sticky_touch.cpp` | Kept the formulas, adapted constants to `board.h`; called from the input polling task instead of a Seeed FreeRTOS touch task |
| `src/display.cpp` | `rotate_page_buffer_to_panel` 180-degree byte/pixel reversal | `examples/esp-idf/dashboard/main/devices/sticky_display.cpp` (`reverse_pixel_order`, `rotate_framebuffer_180`) | Reused convention; added general 0/90/180/270 rotation and QOI decode |
| `src/boards/sticky/panel.cpp` | Panel initialisation structure | `examples/esp-idf/dashboard/main/devices/sticky_display.cpp` (`initialize_display`) | Reused pin/SPI configuration; added gray4 and mono partial panel calls |
| `src/boards/sticky/board.cpp` | Power-latch preload, deep-sleep pin holds, wake button release check | `examples/esp-idf/dashboard/main/board/board.cpp`, `examples/esp-idf/dashboard/main/devices/sticky_power.cpp` | Added BQ25616 charge enable hold and GPIO4/5/6 EXT1 wake; removed SD/mic/IMU handling |
| `src/boards/sticky/board.cpp` | Buzzer LEDC pattern structure | `examples/esp-idf/dashboard/main/devices/sticky_buzzer.cpp` | Uses the Paperboy triple-tone 90/70 ms pattern at 2700 Hz |
| `src/boards/sticky/sensors.cpp` | BQ27220 reads | Uses the vendored `components/bq27220` public functions (`bq27220_probe`, `read_voltage_mv`, `read_current_ma`, `read_remaining_capacity_mah`, `read_state_of_charge`) | Applies the `sticky.yaml` /10 scaling for current and capacity |
| `src/boards/sticky/sensors.cpp` | Sticky sensor bus setup and BQ27220/charger adapters | Pin and device setup from `sticky.yaml`; SHT40 read comes from the shared `src/core/sht4x.cpp` | Uses ESP-IDF `i2c_master` device handles |
| `src/boards/sticky/board_config.h` | Pin constants | `examples/esp-idf/dashboard/main/pin_config.h` | Renamed and documented; values match |
| `src/boards/e1001/panel.cpp` | Panel initialisation structure | `examples/esp-idf/dashboard/main/devices/sticky_display.cpp` (`initialize_display`) via `src/boards/sticky/panel.cpp` | Adapted the pin and SPI setup for the write-only UC8179 bus; selects UC8179, adds the BUSY pull-up and uses the fixed gray4 path |
| `src/boards/e1001/board_config.h`, `src/boards/e1001/board.cpp`, `src/boards/e1001/sensors.cpp`, `src/boards/e1001/touch.cpp` | E1001 pin map, ADC battery read, button, buzzer, LED, sleep parks and no-op touch stubs | Hardware facts and behaviour from Paperboy's `firmware/esphome/e1001.yaml`, `firmware/esphome/README.md` and `docs/design/03-devices.md`; GPIO38 microphone rail note from Tesserae `boards/seeed_reterminal_e1001.h` (behaviour reference only) | New own MIT code: board layer and ADC averaging; E10xx curve and SHT4x read come from the shared core; no AGPL code or LUT tables copied |
| `src/boards/e1003/board_config.h` | E1003 pins, rails, charger, touch and sleep facts | Seeed/ESPHome hardware references and Tesserae board header notes (behaviour reference only) | E1003 board configuration; no Seeed file is copied beyond the shared MIT components |

## bitbank2 FastEPD (E1003 IT8951 protocol reference)

- Repository: https://github.com/bitbank2/FastEPD
- Commit: `4eb83bb90c9a8a04c6fd2b73f64cfe76aba1547f`
- Licence: Apache License 2.0, Copyright 2024 BitBank Software, Inc. (full text at the end of this file)
- Files read: `src/FastEPD.h`, `src/FastEPD.inl` (IT8951 support and panel definitions)

Adapted into `src/boards/e1003/panel.cpp` as a clean ESP-IDF implementation:

| Area | FastEPD reference | Change in Paperboy |
|---|---|---|
| IT8951 command and register constants (`SYS_RUN`, `STANDBY`, `SLEEP`, `REG_RD`, `REG_WR`, `LD_IMG_AREA`, `LD_IMG_END`, `DPY_AREA`, `GET_DEV_INFO`, `VCOM`, `TEMP`; `I80CPCR`, `LISAR`, `LUTAFSR`, `UP1SR`) and the 16-bit SPI preamble sequence (`0x6000`, `0x0000`, `0x1000`) | `FastEPD.h` / `FastEPD.inl` (`it8951WriteCmdCode`, `it8951WriteData`, `it8951ReadData`, `it8951ReadNData`) | Reimplemented with ESP-IDF `spi_device_polling_transmit`, manual CS, separate 4 MHz command and 10 MHz data devices, HRDY GPIO13 HIGH-ready |
| Initialisation order: `SYS_RUN`, `GET_DEV_INFO` (image buffer address), VCOM write/read-back, `REG_I80CPCR=1` packed write, forced temperature | `bbepInitIT8951`, `it8951ProbeController`, `it8951WriteVcom` | Protocol/init shape and CS-high power sequence adapted; E1003 pins/rails from `boards/e1003/board_config.h`; hard power cycle with reset, 300 ms boot wait and long-off retry; VCOM 1400 mV selector `0x0002` and forced 16 °C values from `e1003.yaml`/ESPHome reference, with selector `0x0001` fallback and hard fail on wrong read-back |
| Full-frame 4 bpp load (`LD_IMG_AREA` with `LDIMG_B_ENDIAN` and `4BPP`, mirrored X rows with nibble swap, `DPY_AREA` GC16 mode 2, `LUTAFSR` polling) | `it8951WriteFramebuffer4Bit`, `it8951WaitForLUTReady`, `it8951SetImgBufBaseAddr` | Own PSRAM framebuffer (1,314,144 bytes) and DMA row bounce buffer; full GC16 and partial rectangle API added with 32-pixel controller X alignment and mirrored controller coordinates (alignment behaviour from ESPHome it8951 reference); production policy GC16 only, explicit DU for the selftest; sleep cuts rails |
| Panel identification and geometry for the ED103TC2 (1872 × 1404, 4 bpp, MIRROR_X) | `FastEPD.h` / `FastEPD.inl` panel definitions | Board constants in `boards/e1003/board_config.h`; geometry validated against `GET_DEV_INFO` |

No FastEPD source file is copied into the repository; `src/boards/e1003/panel.cpp` is written for ESP-IDF and Paperboy's framebuffer format. The FastEPD copyright and Apache-2.0 licence are reproduced at the end of this file.

### Other behaviour references (no code copied)

- **Tesserae device firmware** (`dmellok/tesserae-device-firmware`, commit `0b75050`, AGPL-3.0): board header `boards/seeed_reterminal_e1003.h`, `src/panel/drivers/it8951_gray.c` comments/measurements and `src/sy6974.c` were read for pin facts, sleep-rail behaviour, IT8951 waveform behaviour (GC16 2, DU 1, no reduced grayscale modes on these panels) and E1003 partial/full timing notes. No AGPL code was copied or translated.
- **ESPHome** (GPLv3): `firmware/esphome/e1003.yaml`, `common.yaml`, `README.md` and `paperboy.h` supplied the E1003 hardware map, forced 16 °C, 1400 mV VCOM selector, battery curve, mirror-X orientation, 1 MiB QOI buffer and touch identity behaviour. The ESPHome `it8951` component was read only for the 32-pixel controller X alignment requirement of partial updates, the 300 ms ROM boot wait and the 10 ms SYS_RUN settle; no ESPHome code was copied or adapted.
- **SY6974B register map:** chip datasheet facts (REG08 BUS_STAT bits 7:5 and CHRG_STAT bits 4:3; REG0A bit 7 BUS_GD) were checked against public Zephyr/Linux SY6974B driver documentation and Tesserae notes. The register read is implemented directly in `src/boards/e1003/sensors.cpp`; no driver code was copied.

### E1001 behaviour references (no code copied)

- Tesserae device firmware (`dmellok/tesserae-device-firmware`, commit `0b75050`, AGPL-3.0) was read only as a behaviour reference for the E1001 board rails and sleep notes, including the GPIO38 microphone rail. No AGPL code, LUT tables or waveform data were copied.
- `formorer/uc8179_gray4_esphome` (the pinned ESPHome component in `firmware/esphome/e1001.yaml`, commit `61f881b7e970e454a2e8ee503a003276cb0c1b6f`, no licence file) was consulted as a behaviour reference for the E1001 panel settings: both data planes are complemented for inverted polarity, and the OTP LUT mode skips the register LUT upload and uses panel setting `0x1F` with cascade `0x02` and forced temperature `0x5F`. The `src/core/panel_settings.*` and `driver/uc8179.c` OTP implementation is written independently; no code was copied from the unlicensed component. The separate Gray4 `LUT_*_GRAY` tables and register grayscale init come from the permissively licensed Seeed_GFX repository named above.

## Paperboy own code

- Repository: https://github.com/maehld/paperboy
- Licence: MIT, Copyright (c) 2026 Dominik Mähl (repository `LICENSE`)
- Reference used: `firmware/esphome/paperboy.h` (plain C++ protocol/helpers, not ESPHome code)

Adapted into `firmware/idf/src/` (ESP-IDF/POSIX port without ESPHome):

| ESP-IDF file | Function/behaviour from `paperboy.h` | Change |
|---|---|---|
| `src/core/proto.cpp` | `pb_init_rtc`, session counter in NVS, `pb_json_string`, `pb_queue_event`, `pb_button`, `pb_touch_release` event JSON, `pb_sync_body`, `pb_events_drop_sent`, `pb_sync_done`, `pb_set_wake`/`pb_sleep_seconds`/`pb_take_reason`, `pb_unchanged`/`pb_remember`, `pb_log`/log ring, timing line format, `pb_note_boot`, `pb_clock_valid`/`pb_set_clock`/`pb_needs_clock` | Single `RTC_DATA_ATTR` struct with magic; FreeRTOS recursive mutex around event queue/log ring/time for the input task; `pb_time` uses `esp_timer_get_time()`; cJSON from ESP-IDF parses register/sync answers; no ESPHome globals or string allocations |
| `src/core/qoi.cpp`, `src/core/qoi.h` | `pb_qoi_each` byte loop, `pb_qoi_level`/`pb_level`, gray4 level threshold mapping | Stream decoder validated by iteration; the callback maps pixels into the panel layer |
| `src/display.cpp` | `pb_qoi_fits` dimension check, dither and text rendering, gray16 luma mapping from `pb_paint_qoi_gray16`, overlay patch validation; `pb_logo_ink`, `pb_draw_logo`, `pb_draw_lockup`, `pb_draw_splash` and `pb_draw_update` geometry | Decodes directly into the rotated panel buffer (no ESPHome `DisplayBuffer`/`Color`); rotation 0/90/180/270 applied to the panel buffer; Sticky and E1001 dither overlays to their 1 bpp buffer, E1003 keeps 16-level pixels and overwrites patch rectangles opaquely; status screens use generated Go Mono Bold and Inter glyphs |
| `src/core/touch_engine.cpp` | `pb_touch`, `pb_touch_update`, `pb_touch_release`, `pb_touch_page`, swipe thresholds (48 px), tap max (800 ms), stale gap (10 s) | Shared state machine and page rotation for Sticky and E1003; boards supply the compiled-orientation point transform; events go through the shared RTC queue |
| `src/core/sht4x.cpp` | SHT4x command 0xFD, CRC-8 and conversion from `sticky.yaml`, `e1001.yaml` and `e1003.yaml` | Shared reader implemented against ESP-IDF `i2c_master` device handles; each board owns its bus and device setup |
| `src/core/battery_curve.cpp` | E10xx battery percent curve from `e1001.yaml` and `e1003.yaml` | Shared linear interpolation and clamping for the ADC battery boards |
| `src/boards/e1003/panel.cpp` | New E1003 IT8951 backend | Full GC16, partial GC16 rectangle and selftest DU rectangle, E1003 mirror-X rows, rail/sleep handling; protocol adapted from FastEPD (see above) |
| `src/boards/e1003/touch.cpp` | E1003 GT911 board adapter | Uses the shared sensor I2C bus and identity transform before the shared touch engine |
| `src/boards/e1003/sensors.cpp` | SY6974B register reads from datasheet facts; ADC battery read and bus setup | Reimplemented against ESP-IDF `i2c_master` device handles and `esp_adc`; SHT4x read and E10xx curve come from the shared core; no driver code copied |
| `src/boards/e1003/board.cpp` | Wake reason names from `paperboy.h`; power rail, buzzer, LED and deep-sleep pin plan from `e1003.yaml` behaviour reference | Own ESP-IDF GPIO, LEDC, EXT1 and deep-sleep implementation |
| `src/core/text.cpp` | Text parsing, scroll boxes, rows, HD44780 mapping and wrapping adapted from Paperboy's own `firmware/esphome/paperboy.h` | Own C++ implementation on the shared ESP-IDF core; CGRAM glyph patterns from `lcd2004.yaml` (ADR 0155) |
| `src/boards/esp32-lcd2004/panel.cpp` | HD44780 4-bit sequence, PCF8574 backpack bits and row addresses from the HD44780 datasheet and `lcd2004.yaml` behaviour reference | Own ESP-IDF `i2c_master` driver; no ESPHome `lcd_pcf8574` code is copied |
| `src/boards/sticky/touch.cpp` | Sticky GT911 board adapter and Seeed touch transform | Uses the shared GT911 component and shared touch engine; coordinates transformed from GT911/Seeed transform first |
| `src/core/cycle.cpp` | Cycle structure from `common.yaml`/`sticky.yaml` (register, sync retries, 401 re-register, unchanged, timed steps, beep, listen, deep sleep, one-shot wake) | Rewritten as ESP-IDF state machine with serial provisioning and diagnostic screens; OTA uses ESP-IDF `esp_ota` API |
| `src/boards/sticky/board.cpp` | Reset-reason strings and wake reason names | Names follow `paperboy.h`; extra deep-sleep pin holds |
| `src/core/ota.cpp` | `pb_draw_update` behaviour (install screen, pending failure note) | New ESP-IDF OTA implementation; the update screen uses the shared lockup fonts |

New own files with no third-party code: `src/core/ed25519.*` (RFC 8032 Ed25519 verification and SHA-512), `src/core/ota_manifest.*`, `src/core/ota_keys.h` (pinned public keys) and the signed OTA verification in `src/core/ota.cpp` ([ADR 0234](../../docs/adr/0234-signed-ota-manifests.md)). Tesserae was a behaviour reference only; no code was copied.

`src/core/font5x7.h` is Paperboy's own file (no third-party font data) and stays for the selftest headings.

## Status-screen fonts

`src/core/font_go_mono_bold.h` holds rasterized glyphs of Go Mono Bold from `golang.org/x/image` v0.24.0 (BSD-3-Clause; `fonts/Go-Fonts-LICENSE`). `src/core/font_inter_medium.h` holds rasterized glyphs of Inter 4.001 at weight 500 and optical size 24 (SIL OFL 1.1; `fonts/Inter-OFL.txt`). `src/core/font_go_mono_bold_e1003.h` and `src/core/font_inter_medium_e1003.h` hold the same faces scaled 2.5x for the E1003 status screens (ADR 0098). `scripts/gen-idf-fonts.py` generates all four headers and `fonts/README.md` names the pinned sources.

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

## Apache License 2.0 (bitbank2 FastEPD)

Copyright 2024 BitBank Software, Inc.  All rights reserved.

                                 Apache License
                           Version 2.0, January 2004
                        http://www.apache.org/licenses/

   TERMS AND CONDITIONS FOR USE, REPRODUCTION, AND DISTRIBUTION

   1. Definitions.

      "License" shall mean the terms and conditions for use, reproduction,
      and distribution as defined by Sections 1 through 9 of this document.

      "Licensor" shall mean the copyright owner or entity authorized by
      the copyright owner that is granting the License.

      "Legal Entity" shall mean the union of the acting entity and all
      other entities that control, are controlled by, or are under common
      control with that entity. For the purposes of this definition,
      "control" means (i) the power, direct or indirect, to cause the
      direction or management of such entity, whether by contract or
      otherwise, or (ii) ownership of fifty percent (50%) or more of the
      outstanding shares, or (iii) beneficial ownership of such entity.

      "You" (or "Your") shall mean an individual or Legal Entity
      exercising permissions granted by this License.

      "Source" form shall mean the preferred form for making modifications,
      including but not limited to software source code, documentation
      source, and configuration files.

      "Object" form shall mean any form resulting from mechanical
      transformation or translation of a Source form, including but
      not limited to compiled object code, generated documentation,
      and conversions to other media types.

      "Work" shall mean the work of authorship, whether in Source or
      Object form, made available under the License, as indicated by a
      copyright notice that is included in or attached to the work
      (an example is provided in the Appendix below).

      "Derivative Works" shall mean any work, whether in Source or Object
      form, that is based on (or derived from) the Work and for which the
      editorial revisions, annotations, elaborations, or other modifications
      represent, as a whole, an original work of authorship. For the purposes
      of this License, Derivative Works shall not include works that remain
      separable from, or merely link (or bind by name) to the interfaces of,
      the Work and Derivative Works thereof.

      "Contribution" shall mean any work of authorship, including
      the original version of the Work and any modifications or additions
      to that Work or Derivative Works thereof, that is intentionally
      submitted to Licensor for inclusion in the Work by the copyright owner
      or by an individual or Legal Entity authorized to submit on behalf of
      the copyright owner. For the purposes of this definition, "submitted"
      means any form of electronic, verbal, or written communication sent
      to the Licensor or its representatives, including but not limited to
      communication on electronic mailing lists, source code control systems,
      and issue tracking systems that are managed by, or on behalf of, the
      Licensor for the purpose of discussing and improving the Work, but
      excluding communication that is conspicuously marked or otherwise
      designated in writing by the copyright owner as "Not a Contribution."

      "Contributor" shall mean Licensor and any individual or Legal Entity
      on behalf of whom a Contribution has been received by Licensor and
      subsequently incorporated within the Work.

   2. Grant of Copyright License. Subject to the terms and conditions of
      this License, each Contributor hereby grants to You a perpetual,
      worldwide, non-exclusive, no-charge, royalty-free, irrevocable
      copyright license to reproduce, prepare Derivative Works of,
      publicly display, publicly perform, sublicense, and distribute the
      Work and such Derivative Works in Source or Object form.

   3. Grant of Patent License. Subject to the terms and conditions of
      this License, each Contributor hereby grants to You a perpetual,
      worldwide, non-exclusive, no-charge, royalty-free, irrevocable
      (except as stated in this section) patent license to make, have made,
      use, offer to sell, sell, import, and otherwise transfer the Work,
      where such license applies only to those patent claims licensable
      by such Contributor that are necessarily infringed by their
      Contribution(s) alone or by combination of their Contribution(s)
      with the Work to which such Contribution(s) was submitted. If You
      institute patent litigation against any entity (including a
      cross-claim or counterclaim in a lawsuit) alleging that the Work
      or a Contribution incorporated within the Work constitutes direct
      or contributory patent infringement, then any patent licenses
      granted to You under this License for that Work shall terminate
      as of the date such litigation is filed.

   4. Redistribution. You may reproduce and distribute copies of the
      Work or Derivative Works thereof in any medium, with or without
      modifications, and in Source or Object form, provided that You
      meet the following conditions:

      (a) You must give any other recipients of the Work or
          Derivative Works a copy of this License; and

      (b) You must cause any modified files to carry prominent notices
          stating that You changed the files; and

      (c) You must retain, in the Source form of any Derivative Works
          that You distribute, all copyright, patent, trademark, and
          attribution notices from the Source form of the Work,
          excluding those notices that do not pertain to any part of
          the Derivative Works; and

      (d) If the Work includes a "NOTICE" text file as part of its
          distribution, then any Derivative Works that You distribute must
          include a readable copy of the attribution notices contained
          within such NOTICE file, excluding those notices that do not
          pertain to any part of the Derivative Works, in at least one
          of the following places: within a NOTICE text file distributed
          as part of the Derivative Works; within the Source form or
          documentation, if provided along with the Derivative Works; or,
          within a display generated by the Derivative Works, if and
          wherever such third-party notices normally appear. The contents
          of the NOTICE file are for informational purposes only and
          do not modify the License. You may add Your own attribution
          notices within Derivative Works that You distribute, alongside
          or as an addendum to the NOTICE text from the Work, provided
          that such additional attribution notices cannot be construed
          as modifying the License.

      You may add Your own copyright statement to Your modifications and
      may provide additional or different license terms and conditions
      for use, reproduction, or distribution of Your modifications, or
      for any such Derivative Works as a whole, provided Your use,
      reproduction, and distribution of the Work otherwise complies with
      the conditions stated in this License.

   5. Submission of Contributions. Unless You explicitly state otherwise,
      any Contribution intentionally submitted for inclusion in the Work
      by You to the Licensor shall be under the terms and conditions of
      this License, without any additional terms or conditions.
      Notwithstanding the above, nothing herein shall supersede or modify
      the terms of any separate license agreement you may have executed
      with Licensor regarding such Contributions.

   6. Trademarks. This License does not grant permission to use the trade
      names, trademarks, service marks, or product names of the Licensor,
      except as required for reasonable and customary use in describing the
      origin of the Work and reproducing the content of the NOTICE file.

   7. Disclaimer of Warranty. Unless required by applicable law or
      agreed to in writing, Licensor provides the Work (and each
      Contributor provides its Contributions) on an "AS IS" BASIS,
      WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or
      implied, including, without limitation, any warranties or conditions
      of TITLE, NON-INFRINGEMENT, MERCHANTABILITY, or FITNESS FOR A
      PARTICULAR PURPOSE. You are solely responsible for determining the
      appropriateness of using or redistributing the Work and assume any
      risks associated with Your exercise of permissions under this License.

   8. Limitation of Liability. In no event and under no legal theory,
      whether in tort (including negligence), contract, or otherwise,
      unless required by applicable law (such as deliberate and grossly
      negligent acts) or agreed to in writing, shall any Contributor be
      liable to You for damages, including any direct, indirect, special,
      incidental, or consequential damages of any character arising as a
      result of this License or out of the use or inability to use the
      Work (including but not limited to damages for loss of goodwill,
      work stoppage, computer failure or malfunction, or any and all
      other commercial damages or losses), even if such Contributor
      has been advised of the possibility of such damages.

   9. Accepting Warranty or Additional Liability. While redistributing
      the Work or Derivative Works thereof, You may choose to offer,
      and charge a fee for, acceptance of support, warranty, indemnity,
      or other liability obligations and/or rights consistent with this
      License. However, in accepting such obligations, You may act only
      on Your own behalf and on Your sole responsibility, not on behalf
      of any other Contributor, and only if You agree to indemnify,
      defend, and hold each Contributor harmless for any liability
      incurred by, or claims asserted against, such Contributor by reason
      of your accepting any such warranty or additional liability.

   END OF TERMS AND CONDITIONS

   APPENDIX: How to apply the Apache License to your work.

      To apply the Apache License to your work, attach the following
      boilerplate notice, with the fields enclosed by brackets "[]"
      replaced with your own identifying information. (Don't include
      the brackets!)  The text should be enclosed in the appropriate
      comment syntax for the file format. We also recommend that a
      file or class name and description of purpose be included on the
      same "printed page" as the copyright notice for easier
      identification within third-party archives.

   Copyright 2020 BitBank Software, Inc.

   Licensed under the Apache License, Version 2.0 (the "License");
   you may not use this file except in compliance with the License.
   You may obtain a copy of the License at

       http://www.apache.org/licenses/LICENSE-2.0

   Unless required by applicable law or agreed to in writing, software
   distributed under the License is distributed on an "AS IS" BASIS,
   WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
   See the License for the specific language governing permissions and
   limitations under the License.
