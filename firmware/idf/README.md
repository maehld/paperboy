# Paperboy reTerminal Sticky and E1001 ESP-IDF spike firmware

Spike firmware for issues #754 and #759. It is **not production firmware** and is never merged as-is. One shared source tree builds the firmware for the Seeed reTerminal **Sticky** (ESP32-S3R8, 32 MB flash, 8 MB octal PSRAM, 800 × 480 SSD1677 gray4 panel) and the reTerminal **E1001** (ESP32-S3, 32 MB flash, 8 MB octal PSRAM, 800 × 480 UC8179 gray4 panel). The board is selected at compile time with `-DPAPERBOY_BOARD_E1001=1`; without it the Sticky board header is used.

The project uses ESP-IDF through PlatformIO with the vendored MIT drivers from Seeed's reTerminal Sticky repository. It does not use ESPHome. See [THIRD_PARTY.md](THIRD_PARTY.md) for the Seeed repository, commit, licences and every borrowed file or function.

## Build and flash

PlatformIO Core 6.2 or newer and a working ESP-IDF toolchain are required. The platform is pinned in `platformio.ini`:

```ini
platform = platformio/espressif32 @ 6.13.0
framework = espidf
```

Platform 6.13.0 supplies ESP-IDF 5.5.3. `extra_env.py` disables the ESP-IDF Python component manager because the project has no managed components.

```bash
cd firmware/idf
pio run -e sticky                         # Sticky firmware.bin
pio run -e sticky -t upload               # first flash over USB-C (bootloader, partitions, app)
pio run -e sticky -t upload --upload-port /dev/ttyUSB0
pio run -e e1001                          # E1001 firmware.bin
pio run -e e1001 -t upload --upload-port /dev/ttyUSB0
pio device monitor -b 115200              # UART0 serial console and provisioning
```

If PlatformIO's IDF Python virtual environment fails to install on Python 3.14 (`pydantic-core` is too old for Python 3.14), use Python 3.11–3.13 for PlatformIO, or install the IDF Python requirements (`cryptography`, `esp-idf-kconfig`, `pyparsing`) into PlatformIO's `.espidf-5.5.3` virtual environment. The C/C++ build itself only needs the ESP-IDF framework and the toolchain.

The built app image is `.pio/build/<env>/firmware.bin`. It is an ESP-IDF app image that `esp_ota_end` validates (magic and appended SHA-256) and that Paperboy can serve as an OTA image.

### Environments

| Environment | Board | Build defines | Purpose |
|---|---|---|---|
| `sticky` | Sticky | `PAPERBOY_FW_VERSION="0.2.0"` | QOI page path, self-confirm, deep sleep |
| `sticky-raw` | Sticky | `PAPERBOY_FW_VERSION="0.2.2"`, `PAPERBOY_FRAME_RAW=1` | Raw 2 bpp gray4 frame (`?format=gray4`) |
| `sticky-selftest` | Sticky | `PAPERBOY_FW_VERSION="0.2.0"`, `PAPERBOY_SELFTEST=1` | Panel bring-up only, no networking |
| `sticky-broken` | Sticky | `PAPERBOY_FW_VERSION="0.2.3-broken"`, `PAPERBOY_SPIKE_BROKEN_OTA=1` | Deliberately broken OTA image for rollback testing |
| `e1001` | E1001 | `PAPERBOY_BOARD_E1001=1`, `PAPERBOY_FW_VERSION="0.3.0"` | E1001 QOI page path, sensors, deep sleep |
| `e1001-selftest` | E1001 | `PAPERBOY_BOARD_E1001=1`, `PAPERBOY_FW_VERSION="0.3.0"`, `PAPERBOY_SELFTEST=1` | E1001 panel bring-up only, no networking |

`PAPERBOY_FW_VERSION` is a build define with a default `"0.2.0"` in `src/version.h`. `platformio.ini` sets it explicitly per environment. To build another version, change `-DPAPERBOY_FW_VERSION=\"0.2.0\"` in the environment (for example to `0.3.0`) and run `pio run -e sticky`. The reported firmware version, the register body, the sync body and the status/log text use that define. The broken environment keeps its distinct version `0.2.3-broken`.

## Hardware map

All pins and geometry live in `src/board_sticky.h` or `src/board_e1001.h`, selected by `src/board.h`:

### Sticky (default)

- Geometry: 800 × 480, 4 gray levels, hardware `sticky`, compiled rotation `180`.
- Power latch: GPIO45 (`PWR_HOLD`), GPIO46 (`PWR_LOCK`), high and held through deep sleep.
- BQ25616 charge enable: GPIO39 (`EN_BAT_CHGn`), active low; driven low at boot and held through deep sleep.
- BQ25616 `STAT`: GPIO40, input pull-up, low while charging.
- USB power detect: GPIO9, ADC 12 dB attenuation, 5.1 kΩ/5.1 kΩ divider (×2), above 3.0 V reports `power: "mains"`.
- Sensor I²C (I²C1): GPIO0 SCL, GPIO1 SDA, 400 kHz. BQ27220 at 0x55, SHT40 at 0x44.
- Touch I²C (I²C0): GPIO2 SCL, GPIO3 SDA; GT911 INT GPIO21, RST GPIO41, power GPIO42. The vendored Seeed GT911 component uses 400 kHz internally (ESPHome's Sticky YAML uses 100 kHz).
- Panel (SPI2): CS GPIO15, DC GPIO16, RST GPIO17, BUSY GPIO18, EN GPIO47; CLK GPIO13, MOSI GPIO14, MISO GPIO12; 10 MHz, half-duplex 3-wire, `mirror_x = true`.
- Buttons, active low pull-up: GPIO4 `home` (OK), GPIO5 `previous` (up), GPIO6 `next` (down). EXT1 wake on GPIO4/5/6 with `ANY_LOW`.
- Buzzer: GPIO48, passive piezo, 2700 Hz LEDC PWM, triple tone 90 ms on / 70 ms gap.
- MicroSD shares SPI2 and is kept deselected and powered down; microphone and SD rails are held low in deep sleep.

### E1001 (issue #759)

- Geometry: 800 × 480, 4 gray levels, hardware `e1001`, compiled rotation `0` (matches `firmware/esphome/e1001.yaml`).
- Panel (SPI2): UC8179 (GDEY075T7) on GPIO7 CLK, GPIO9 MOSI, GPIO10 CS, GPIO11 DC, GPIO12 RST, GPIO13 BUSY (active low, internal pull-up enabled by `display_init` after panel construction); write-only, no MISO and no panel enable pin; 10 MHz. The Seeed component uses `mirror_x = false` for this board.
- Buttons from left to right, active low pull-up: GPIO5 `previous`, GPIO4 `next`, GPIO3 (green) `home`. EXT1 wake on GPIO3/4/5 `ANY_LOW`.
- Battery: ADC1 channel 0 on GPIO1, 1:2 divider, divider enabled by GPIO21 high; firmware averages eight samples 5 ms apart and maps the voltage with Seeed's E10xx curve (3.27 V = 0 % … 4.15 V = 100 %). No fuel gauge and no charger-state pin; `battery.charging` is omitted. USB power is not visible to the ESP32, so the firmware reports `power: "battery"` (put `power: mains` in the device configuration when it runs on USB, ADR 0051).
- Room sensor: SHT4x at 0x44 on I²C port 0, GPIO20 SCL / GPIO19 SDA, 100 kHz. Those pins are the ESP32-S3 USB pair, so the console and provisioning port stay on UART0 (see `firmware/esphome/README.md` and ADR 0134). A failed read adds no reading.
- Buzzer: GPIO45, passive piezo, 2700 Hz LEDC PWM, triple tone (90 ms on / 70 ms gap), same as Sticky. Green LED: GPIO6, active low; `blink` alternates 150 ms on / 100 ms off / 150 ms on, matching `e1001.yaml`.
- Deep sleep: no power latch. The battery divider enable GPIO21 is driven low, the PDM microphone rail GPIO38 is driven low (behaviour reference: Tesserae E1001 board header, Seeed MicRecordToSD note), the green LED is held off, the buzzer is held low, and the three button pins are held with pull-up for EXT1 wake. The UC8179 panel is put to sleep first (`display_sleep()`). No touch controller.

## Serial provisioning

Provisioning is deliberately serial-only during the spike: no captive portal, no Improv, no web UI. Open the UART0 monitor at 115200 baud and type one command per line:

```text
wifi <ssid> <password>    save Wi-Fi credentials; quote values with spaces, e.g. wifi "My WLAN" "secret"
url <paperboy-url>        save the Paperboy base URL, e.g. url http://10.1.1.2:8090
show                      print stored SSID, password, URL and device key
clear                     erase Wi-Fi, URL and device key
```

Quotes around the SSID allow spaces in the network name. Quotes around the password are optional unless the password itself needs them; an unquoted password takes the rest of the line. `\"` and `\\` escape a quote or backslash inside quoted values.

Settings live in NVS namespace `paperboy` (`wifi_ssid`, `wifi_pass`, `url`, `key`, `session`). The device key is not typed by hand: `POST /api/device/register` obtains it and stores it in NVS. A `clear` makes the next cycle register again; a configured display gets its key back for the same MAC after pairing if needed. The same provisioning and console work on the E1001 over UART0 at 115200 baud (GPIO19/20 are the SHT4x bus, not a USB console).

When Wi-Fi or the URL is missing, the panel shows a diagnostic screen with the MAC, the current settings and the serial commands, and the firmware keeps polling UART0. A configured device that cannot connect to Wi-Fi, or cannot get an HTTPS clock, logs a warning note, keeps the current page on the panel (showing the diagnostic text only when no page was ever shown), puts the panel to sleep and enters deep sleep for `refresh_s`. It retries on the next wake instead of staying awake. During registration the panel shows the pairing code from `403` and the register retries every 15 seconds.

## Cycle

1. **Boot and time** — `board_init` releases the previous deep-sleep holds, configures the board power and pins and decodes the wake cause/pin. On the Sticky it drives the power latch, charge enable and panel rails; on the E1001 it enables the battery divider and parks the unused rails. A boot `timing boot: N ms (+0)` line is emitted after panel, sensor, touch and network initialisation. The RTC memory block has a magic; a layout mismatch clears the shown hash, event queue, log ring and one-shot wake, and obtains a new session counter from NVS.
2. **Wake button** — EXT1 pins decode to the board's `previous`, `next` or `home` button (Sticky GPIO5/6/4; E1001 GPIO5/4/3). The press is measured until release or the five-second timeout (capped at 60 s) and queued as a button event with `hold_ms`. All three buttons are also polled while awake (20 ms polling task), including during sync, download and panel refresh. The E1001 has no touch controller, so touch polling is a no-op there.
3. **Wi-Fi** — station connect from NVS. After a successful connect the firmware stores BSSID and channel in RTC memory and uses a fast reconnect attempt (6 s) next wake, then falls back to a scan within the 15 s cycle budget. For `https://` URLs SNTP (`pool.ntp.org`, `time.cloudflare.com`) provides the clock the certificate check needs; the sync answer also sets the clock. HTTP uses `esp_http_client` with the ESP-IDF CA bundle for `https://`.
4. **Register** — `POST <url>/api/device/register` with `mac`, `hardware: "sticky"`, `firmware` and `session`. HTTP 200 stores the key in NVS. HTTP 403 with `code` shows the pairing code and retries every 15 s; HTTP 403 without a code shows the unclaimed-screen message. Other failures retry three times with 2 s spacing.
5. **Sync** — `POST <url>/api/device/sync` with `Authorization: Bearer <key>`, `firmware`, `hardware`, `reason`, `shown`, `session`, `events` (buttons/taps), top-level `swipes` (ADR 0227), `battery`, `readings`, `rssi`, `power` and the RTC `log` ring (24 lines × 80 characters, each with `id`, `time`, `level`, `message`, `source: "firmware"`). The sync body is rebuilt for each attempt; the queue and log ring are dropped only after HTTP 200 with a valid answer. Three attempts are made; HTTP 401 drops the NVS key, registers again and repeats the sync.
6. **Answer parsing** — `image.path/hash`, `refresh_s` (default 600 s), `listen_s`, `sleep` (missing = true), `time`, `rotation`, `beep`, `blink`, `firmware {version,path,md5}` and one-shot `wake {reason,after_s}`.
7. **Firmware offer** — if the offer has path and MD5, the firmware paints a minimal update screen, downloads `<url><path>` with the same HTTP/TLS client, computes MD5 while streaming, flashes the next OTA partition, validates the ESP-IDF app image with `esp_ota_end`, sets the boot partition, stores the pending version in NVS, clears the shown hash and restarts.
8. **Unchanged page** — when `image.hash` equals the remembered shown hash, nothing is downloaded or painted and `timing unchanged: N ms (+delta)` is logged instead of `image`/`paint`. Beep/blink and input still run.
9. **Changed page** — downloads `<url><image.path>?format=qoi` (or `?format=gray4` for `sticky-raw`) with the device key, decodes/rotates into the 96 KiB PSRAM panel buffer, logs `timing image` (this includes download + decode + rotation), paints with gray4 and logs `timing paint`. The shown hash is stored only after a successful paint.
10. **Signal and input** — `beep` plays the triple tone after the paint (or unchanged cycle); `blink` is a no-op on the Sticky (no user LED) and blinks the green LED on the E1001. Input arriving during paint is queued in RTC memory and synced after a 150 ms settle.
11. **Listen and sleep** — after paint the device stays awake for `listen_s` and polls buttons, touch (Sticky) and serial. A battery device then puts the panel to sleep, holds the board rails/pins, arms EXT1 on the board's three buttons and deep-sleeps for `refresh_s` (or the one-shot `wake.after_s`). A mains device with `sleep: false` stays awake with Wi-Fi and syncs again after `refresh_s`. The next wake reports `timer`, `button`, `powercycle` or the stored one-shot reason.

Timing lines have the ESPHome format:

```text
timing boot: 412 ms (+0)
timing wifi: 1200 ms (+788)
timing sync: 1300 ms (+100)
timing image: 1380 ms (+80)
timing paint: 3400 ms (+2020)
```

A button emits `timing button: ...`, and an unchanged page emits `timing unchanged: ...`.

## Panel and frame path

The panel is initialised with the vendored `seeed_epaper` component in `components/seeed_epaper`. The Sticky selects `SEEED_EPAPER_PANEL_SSD1677` (SSD2677 auto-detected and also supported by the component), `mirror_x = true`, 10 MHz half-duplex 3-wire SPI. The E1001 selects `SEEED_EPAPER_PANEL_UC8179`, `mirror_x = false`, 10 MHz write-only SPI. The panel buffer is 96,000 bytes in PSRAM (2 bpp gray4, 800 × 480, 4 pixels per byte MSB first, values 0/1/2/3 = black/dark/light/white). A second 96 KiB PSRAM buffer is used for diagnostic/selftest page drawing.

The page frame arrives in page orientation. The firmware applies `rotation = (board compiled rotation + server rotation) mod 360` clockwise into the panel buffer (compiled `180` on Sticky using the Seeed dashboard 180-degree byte/pixel-reversal convention; compiled `0` on E1001). For total 90°/270° the expected page is 480 × 800; for 0°/180° it is 800 × 480. QOI dimensions are checked against the rotated display before decoding; a wrong size, broken/truncated QOI, wrong raw byte count or download error keeps the old panel picture and writes a `warn` line to the RTC log ring. The panel is not touched on a rejected frame.

The QOI decoder matches `paperboy.h`: `pb_qoi_level` uses luma `(r*77 + g*150 + b*29) >> 8` and thresholds `43/128/213` for the four levels, and the stream is validated by decoder iteration (`qoif`, channels 3/4, colorspace ≤ 1, complete pixel count). Raw gray4 is copied and rotated directly without QOI decoding (96,000 bytes for either 800 × 480 or 480 × 800). `e1001` (and `e1001-selftest`) use QOI like `sticky`; only the Sticky `sticky-raw` environment requests `?format=gray4`.

On the E1001, `seeed_epaper_panel_write_bitmap_gray4` builds the two 1 bpp controller planes DTM1/DTM2 (48,000 bytes each) from the 2 bpp page buffer and writes them to 0x10/0x13. The vendored MIT `driver/uc8179.c` treats `SEEED_EPAPER_REFRESH_GRAY4` through `uc8179_init_fast`: reset, power/resolution/timing registers, five 42-byte register LUTs (0x20–0x24) and PSR `0x3F`, then one full refresh (`0x12`) and wait for BUSY. The component's `configure_gpio` leaves BUSY as a floating input, so `display_init` enables the internal pull-up on GPIO13 after `seeed_epaper_new_panel` and before the first driver init/refresh, matching `e1001.yaml`. The driver does not probe the panel OTP or select an OTP waveform; it has no runtime LUT mode or `invert_colors` setting yet (ADR 0087), and it ignores the external temperature API. It sleeps through the component's `0x50/0x02/0x07` sequence. Partial refresh is not used or implemented for either panel in this spike.

The `timing image` boundary ends after download, decode and rotation into the panel buffer; `timing paint` covers `seeed_epaper_panel_write_bitmap_gray4` and `seeed_epaper_panel_commit(..., SEEED_EPAPER_REFRESH_GRAY4)`. On ESPHome, `timing image` ends after download and `timing paint` includes decode plus panel refresh. Compare the total or read both boundaries with this difference in mind.

The SHT4x temperature is passed to `seeed_epaper_panel_set_external_temperature` when a reading succeeds. The vendored SSD1677 gray4 refresh writes fixed temperature compensation (`0x67 0x00`); the UC8179 register-LUT path also does not use the value. Both are hardware/component points to verify in the spike.

## Input, sensors and power

- **Touch (Sticky only)**: GT911 through the vendored `gt911` component on I2C0 GPIO2/3, power GPIO42, INT GPIO21, RST GPIO41. The point transform is the Seeed/ESPHome Sticky transform (`swap_xy`, `mirror_x`, `mirror_y` → compiled coordinates 0..799/0..479), then `paperboy.h`'s `pb_touch_page` with width 800 and height 480 applies the server rotation. One event is queued at release: a tap under 800 ms without movement is `{"type":"touch","x":...,"y":...}`; a horizontal movement of at least 48 px with a larger horizontal than vertical part is a swipe `left`/`right` sent in the top-level `swipes` list; other movement sends nothing. A contact with no report for 10 s is dropped. E1001 builds compile the same file with no-op touch stubs.
- **BQ27220 (Sticky only)**: 0x55 on GPIO0/1 at 400 kHz using the vendored `bq27220` component. Registers match `sticky.yaml`: 0x08 volts/1000, 0x2C percent (≤100), 0x0C current signed /10, 0x10 remaining capacity /10. `charging` comes from BQ25616 `STAT` GPIO40 (low = charging).
- **Battery ADC (E1001 only)**: ADC1 channel 0 on GPIO1, 12 dB attenuation, ×2 divider, GPIO21 divider enable high. Eight samples 5 ms apart, converted with ADC calibration (linear 3100 mV fallback), then Seeed's E10xx curve linearly interpolated and clamped 0–100 %. There is no fuel gauge and no charger state, so `battery.charging` is omitted and `power` is always `"battery"`.
- **SHT4x**: 0x44 on the board sensor bus (Sticky: I²C1 GPIO0/1 at 400 kHz; E1001: I²C0 GPIO20 SCL / GPIO19 SDA at 100 kHz), command 0xFD, 15 ms wait, CRC-8 (poly 0x31, init 0xFF) on both words, temperature −45 + 175·t/65535, humidity −6 + 125·h/65535 clamped 0–100. A failed read adds no reading.
- **Power**: on Sticky, GPIO9 ADC 12 dB × divider 2 is above 3.0 V for `power: "mains"`, otherwise `"battery"`. On E1001, `board_usb_power()` returns false and the sync always reports `"battery"` (an E1001 on a charger needs `power: mains` in its device configuration).
- **Battery JSON**: same shape as `paperboy.h` (`volts` 3 decimals, `percent` 0 decimals, `mah` 1 decimal, `ma` 1 decimal, `charging`), included only when a positive voltage was measured.

## OTA and rollback

Partitions in `partitions.csv` are two 4 MB app slots `ota_0` and `ota_1`, `otadata`, NVS and PHY data in 32 MB flash. `sdkconfig.defaults` enables `CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE=y` and `CONFIG_ESP_SYSTEM_PANIC_PRINT_REBOOT=y`.

**Verification decision:** the device verifies the offer's MD5 over the streamed image bytes and then relies on ESP-IDF's app image validation in `esp_ota_end` (image magic and the appended SHA-256). This is plain SHA-256/ESP image validation chosen for the spike. No Ed25519 signature is used yet because there is no key management for it in this spike; this decision does not change the device protocol.

Before restarting, the firmware stores the offered version in NVS, because a bootloader rollback resets the RTC block. On boot:

- If a pending version matches the running version and the basic health check succeeds (NVS/RTC init and panel init), the new app calls `esp_ota_mark_app_valid_cancel_rollback()` and writes `firmware update to <v> ok` to the log ring. A failing mark writes an error line to the log ring and clears the pending version.
- If the health check fails, it restarts without confirming, so the bootloader rolls back.
- If the pending version differs from the running version (the old image booted after rollback), or the running partition state is invalid/aborted, it writes `firmware update to <v> failed` to the RTC log ring and clears the pending version. The next sync carries that line in `log`.

`sticky-broken` has its own version `0.2.3-broken`; its `app_main` fails immediately with `esp_ota_mark_app_invalid_rollback_and_reboot()` before any health check or self-confirm, which exercises A/B rollback. The image is still a valid ESP-IDF app image for the download/verification path. The E1001 builds use the same shared OTA code and partition table; there is no `e1001-broken` environment yet and E1001 OTA rollback is still a hardware check.

## Selftest

Build and flash `sticky-selftest` or `e1001-selftest`. Each environment initialises power, NVS/RTC, panel and sensors, but no networking or touch. It paints two full-screen patterns and logs `selftest pass 1/2`:

1. Pass 1: 8 vertical color bars cycling black/dark/light/white with a heading and level legend.
2. Pass 2 (after 2 s): four large gray blocks, 32 narrow repeated four-level ramp stripes, an 8-pixel checker patch and a white block with a black border. Pass 2's white areas expose migration/ghosting from pass 1.

The panel shows the patterns for 2 s each and then stays idle; reset or power-cycle to repeat.

## Sources and licences

- Seeed Studio `OSHW-reTerminal-Sticky`, repository `https://github.com/Seeed-Projects/OSHW-reTerminal-Sticky.git`, commit `53b67d8536bb187f5a456912ef1a6912155e01d3`, MIT licence. The vendored files are the `seeed_epaper` (including the `uc8179`, `ssd1677` and `ssd2677` drivers), `gt911`, `bq27220` and `debug_logging` components under `components/`. Their files stay unchanged. E1001 uses the same vendored `uc8179.c` and `epaper_panel.c` gray4 path unmodified. The MIT licence text is in `THIRD_PARTY.md`.
- E1001 hardware facts and behaviour follow Paperboy's own `firmware/esphome/e1001.yaml`, `firmware/esphome/README.md` and `docs/design/03-devices.md` (pin map, battery curve, SHT4x bus, buzzer/LED timing, compiled rotation 0). `uc8179_gray4_esphome` was consulted only as the existing ADR 0086 component reference; no code from it was copied (upstream has no license file).
- Tesserae device firmware (`dmellok/tesserae-device-firmware`, commit `0b75050`, AGPL-3.0) was read as a behaviour reference only for the E1001 board pin/rail facts and sleep/panel notes; no AGPL code or LUT tables were copied. The E1001 pin map, board header, ADC battery code and shared-source refactor are Paperboy's own MIT code; see `THIRD_PARTY.md`.

## QOI versus raw measurements

The fixed page set is `examples/pages/uebersicht.sticky.yaml` (text-heavy), `examples/pages/pokemon.yaml` (artwork and dither) and the selftest pass 2 ramp (four gray levels). Use the same pages, plan and server for the ESPHome baseline and the spike firmware. The selftest ramp is the panel reference; the two server pages cover the frame path and ordinary refresh timing.

Both environments use the same server, page and plan. Only the frame encoding differs:

```bash
pio run -e sticky         # QOI: GET ...?format=qoi
pio run -e sticky-raw     # raw 800x480 2 bpp gray4, 96,000 bytes: GET ...?format=gray4
```

Flash each image over USB-C or serve it as an OTA offer. For each wake, compare the serial/log lines:

- `timing image: N ms (+delta)` includes HTTP download + QOI decode (or raw rotation) into the panel buffer.
- `timing paint: N ms (+delta)` is the panel write and gray4 commit.
- For the unchanged case, `timing unchanged` replaces both.
- QOI pages are typically 22–50 KB; the raw frame is always 96,000 bytes. A page with much structure is the worst case for QOI size and decode work; a mostly white page is the opposite.

`sticky-raw` requires the spike server change that serves `?format=gray4`; with a server that ignores the parameter the raw decoder rejects the wrong byte count and keeps the old picture while logging a warning. Use the same page/plan for both runs and record battery/power from the sync log for the comparison table.

## OTA rollback demonstration without USB

Use a charged Sticky (the server offers firmware only above the battery update gate, 30 % / 3.6 V) with `firmware: update: auto` in `config/paperboy.yaml` and the device registered with `protocol: paperboy`.

1. **Base image:** build and flash `sticky` (reports `0.2.0`) once over USB-C. Provision Wi-Fi and URL over serial and verify a sync paints a page.
2. **Broken offer:** build the broken image and place it in the instance firmware directory. For the format 5 instance layout this is `<instance>/bin/firmware/`; older instances may still read `<instance>/firmware/`.
   ```bash
   pio run -e sticky-broken
   cp .pio/build/sticky-broken/firmware.bin <instance>/bin/firmware/sticky-v0.2.3-broken.bin
   ```
   Paperboy computes the MD5 and offers `0.2.3-broken` on the next sync. The device shows the update screen, downloads, verifies MD5 and the app image, flashes, stores pending `0.2.3-broken` in NVS and restarts. The broken image fails immediately and rolls back to `0.2.0`. The old firmware sees pending `0.2.3-broken` != running `0.2.0`, logs `firmware update to 0.2.3-broken failed` in the RTC log ring, and sends it in the next sync's `log`. Check the Paperboy device journal/log for the failure line and the device editor log ring entry; the device still reports `0.2.0`.
3. **Good offer again without USB:** remove the broken image (or leave it, since a final `0.3.0` is higher than `0.2.3-broken`). Edit `-DPAPERBOY_FW_VERSION=\"0.2.0\"` to `0.3.0` in the `sticky` environment of `platformio.ini`, build, and place the image:
   ```bash
   pio run -e sticky
   cp .pio/build/sticky/firmware.bin <instance>/bin/firmware/sticky-v0.3.0.bin
   ```
   The next sync offers `0.3.0`; after reboot the new app passes the health check, marks itself valid, logs `firmware update to 0.3.0 ok`, and the next sync reports `0.3.0`.
4. Restore all Sticky units to the normal ESPHome firmware after the spike; none should stay on the spike image.

## Limitations of the spike

- No captive portal, Improv, web UI, device settings UI or 5xx/status pages beyond the serial-provisioned diagnostic screen.
- Touch wake is not implemented; only buttons wake from deep sleep. Touch and button polling runs in a 20 ms task while awake, including during blocking panel and network work.
- Blink is a no-op on the Sticky (no user LED); the E1001 blinks the green LED.
- The vendored Seeed SSD1677 gray4 driver writes fixed temperature compensation; the SHT40 value is passed to the component but not used by that backend. The UC8179 backend likewise uses fixed register LUTs and ignores the temperature value.
- The GT911 component runs I2C0 at 400 kHz while ESPHome's Sticky YAML uses 100 kHz; verify touch reliability on hardware.
- The E1001 is a compiling, hardware-unverified port: it has no touch, no partial refresh, no runtime LUT-mode/invert-colors setting (ADR 0087), no charger-state read and no USB-power detection, and no E1001 broken-OTA environment yet.
- OTA verification is MD5 + ESP image SHA-256 only; no Ed25519.
- E1003 and LCD2004 are out of scope.

## E1001 open hardware verification

The E1001 builds (`e1001`, `e1001-selftest`) compile, but no E1001 hardware test has been run on this branch yet. Bring-up must check:

- **Panel output**: `e1001-selftest` color bars and four-level ramp show four distinct levels without a negative picture, washed-out or swapped levels; orientation and X mirror are correct for compiled rotation 0. Some UC8179 batches need inverted data polarity or a different LUT bank (ADR 0087); the vendored `uc8179.c` currently fixes one register-LUT bank and polarity.
- **Refresh**: full refresh time, ghosting after repeated refreshes, and whether the vendored register-LUT waveform settles cleanly on this glass. Partial refresh is not implemented; measure only after a separate waveform experiment.
- **Battery**: ADC1 GPIO1 reading with GPIO21 enable matches the E10xx voltage/percentage curve under battery and USB load; check ADC calibration and divider tolerance.
- **Sensors**: SHT4x at 0x44 on GPIO19/20 reads temperature and humidity while UART0 remains usable for provisioning; confirm the I²C bus does not interfere with USB.
- **Buttons, beep and LED**: GPIO5 previous, GPIO4 next, GPIO3 home report the right roles, wake from deep sleep via EXT1 `ANY_LOW`, and green LED/GPIO45 buzzer pulses match the ESPHome scripts.
- **Sleep and rails**: measure deep-sleep current with the battery divider, microphone rail GPIO38, LED, buzzer and UC8179 in sleep; verify the panel wakes and repaints after deep sleep without reinit artefacts.
- **OTA and timing**: confirm sync, image download, paint timing lines and the OTA sheet/update path on an E1001; then flip ESPHome `e1001` and this build on the same plan/pages for the measurement table.
