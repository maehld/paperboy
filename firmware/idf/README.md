# Paperboy reTerminal Sticky and E1003 ESP-IDF spike firmware

Spike firmware for issue #754 (`spike/idf-sticky`) and follow-up #760
(`spike/idf-e1003`). It is **not production firmware** and is never merged
as-is. It implements the Seeed reTerminal **Sticky** (ESP32-S3R8, 32 MB flash,
8 MB octal PSRAM, 800 × 480 SSD1677 gray4 panel) and an initial **E1003**
port (ESP32-S3, 32 MB flash, 8 MB octal PSRAM, 1872 × 1404 16-level IT8951
panel).

The project uses ESP-IDF through PlatformIO. It does not use ESPHome. The
Sticky panel, touch and gauge components are vendored MIT drivers from Seeed's
reTerminal Sticky repository; the E1003 IT8951 driver is an own ESP-IDF
implementation written from protocol facts and the Apache-2.0 FastEPD source.
E1003 hardware values follow `firmware/esphome/e1003.yaml` and the ESPHome
`it8951` component as behaviour references. See
[THIRD_PARTY.md](THIRD_PARTY.md) for repository, commit and licence details and
every borrowed file or function.

## Build and flash

PlatformIO Core 6.2 or newer and a working ESP-IDF toolchain are required. The
platform is pinned in `platformio.ini`:

```ini
platform = platformio/espressif32 @ 6.13.0
framework = espidf
```

Platform 6.13.0 supplies ESP-IDF 5.5.3. `extra_env.py` disables the ESP-IDF
Python component manager because the project has no managed components.

```bash
cd firmware/idf
pio run -e sticky                         # Sticky build, firmware.bin
pio run -e e1003                          # E1003 build, firmware.bin
pio run -e e1003 -t upload                # first E1003 flash over USB-C
pio run -e sticky -t upload               # first Sticky flash over USB-C
pio device monitor -b 115200              # UART0 serial console and provisioning
```

If PlatformIO's IDF Python virtual environment fails to install on Python 3.14
(`pydantic-core` is too old for Python 3.14), use Python 3.11–3.13 for
PlatformIO, or install the IDF Python requirements (`cryptography`,
`esp-idf-kconfig`, `pyparsing`) into PlatformIO's `.espidf-5.5.3` virtual
environment. The C/C++ build itself only needs the ESP-IDF framework and the
toolchain.

The built app image is `.pio/build/<env>/firmware.bin`. It is an ESP-IDF app
image that `esp_ota_end` validates (magic and appended SHA-256) and that
Paperboy can serve as an OTA image.

### Environments

| Environment | Build defines | Purpose |
|---|---|---|
| `sticky` | `PAPERBOY_FW_VERSION="0.2.0"`, `PAPERBOY_BOARD_E1003=0` | Sticky QOI page path, self-confirm, deep sleep |
| `sticky-raw` | `PAPERBOY_FW_VERSION="0.2.2"`, `PAPERBOY_BOARD_E1003=0`, `PAPERBOY_FRAME_RAW=1` | Sticky raw 2 bpp gray4 frame (`?format=gray4`) |
| `sticky-selftest` | `PAPERBOY_FW_VERSION="0.2.0"`, `PAPERBOY_BOARD_E1003=0`, `PAPERBOY_SELFTEST=1` | Sticky panel bring-up only, no networking |
| `sticky-broken` | `PAPERBOY_FW_VERSION="0.2.3-broken"`, `PAPERBOY_BOARD_E1003=0`, `PAPERBOY_SPIKE_BROKEN_OTA=1` | Sticky deliberately broken OTA image for rollback testing |
| `e1003` | `PAPERBOY_FW_VERSION="0.3.0"`, `PAPERBOY_BOARD_E1003=1` | E1003 QOI page path, 16-level IT8951 paint, self-confirm, deep sleep |
| `e1003-selftest` | `PAPERBOY_FW_VERSION="0.3.0"`, `PAPERBOY_BOARD_E1003=1`, `PAPERBOY_SELFTEST=1` | E1003 panel bring-up only: 16-level ramp, ghost pattern and partial rects |

`PAPERBOY_FW_VERSION` is a build define with a default `"0.2.0"` in
`src/version.h`. `platformio.ini` sets it explicitly per environment. The
reported firmware version, the register body, the sync body and the status/log
text use that define. The broken environment keeps its distinct version
`0.2.3-broken`. The E1003 environments use `0.3.0` as the initial spike
version.

`PAPERBOY_BOARD_E1003` selects `board_e1003.h/.cpp` and `panel_e1003.cpp`;
without it (default 0) the Sticky files build. The shared protocol, network,
provisioning, OTA, sensors, touch and display code compiles for both boards.

## Hardware map

### Sticky

All pins and geometry live in `src/board_sticky.h`:

- Geometry: 800 × 480, 2 bpp, 4 gray levels, hardware `sticky`, compiled
  rotation `180`; panel buffer 96,000 bytes.
- Power latch: GPIO45 (`PWR_HOLD`), GPIO46 (`PWR_LOCK`), high and held through
  deep sleep.
- BQ25616 charge enable: GPIO39 (`EN_BAT_CHGn`), active low; driven low at boot
  and held through deep sleep.
- BQ25616 `STAT`: GPIO40, input pull-up, low while charging.
- USB power detect: GPIO9, ADC 12 dB attenuation, 5.1 kΩ/5.1 kΩ divider (×2),
  above 3.0 V reports `power: "mains"`.
- Sensor I²C (I²C1): GPIO0 SCL, GPIO1 SDA, 400 kHz. BQ27220 at 0x55, SHT40 at
  0x44.
- Touch I²C (I²C0): GPIO2 SCL, GPIO3 SDA; GT911 INT GPIO21, RST GPIO41, power
  GPIO42. The vendored Seeed GT911 component uses 400 kHz internally
  (ESPHome's Sticky YAML uses 100 kHz).
- Panel (SPI2): CS GPIO15, DC GPIO16, RST GPIO17, BUSY GPIO18, EN GPIO47; CLK
  GPIO13, MOSI GPIO14, MISO GPIO12; 10 MHz, half-duplex 3-wire,
  `mirror_x = true`.
- Buttons, active low pull-up: GPIO4 `home` (OK), GPIO5 `previous` (up), GPIO6
  `next` (down). EXT1 wake on GPIO4/5/6 with `ANY_LOW`.
- Buzzer: GPIO48, passive piezo, 2700 Hz LEDC PWM, triple tone 90 ms on / 70 ms
  gap. No user LED in this firmware.
- MicroSD shares SPI2 and is kept deselected and powered down; microphone and
  SD rails are held low in deep sleep.

### E1003

All pins and geometry live in `src/board_e1003.h`. Hardware follows
`firmware/esphome/e1003.yaml`, `firmware/esphome/README.md` and
`docs/design/03-devices.md`:

- Geometry: 1872 × 1404, 4 bpp packed (two pixels per byte), 16 gray levels
  (0 = black, 15 = white), hardware `e1003`, compiled rotation `0`; framebuffer
  1,314,144 bytes with a 936-byte row stride. PSRAM also holds a second
  1,314,144-byte work buffer and a 1 MiB QOI download buffer.
- Panel (SPI2): IT8951 controller, CLK GPIO7, MOSI GPIO9, MISO GPIO8, CS GPIO10
  (manual CS, no DC pin), RST GPIO12, BUSY/HRDY GPIO13 (HIGH = ready). Panel
  rails EN GPIO11 and VCC_EN GPIO21, both active high.
- IT8951 SPI clocks: commands/register reads 4 MHz, image data bursts 10 MHz.
- Battery: ADC1 channel 0 on GPIO1, 12 dB attenuation, 1:2 divider, enable
  GPIO40 high while awake and low in deep sleep; 5 samples averaged; Seeed
  E10xx curve (`3.27 V = 0 %` … `4.15 V = 100 %`), no fuel gauge.
- Shared I²C0: SDA GPIO19, SCL GPIO20. SHT4x at 0x44 (100 kHz device clock),
  SY6974B charger at 0x6B (400 kHz), GT911 touch at 0x5D/0x14 (400 kHz), and
  PCF8563 RTC at 0x51. The PCF8563 is probed once at 100 kHz during sensor init
  and is not used by the spike time path. No separate touch power pin.
- GT911: INT GPIO2, RST GPIO48, no coordinate transform; touch assumes the
  compiled rotation 0 for physical alignment.
- Buttons, active low pull-up: GPIO5 `previous` (left white), GPIO4 `next`
  (right white), GPIO3 `home` (green). EXT1 wake on GPIO3/4/5 with `ANY_LOW`.
- Buzzer: GPIO45, passive piezo, 2700 Hz LEDC PWM, triple tone 90 ms on / 70 ms
  gap. Green LED: GPIO16, active low, 150 ms on / 100 ms off / 150 ms on blink.
- Deep sleep: GPIO11, 21, 38 (PDM mic rail), 39 (SD slot power gate), 40
  (battery divider), 45 (buzzer) and 48 (touch reset) are driven low and held;
  I²C pins 19/20 are disabled; GPIO16 LED is left off; RTC peripherals stay on
  for EXT1 button wake (`ANY_LOW` on GPIO3/4/5) with timer wake. This matches
  `e1003.yaml` and still needs a current and wake verification on hardware.

## Serial provisioning

Provisioning is deliberately serial-only during the spike: no captive portal,
no Improv, no web UI. It is shared by Sticky and E1003. Open the UART0 monitor
at 115200 baud and type one command per line:

```text
wifi <ssid> <password>    save Wi-Fi credentials; quote values with spaces, e.g. wifi "My WLAN" "secret"
url <paperboy-url>        save the Paperboy base URL, e.g. url http://10.1.1.2:8090
show                      print stored SSID, password, URL and device key
clear                     erase Wi-Fi, URL and device key
```

Quotes around the SSID allow spaces in the network name. Quotes around the
password are optional unless the password itself needs them; an unquoted
password takes the rest of the line. `\"` and `\\` escape a quote or backslash
inside quoted values.

Settings live in NVS namespace `paperboy` (`wifi_ssid`, `wifi_pass`, `url`,
`key`, `session`). The device key is not typed by hand: `POST
/api/device/register` obtains it and stores it in NVS. A `clear` makes the
next cycle register again; a configured display gets its key back for the same
MAC after pairing if needed.

When Wi-Fi or the URL is missing, the panel shows a diagnostic screen with the
MAC, the current settings and the serial commands, and the firmware keeps
polling UART0. A configured device that cannot connect to Wi-Fi, or cannot get
an HTTPS clock, logs a warning note, keeps the current page on the panel
(showing the diagnostic text only when no page was ever shown), puts the panel
to sleep and enters deep sleep for `refresh_s`. It retries on the next wake
instead of staying awake. During registration the panel shows the pairing code
from `403` and the register retries every 15 seconds.

## Cycle

The cycle is shared by both boards:

1. **Boot and time** — `board_init` releases the previous deep-sleep holds,
   drives the board power/rails, decodes the wake cause/pin and sets up buttons.
   A boot `timing boot: N ms (+0)` line is emitted after panel, sensor, touch
   and network initialisation. The RTC memory block has a magic; a layout
   mismatch clears the shown hash, event queue, log ring and one-shot wake,
   and obtains a new session counter from NVS.
2. **Wake button** — EXT1 pins decode to `home`, `previous` or `next`. The
   press is measured until release or the five-second timeout (capped at 60 s)
   and queued as a button event with `hold_ms`. All buttons are also polled
   while awake (20 ms polling task), including during sync, download and panel
   refresh.
3. **Wi-Fi** — station connect from NVS. After a successful connect the
   firmware stores BSSID and channel in RTC memory and uses a fast reconnect
   attempt (6 s) next wake, then falls back to a scan within the 15 s cycle
   budget. For `https://` URLs SNTP (`pool.ntp.org`,
   `time.cloudflare.com`) provides the clock the certificate check needs; the
   sync answer also sets the clock. HTTP uses `esp_http_client` with the
   ESP-IDF CA bundle for `https://`.
4. **Register** — `POST <url>/api/device/register` with `mac`,
   `hardware: "sticky"` or `"e1003"`, `firmware` and `session`. HTTP 200 stores
   the key in NVS. HTTP 403 with `code` shows the pairing code and retries every
   15 s; HTTP 403 without a code shows the unclaimed-screen message. Other
   failures retry three times with 2 s spacing.
5. **Sync** — `POST <url>/api/device/sync` with `Authorization: Bearer <key>`,
   `firmware`, `hardware`, `reason`, `shown`, `session`, `events`
   (buttons/taps), top-level `swipes` (ADR 0227), `battery`, `readings`, `rssi`,
   `power` and the RTC `log` ring (24 lines × 80 characters, each with `id`,
   `time`, `level`, `message`, `source: "firmware"`). The sync body is rebuilt
   for each attempt; the queue and log ring are dropped only after HTTP 200
   with a valid answer. Three attempts are made; HTTP 401 drops the NVS key,
   registers again and repeats the sync.
6. **Answer parsing** — `image.path/hash`, `refresh_s` (default 600 s),
   `listen_s`, `sleep` (missing = true), `time`, `rotation`, `beep`, `blink`,
   `firmware {version,path,md5}` and one-shot `wake {reason,after_s}`.
7. **Firmware offer** — if the offer has path and MD5, the firmware paints a
   minimal update screen, downloads `<url><path>` with the same HTTP/TLS
   client, computes MD5 while streaming, flashes the next OTA partition,
   validates the ESP-IDF app image with `esp_ota_end`, sets the boot partition,
   stores the pending version in NVS, clears the shown hash and restarts.
8. **Unchanged page** — when `image.hash` equals the remembered shown hash,
   nothing is downloaded or painted and `timing unchanged: N ms (+delta)` is
   logged instead of `image`/`paint`. Beep/blink and input still run.
9. **Changed page** — downloads `<url><image.path>?format=qoi` (or
   `?format=gray4` for `sticky-raw`) with the device key, decodes/rotates into
   the PSRAM framebuffer, logs `timing image` (this includes download + decode
   + rotation), paints and logs `timing paint`. The shown hash is stored only
   after a successful paint.
10. **Signal and input** — `beep` plays the triple tone after the paint (or
    unchanged cycle); `blink` runs the board's LED method (E1003 blinks the
    green LED, Sticky has no user LED in this firmware). Input arriving during
    paint is queued in RTC memory and synced after a 150 ms settle.
11. **Listen and sleep** — after paint the device stays awake for `listen_s`
    and polls touch/buttons/serial. A battery device then puts the panel to
    sleep, holds the rails/pins, arms EXT1 on the buttons and deep-sleeps for
    `refresh_s` (or the one-shot `wake.after_s`). A mains device with
    `sleep: false` stays awake with Wi-Fi and syncs again after `refresh_s`.
    The next wake reports `timer`, `button`, `powercycle` or the stored
    one-shot reason.

Timing lines have the ESPHome format:

```text
timing boot: 412 ms (+0)
timing wifi: 1200 ms (+788)
timing sync: 1300 ms (+100)
timing image: 1380 ms (+80)
timing paint: 3400 ms (+2020)
```

A button emits `timing button: ...`, and an unchanged page emits
`timing unchanged: ...`.

## Panels and frame path

### Sticky panel

The panel is initialised with the vendored `seeed_epaper` component in
`components/seeed_epaper`: SSD1677 auto-detected (SSD2677 also supported by the
component), `mirror_x = true`, 10 MHz half-duplex 3-wire SPI. The panel buffer
is 96,000 bytes in PSRAM (2 bpp gray4, 800 × 480, 4 pixels per byte MSB first,
values 0/1/2/3 = black/dark/light/white). A second 96 KiB PSRAM buffer is used
for diagnostic/selftest page drawing.

The page frame arrives in page orientation. The firmware applies
`rotation = (compiled 180 + server rotation) mod 360` clockwise into the panel
buffer, using the Seeed dashboard's 180-degree byte/pixel-reversal convention
because the driver has `mirror_x = true`. For total 90°/270° the expected page
is 480 × 800; for 0°/180° it is 800 × 480. QOI dimensions are checked against
the rotated display before decoding; a wrong size, broken/truncated QOI, wrong
raw byte count or download error keeps the old panel picture and writes a
`warn` line to the RTC log ring. The panel is not touched on a rejected frame.

The QOI decoder matches `paperboy.h`: `pb_qoi_level` uses luma
`(r*77 + g*150 + b*29) >> 8` and thresholds `43/128/213` for the four levels,
and the stream is validated by decoder iteration (`qoif`, channels 3/4,
colorspace ≤ 1, complete pixel count). Raw gray4 is copied and rotated directly
without QOI decoding (96,000 bytes for either 800 × 480 or 480 × 800).

The `timing image` boundary ends after download, decode and rotation into the
panel buffer; `timing paint` covers
`seeed_epaper_panel_write_bitmap_gray4` and
`seeed_epaper_panel_commit(..., SEEED_EPAPER_REFRESH_GRAY4)`. On ESPHome,
`timing image` ends after download and `timing paint` includes decode plus
panel refresh. Compare the total or read both boundaries with this difference
in mind.

The SHT40 temperature is passed to
`seeed_epaper_panel_set_external_temperature` when a reading succeeds. Note
that the vendored SSD1677 gray4 refresh currently writes fixed temperature
compensation (`0x67 0x00`) and does not consume the external value; the API
call is in place for the panel component, and this is a hardware/component
point to verify in the spike.

### E1003 panel and IT8951 driver

The E1003 panel is an ED103TC2 1872 × 1404 16-level panel behind an IT8951
controller. The own ESP-IDF driver is in `src/panel_e1003.cpp`; it uses two
SPI devices on SPI2 (4 MHz for commands/register reads, 10 MHz for image data)
with manual CS and 16-bit big-endian words:

- **Framebuffer:** 4 bpp packed, two pixels per byte, high nibble for the even
  X pixel, `0x0` = black through `0xF` = white; 1,314,144 bytes in PSRAM.
- **Protocol:** command preamble `0x6000`, data preamble `0x0000`, read
  preamble `0x1000` plus dummy; HRDY GPIO13 is HIGH when ready. Initialisation
  uses soft attach when the controller is already alive, otherwise a power
  cycle with CS high while the rails are off, reset, a 300 ms ROM boot wait
  (500 ms off, 1.5 s long-off retry), a 10 ms settle after `SYS_RUN`,
  validates `GET_DEV_INFO` against 1872 × 1404, and stores the image buffer
  address. It reads the stored VCOM, writes VCOM with the e1003 preset
  (selector `0x0002`, 1400 mV), checks the read-back, falls back to selector
  `0x0001`, and fails panel init (cutting the rails) if no selector reads back
  1400 mV. It then enables packed writes (`REG_I80CPCR=1`) and forces the
  waveform temperature to 16 °C (`CMD_TEMP`, matching `e1003.yaml`). A
  failure after power-up cuts both panel rails. The SHT4x reading is reported
  to Paperboy and does not change the forced LUT temperature.
- **Mirror and rotation:** the panel batch mirrors X, so rows stream reversed
  with nibbles swapped and partial rectangles align in mirrored controller X
  coordinates. The framebuffer is in the compiled orientation 0; QOI pages
  apply `(compiled 0 + server rotation) mod 360` into it and validate the
  rotated dimensions (1872 × 1404 or 1404 × 1872).
- **Full refresh:** every page uses a full-screen GC16 refresh (mode 2)
  through `LD_IMG_AREA`, `LD_IMG_END` and `DPY_AREA`, then polls `REG_LUTAFSR`
  until idle (30 s bound) instead of a fixed paint wait. The controller is
  left in STANDBY between updates; `panel_sleep()` sends SLEEP and cuts both
  panel rails (GPIO11/21).
- **Partial refresh:** `display_paint_rect(x, y, w, h, mode)` writes one
  clamped rectangle from the persistent framebuffer and refreshes it with
  `DPY_AREA`. The IT8951 partial refresh snaps X to 32-pixel chunks in
  **controller** coordinates, not in logical framebuffer coordinates. The
  driver maps the logical box to controller X via the mirror relation
  (`c0 = 1872 - x1`, `c1 = 1872 - x0`), rounds the controller start down and
  the controller end up to 32 pixels, clamps the end to the 1872-pixel panel
  edge, and maps the result back to logical coordinates for the framebuffer
  stream. Because 1872 is 16 mod 32, a box touching the panel edge clamps at
  1872 instead of extending past it; full-width loads keep 1872. The alignment
  also satisfies the 4-pixel/4 bpp load rule (`32` and `1872` are multiples of
  4). Examples:
  - `x=900, w=400` (logical `900..1300`): controller `572..972` becomes
    `544..992` (`cx=544=17*32`, `cw=448=14*32`), logical `880..1328`.
  - `x=250, w=300` (logical `250..550`): controller `1322..1622` becomes
    `1312..1632` (`cx=1312=41*32`, `cw=320=10*32`), logical `240..560`.

  `GC16` is the default policy for `Auto`/`GC16` (matching ADR 0229 and the
  E1003 firmware: the reduced grayscale waveforms render incorrectly on
  supported panels). `DU` (mode 1) is an explicit opt-in for a fast binary
  patch that accepts ghosting. The spike sync parser does not yet consume
  `patches`/expose patches; the partial call is exercised by `e1003-selftest`.
- **QOI mapping:** 16-level QOI pages map the same luma
  `(r*77 + g*150 + b*29) >> 8` to nibble
  `(luma * 15 + 127) / 255`, so Paperboy's 0/85/170/255 four-level palette
  becomes 0/5/10/15 and 16-level pages keep their tones. `PAPERBOY_FRAME_RAW`
  is Sticky-only; E1003 rejects a raw gray4 request with a log line.
- **Memory and download buffer:** PSRAM holds the 1,314,144-byte framebuffer,
  the 1,314,144-byte work buffer and the 1,048,576-byte download buffer.
  `sdkconfig.defaults` enables `CONFIG_SPIRAM_USE_MALLOC=y` (and disables
  `SPIRAM_USE_CAPS_ALLOC`) with `CONFIG_SPIRAM_MALLOC_RESERVE_INTERNAL=32768`
  so page/download copies may use PSRAM while DMA-able memory stays free.
  The E1003 QOI limit on the server is still 1 MiB (ADR 0105); the download
  buffer matches that limit.

## Input, sensors and power

### Shared cycle pieces

- **Touch:** GT911 through the vendored MIT `components/gt911` component. On
  the Sticky it is on I²C0 GPIO2/3, power GPIO42, INT GPIO21, RST GPIO41, and
  uses the Seeed/ESPHome Sticky transform (`swap_xy`, `mirror_x`, `mirror_y`
  → compiled coordinates 0..799/0..479), then `paperboy.h`'s `pb_touch_page`
  with width 800 and height 480 applies the server rotation. On the E1003 it
  shares the sensor I²C bus (GPIO19/20), INT GPIO2, RST GPIO48, has no power
  pin, and applies no transform (identity points in the 1872 × 1404 frame
  space); `pb_touch_page` still applies server rotation. One event is queued
  at release: a tap under 800 ms without movement is
  `{"type":"touch","x":...,"y":...}`; a horizontal movement of at least 48 px
  with a larger horizontal than vertical part is a swipe `left`/`right` sent
  in the top-level `swipes` list; other movement sends nothing. A contact with
  no report for 10 s is dropped.
- **SHT4x/SHT40:** 0x44 on the sensor bus, command 0xFD, 15 ms wait, CRC-8
  (poly 0x31, init 0xFF) on both words, temperature −45 + 175·t/65535,
  humidity −6 + 125·h/65535 clamped 0–100. A failed read adds no reading. The
  E1003 SHT4x uses its own 100 kHz device clock on the shared bus.
- **Power field:** the sync reports `mains` or `battery` from the board
  charger/USB detection; the server uses it for the refresh policy (ADR 0051).
- **Battery JSON:** same shape as `paperboy.h` (`volts` 3 decimals, `percent`
  0 decimals, `mah` 1 decimal, `ma` 1 decimal, `charging`), included only when
  a positive voltage was measured.

### Sticky specifics

- **BQ27220**: 0x55 on GPIO0/1 at 400 kHz using the vendored `bq27220`
  component. Registers match `sticky.yaml`: 0x08 volts/1000, 0x2C percent
  (≤100), 0x0C current signed /10, 0x10 remaining capacity /10. `charging`
  comes from BQ25616 `STAT` GPIO40 (low = charging).
- **Power**: GPIO9 ADC 12 dB × divider 2 is above 3.0 V for `power: "mains"`,
  otherwise `"battery"`.

### E1003 specifics

- **Battery:** ADC GPIO1 × 2, enabled by GPIO40; 5 samples averaged with the
  calibrated ADC (fallback 3100 mV full scale). No fuel gauge; `percent` uses
  Seeed's E10xx curve from 3.27 V = 0 % to 4.15 V = 100 %, linearly
  interpolated and clamped. The ADC reads under the device's own load, so the
  percentage is a little low while awake.
- **Charger:** SY6974B at 0x6B on the shared I²C bus. The driver reads REG08
  (BUS_STAT bits 7:5, CHRG_STAT bits 4:3: 0 not charging, 1 precharge, 2 fast
  charge, 3 done) and REG0A bit 7 (BUS_GD); `mains` is true when either reports
  a cable, `charging` is true for precharge/fast charge. `e1003.yaml` names
  REG0A for both cable and charge state; using REG08 for CHRG_STAT follows the
  SY6974B register map and should be confirmed on hardware. A failed read
  reports `charging` unknown and falls back to `battery` with a warning.
- **PCF8563 RTC:** probed once at 0x51 during sensor init and logged. The
  ESP-IDF `i2c_master_probe()` call runs at 100 kHz; the spike time path still
  uses ESP-IDF SNTP and the RTC memory/sync `time` answer.
- **Buttons, buzzer and LED:** GPIO5/4/3 roles as listed above; buzzer GPIO45
  triple tone; green LED GPIO16 active low blinks when the sync asks for
  `blink`. EXT1 wakes on GPIO3/4/5 `ANY_LOW`.
- **Deep sleep rails:** see the E1003 hardware map; `board_enter_deep_sleep`
  waits for button release, drives/holds the rails low, disables I²C pins
  19/20, arms EXT1/timer and sleeps.

## OTA and rollback

Partitions in `partitions.csv` are two 4 MB app slots `ota_0` and `ota_1`,
`otadata`, NVS and PHY data in 32 MB flash. `sdkconfig.defaults` enables
`CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE=y` and
`CONFIG_ESP_SYSTEM_PANIC_PRINT_REBOOT=y`. This OTA core is shared by Sticky
and E1003.

**Verification decision:** the device verifies the offer's MD5 over the
streamed image bytes and then relies on ESP-IDF's app image validation in
`esp_ota_end` (image magic and the appended SHA-256). This is plain
SHA-256/ESP image validation chosen for the spike. No Ed25519 signature is
used yet because there is no key management for it in this spike; this
decision does not change the device protocol.

Before restarting, the firmware stores the offered version in NVS, because a
bootloader rollback resets the RTC block. On boot:

- If a pending version matches the running version and the basic health check
  succeeds (NVS/RTC init and panel init), the new app calls
  `esp_ota_mark_app_valid_cancel_rollback()` and writes
  `firmware update to <v> ok` to the log ring. A failing mark writes an error
  line to the log ring and clears the pending version.
- If the health check fails, it restarts without confirming, so the
  bootloader rolls back.
- If the pending version differs from the running version (the old image
  booted after rollback), or the running partition state is invalid/aborted,
  it writes `firmware update to <v> failed` to the RTC log ring and clears the
  pending version. The next sync carries that line in `log`.

`sticky-broken` has its own version `0.2.3-broken`; its `app_main` fails
immediately with `esp_ota_mark_app_invalid_rollback_and_reboot()` before any
health check or self-confirm, which exercises A/B rollback. The image is still
a valid ESP-IDF app image for the download/verification path. The E1003
environment uses the same code path and can be given a distinct version or
`PAPERBOY_SPIKE_BROKEN_OTA=1` build flag for the same rollback test once USB
bring-up is done.

## Selftests

Build and flash `sticky-selftest` or `e1003-selftest`. They initialise power,
NVS/RTC, panel and sensors, but no networking or touch.

- **`sticky-selftest`:** paints two full-screen patterns and logs
  `selftest pass 1/2`:
  1. Pass 1: 8 vertical color bars cycling black/dark/light/white with a
     heading and level legend.
  2. Pass 2 (after 2 s): four large gray blocks, 32 narrow repeated four-level
     ramp stripes, an 8-pixel checker patch and a white block with a black
     border.
- **`e1003-selftest`:**
  1. Pass 1: a 16-level vertical ramp from black (0) to white (15), labels and
     legend on a full GC16 refresh, to verify 16 tones, X-mirror orientation
     and contrast.
  2. Pass 2 (after 2 s): 16 gray blocks, repeated ramp stripes, an 8-pixel
     checker patch and a white bordered block to expose migration/ghosting.
  3. Pass 3 (after 2 s): a partial GC16 rectangle (`x=900, w=400`, aligned
     to controller `544..992`) and an explicit partial DU binary rectangle
     (`x=250, w=300`, aligned to controller `1312..1632`), both from the
     persistent framebuffer with logs `partial GC16`/`partial DU`; addresses
     the partial policy and 32-pixel controller alignment and gives a timing
     point once real hardware is available.

Each selftest shows the patterns for 2 s and then stays idle; reset or
power-cycle to repeat.

## QOI versus raw measurements

The fixed Sticky page set is `examples/pages/uebersicht.sticky.yaml`
(text-heavy), `examples/pages/pokemon.yaml` (artwork and dither) and the
selftest pass 2 ramp (four gray levels). Use the same pages, plan and server
for the ESPHome baseline and the spike firmware. The selftest ramp is the panel
reference; the two server pages cover the frame path and ordinary refresh
timing.

For Sticky, both environments use the same server, page and plan. Only the
frame encoding differs:

```bash
pio run -e sticky         # QOI: GET ...?format=qoi
pio run -e sticky-raw     # raw 800x480 2 bpp gray4, 96,000 bytes: GET ...?format=gray4
```

Flash each image over USB-C or serve it as an OTA offer. For each wake, compare
the serial/log lines:

- `timing image: N ms (+delta)` includes HTTP download + QOI decode (or raw
  rotation) into the panel buffer.
- `timing paint: N ms (+delta)` is the panel write and gray4 commit.
- For the unchanged case, `timing unchanged` replaces both.
- QOI pages are typically 22–50 KB; the raw frame is always 96,000 bytes. A
  page with much structure is the worst case for QOI size and decode work; a
  mostly white page is the opposite.

`sticky-raw` requires the spike server change that serves `?format=gray4`;
with a server that ignores the parameter the raw decoder rejects the wrong
byte count and keeps the old picture while logging a warning. Use the same
page/plan for both runs and record battery/power from the sync log for the
comparison table.

For E1003 only the QOI path exists in this port (`e1003`); the 1 MiB download
buffer matches the server's QOI limit and the 1872 × 1404 pages are expected to
be composed at 16 tones. Compare its `timing image`, `timing paint` and
`timing unchanged` lines against the ESPHome E1003 firmware on the same pages
and plan; the pilot should also record the actual partial GC16/DU times from
`e1003-selftest` logs.

## OTA rollback demonstration without USB

Use a charged Sticky (the server offers firmware only above the battery update
gate, 30 % / 3.6 V) with `firmware: update: auto` in `config/paperboy.yaml` and
the device registered with `protocol: paperboy`.

1. **Base image:** build and flash `sticky` (reports `0.2.0`) once over USB-C.
   Provision Wi-Fi and URL over serial and verify a sync paints a page.
2. **Broken offer:** build the broken image and place it in the instance
   firmware directory. For the format 5 instance layout this is
   `<instance>/bin/firmware/`; older instances may still read
   `<instance>/firmware/`.
   ```bash
   pio run -e sticky-broken
   cp .pio/build/sticky-broken/firmware.bin <instance>/bin/firmware/sticky-v0.2.3-broken.bin
   ```
   Paperboy computes the MD5 and offers `0.2.3-broken` on the next sync. The
   device shows the update screen, downloads, verifies MD5 and the app image,
   flashes, stores pending `0.2.3-broken` in NVS and restarts. The broken image
   fails immediately and rolls back to `0.2.0`. The old firmware sees pending
   `0.2.3-broken` != running `0.2.0`, logs
   `firmware update to 0.2.3-broken failed` in the RTC log ring, and sends it
   in the next sync's `log`. Check the Paperboy device journal/log for the
   failure line and the device editor log ring entry; the device still reports
   `0.2.0`.
3. **Good offer again without USB:** remove the broken image (or leave it,
   since a final `0.3.0` is higher than `0.2.3-broken`). Edit
   `-DPAPERBOY_FW_VERSION=\"0.2.0\"` to `0.3.0` in the `sticky` environment of
   `platformio.ini`, build, and place the image:
   ```bash
   pio run -e sticky
   cp .pio/build/sticky/firmware.bin <instance>/bin/firmware/sticky-v0.3.0.bin
   ```
   The next sync offers `0.3.0`; after reboot the new app passes the health
   check, marks itself valid, logs `firmware update to 0.3.0 ok`, and the next
   sync reports `0.3.0`.
4. Restore all Sticky units to the normal ESPHome firmware after the spike;
   none should stay on the spike image.

The E1003 uses the same OTA and rollback implementation; its first USB flash
and an OTA rollback on hardware are still open verification items.

## Sources and licences

- Seeed Studio `OSHW-reTerminal-Sticky` (MIT, commit
  `53b67d8536bb187f5a456912ef1a6912155e01d3`) supplies the unmodified
  `seeed_epaper`, `gt911`, `bq27220` and `debug_logging` components; the MIT
  licence text and adapted-function list are in [THIRD_PARTY.md](THIRD_PARTY.md).
- bitbank2 `FastEPD` (Apache-2.0, commit
  `4eb83bb90c9a8a04c6fd2b73f64cfe76aba1547f`) is the source for the IT8951
  command/register protocol sequence and the E1003 panel conventions adapted
  into `src/panel_e1003.cpp`; its notice and licence are in
  [THIRD_PARTY.md](THIRD_PARTY.md).
- Tesserae device firmware (AGPL-3.0, commit `0b75050`) and ESPHome's IT8951
  component (GPLv3) were read as behaviour references only for pin facts,
  E1003 board notes, waveform observations and sleep-rail behaviour. No AGPL
  or GPL code was copied; the E1003 driver is an independent ESP-IDF
  implementation. Paperboy's own shared C++ protocol helpers come from
  `firmware/esphome/paperboy.h` (MIT) without ESPHome types.

## Limitations and open hardware checks

- No captive portal, Improv, web UI, device settings UI or 5xx/status pages
  beyond the serial-provisioned diagnostic screen.
- Touch wake is not implemented; only buttons wake from deep sleep. Touch and
  button polling runs in a 20 ms task while awake, including during blocking
  panel and network work.
- Sticky blink is a no-op (the Sticky has no user LED).
- The vendored Seeed SSD1677 gray4 driver writes fixed temperature
  compensation; the SHT40 value is passed to the component but not used by
  that backend.
- The GT911 component runs I2C at 400 kHz; verify touch reliability on both
  boards (the Sticky ESPHome YAML uses 100 kHz; the E1003 shares the bus with
  the 100 kHz SHT4x and 400 kHz SY6974B/GT911, while the PCF8563 is only
  probed at 100 kHz).
- OTA verification is MD5 + ESP image SHA-256 only; no Ed25519.
- E1001 and LCD2004 remain out of scope for this spike.

Open for E1003 on real hardware:

1. Flash `e1003-selftest` over USB-C and verify IT8951 init, VCOM read-back
   (1400 mV selector 0x0002 with selector 0x0001 fallback), forced 16 °C,
   mirror-X orientation, all 16 gray levels and GC16 timing; watch HRDY
   timeouts, the 300 ms reset-to-HRDY wait and the 500 ms/1.5 s power-cycle
   retry.
2. Run the `e1003` QOI path on real pages, record `timing` lines and check
   16-level fidelity/ghosting, rotation 0 and 90/180/270 dimensions.
3. Measure partial GC16 and explicit DU rectangles from `e1003-selftest`
   (ghosting, contrast, latency, 32-pixel controller-aligned edges) and decide
   whether ADR 0229 patch support should be wired into the sync path (the
   spike only exposes the driver API).
4. Verify battery ADC curve values and the SY6974B `mains`/`charging` fields
   (REG08 CHRG_STAT vs the `e1003.yaml` REG0A note), and whether the PCF8563
   should supply the clock on battery-only boots.
5. Verify GT911 on the shared I²C bus with the identity transform and
   rotation-0 assumption; confirm taps/swipes and no address conflict at
   0x5D/0x14.
6. Measure deep-sleep current and verify EXT1 button wake with the GPIO48
   touch-reset low hold and I²C pins 19/20 disabled. Tesserae's notes report
   that holding TP_RST broke EXT1 wake on one unit and that a permanent GT911
   needs an explicit sleep/park command; `e1003.yaml` currently holds GPIO48
   low and disables the I²C pads, so confirm which behaviour is correct for
   this board batch.
7. Verify buzzer GPIO45 and green LED GPIO16 active-low blink, and the E1003
   OTA update/rollback path (including health check on the IT8951 init).
