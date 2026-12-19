# Paperboy reTerminal Sticky ESP-IDF spike firmware

Spike firmware for issue #754 on branch `spike/idf-sticky`. It is **not production firmware** and is never merged as-is. It implements only the Seeed reTerminal **Sticky** (ESP32-S3R8, 32 MB flash, 8 MB octal PSRAM, 800 × 480 SSD1677 gray4 panel).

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
pio run -e sticky                         # build firmware.bin
pio run -e sticky -t upload               # first flash over USB-C (bootloader, partitions, app)
pio run -e sticky -t upload --upload-port /dev/ttyUSB0
pio device monitor -b 115200              # UART0 serial console and provisioning
```

If PlatformIO's IDF Python virtual environment fails to install on Python 3.14 (`pydantic-core` is too old for Python 3.14), use Python 3.11–3.13 for PlatformIO, or install the IDF Python requirements (`cryptography`, `esp-idf-kconfig`, `pyparsing`) into PlatformIO's `.espidf-5.5.3` virtual environment. The C/C++ build itself only needs the ESP-IDF framework and the toolchain.

The built app image is `.pio/build/<env>/firmware.bin`. It is an ESP-IDF app image that `esp_ota_end` validates (magic and appended SHA-256) and that Paperboy can serve as an OTA image.

### Environments

| Environment | Build defines | Purpose |
|---|---|---|
| `sticky` | `PAPERBOY_FW_VERSION="0.2.0"` | QOI page path, self-confirm, deep sleep |
| `sticky-raw` | `PAPERBOY_FW_VERSION="0.2.2"`, `PAPERBOY_FRAME_RAW=1` | Raw 2 bpp gray4 frame (`?format=gray4`) |
| `sticky-selftest` | `PAPERBOY_FW_VERSION="0.2.0"`, `PAPERBOY_SELFTEST=1` | Panel bring-up only, no networking |
| `sticky-broken` | `PAPERBOY_FW_VERSION="0.2.3-broken"`, `PAPERBOY_SPIKE_BROKEN_OTA=1` | Deliberately broken OTA image for rollback testing |

`PAPERBOY_FW_VERSION` is a build define with a default `"0.2.0"` in `src/version.h`. `platformio.ini` sets it explicitly per environment. To build another version, change `-DPAPERBOY_FW_VERSION=\"0.2.0\"` in the environment (for example to `0.3.0`) and run `pio run -e sticky`. The reported firmware version, the register body, the sync body and the status/log text use that define. The broken environment keeps its distinct version `0.2.3-broken`.

## Hardware map

All pins and geometry live in `src/board.h`:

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

## Serial provisioning

Provisioning is deliberately serial-only during the spike: no captive portal, no Improv, no web UI. Open the UART0 monitor at 115200 baud and type one command per line:

```text
wifi <ssid> <password>    save Wi-Fi credentials; quote values with spaces, e.g. wifi "My WLAN" "secret"
url <paperboy-url>        save the Paperboy base URL, e.g. url http://10.1.1.2:8090
show                      print stored SSID, password, URL and device key
clear                     erase Wi-Fi, URL and device key
```

Quotes around the SSID allow spaces in the network name. Quotes around the password are optional unless the password itself needs them; an unquoted password takes the rest of the line. `\"` and `\\` escape a quote or backslash inside quoted values.

Settings live in NVS namespace `paperboy` (`wifi_ssid`, `wifi_pass`, `url`, `key`, `session`). The device key is not typed by hand: `POST /api/device/register` obtains it and stores it in NVS. A `clear` makes the next cycle register again; a configured display gets its key back for the same MAC after pairing if needed.

When Wi-Fi or the URL is missing, the panel shows a diagnostic screen with the MAC, the current settings and the serial commands, and the firmware keeps polling UART0. A configured device that cannot connect to Wi-Fi, or cannot get an HTTPS clock, logs a warning note, keeps the current page on the panel (showing the diagnostic text only when no page was ever shown), puts the panel to sleep and enters deep sleep for `refresh_s`. It retries on the next wake instead of staying awake. During registration the panel shows the pairing code from `403` and the register retries every 15 seconds.

## Cycle

1. **Boot and time** — `board_init` releases GPIO45/46/39 holds, drives the power latch and charge enable, powers the panel rails and decodes the wake cause/pin. A boot `timing boot: N ms (+0)` line is emitted after panel, sensor, touch and network initialisation. The RTC memory block has a magic; a layout mismatch clears the shown hash, event queue, log ring and one-shot wake, and obtains a new session counter from NVS.
2. **Wake button** — EXT1 pins decode to `home` (GPIO4), `previous` (GPIO5) or `next` (GPIO6). The press is measured until release or the five-second timeout (capped at 60 s) and queued as a button event with `hold_ms`. All three buttons are also polled while awake (20 ms polling task), including during sync, download and panel refresh.
3. **Wi-Fi** — station connect from NVS. After a successful connect the firmware stores BSSID and channel in RTC memory and uses a fast reconnect attempt (6 s) next wake, then falls back to a scan within the 15 s cycle budget. For `https://` URLs SNTP (`pool.ntp.org`, `time.cloudflare.com`) provides the clock the certificate check needs; the sync answer also sets the clock. HTTP uses `esp_http_client` with the ESP-IDF CA bundle for `https://`.
4. **Register** — `POST <url>/api/device/register` with `mac`, `hardware: "sticky"`, `firmware` and `session`. HTTP 200 stores the key in NVS. HTTP 403 with `code` shows the pairing code and retries every 15 s; HTTP 403 without a code shows the unclaimed-screen message. Other failures retry three times with 2 s spacing.
5. **Sync** — `POST <url>/api/device/sync` with `Authorization: Bearer <key>`, `firmware`, `hardware`, `reason`, `shown`, `session`, `events` (buttons/taps), top-level `swipes` (ADR 0227), `battery`, `readings`, `rssi`, `power` and the RTC `log` ring (24 lines × 80 characters, each with `id`, `time`, `level`, `message`, `source: "firmware"`). The sync body is rebuilt for each attempt; the queue and log ring are dropped only after HTTP 200 with a valid answer. Three attempts are made; HTTP 401 drops the NVS key, registers again and repeats the sync.
6. **Answer parsing** — `image.path/hash`, `refresh_s` (default 600 s), `listen_s`, `sleep` (missing = true), `time`, `rotation`, `beep`, `blink`, `firmware {version,path,md5}`, `expose`, `patches [{path,x,y,width,height}]` and one-shot `wake {reason,after_s}`.
7. **Firmware offer** — if the offer has path and MD5, the firmware paints a minimal update screen, downloads `<url><path>` with the same HTTP/TLS client, computes MD5 while streaming, flashes the next OTA partition, validates the ESP-IDF app image with `esp_ota_end`, sets the boot partition, stores the pending version in NVS, clears the shown hash and restarts.
8. **Unchanged page** — when `image.hash` equals the remembered shown hash, nothing is downloaded or painted and `timing unchanged: N ms (+delta)` is logged instead of `image`/`paint`. Beep/blink and input still run.
9. **Changed page** — downloads `<url><image.path>?format=qoi` (or `?format=gray4` for `sticky-raw`) with the device key, decodes/rotates into the 96 KiB PSRAM panel buffer, logs `timing image` (this includes download + decode + rotation), paints with gray4 and logs `timing paint`. The shown hash is stored only after a successful paint. An open expose view with `expose: true` uses the mono overlay path instead (see below).
10. **Signal and input** — `beep` plays the triple tone after the paint (or unchanged cycle); `blink` is a no-op because the Sticky has no user LED in this firmware. Input arriving during paint is queued in RTC memory and synced after a 150 ms settle.
11. **Listen and sleep** — after paint the device stays awake for `listen_s` and polls touch/buttons/serial. A battery device then puts the panel to sleep, holds the rails/pins, arms EXT1 on GPIO4/5/6 and deep-sleeps for `refresh_s` (or the one-shot `wake.after_s`). A mains device with `sleep: false` stays awake with Wi-Fi and syncs again after `refresh_s`. The next wake reports `timer`, `button`, `powercycle` or the stored one-shot reason.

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

The panel is initialised with the vendored `seeed_epaper` component in `components/seeed_epaper`: SSD1677 auto-detected (SSD2677 also supported by the component), `mirror_x = true`, 10 MHz half-duplex 3-wire SPI. The panel buffer is 96,000 bytes in PSRAM (2 bpp gray4, 800 × 480, 4 pixels per byte MSB first, values 0/1/2/3 = black/dark/light/white). A second 96 KiB PSRAM buffer is used for diagnostic/selftest page drawing.

The page frame arrives in page orientation. The firmware applies `rotation = (compiled 180 + server rotation) mod 360` clockwise into the panel buffer, using the Seeed dashboard's 180-degree byte/pixel-reversal convention because the driver has `mirror_x = true`. For total 90°/270° the expected page is 480 × 800; for 0°/180° it is 800 × 480. QOI dimensions are checked against the rotated display before decoding; a wrong size, broken/truncated QOI, wrong raw byte count or download error keeps the old panel picture and writes a `warn` line to the RTC log ring. The panel is not touched on a rejected frame.

The QOI decoder matches `paperboy.h`: `pb_qoi_level` uses luma `(r*77 + g*150 + b*29) >> 8` and thresholds `43/128/213` for the four levels, and the stream is validated by decoder iteration (`qoif`, channels 3/4, colorspace ≤ 1, complete pixel count). Raw gray4 is copied and rotated directly without QOI decoding (96,000 bytes for either 800 × 480 or 480 × 800).

The `timing image` boundary ends after download, decode and rotation into the panel buffer; `timing paint` covers `seeed_epaper_panel_write_bitmap_gray4` and `seeed_epaper_panel_commit(..., SEEED_EPAPER_REFRESH_GRAY4)`. On ESPHome, `timing image` ends after download and `timing paint` includes decode plus panel refresh. Compare the total or read both boundaries with this difference in mind.

The SHT40 temperature is passed to `seeed_epaper_panel_set_external_temperature` when a reading succeeds. Note that the vendored SSD1677 gray4 refresh currently writes fixed temperature compensation (`0x67 0x00`) and does not consume the external value; the API call is in place for the panel component, and this is a hardware/component point to verify in the spike.

## Partial-overlay experiment

The Sticky spike implements partial overlay updates for the open expose view (ADR 0229). Normal pages keep the gray4 QOI and raw paths and their timing boundaries. Only the expose overlay uses the monochrome path.

- **Sync capability:** every image wake sends `partial: true` and `buffer: true|false`. `buffer` is true only while the local mono framebuffer holds the image named by `shown` since boot. It is false after boot, after a deep sleep wake and after any gray4 paint.
- **Mono framebuffer:** `display.cpp` keeps a 48,000-byte 1-bpp buffer in PSRAM (800 × 480, stride 100 bytes, 1 = white). The full overlay QOI is converted to 1 bpp and mapped through the compiled 180° mounting plus the server rotation. Patches are applied opaquely at their page `x`/`y` without clearing the rest of the buffer.
- **Dither tradeoff:** the 4-level overlay preview becomes 1 bpp in a fixed 2×2 ordered pattern in page coordinates. Dark gray is 3 of 4 black pixels and light gray is 1 of 4. The expose overlay therefore looks mono and grainy. Closing the view repaints the normal page in gray4 again.
- **Full and partial refresh:** the first overlay paint after boot, a changed window or a missing/old buffer uses a full mono refresh from the overlay QOI. A selection move within one window downloads the patches as QOI and applies them to the mono buffer. It then does one partial refresh over their union box. The firmware requests `?format=qoi` for overlays and patches even in `sticky-raw` builds.
- **Aligned partial crop:** partial rectangles are expanded to 8-pixel x bounds and cropped byte-aligned from the mono buffer. This keeps the real margin pixels and lets the component take its direct mono copy path without white margins. The vendored `seeed_epaper` component carries a local fix for mirrored partial framebuffer bookkeeping (see `THIRD_PARTY.md`). The software framebuffer uses logical aligned coordinates on SSD1677 and mirrored hardware-order coordinates on SSD2677.
- **Fallback and hygiene:** a malformed patch list, a failed patch download or decode, a bad patch size or a wrong `shown` hash falls back to the full overlay QOI. The display resets partial state on boot and display init. It forces a full mono refresh after 20 partial refreshes.
- **Timing:** `timing image` covers the overlay or patch downloads and decode. `timing paint` covers the panel refresh. The existing timing line format is unchanged.

### Hardware test steps

Use a Sticky with the spike server branch and the `spike` plan. Check the serial console or device log ring for timing and warning lines.

1. Flash `sticky` or `sticky-raw`. Open the expose view with a short `home` press. The first open downloads the full overlay QOI and does a full mono refresh (`timing image`, `timing paint`). The sync request carries `partial: true` and `buffer: false`.
2. Press `next` or `previous` to move the selection inside one window. The sync answer carries `expose: true` and `patches`. The firmware downloads the QOI patches, logs `timing image`, and does one partial mono refresh (`timing paint`). Verify that only the title strips change and that the panel has no visible ghosting or seams.
3. Swipe left or right to change the window, or jump across a row. The server sends no patches; the firmware downloads the full overlay and logs a full mono refresh.
4. Confirm the selection with `home` or tap a tile. The view closes and the normal page paints in gray4. Verify that four-level grays return and the next sync request sends `buffer: false`.
5. Optional hygiene check: keep the device awake and move the selection more than 20 times. The firmware logs `mono full refresh after 20 partial updates` and repaints the full overlay.

## Input, sensors and power

- **Touch**: GT911 through the vendored `gt911` component on I2C0 GPIO2/3, power GPIO42, INT GPIO21, RST GPIO41. The point transform is the Seeed/ESPHome Sticky transform (`swap_xy`, `mirror_x`, `mirror_y` → compiled coordinates 0..799/0..479), then `paperboy.h`'s `pb_touch_page` with width 800 and height 480 applies the server rotation. One event is queued at release: a tap under 800 ms without movement is `{"type":"touch","x":...,"y":...}`; a horizontal movement of at least 48 px with a larger horizontal than vertical part is a swipe `left`/`right` sent in the top-level `swipes` list; other movement sends nothing. A contact with no report for 10 s is dropped.
- **BQ27220**: 0x55 on GPIO0/1 at 400 kHz using the vendored `bq27220` component. Registers match `sticky.yaml`: 0x08 volts/1000, 0x2C percent (≤100), 0x0C current signed /10, 0x10 remaining capacity /10. `charging` comes from BQ25616 `STAT` GPIO40 (low = charging).
- **SHT40**: 0x44 on the sensor bus, command 0xFD, 15 ms wait, CRC-8 (poly 0x31, init 0xFF) on both words, temperature −45 + 175·t/65535, humidity −6 + 125·h/65535 clamped 0–100. A failed read adds no reading.
- **Power**: GPIO9 ADC 12 dB × divider 2 is above 3.0 V for `power: "mains"`, otherwise `"battery"`.
- **Battery JSON**: same shape as `paperboy.h` (`volts` 3 decimals, `percent` 0 decimals, `mah` 1 decimal, `ma` 1 decimal, `charging`), included only when a positive voltage was measured.

## OTA and rollback

Partitions in `partitions.csv` are two 4 MB app slots `ota_0` and `ota_1`, `otadata`, NVS and PHY data in 32 MB flash. `sdkconfig.defaults` enables `CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE=y` and `CONFIG_ESP_SYSTEM_PANIC_PRINT_REBOOT=y`.

**Verification decision:** the device verifies the offer's MD5 over the streamed image bytes and then relies on ESP-IDF's app image validation in `esp_ota_end` (image magic and the appended SHA-256). This is plain SHA-256/ESP image validation chosen for the spike. No Ed25519 signature is used yet because there is no key management for it in this spike; this decision does not change the device protocol.

Before restarting, the firmware stores the offered version in NVS, because a bootloader rollback resets the RTC block. On boot:

- If a pending version matches the running version and the basic health check succeeds (NVS/RTC init and panel init), the new app calls `esp_ota_mark_app_valid_cancel_rollback()` and writes `firmware update to <v> ok` to the log ring. A failing mark writes an error line to the log ring and clears the pending version.
- If the health check fails, it restarts without confirming, so the bootloader rolls back.
- If the pending version differs from the running version (the old image booted after rollback), or the running partition state is invalid/aborted, it writes `firmware update to <v> failed` to the RTC log ring and clears the pending version. The next sync carries that line in `log`.

`sticky-broken` has its own version `0.1.1-broken`; its `app_main` fails immediately with `esp_ota_mark_app_invalid_rollback_and_reboot()` before any health check or self-confirm, which exercises A/B rollback. The image is still a valid ESP-IDF app image for the download/verification path.

## Selftest

Build and flash `sticky-selftest`. It initialises power, NVS/RTC, panel and sensors, but no networking or touch. It paints two full-screen patterns and logs `selftest pass 1/2`:

1. Pass 1: 8 vertical color bars cycling black/dark/light/white with a heading and level legend.
2. Pass 2 (after 2 s): four large gray blocks, 32 narrow repeated four-level ramp stripes, an 8-pixel checker patch and a white block with a black border. Pass 2's white areas expose migration/ghosting from pass 1.

The panel shows the patterns for 2 s each and then stays idle; reset or power-cycle to repeat.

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
- Blink is a no-op (the Sticky has no user LED).
- The vendored Seeed SSD1677 gray4 driver writes fixed temperature compensation; the SHT40 value is passed to the component but not used by that backend.
- The GT911 component runs I2C0 at 400 kHz while ESPHome's Sticky YAML uses 100 kHz; verify touch reliability on hardware.
- OTA verification is MD5 + ESP image SHA-256 only; no Ed25519.
- E1001, E1003 and LCD2004 are out of scope.
