# Paperboy ESP-IDF firmware

Own firmware for Paperboy's image displays, built directly on ESP-IDF with no
ESPHome dependency ([ADR 0232](../../docs/adr/0232-own-idf-firmware-family.md)).
The Seeed reTerminal **Sticky** is the first production board. The shared core,
the image-display layer and the Sticky board share one source tree. E1001 and
E1003 add their own board and panel files later. LCD2004 stays on ESPHome.

The build uses ESP-IDF through PlatformIO with the vendored MIT drivers from
Seeed's reTerminal Sticky repository. See [THIRD_PARTY.md](THIRD_PARTY.md) for
the Seeed repository, commit, licences and every borrowed file or function.
The Sticky spike report in
[`docs/spikes/idf-sticky.md`](../../docs/spikes/idf-sticky.md) holds the
measurements that led to this firmware family.

## Source layout

| Path | Responsibility |
|---|---|
| `VERSION` | Single SemVer version source of the family, injected as `PAPERBOY_FW_VERSION` (ADR 0235) |
| `src/main.cpp` | Entry point: `board_init()` then the shared cycle |
| `src/board.h`, `src/display.h`, `src/panel.h`, `src/touch.h`, `src/sensors.h` | Interfaces between the shared code and one board |
| `src/core/proto.*` | Device protocol, RTC event queue and log ring, session, JSON, Wi-Fi cache, pending OTA |
| `src/core/net.*` | Wi-Fi station, SNTP, HTTP client and TLS verification |
| `src/core/provision.*` | Provisioning settings in NVS, UART0 line CLI and Improv dispatch |
| `src/core/captive.*` | Provisioning SoftAP `paperboy-<id>` and DNS hijack |
| `src/core/web.*` | Shared HTTP server on port 80: captive page, device UI and diagnostics |
| `src/core/improv.*` | Improv Serial version 1 over UART0: state, device info, scan and Send Wi-Fi |
| `src/core/ota.*` | Firmware offers, A/B slots, MD5, SHA-256 and ESP image validation, rollback |
| `src/core/ota_manifest.*`, `src/core/ota_rules.*`, `src/core/ota_keys.h` | Signed OTA manifest verification, field rules and pinned Ed25519 public keys (ADR 0234) |
| `src/core/ed25519.*` | Own RFC 8032 Ed25519 verification and SHA-512 |
| `src/core/cycle.*` | Register, sync, download, paint, listen and sleep cycle |
| `src/core/qoi.*`, `src/core/font5x7.h` | Shared QOI decoder, gray4 levels and dither, selftest font |
| `src/core/font.h`, `src/core/font_go_mono_bold.h`, `src/core/font_inter_medium.h` | Generated bitmap glyphs for the lockup, version and setup text (ADR 0098; `fonts/`) |
| `src/display.cpp` | Shared image decode, rotation, mono patches, splash/setup/update screens and selftest |
| `src/boards/sticky/board_config.h` | Sticky pins, geometry, hardware name and compiled rotation |
| `src/boards/sticky/board.cpp` | Power latch, buttons, EXT1 wake, buzzer, charger STAT and USB power |
| `src/boards/sticky/panel.cpp` | SSD1677/SSD2677 gray4 and mono panel backend |
| `src/boards/sticky/touch.cpp` | GT911 taps, swipes and the Sticky transform |
| `src/boards/sticky/sensors.cpp` | BQ27220 gauge, BQ25616 charger state and SHT40 |

One source tree builds one image per hardware type. The build selects the board
with `-DPAPERBOY_BOARD_STICKY=1`; the shared code uses only the interfaces
above and no board pin directly.

The Sticky port has 6,661 lines in the shared core, image layer and interfaces
against 995 lines in its board layer. This keeps 87 % of the Sticky source in
shared files; cross-board reuse is measured when E1001 and E1003 use this tree
(#759, #760).

## Protocol additions

The firmware signals its family and image mode as ADR 0232 defines:

- Every register and sync request carries `family: "idf"`.
- The sync answer's `firmware` object carries the image family and, for the own
  family, the signed `manifest` object with `schema`, `hardware`, `family`,
  `version`, `sha256`, `key_id` and `signature` (ADR 0234). The firmware
  installs only an offer whose family is `idf`. It refuses an offer without
  valid manifest fields. It verifies the manifest against its pinned public
  keys.
- The sync answer's `image.mode` selects the pixel mode: `gray4` or empty for a
  normal page, `mono` for the open or changed expose overlay. `partial` and
  `buffer` stay request capabilities, and `patches` list the overlay updates.

Paperboy accepts these additive fields. It offers each device the images of
its hardware and family: `<hardware>-esphome-v<version>.bin` for ESPHome and
`<hardware>-idf-v<version>.bin` for the own family (ADR 0232, 0236). ESPHome firmware
sends `family: esphome`. Older ESPHome firmware omits it (ADR 0233).
Legacy `<hardware>-v<version>.bin` images stay readable as ESPHome (ADR 0236).

## Build and flash

PlatformIO Core 6.2.0 and Python 3.12 are the CI pins; Python 3.12 and 3.13
work with PlatformIO 6.2.0. The platform is pinned in `platformio.ini`:

```ini
platform = platformio/espressif32 @ 6.13.0
framework = espidf
```

Platform 6.13.0 supplies ESP-IDF 5.5.3. `extra_env.py` disables the ESP-IDF
Python component manager because the project has no managed components. It
also reads `VERSION`, validates the SemVer version and injects
`PAPERBOY_FW_VERSION` into the build.

```bash
cd firmware/idf
pio run -e sticky                         # build firmware.bin
pio run -e sticky -t upload               # first flash over USB-C (bootloader, partitions, app)
pio run -e sticky -t upload --upload-port /dev/ttyUSB0
pio device monitor -b 115200              # UART0 serial console and provisioning
```

If PlatformIO's IDF Python virtual environment fails to install on Python 3.14,
use Python 3.11–3.13 for PlatformIO. The cause is an old `pydantic-core`.
Alternatively, install the IDF Python requirements into PlatformIO's
`.espidf-5.5.3` virtual environment. Those requirements are `cryptography`,
`esp-idf-kconfig` and `pyparsing`. The C/C++ build needs only the ESP-IDF
framework and the toolchain.

The built app image is `.pio/build/<env>/firmware.bin`. It is an ESP-IDF app
image that `esp_ota_end` validates (magic and appended SHA-256) and that
Paperboy serves as an OTA image. The release asset name is
`<hardware>-idf-v<version>.bin`, for example
`sticky-idf-v0.4.0.bin`. The first flash from ESPHome to the own
partition table needs USB-C and loses the stored Wi-Fi settings and pairing.

The script `./scripts/build-idf-factory.sh [env]` merges one factory image for
USB or browser flashing. It puts the bootloader at `0x0`, the partition table
at `0x8000`, `otadata` at its partition offset and the app at `ota_0`. The
default output is
`firmware/idf/.pio/build/<env>/<hardware>-idf-v<version>-factory.bin`.
Use `--no-build` to reuse an existing build and `-o <file>` to choose another
path. The script handles the ESP32-S3 boards of the own family. The *Firmware*
workflow compiles each board once and calls the script with `--no-build`, so it
creates the factory image from the same compile. It packs the images flat into
`paperboy-factory-firmware.zip`, named
`<hardware>-idf-v<version>-factory.bin` per board
([ADR 0237](../../docs/adr/0237-factory-images-from-the-firmware-build.md)).
A release attaches that zip beside the OTA bundle. The factory images are not
in `paperboy-firmware.zip` and have no OTA manifest. Flash the merged image at
offset `0x0`:

```sh
./scripts/build-idf-factory.sh
pio pkg exec -p tool-esptoolpy -- esptool.py --chip esp32s3 write_flash 0x0 \
  firmware/idf/.pio/build/sticky/sticky-idf-v0.4.0-factory.bin
```

### Environments

| Environment | Build defines | Purpose |
|---|---|---|
| `sticky` | `PAPERBOY_BOARD_STICKY=1` | QOI page path, mono partial expose overlay, deep sleep |
| `sticky-selftest` | `PAPERBOY_BOARD_STICKY=1`, `PAPERBOY_SELFTEST=1` | Panel bring-up only, no networking |

`VERSION` holds one SemVer version line, `0.4.0` today. `extra_env.py`
reads and validates it and passes `PAPERBOY_FW_VERSION` to every environment.
`platformio.ini` and `src/version.h` carry no second version; a build without
the script reports `dev`. The reported firmware version, the register body, the
sync body and the status/log text use that define.

### CI, cache and release

The *Firmware* workflow triggers on `firmware/idf/**`,
`scripts/build-idf-factory.sh`, `scripts/sign-idf-firmware.sh`,
`scripts/patch-platformio-idf.py` and the workflow file. It detects ESPHome and
IDF changes separately. The IDF matrix comes from the board environments in
`platformio.ini` without the `-selftest` suffix; `sticky` is the only board
today. Add the `e1001` and `e1003` environments and board directories when
#759 and #760 land. A release or manual build compiles every IDF board, merges
each factory image into the factory zip and bundles the OTA image with the
ESPHome images.

The CI pins PlatformIO Core 6.2.0, Python 3.12 and `espressif32` 6.13.0. It
caches `~/.platformio/packages`, `~/.platformio/platforms` and
`~/.platformio/penv`, not the download cache under `~/.platformio/.cache`.
`scripts/patch-platformio-idf.py` sets the RISC-V toolchain to optional for a
plain ESP32-S3 build without a `ulp/` directory. The script checks platform
version 6.13.0 and the exact source block, and fails on a mismatch. A developer
can run the script locally after the first platform install to skip the RISC-V
download there too. The cache key includes the pins and the hashes of
`platformio.ini` and the patch script.
Local `~/.platformio` is 5.6 GB including a 1.2 GB download cache and a 2.4 GB
unused RISC-V toolchain. The CI cache subset is about 2.1 GB uncompressed, or
498 MiB as a local `zstd -3` archive. The GitHub Actions cache weight and the
first CI build time are not yet measured. The
measurement record and decision are in [ADR 0235](../../docs/adr/0235-build-and-release-the-own-idf-firmware.md);
the operator steps are in [Releases and downloads](../../docs/releases.md).

A release of the firmware train signs every own-family OTA image with
`OTA_SIGNING_KEY`. `release.yml` calls the *Firmware* workflow with
`secrets: inherit` and `release: true`. The build writes the secret to a mode
0600 temporary file in the runner, calls `scripts/sign-idf-firmware.sh` and
removes the file. A missing secret fails the release; the bundle requires a
signed manifest for every own-family image. Pull request, `main` and manual
non-release builds compile without the secret and leave own-family images
unsigned. Factory images stay outside the bundle and unsigned; the signing
script skips `*-factory.bin` files (ADR 0237).

## Hardware map (Sticky)

All pins and geometry live in `src/boards/sticky/board_config.h`:

- Geometry: 800 × 480, 4 gray levels, hardware `sticky`, compiled rotation
  `180`; 96 KiB gray4 frame and 48 KiB mono overlay buffer in PSRAM.
- Power latch: GPIO45 (`PWR_HOLD`), GPIO46 (`PWR_LOCK`), high and held through
  deep sleep.
- BQ25616 charge enable: GPIO39 (`EN_BAT_CHGn`), active low; driven low at boot
  and held through deep sleep. `STAT` GPIO40, input pull-up, low while
  charging.
- USB power detect: GPIO9, ADC 12 dB attenuation, 5.1 kΩ/5.1 kΩ divider (×2),
  above 3.0 V reports `power: "mains"`.
- Sensor I²C (I²C1): GPIO0 SCL, GPIO1 SDA, 400 kHz. BQ27220 at 0x55, SHT40 at
  0x44.
- Touch I²C (I²C0): GPIO2 SCL, GPIO3 SDA; GT911 INT GPIO21, RST GPIO41, power
  GPIO42. The vendored Seeed GT911 component uses 400 kHz internally
  (ESPHome's Sticky YAML uses 100 kHz).
- Panel (SPI2): CS GPIO15, DC GPIO16, RST GPIO17, BUSY GPIO18, EN GPIO47; CLK
  GPIO13, MOSI GPIO14, MISO GPIO12; 10 MHz, half-duplex 3-wire, `mirror_x =
  true`.
- Buttons, active low pull-up: GPIO4 `home` (OK), GPIO5 `previous` (up), GPIO6
  `next` (down). EXT1 wake on GPIO4/5/6 with `ANY_LOW`.
- Buzzer: GPIO48, passive piezo, 2700 Hz LEDC PWM, triple tone 90 ms on / 70 ms
  gap.
- MicroSD shares SPI2 and is kept deselected and powered down; microphone and
  SD rails are held low in deep sleep.

## Provisioning

Provisioning uses the captive portal, Improv Serial over USB or UART0, the
device web UI and a UART0 line CLI fallback. In the setup window with missing
`wifi_ssid`, the device opens the open hotspot `paperboy-<last three MAC bytes>`
in lowercase hex. Join it and open `http://192.168.4.1/` (other paths redirect
there). The page scans WLANs for SSID suggestions, saves the SSID and password
and edits the Paperboy URL. Type the SSID when the browser shows no suggestions.
The `url` command stays as a serial fallback. New Wi-Fi credentials clear the
cached BSSID and channel.

Open the UART0 monitor at 115200 baud for the serial paths and type one
command per line:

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

UART0 also speaks Improv Serial version 1 for ESP Web Tools-style tools. It
handles current state, device information, Wi-Fi scan and Send Wi-Fi. Send
Wi-Fi connects before it saves the credentials. Unknown commands return error
state 0x02. Text CLI lines keep working next to the binary frames.

Settings live in NVS namespace `paperboy` (`wifi_ssid`, `wifi_pass`, `url`,
`key`, `session`, `pending_ota`). The device key is not typed by hand:
`POST /api/device/register` obtains it and stores it in NVS. A `clear` makes
the next cycle register again; a configured display gets its key back for the
same MAC after pairing if needed.

When Wi-Fi or the URL is missing, the panel shows the setup screen. It carries
the Paperboy lockup and firmware version above the hotspot name, address, MAC,
current settings and serial commands. A power-on wake shows the same lockup and
version alone for 5 s before the cycle starts. The firmware stays awake for 15
minutes and polls the portal and UART0. After that it shows
`Retrying in 5 minutes` and wakes every five minutes. A missing-configuration
five-minute wake keeps the portal and serial open for one minute. A new setup
reason starts the fast window again. An unchanged setup text does not repaint.
During registration the panel shows the pairing code from `403`. The register
repeats every 15 seconds for 15 minutes. After that each five-minute wake sends
one register attempt and then sleeps. A power-on wake stays awake for 3 minutes
after boot for the web UI.
Each local button, touch, serial command or web request keeps the device awake
for 120 seconds after the last input. The HTTP server stops before deep sleep.
A configured device that cannot connect to Wi-Fi logs a warning note. The same
happens without an HTTPS clock. The device keeps the current page on the panel.
It shows the diagnostic text only when no page was ever shown. It then puts the
panel to sleep and enters deep sleep for `refresh_s`. It retries on the next
wake instead of staying awake.

## Device web UI

The shared HTTP server on port 80 serves the captive page in AP mode and the
device UI on the station network. Open `http://<device-ip>/`.

- **Paperboy URL:** validates an `http://` or `https://` URL, saves it to NVS
  and starts a cycle at once when the device is connected and idle.
- **Wi-Fi:** forget clears `wifi_ssid` and `wifi_pass` and returns to the setup
  hotspot.
- **Diagnostics:** shows firmware version, family (`idf`), hardware, MAC, IP, Wi-Fi SSID and
  RSSI, battery, room readings, pairing code if present, boot reason and the
  log ring.
- The UI shows no device key, no Wi-Fi password and no upload or OTA route.
  Rotation, power and refresh stay server-driven.
- The embedded stylesheet follows the operator UI tokens and loads no external
  assets.

With Wi-Fi configured and the URL missing, the device connects and the setup
screen shows the web address `http://<ip>/`. The setup screen updates after a
URL change.

## Cycle

1. **Boot and time** — `board_init` releases GPIO45/46/39 holds, drives the
   power latch and charge enable, powers the panel rails and decodes the wake
   cause/pin. A boot `timing boot: N ms (+0)` line is emitted after panel,
   sensor, touch and network initialisation. The RTC memory block has a magic.
   A layout mismatch clears the shown hash, event queue, log ring and one-shot
   wake. It obtains a new session counter from NVS.
2. **Wake button** — EXT1 pins decode to `home` (GPIO4), `previous` (GPIO5) or
   `next` (GPIO6). The press is measured until release or the five-second
   timeout (capped at 60 s) and queued as a button event with `hold_ms`. All
   three buttons are also polled while awake (20 ms polling task), including
   during sync, download and panel refresh.
3. **Wi-Fi** — station connect from NVS. After a successful connect the
   firmware stores BSSID and channel in RTC memory. Next wake it tries a fast
   reconnect (6 s). It then falls back to a scan within the 15 s cycle budget.
   For `https://` URLs SNTP (`pool.ntp.org`, `time.cloudflare.com`) provides the
   clock the certificate check needs. The sync answer also sets the clock. HTTP
   uses `esp_http_client` with the ESP-IDF CA bundle for `https://`.
4. **Register** — `POST <url>/api/device/register` with `mac`, `hardware:
   "sticky"`, `family: "idf"`, `firmware` and `session`. HTTP 200 stores the
   key in NVS. HTTP 403 with `code` shows the pairing code and retries every 15
   seconds; HTTP 403 without a code shows the unclaimed-screen message. Other
   failures retry three times with 2 s spacing.
5. **Sync** — `POST <url>/api/device/sync` with `Authorization: Bearer <key>`.
   The body carries `firmware`, `hardware`, `family: "idf"`, `reason`, `shown`,
   `session`, `events` (buttons/taps), top-level `swipes` (ADR 0227), `battery`,
   `readings`, `rssi` and `power`. It also carries the RTC `log` ring: 24 lines ×
   80 characters, each with `id`, `time`, `level`, `message` and `source:
   "firmware"`. The sync body is rebuilt for each attempt. The queue and log
   ring are dropped only after HTTP 200 with a valid answer. The firmware makes
   three attempts. HTTP 401 drops the NVS key, registers again and repeats the
   sync.
6. **Answer parsing** — `image.path/hash/mode`, `refresh_s` (default 600 s),
   `listen_s`, `sleep` (missing = true), `time`, `rotation`, `beep`, `blink`,
   `firmware {version,path,md5,family,manifest}`,
   `patches [{path,x,y,width,height}]` and one-shot `wake {reason,after_s}`.
7. **Firmware offer** — an offer is accepted only with family `idf`, an MD5
   and a valid signed manifest. The firmware checks the manifest schema,
   hardware, family, version, pinned key id and Ed25519 signature before it
   shows the update screen or downloads anything. It paints the minimal update
   screen and downloads `<url><path>` with the same HTTP/TLS client. It computes
   MD5 and SHA-256 while streaming and flashes the next OTA partition. Before
   it sets the boot partition, it checks both digests against the offer and
   the signed manifest and `esp_ota_end` validates the ESP-IDF app image. The
   firmware then sets the boot partition and stores the pending version in NVS.
   It clears the shown hash and restarts. A failure logs the reason and reports
   the failed update on the next wake.
8. **Unchanged page** — when `image.hash` equals the remembered shown hash,
   nothing is downloaded or painted and `timing unchanged: N ms (+delta)` is
   logged instead of `image`/`paint`. Beep/blink and input still run.
9. **Changed page** — downloads `<url><image.path>?format=qoi` with the device
   key, decodes/rotates into the 96 KiB PSRAM panel buffer, logs `timing image`
   (this includes download + decode + rotation), paints with gray4 and logs
   `timing paint`. The shown hash is stored only after a successful paint. A
   page with `image.mode: "mono"` uses the mono overlay path instead (see
   below).
10. **Signal and input** — `beep` plays the triple tone after the paint (or
    unchanged cycle); `blink` is a no-op because the Sticky has no user LED.
    Input arriving during paint is queued in RTC memory and synced after a 150
    ms settle.
11. **Listen and sleep** — after boot a power-on wake stays awake for 3 minutes
    for the web UI. Any local input or web request keeps the device awake for
    120 seconds after the last activity. Other wakes still wait for `listen_s`
    and poll touch, buttons and serial. The HTTP server stops before deep sleep.
    A battery device then puts the panel to sleep, holds the rails/pins, arms
    EXT1 on GPIO4/5/6 and deep-sleeps for `refresh_s` (or the one-shot
    `wake.after_s`). A mains device with `sleep: false` stays awake with Wi-Fi
    and syncs again after `refresh_s`. The next wake reports `timer`, `button`,
    `powercycle` or the stored one-shot reason.

Timing lines have the ESPHome format:

```text
timing boot: 412 ms (+0)
timing wifi: 1200 ms (+788)
timing sync: 1300 ms (+100)
timing image: 1380 ms (+80)
timing paint: 3400 ms (+2020)
```

A button emits `timing button: ...`, and an unchanged page emits `timing
unchanged: ...`.

## Panel and frame path

The panel is initialised with the vendored `seeed_epaper` component in
`components/seeed_epaper`: SSD1677 auto-detected (SSD2677 also supported by the
component), `mirror_x = true`, 10 MHz half-duplex 3-wire SPI. The panel buffer
is 96,000 bytes in PSRAM (2 bpp gray4, 800 × 480, 4 pixels per byte MSB first,
values 0/1/2/3 = black/dark/light/white). A second 96 KiB PSRAM buffer is used
for diagnostic/selftest page drawing.

The page frame arrives in page orientation. The firmware applies `rotation =
(compiled 180 + server rotation) mod 360` clockwise into the panel buffer,
using the Seeed dashboard's 180-degree byte/pixel-reversal convention because
the driver has `mirror_x = true`. For total 90°/270° the expected page is
480 × 800; for 0°/180° it is 800 × 480. QOI dimensions are checked against the
rotated display before decoding. A wrong size or a broken QOI leaves the old
panel picture. It writes a `warn` line to the RTC log ring. The panel is not
touched on a rejected frame.

The QOI decoder uses luma `(r*77 + g*150 + b*29) >> 8` and thresholds
`43/128/213` for the four levels. It validates the stream by decoder iteration:
`qoif`, channels 3/4, colorspace ≤ 1 and complete pixel count. Normal pages
always use QOI and a full gray4 refresh. The raw gray4 spike path is not part of
the production firmware.

The `timing image` boundary ends after download, decode and rotation into the
panel buffer; `timing paint` covers the panel write and refresh.

The SHT40 temperature is passed to `seeed_epaper_panel_set_external_temperature`
when a reading succeeds. The vendored SSD1677 gray4 refresh currently writes
fixed temperature compensation (`0x67 0x00`) and does not consume the external
value. The API call is in place for the panel component. This is a hardware
point to verify (#768).

## Mono overlay (expose view)

The Sticky implements partial overlay updates for the open expose view
(ADR 0226, 0229). Normal pages keep gray4 QOI and full refresh.

- **Sync capability:** every image wake sends `partial: true` and `buffer:
  true|false`. `buffer` is true only while the local mono framebuffer holds the
  image named by `shown` since boot. It is false after boot, after a deep sleep
  wake and after any gray4 paint.
- **Mono framebuffer:** `display.cpp` keeps a 48,000-byte 1-bpp buffer in PSRAM
  (800 × 480, stride 100 bytes, 1 = white). The full overlay QOI is converted
  to 1 bpp and mapped through the compiled 180° mounting plus the server
  rotation. Patches are applied opaquely at their page `x`/`y` without clearing
  the rest of the buffer.
- **Dither tradeoff:** the 4-level overlay preview becomes 1 bpp in a fixed 2×2
  ordered pattern in page coordinates. Dark gray is 3 of 4 black pixels and
  light gray is 1 of 4. The expose overlay therefore looks mono and grainy.
  Closing the view repaints the normal page in gray4 again.
- **Full and partial refresh:** the first overlay paint after boot, a changed
  window or a missing/old buffer uses a full mono refresh from the overlay QOI.
  A selection move within one window downloads the patches as QOI and applies
  them to the mono buffer. It then does one partial refresh over their union
  box. The firmware requests QOI for pages, overlays and patches.
- **Aligned partial crop:** partial rectangles are expanded to 8-pixel x bounds
  and cropped byte-aligned from the mono buffer. This keeps the real margin
  pixels and lets the component take its direct mono copy path without white
  margins. The vendored `seeed_epaper` component carries a local fix for
  mirrored partial framebuffer bookkeeping (see `THIRD_PARTY.md`). The software
  framebuffer uses logical aligned coordinates on SSD1677 and mirrored
  hardware-order coordinates on SSD2677.
- **Fallback and hygiene:** a malformed patch list, a failed patch download or
  decode, a bad patch size or a wrong `shown` hash falls back to the full
  overlay QOI. The display resets partial state on boot and display init. It
  forces a full mono refresh after 20 partial refreshes.
- **Timing:** `timing image` covers the overlay or patch downloads and decode.
  `timing paint` covers the panel refresh. The timing line format is unchanged.

## Input, sensors and power

- **Touch**: GT911 through the vendored `gt911` component on I2C0 GPIO2/3,
  power GPIO42, INT GPIO21, RST GPIO41. The point transform is the
  Seeed/ESPHome Sticky transform (`swap_xy`, `mirror_x`, `mirror_y` → compiled
  coordinates 0..799/0..479), then the page rotation applies to page
  coordinates. One event is queued at release. A tap under 800 ms without
  movement is `{"type":"touch","x":...,"y":...}`. A horizontal movement of at
  least 48 px is a swipe `left`/`right` when its horizontal part is larger. The
  firmware sends the swipe in the top-level `swipes` list. Other movement sends
  nothing. A contact with no report for 10 s is dropped.
- **BQ27220**: 0x55 on GPIO0/1 at 400 kHz using the vendored `bq27220`
  component. Registers match `sticky.yaml`: 0x08 volts/1000, 0x2C percent
  (≤100), 0x0C current signed /10, 0x10 remaining capacity /10. `charging`
  comes from BQ25616 `STAT` GPIO40 (low = charging).
- **SHT40**: 0x44 on the sensor bus, command 0xFD, 15 ms wait, CRC-8 (poly
  0x31, init 0xFF) on both words, temperature −45 + 175·t/65535, humidity −6 +
  125·h/65535 clamped 0–100. A failed read adds no reading.
- **Power**: GPIO9 ADC 12 dB × divider 2 is above 3.0 V for `power: "mains"`,
  otherwise `"battery"`.
- **Battery JSON**: same shape as `paperboy.h` (`volts` 3 decimals, `percent` 0
  decimals, `mah` 1 decimal, `ma` 1 decimal, `charging`), included only when a
  positive voltage was measured.

## OTA and rollback

Partitions in `partitions.csv` are two 4 MB app slots `ota_0` and `ota_1`,
`otadata`, NVS and PHY data in 32 MB flash. `sdkconfig.defaults` enables
`CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE=y` and
`CONFIG_ESP_SYSTEM_PANIC_PRINT_REBOOT=y`.

The device accepts only an offer with family `idf` and a valid signed manifest
(ADR 0234). The manifest is a fixed LF text format. The signed bytes are the
header and the lines `schema` through `key_id`, each terminated by one LF:

```text
paperboy-ota-v1
schema: 1
hardware: sticky
family: idf
version: 0.4.0
sha256: <64 lowercase hex characters>
key_id: <16 lowercase hex characters>
signature: <128 lowercase hex characters>
```

The signature is a standard Ed25519 signature over the signed bytes. `key_id`
is the first 8 bytes of SHA-256 of the public key as 16 lowercase hex
characters. The device checks the schema, hardware, family, version, pinned key
id in `src/core/ota_keys.h` and the signature before it starts the download.
It refuses an unknown or revoked key id.

During the download the firmware computes MD5 and SHA-256 over the streamed
image. Before `esp_ota_set_boot_partition`, it checks both digests against the
offer and the signed manifest, and `esp_ota_end` validates the ESP-IDF app
image (magic and appended SHA-256). A failure aborts the update, logs the
reason, stores no pending version and reports the failure on the next wake as
before. The firmware uses its own RFC 8032 Ed25519 and SHA-512 implementation
because ESP-IDF 5.5's mbedTLS 3.6 has no Ed25519. The Sticky build compiles and
a host check covers RFC 8032 vectors; the OTA verification path has not run on
hardware yet.

Before restarting, the firmware stores the offered version in NVS, because a
bootloader rollback resets the RTC block. On boot:

- If a pending version matches the running version and the basic health check
  succeeds (NVS/RTC init and panel init), the new app calls
  `esp_ota_mark_app_valid_cancel_rollback()` and writes `firmware update to <v>
  ok` to the log ring.
- If the health check fails, it restarts without confirming, so the bootloader
  rolls back.
- If the pending version differs from the running version (the old image
  booted after rollback), or the running partition state is invalid/aborted, it
  writes `firmware update to <v> failed` to the RTC log ring and clears the
  pending version.

## Selftest

Build and flash `sticky-selftest`. It initialises power, NVS/RTC, panel and
sensors, but no networking or touch. It paints two full-screen patterns and
logs `selftest pass 1/2`:

1. Pass 1: 8 vertical color bars cycling black/dark/light/white with a heading
   and level legend.
2. Pass 2 (after 2 s): four large gray blocks, 32 narrow repeated four-level
   ramp stripes, an 8-pixel checker patch and a white block with a black
   border. Pass 2's white areas expose migration/ghosting from pass 1.

The panel shows the patterns for 2 s each and then stays idle; reset or
power-cycle to repeat.

## Limitations and open work

- The device UI has no Wi-Fi edit form beyond forget; new credentials come
  from the setup hotspot or serial paths.
- The captive portal and device web UI ran on the first Sticky flash. Improv
  Serial awaits a hardware run.
- Signed OTA verification builds and passes the host RFC 8032 check, but the
  signed update path has not run on hardware yet (#766).
- Touch wake is not implemented; only buttons wake from deep sleep. The GT911
  runs at 400 kHz on I2C0; long-term reliability needs hardware verification
  (#769).
- Deep-sleep current is not measured yet (#770).
- The vendored Seeed SSD1677 gray4 driver writes fixed temperature
  compensation; temperature compensation and partial hygiene need hardware
  work (#768).
- The CI build, cache and signing path is defined and builds locally; the first
  GitHub Actions run is pending.
- E1001 and E1003 board and panel ports follow after the Sticky core (#759,
  #760).

## Signing key and manifests

The private signing key stays outside the repository and the Paperboy server.
The operator tool is `server/cmd/ota-sign`:

```sh
GOTOOLCHAIN=go1.27.0 go run ./server/cmd/ota-sign keygen -out ~/.config/paperboy/ota-signing-key
GOTOOLCHAIN=go1.27.0 go run ./server/cmd/ota-sign sign -key ~/.config/paperboy/ota-signing-key -image bin/firmware/sticky-idf-v0.4.0.bin
scripts/sign-idf-firmware.sh <firmware-dir> ~/.config/paperboy/ota-signing-key
```

The public keys are pinned in `src/core/ota_keys.h`. The first operator key id
is `bdd7adf57c8b93ab`. See [Releases and downloads](../../docs/releases.md#signing-own-firmware-images)
for key storage, the GitHub Actions secret, rotation and revocation.
