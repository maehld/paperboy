# Paperboy ESP-IDF firmware

Own firmware for Paperboy's image and text displays, built directly on ESP-IDF
with no ESPHome dependency ([ADR 0232](../../docs/adr/0232-own-idf-firmware-family.md),
[ADR 0243](../../docs/adr/0243-port-lcd2004-to-the-own-idf-firmware.md),
[ADR 0283](../../docs/adr/0283-name-the-diy-text-board-and-configure-its-i2c-bus.md)).
The Seeed reTerminal **Sticky**, **E1001** and **E1003** and the DIY
**esp32-lcd2004** text board are the production boards. The shared core, the
image-display and text-display layers and each board layer share one source
tree. The ESPHome LCD2004 image keeps the legacy hardware name `lcd2004` and
stays buildable until a display moves by USB factory flash.

The build uses ESP-IDF through PlatformIO with the vendored MIT drivers from
Seeed's reTerminal Sticky repository. The E1003 IT8951 driver is an own
implementation adapted from bitbank2/FastEPD (Apache-2.0). See
[THIRD_PARTY.md](THIRD_PARTY.md) for the repositories, commits, licences and
every borrowed file or function. The Sticky spike report in
[`docs/spikes/idf-sticky.md`](../../docs/spikes/idf-sticky.md) holds the
measurements that led to this firmware family.

## Source layout

| Path | Responsibility |
|---|---|
| `VERSION` | Single SemVer version source of the family, injected as `PAPERBOY_FW_VERSION` (ADR 0235) |
| `src/main.cpp` | Entry point: `board_init()` then the shared cycle |
| `src/board.h`, `src/display.h`, `src/panel.h`, `src/text_panel.h`, `src/touch.h`, `src/sensors.h` | Interfaces between the shared code and one board |
| `src/core/proto.*` | Device protocol, RTC event queue and log ring, session, JSON, Wi-Fi cache, pending OTA |
| `src/core/net.*` | Wi-Fi station, SNTP, HTTP client and TLS verification |
| `src/core/provision.*` | Provisioning settings in NVS, UART0 line CLI and Improv dispatch |
| `src/core/panel_settings.*` | Per-device E1001 panel polarity and Gray4/mono waveform settings in NVS (ADR 0087, 0239) |
| `src/core/text_panel_settings.*` | Per-device esp32-lcd2004 I2C SDA/SCL pins and address in NVS (ADR 0283) |
| `src/core/touch_wake.*` | Per-device `touch_wake` setting in NVS and the RTC GT911 wake stub (ADR 0240) |
| `src/core/motion_wake.*` | Per-device `motion_wake` setting in NVS and its one-shot RTC suppression (ADR 0242) |
| `src/core/captive.*` | Provisioning SoftAP `paperboy-<id>` and DNS hijack |
| `src/core/web.*` | Shared HTTP server on port 80: captive page, device UI and diagnostics |
| `src/core/web_auth.*` | Device web UI CSRF token, admin code, Basic authentication and URL change helpers (ADR 0254) |
| `src/core/improv.*` | Improv Serial version 1 over UART0: state, device info, scan and Send Wi-Fi |
| `src/core/ota.*` | Firmware offers, A/B slots, MD5, SHA-256 and ESP image validation, rollback |
| `src/core/ota_manifest.*`, `src/core/ota_rules.*`, `src/core/ota_keys.h` | Signed OTA manifest verification, field rules and pinned Ed25519 public keys (ADR 0234) |
| `src/core/ed25519.*` | Own RFC 8032 Ed25519 verification and SHA-512 |
| `src/core/cycle.*` | Register, sync, download, paint, listen and sleep cycle; the text cycle |
| `src/core/text.*` | Shared text model: text answer parsing, scroll boxes, rows, wrapping and HD44780 mapping (ADR 0044, 0117, 0118, 0155) |
| `src/core/qoi.*`, `src/core/font5x7.h` | Shared QOI decoder, gray4 levels and mono dither, selftest font |
| `src/core/sht4x.*`, `src/core/battery_curve.*` | Shared SHT4x read and E10xx battery discharge curve |
| `src/core/touch_engine.*` | Shared GT911 tap/swipe state machine with page rotation |
| `src/core/font.h`, `src/core/font_go_mono_bold.h`, `src/core/font_inter_medium.h`, `src/core/font_inter_setup.h`, `src/core/font_go_mono_bold_e1003.h`, `src/core/font_inter_medium_e1003.h`, `src/core/font_inter_setup_e1003.h` | Generated bitmap glyphs for the lockup, version, setup text and onboarding screens; the E1003 sets scale 2.5x (ADR 0098; `fonts/`) |
| `src/display.cpp` | Shared image decode, rotation, gray16 mapping, overlay patches, splash, onboarding/update/diagnostic screens and selftest |
| `src/text_display.cpp` | Text-display implementation of `display.h`: wrapped setup/update screens, rows, CGRAM mapping and selftest |
| `src/boards/sticky/board_config.h` | Sticky pins, geometry, hardware name and compiled rotation |
| `src/boards/sticky/board.cpp` | Power latch, buttons, EXT1 wake, buzzer, charger STAT and USB power |
| `src/boards/sticky/imu.cpp`, `imu.h` | LSM6DS3TR-C wake-up interrupt on INT1 GPIO7 for motion wake (ADR 0242) |
| `src/boards/sticky/panel.cpp` | SSD1677/SSD2677 gray4 and mono panel backend |
| `src/boards/sticky/touch.cpp` | GT911 taps, swipes and the Sticky transform |
| `src/boards/sticky/sensors.cpp` | BQ27220 gauge, BQ25616 charger state and SHT40 |
| `src/boards/e1001/board_config.h` | E1001 pins, geometry, hardware name and compiled rotation |
| `src/boards/e1001/board.cpp` | Buttons, EXT1 wake, buzzer, green LED and deep-sleep pin holds |
| `src/boards/e1001/panel.cpp` | UC8179 gray4 and full/partial mono panel backend |
| `src/boards/e1001/touch.cpp` | No-op touch stubs because the E1001 has no touch controller |
| `src/boards/e1001/sensors.cpp` | ADC battery voltage with the E10xx curve and SHT4x |
| `sdkconfig.defaults` | Shared ESP32-S3 SDK config: 32 MB flash, octal PSRAM, 240 MHz, OTA rollback and TLS CA bundle |
| `sdkconfig.e1001.defaults` | E1001 SDK config layer: disables USB Serial/JTAG so GPIO19/20 serve the SHT4x |
| `sdkconfig.e1003.defaults` | E1003 SDK config layer: disables USB Serial/JTAG so GPIO19/20 serve the shared I²C0; performance optimisation, 64 KB data cache with 64-byte lines and 32 KB instruction cache |
| `src/boards/e1003/board_config.h` | E1003 pins, geometry, hardware name and compiled rotation |
| `src/boards/e1003/board.cpp` | Panel rails, buttons, EXT1 wake, buzzer, green LED and deep-sleep holds |
| `src/boards/e1003/panel.cpp` | IT8951 16-level GC16 full and partial panel backend |
| `src/boards/e1003/touch.cpp` | GT911 taps, swipes and the E1003 identity transform on the shared I2C bus |
| `src/boards/e1003/sensors.cpp` | ADC battery curve, SY6974B charger state, SHT4x and PCF8563 probe |
| `partitions_esp32-lcd2004.csv` | esp32-lcd2004 partition table: two 1.9 MB OTA slots in 4 MB flash |
| `sdkconfig.esp32-lcd2004.defaults` | esp32-lcd2004 classic ESP32 SDK config: 4 MB DIO flash, no PSRAM, OTA rollback |
| `src/boards/esp32-lcd2004/board_config.h` | esp32-lcd2004 hardware name, text geometry and default I2C pins and PCF8574 address |
| `src/boards/esp32-lcd2004/board.cpp` | Mains power, backlight blink and no-op buttons/beep; no deep sleep |
| `src/boards/esp32-lcd2004/panel.cpp` | HD44780 20 × 4 driver behind the PCF8574, CGRAM glyphs and row output |
| `src/boards/esp32-lcd2004/touch.cpp`, `src/boards/esp32-lcd2004/sensors.cpp` | No-op touch, sensor and battery stubs for the esp32-lcd2004 |

One source tree builds one image per hardware type. The build selects the board
with `-DPAPERBOY_BOARD_STICKY=1`, `-DPAPERBOY_BOARD_E1001=1`,
`-DPAPERBOY_BOARD_E1003=1` or `-DPAPERBOY_BOARD_ESP32_LCD2004=1`. `extra_env.py`
reads that define and passes the board directory to `src/CMakeLists.txt`, so
only the chosen board layer compiles. The esp32-lcd2004 also selects
`text_display.cpp` instead of `display.cpp` and compiles
`core/text_panel_settings.cpp`. The shared code uses only the interfaces above
and no board pin directly.

The shared core, image layer, text layer and interfaces hold the bulk of the
source. The Sticky board layer adds 852 lines, which keeps about 91 % of the
Sticky source in shared files. The E1001 reuses the same shared files with a
714-line board layer (#759). The E1003 adds a 1,380-line board layer and
extends the shared image layer with 16-level frames and persistent gray16
overlay patches (#760). The esp32-lcd2004 adds a small text board layer and
reuses the shared protocol, provisioning, OTA and log ring (#811, #1003).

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
  normal Sticky or E1001 page, `gray16` for a normal 16-level E1003 page, and
  `mono` for the open or changed expose overlay. Sticky and E1001 paint the
  `mono` overlay through its dither to the 1 bpp buffer. E1003 keeps it in 16
  levels in the persistent gray16 buffer. `partial` and `buffer` stay request
  capabilities, and `patches` list the overlay updates. All three image boards
  advertise `partial`. E1001 partial updates cover the mono overlay only;
  E1003 uses GC16 rectangles.
- The optional `settings` object carries the panel, touch and motion settings
  from the device file: `panel_invert`, `panel_gray4_waveform` (`register` or
  `otp`), `panel_mono_waveform`, `touch_wake` and `motion_wake`. Absent fields
  leave the stored NVS value unchanged (ADR 0241, 0242).
- The sync answer of a text display carries `image: null` and `text` with
  `lines`, `hash`, `scrolls` (`row`, `col`, `width`, `height`, `text`,
  `window`, `step_ms`, `direction`, `align`) and `scroll_changed`. The
  esp32-lcd2004 polls `GET /api/device/text?shown=<hash>` every `refresh_s`. A 204 or 304
  answer leaves the panel unchanged (ADR 0044, 0045, 0118, 0243). A text
  answer is limited to 12 KiB and fits the firmware's 16 KiB response buffer.
  The own firmware reports `hardware: esp32-lcd2004`, `family: idf` and
  `power: mains`. The legacy ESPHome LCD2004 reports `hardware: lcd2004`.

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
pio run -e sticky                         # build Sticky firmware.bin
pio run -e sticky -t upload               # first flash over USB-C (bootloader, partitions, app)
pio run -e sticky -t upload --upload-port /dev/ttyUSB0
pio run -e e1001                          # build E1001 firmware.bin
pio run -e e1001 -t upload --upload-port /dev/ttyUSB0
pio run -e e1003                          # build E1003 firmware.bin
pio run -e e1003 -t upload                # first E1003 flash over USB-C
pio run -e esp32-lcd2004                  # build esp32-lcd2004 firmware.bin
pio run -e esp32-lcd2004 -t upload --upload-port /dev/ttyUSB0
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
`sticky-idf-v0.5.8.bin`. The first flash from ESPHome to the own
partition table needs USB-C and loses the stored Wi-Fi settings and pairing.

The script `./scripts/build-idf-factory.sh [env]` merges one factory image for
USB or browser flashing. It puts the bootloader at `0x0` on ESP32-S3 or
`0x1000` on classic ESP32, the partition table at `0x8000`, `otadata` at its
partition offset and the app at `ota_0`. The default output is
`firmware/idf/.pio/build/<env>/<hardware>-idf-v<version>-factory.bin`.
Use `--no-build` to reuse an existing build and `-o <file>` to choose another
path. The script reads the MCU and partition file of the selected environment
and handles the ESP32-S3 and classic ESP32 boards of the own family. The
*Firmware* workflow compiles each board once and calls the script with
`--no-build`, so it creates the factory image from the same compile. It packs
the images flat into `paperboy-factory-firmware.zip`, named
`<hardware>-idf-v<version>-factory.bin` per board
([ADR 0237](../../docs/adr/0237-factory-images-from-the-firmware-build.md)).
A release attaches that zip beside the OTA bundle. The factory images are not
in `paperboy-firmware.zip` and have no OTA manifest. Flash the merged image at
offset `0x0`:

```sh
./scripts/build-idf-factory.sh
pio pkg exec -p tool-esptoolpy -- esptool.py --chip esp32s3 write_flash 0x0 \
  firmware/idf/.pio/build/sticky/sticky-idf-v0.5.8-factory.bin
```

### Environments

| Environment | Build defines | Purpose |
|---|---|---|
| `sticky` | `PAPERBOY_BOARD_STICKY=1` | QOI gray4 page path, mono partial expose overlay, deep sleep |
| `sticky-selftest` | `PAPERBOY_BOARD_STICKY=1`, `PAPERBOY_SELFTEST=1` | Sticky panel bring-up only, no networking |
| `e1001` | `PAPERBOY_BOARD_E1001=1` | QOI gray4 page path, full mono expose overlay, ADC battery, SHT4x, deep sleep |
| `e1001-selftest` | `PAPERBOY_BOARD_E1001=1`, `PAPERBOY_SELFTEST=1` | E1001 panel bring-up only, no networking |
| `e1003` | `PAPERBOY_BOARD_E1003=1` | QOI gray16 page path, IT8951 GC16 full and partial expose overlay, deep sleep |
| `e1003-selftest` | `PAPERBOY_BOARD_E1003=1`, `PAPERBOY_SELFTEST=1` | E1003 panel bring-up: 16-level ramp, ghost pattern and partial rectangles, no networking |
| `esp32-lcd2004` | `PAPERBOY_BOARD_ESP32_LCD2004=1` | Classic ESP32 20 × 4 HD44780 text path, PCF8574 I2C, mains polling, no deep sleep |
| `esp32-lcd2004-selftest` | `PAPERBOY_BOARD_ESP32_LCD2004=1`, `PAPERBOY_SELFTEST=1` | esp32-lcd2004 rows, CGRAM glyphs and backlight check, no networking |

The two `e1001` environments layer `sdkconfig.e1001.defaults` after
`sdkconfig.defaults` through `board_build.cmake_extra_args`; the two `e1003`
environments layer `sdkconfig.e1003.defaults` in the same way. Both layers
disable the USB Serial/JTAG module so its PHY pads do not occupy GPIO19/20,
which carry the I2C bus. The console and provisioning port stay on UART0. The
shared `sdkconfig.defaults` selects 240 MHz for the ESP32-S3 boards. The
`e1003` image adds performance optimisation, a 64 KB data cache with 64-byte
lines and a 32 KB instruction cache. The two `esp32-lcd2004` environments use
`sdkconfig.esp32-lcd2004.defaults` for the classic ESP32 target with 4 MB
flash, no PSRAM and `partitions_esp32-lcd2004.csv`.

The Sticky and the E1001 use the 800 x 480 status-screen sizes. The E1003
scales that layout and its generated fonts by 2.5, matching the diagonal pixel
count of its 1872 x 1404 panel. The board config carries `BOARD_UI_SCALE_NUM`
and `BOARD_UI_SCALE_DEN`; `display.cpp` applies the scale to the splash, setup
and update screens.

`VERSION` holds one SemVer version line, `0.5.15` today. `extra_env.py`
reads and validates it and passes `PAPERBOY_FW_VERSION` to every environment.
`platformio.ini` and `src/version.h` carry no second version; a build without
the script reports `dev`. The reported firmware version, the register body, the
sync body and the status/log text use that define.

### CI, cache and release

The *Firmware* workflow triggers on `firmware/idf/**`,
`scripts/build-idf-factory.sh`, `scripts/sign-idf-firmware.sh`,
`scripts/patch-platformio-idf.py` and the workflow file. It detects ESPHome and
IDF changes separately. The IDF matrix comes from the board environments in
`platformio.ini` without the `-selftest` suffix; it holds `sticky`, `e1001`,
`e1003` and `esp32-lcd2004` today. The job also compiles the matching `-selftest`
environment of each board without packaging it. A release or manual build
compiles every IDF board, merges each factory image into the factory zip and
bundles the OTA image with the ESPHome images.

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
`release: true` and passes only `OTA_SIGNING_KEY`. The signing job runs in the
protected `firmware-signing` environment on a fresh runner without a checkout
or repository build code ([ADR 0255](../../docs/adr/0255-isolate-firmware-signing.md)).
It downloads the compiled images, writes the secret to a mode 0600 temporary
directory, produces each manifest with OpenSSL and removes the directory on
every exit path. A missing secret fails the release; the bundle requires a
signed manifest for every own-family image. Pull request, `main` and manual
non-release builds compile without the secret and leave own-family images
unsigned. Factory images stay outside the bundle and unsigned; the signing job
skips `*-factory.bin` files (ADR 0237). Local signing still uses
`scripts/sign-idf-firmware.sh` and `server/cmd/ota-sign`.

## Hardware map

### Sticky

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
  0x44, LSM6DS3TR-C at 0x6A and PCF8563 at 0x51. The LSM6DS3TR-C INT1 is on
  GPIO7. With motion wake enabled, GPIO7 joins the EXT1 wake mask.
- Touch I²C (I²C0): GPIO2 SCL, GPIO3 SDA; GT911 INT GPIO21, RST GPIO41, power
  GPIO42. The vendored Seeed GT911 component uses 100 kHz, like ESPHome's
  Sticky configuration. With touch wake enabled, GPIO42 and GPIO41 stay high in
  deep sleep and INT GPIO21 joins the EXT1 wake mask.
- Panel (SPI2): CS GPIO15, DC GPIO16, RST GPIO17, BUSY GPIO18, EN GPIO47; CLK
  GPIO13, MOSI GPIO14, MISO GPIO12; 10 MHz, half-duplex 3-wire, `mirror_x =
  true`.
- Buttons, active low pull-up: GPIO4 `home` (OK), GPIO5 `previous` (up), GPIO6
  `next` (down). EXT1 wake on GPIO4/5/6 with `ANY_LOW`.
- Buzzer: GPIO48, passive piezo, 2700 Hz LEDC PWM, triple tone 90 ms on / 70 ms
  gap.
- MicroSD shares SPI2 and is kept deselected and powered down; microphone and
  SD rails are held low in deep sleep.

### E1001

All pins and geometry live in `src/boards/e1001/board_config.h`:

- Geometry: 800 × 480, 4 gray levels, hardware `e1001`, compiled rotation `0`;
  96 KiB gray4 frame and 48 KiB mono overlay buffer in PSRAM.
- Panel (SPI2): GDEY075T7 with UC8179 controller; CLK GPIO7, MOSI GPIO9, CS
  GPIO10, DC GPIO11, RST GPIO12, BUSY GPIO13; write-only (no MISO), no enable
  pin; 10 MHz, half-duplex 3-wire, `mirror_x = false`. The panel backend enables
  the internal pull-up on active-low BUSY after the vendored component sets up
  the GPIOs, matching `e1001.yaml`.
- Panel gray levels: the vendored Seeed `seeed_epaper` component
  (`driver/uc8179.c` and `epaper_panel.c`) writes the 2 bpp gray4 frame as two
  1 bpp planes.
- Panel settings: ADR 0087 and ADR 0239 keep these per device in NVS
  (`panel_invert`, `panel_gray4_lut`, `panel_mono_lut`) and in the device web
  UI. The device file and operator editor use `panel_invert`,
  `panel_gray4_waveform` and `panel_mono_waveform` and send them in the sync
  `settings` object (ADR 0241). A device-file field wins on every sync; an
  absent field keeps the NVS value. **Invert colors** complements both data
  planes. **Gray4 waveform** selects the Seeed_GFX grayscale LUT (`register`,
  the image default) or the panel OTP grayscale waveform (`otp`). **Mono
  waveform** selects the binary register LUT (`register`, the image default)
  or the panel OTP waveform (`otp`) for the 1 bpp overlay. **Apply display
  settings** saves the choices and repaints the current frame immediately.
- Mono and polarity: actions and partial mono rectangles share the panel
  polarity setting. The component flips the Mono1 planes before the panel
  setting applies. The panel is write-only, so its batch cannot be probed.
  Select the waveforms that give four even gray levels on that unit. The
  component ignores the external temperature value.
- Mono overlay partial refresh: the E1001 advertises `partial` and `buffer`
  and updates changed overlay rectangles through the UC8179 partial path. A
  full mono refresh after 20 partial updates cleans ghosting. Gray4 pages stay
  full refresh only.
- Buttons, active low pull-up: GPIO5 `previous`, GPIO4 `next`, GPIO3 green
  `home`. EXT1 wake on GPIO3/4/5 with `ANY_LOW`.
- Battery: ADC1 channel 0 on GPIO1, 12 dB attenuation, 1:2 divider, enabled by
  GPIO21 high at boot and switched low in deep sleep. The firmware averages
  eight samples 5 ms apart, uses ADC calibration with a 3100 mV full-scale
  fallback and maps the voltage with Seeed's E10xx curve (`3.27 V` = 0 % to
  `4.15 V` = 100 %, linearly interpolated). There is no fuel gauge and no
  charger `STAT` pin: `battery.charging` is omitted. No GPIO sees USB power, so
  the firmware always reports `power: "battery"`; an E1001 on a charger needs
  `power: mains` in its device file (ADR 0051).
- Sensor I²C (I²C0): GPIO20 SCL, GPIO19 SDA, 100 kHz; SHT4x at 0x44. Those
  pins are the ESP32-S3 USB pair, so UART0 is the console and provisioning
  port, and `sdkconfig.e1001.defaults` disables USB Serial/JTAG.
- Buzzer: GPIO45, passive piezo, 2700 Hz LEDC PWM, triple tone 90 ms on / 70 ms
  gap. Green LED: GPIO6, active low; a blink is 150 ms on, 100 ms off, 150 ms
  on, matching `e1001.yaml`.
- Deep sleep: no power latch. The firmware puts the UC8179 to sleep first, then
  holds the battery divider enable GPIO21 low, the microphone load-switch rail
  GPIO38 low, the green LED GPIO6 high (off) and the buzzer GPIO45 low. The
  three button pins stay input pull-up and armed for EXT1 wake. There is no
  touch controller, power latch, fuel gauge, charger state pin or USB power
  detect. The GPIO38 rail value follows the spike's behaviour reference and
  still needs a measurement on the device.

### E1003

All pins and geometry live in `src/boards/e1003/board_config.h`. Hardware facts
follow `firmware/esphome/e1003.yaml`, `firmware/esphome/README.md` and
`docs/design/03-devices.md`:

- Geometry: 1872 × 1404, 4 bpp packed (two pixels per byte), 16 gray levels
  (0 = black, 15 = white), hardware `e1003`, compiled rotation `0`;
  framebuffer 1,314,144 bytes with a 936-byte row stride. PSRAM also holds a
  second 1,314,144-byte work buffer and a 1 MiB QOI download buffer. There is no
  mono overlay buffer: E1003 overlay patches use the persistent gray16 buffer.
  The status screens scale the 800 x 480 layout and generated fonts by 2.5
  (`BOARD_UI_SCALE_NUM` / `BOARD_UI_SCALE_DEN`).
- Panel (SPI2): IT8951 controller, CLK GPIO7, MOSI GPIO9, MISO GPIO8, CS GPIO10
  (manual CS, no DC pin), RST GPIO12, BUSY/HRDY GPIO13 (HIGH = ready). Panel
  rails EN GPIO11 and VCC_EN GPIO21, both active high.
- IT8951 SPI clocks: commands/register reads 4 MHz, image data bursts 10 MHz.
  VCOM 1400 mV with selector `0x0002` (fallback `0x0001`), forced waveform
  temperature 16 °C, mirrored X rows and 32-pixel controller X alignment for
  partial updates.
- Battery: ADC1 channel 0 on GPIO1, 12 dB attenuation, 1:2 divider, enable
  GPIO40 high while awake and low in deep sleep; 5 samples averaged; Seeed
  E10xx curve (`3.27 V = 0 %` … `4.15 V = 100 %`), no fuel gauge.
- Shared I²C0: SDA GPIO19, SCL GPIO20. SHT4x at 0x44 (100 kHz device clock),
  SY6974B charger at 0x6B (400 kHz), GT911 touch at 0x5D/0x14 (100 kHz), and
  PCF8563 RTC at 0x51. The firmware probes the PCF8563 once during sensor init
  and does not use it for the time path.
- GT911: INT GPIO2, RST GPIO48, no touch power pin and no coordinate transform
  (identity points in the 1872 × 1404 logical frame space). The shared touch
  engine applies the server rotation. With touch wake enabled, INT GPIO2 joins
  the EXT1 wake mask and RST GPIO48 stays on its external pull-up.
- Console: UART0 is the console and provisioning port; `sdkconfig.e1003.defaults`
  disables USB Serial/JTAG so GPIO19/20 serve the shared I²C0 bus.
- Buttons, active low pull-up: GPIO5 `previous` (left white), GPIO4 `next`
  (right white), GPIO3 `home` (green). EXT1 wake on GPIO3/4/5 with `ANY_LOW`.
- Buzzer: GPIO45, passive piezo, 2700 Hz LEDC PWM, triple tone 90 ms on / 70 ms
  gap. Green LED: GPIO16, active low, 150 ms on / 100 ms off / 150 ms on blink.
- Auxiliary rails: PDM microphone GPIO38 and microSD slot power gate GPIO39,
  held low while awake and in deep sleep.
- Deep sleep: GPIO10 (panel CS) and GPIO12 (panel reset) are driven low and
  held together with GPIO11, 21, 38, 39, 40 (battery divider) and 45 (buzzer).
  GPIO48 (touch reset) joins them when touch wake is off. I²C pins 19/20 are
  disabled; the LED is left off; RTC peripherals stay on for EXT1 button wake
  with timer wake. With touch wake enabled, GPIO48 is left to its external
  pull-up instead of being driven and held low, and INT GPIO2 joins EXT1.
  The panel controller and rails stay off while asleep, matching the off
  window of the panel driver. This still needs a current and wake verification
  on hardware.

### esp32-lcd2004

Defaults and geometry live in `src/boards/esp32-lcd2004/board_config.h`. The
device web UI can override the I2C pins and address in NVS (ADR 0283):

- Hardware: classic ESP32 dev board (`esp32dev`), at least 4 MB flash, no
  PSRAM. It does not target ESP32-S2, ESP32-S3 or ESP32-C3. The hardware name
  is `esp32-lcd2004`, text mode (`BOARD_TEXT_DISPLAY`), 20 × 4 characters.
- Display: HD44780 20 × 4 behind a PCF8574 I2C expander. Defaults are address
  `0x27`, SDA GPIO21, SCL GPIO22 and 100 kHz. The device web UI edits SDA,
  SCL and the address. The 4-bit driver writes the PCF8574 bits RS=P0, RW=P1,
  EN=P2, BL=P3, D4..D7=P4..P7. Row DDRAM addresses are `0x00`, `0x40`, `0x14`
  and `0x54`.
- I2C settings: `core/text_panel_settings.*` stores `lcd_sda`, `lcd_scl` and
  `lcd_addr` in the `paperboy` NVS namespace. Valid pins are GPIO4, GPIO5,
  GPIO13, GPIO14 and GPIO16 to GPIO33. Pins 0 to 3, 6 to 12 and 15 are
  reserved; 34 to 39 are input only. A valid address is 0x08 to 0x77. The
  device web UI posts to `/display` with the web code, CSRF token and
  same-origin header. The main task reloads the panel and redraws the text.
- CGRAM: slots 1–5 hold the ADR 0155 left, right, up and down arrows and the
  checkmark. They are uploaded once during panel init.
- Power and signals: mains power only, no battery, buttons, touch, sensors or
  deep sleep. `beep` is a no-op; `blink` flashes the backlight (200 ms off,
  150 ms on, 200 ms off, 150 ms on).
- Text path: `src/core/text.cpp` parses the `text` answer, keeps scroll boxes
  and offsets, maps UTF-8 to the A00 ROM and CGRAM bytes, and wraps local
  setup, pairing and update messages to four 20-column rows.
- Partitions: `partitions_esp32-lcd2004.csv` has two 1.9 MB OTA slots at
  `0x20000` and `0x210000` in 4 MB flash. `sdkconfig.esp32-lcd2004.defaults`
  selects the classic ESP32 target with DIO flash, no PSRAM and OTA rollback.
- Legacy ESPHome: `firmware/esphome/lcd2004.yaml` keeps the hardware name
  `lcd2004` and the same default wiring until the USB factory flash.

## Provisioning

Provisioning uses the captive portal, Improv Serial over USB or UART0, the
device web UI and a UART0 line CLI fallback. The onboarding screens show each step
on its own page: the Wi-Fi hotspot and portal address as two numbered steps,
the device web address while the Paperboy URL is missing, and the pairing code
in large type. Every setup screen also shows the device web code in its header.
Other diagnostics keep the text screen. On the E1001 and E1003 the console
and provisioning use UART0, because GPIO19/20 carry the I2C bus. In the
setup window with missing `wifi_ssid`, the device opens the open hotspot
`paperboy-<last three MAC bytes>` in lowercase hex. Join it and open
`http://192.168.4.1/` (other paths redirect there). The page scans WLANs for
SSID suggestions, saves the SSID and password and edits the Paperboy URL. Type
the SSID when the browser shows no suggestions. The `url` command stays as a
serial fallback. New Wi-Fi credentials clear the cached BSSID and channel.
Setting the URL before or after Wi-Fi saves the same device state. After Wi-Fi
is saved, the station connect retries up to three times within its 15 s timeout
before it reports no Wi-Fi connection.

Open the UART0 monitor at 115200 baud for the serial paths and type one
command per line:

```text
wifi <ssid> <password>    save Wi-Fi credentials; quote values with spaces, e.g. wifi "My WLAN" "secret"
url <paperboy-url>        save the Paperboy base URL, e.g. url http://10.1.1.2:8090
show                      print stored SSID, password, URL, device key and web code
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
`key`, `web_code`, `session`, `pending_ota`, `crash_count`, `touch_wake`,
`motion_wake`, and on the E1001 `panel_invert`, `panel_gray4_lut`,
`panel_mono_lut`). The sync `settings` object writes the same keys when the
device file sets them (ADR 0241). The firmware generates the eight-character
`web_code` at first boot and keeps it in NVS. The setup screens and the serial
`show` command show it; a factory reset changes it. A changed Paperboy URL
clears the stored `key` before the next sync (ADR 0254). The device key is not
typed by hand:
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
one register attempt and then sleeps. A normal power-on wake shows the splash
and stays awake for 3 minutes after boot for the web UI. Crashes, watchdogs,
brownouts and software restarts skip the splash and the three-minute window
(ADR 0250). After three consecutive crash resets the firmware logs a crash loop
and sleeps for its normal interval before it retries. The esp32-lcd2004 has no deep
sleep and waits up to 60 seconds at the crash limit instead.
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

Every write requires HTTP Basic authentication with the device web code. The
user name is ignored. The setup screen or the serial `show` command shows the
code. The browser prompts for it and caches it for later writes. A missing or
wrong code answers `401` with `WWW-Authenticate: Basic realm="Paperboy device"`.
Read-only diagnostics stay open on the local network.

Every write form also carries a per-boot CSRF token in a hidden `csrf` field.
A write requires the token and a matching `Origin` or `Referer` header. A
missing token or header answers `403`.

- **Paperboy URL:** validates an `http://` or `https://` URL, saves it to NVS
  and starts a cycle at once when the device is connected and idle. A changed
  URL clears the stored device key before the next sync (ADR 0254).
- **Display settings (E1001 only):** Invert colors, Gray4 waveform (`register`
  or `otp`) and Mono waveform (`register` or `otp`) are saved to NVS. Apply
  display settings repaints the current panel frame immediately, without a
  server sync or reboot.
- **Wake settings (Sticky and E1003 for touch, Sticky for motion):** Wake on
  touch saves `touch_wake` to NVS and wake on motion saves `motion_wake`. Both
  are off by default and take effect at the next deep sleep. A matching field
  in the device file overrides it on the next sync.
- **Device Actions:** Sleep now stops the web UI and enters deep sleep for the
  next configured interval. The esp32-lcd2004 omits Sleep now because it never
  sleeps. Signal plays the triple beep and blinks the LED at once. Restart
  sleeps the panel and restarts the firmware with its settings and RTC state
  kept (ADR 0252). Factory reset asks for confirmation, clears every key in
  the `paperboy` NVS namespace and the RTC state, and restarts into the setup
  hotspot.
- **Wi-Fi:** forget clears `wifi_ssid` and `wifi_pass` and returns to the setup
  hotspot.
- **Diagnostics:** shows firmware version, family (`idf`), trusted OTA key IDs
  (comma-separated), hardware, MAC, IP, Wi-Fi SSID and
  RSSI, battery, room readings, pairing code if present, touch wake, motion
  wake, boot reason and the log ring.
- The UI shows no device key, no web code, no Wi-Fi password and no upload or OTA route.
  Rotation, power and refresh stay server-driven.
- The embedded stylesheet follows the operator UI tokens and loads no external
  assets. The pages use short labels and show no explanatory hint paragraphs.

With Wi-Fi configured and the URL missing, the device connects and the setup
screen shows the web address `http://<ip>/`. The setup screen updates after a
URL change.

## Cycle

1. **Boot and time** — `board_init` releases the previous deep-sleep holds and
   configures the board pins. On Sticky it releases GPIO45/46/39 holds, drives
   the power latch and charge enable and powers the panel rails. On E1001 it
   enables the battery divider, parks the microphone rail and keeps the green
   LED off. On E1003 it keeps the panel rails off until the panel driver powers
   them, enables the battery divider, parks the microphone and SD rails, and
   decodes the wake cause/pin. Part lines `timing boot-start`, `boot-display`,
   `boot-panel`, `boot-sensors`, `boot-touch`, `boot-net` and `boot-ota` split
   the init stages, and `boot-panel` nests inside `boot-display`. A boot
   `timing boot: N ms (+0)` line is emitted after panel, sensor, touch and
   network initialisation. The RTC noinit memory
   block has a magic. It survives deep sleep, panic, watchdog and software
   resets; a cold power loss, lost RTC retention or a layout mismatch
   reinitializes it (ADR 0252). A layout mismatch clears the shown hash, event
   queue, log ring and one-shot wake. It obtains a new session counter from
   NVS when it initializes. The block also keeps the last server rotation for
   touch coordinates before the first sync.
   `pb_init` classifies the reset reason and updates the bounded NVS
   `crash_count`: clean and power-on resets clear it, crash resets raise it to
   three, and deep-sleep wakes keep it until a successful sync clears it. At
   three a crash reset logs a crash loop and enters deep sleep for its normal
   interval, with at least 60 seconds, before retrying on the next wake. A
   normal power-on alone shows the splash and gets the 180-second web UI
   window (ADR 0250). The esp32-lcd2004 text cycle waits up to 60 seconds at the
   crash limit because it has no deep sleep.
2. **Wake input** — EXT1 pins decode to the board roles. Sticky maps GPIO4
   `home`, GPIO5 `previous` and GPIO6 `next`; E1001 and E1003 map GPIO3 `home`,
   GPIO5 `previous` and GPIO4 `next`. With `touch_wake` enabled, INT on GPIO21
   (Sticky) or GPIO2 (E1003) also wakes the device through EXT1 ANY_LOW. With
   `motion_wake` enabled, INT1 on GPIO7 wakes the Sticky the same way. The
   report names `touch` when no button bit triggered, or `motion` for GPIO7.
   The RTC wake stub
   captures a quick GT911 point before boot; the boot path replays it when no
   live point appears within 120 ms. The press is measured until release or
   the five-second timeout (capped at 60 s) and queued as a button event with
   `hold_ms`. All three buttons are also polled while awake (20 ms polling
   task), including during sync, download and panel refresh.
3. **Wi-Fi** — station connect from NVS. With complete provisioning the
   image firmware starts the Wi-Fi reconnect in a task during the panel
   initialisation, and joins it before the sync. After a successful connect the
   firmware stores BSSID and channel in RTC memory. Next wake it tries a fast
   reconnect (6 s). It then falls back to a scan within the 15 s cycle budget.
   For `https://` URLs SNTP (`pool.ntp.org`, `time.cloudflare.com`) provides the
   clock the certificate check needs. The sync answer also sets the clock. HTTP
   uses `esp_http_client` with the ESP-IDF CA bundle for `https://`.
4. **Register** — `POST <url>/api/device/register` with `mac`, `hardware`
   (`sticky`, `e1001`, `e1003` or `esp32-lcd2004`), `family: "idf"`, `firmware` and `session`. The legacy ESPHome image reports `lcd2004`.
   HTTP 200 stores the key in NVS. HTTP 403 with `code` shows the pairing code
   and retries every 15 seconds; HTTP 403 without a code shows the
   unclaimed-screen message. Other failures retry three times with 2 s spacing.
5. **Sync** — `POST <url>/api/device/sync` with `Authorization: Bearer <key>`.
   The body carries `firmware`, `hardware`, `family: "idf"`, `reason`, `shown`,
   `session`, `events` (buttons/taps), top-level `swipes` (ADR 0227), `battery`,
   `readings`, `rssi` and `power`. It also carries the RTC `log` ring: 24 lines ×
   80 characters, each with `id`, `time`, `level`, `message` and `source:
   "firmware"`. The sync body is rebuilt for each attempt. The queue and log
   ring are dropped only after HTTP 200 with a valid answer. The firmware makes
   three attempts. HTTP 401 drops the NVS key, registers again and repeats the
   sync. A Wi-Fi, clock or sync failure drops the one-shot wake delay and
   sleeps with a bounded backoff from 60 to 900 seconds; a successful sync
   resets it (ADR 0251).
6. **Answer parsing** — `image.path/hash/mode`, `refresh_s` (default 600 s),
   `listen_s`, `sleep` (missing = true), `time`, `rotation`, `settings`,
   `beep`, `blink`, `firmware {version,path,md5,family,manifest}`,
   `patches [{path,x,y,width,height}]`, `text {lines,hash,scrolls,scroll_changed}`
   (ADR 0044, 0118, 0243) and one-shot `wake {reason,after_s}`. A `settings`
   object applies panel, touch and motion fields to NVS before the paint. A
   changed panel setting repaints the current frame when the page is unchanged
   (ADR 0241, 0242).
7. **Firmware offer** — an offer is accepted only with family `idf`, an MD5
   and a valid signed manifest. The firmware checks the manifest schema,
   hardware, family, version, pinned key id and Ed25519 signature before it
   shows the update screen or downloads anything. It paints the minimal update
   screen (the lockup on image panels, `Installing update` on the esp32-lcd2004) and
   downloads `<url><path>` with the same HTTP/TLS client. It computes
   MD5 and SHA-256 while streaming and flashes the next OTA partition. Before
   it sets the boot partition, it checks both digests against the offer and
   the signed manifest and `esp_ota_end` validates the ESP-IDF app image. The
   firmware then sets the boot partition and stores the pending version in NVS.
   It clears the shown hash, puts the panel to sleep and cuts its rails, then
   restarts. A failure logs the reason and reports the failed update on the
   next wake.
8. **Unchanged page** — when `image.hash` equals the remembered shown hash,
   nothing is downloaded or painted and `timing unchanged: N ms (+delta)` is
   logged instead of `image`/`paint`. Beep/blink and input still run.
9. **Changed page** — downloads `<url><image.path>?format=qoi` with the device
   key, decodes/rotates into the PSRAM panel buffer (96 KiB gray4 on Sticky and
   E1001, 1.3 MiB gray16 on E1003), logs `timing image` (this includes download
   + decode + rotation), paints and logs `timing paint`. Part lines
   `timing image-download` and `timing image-decode` split the download from
   decode and rotation. The shown hash is stored
   only after a successful paint. A page with `image.mode: "mono"` uses the
   overlay path instead (see below).
10. **Signal and input** — `beep` plays the triple tone after the paint (or
    unchanged cycle). `blink` is a no-op on the Sticky (no user LED) and
    blinks the green LED on the E1001 and E1003. Input arriving during paint is
    queued in RTC memory and synced after a 150 ms settle.
11. **Listen and sleep** — after a normal power-on boot the device stays awake
    for 3 minutes for the web UI. Any local input or web request keeps the
    device awake for 120 seconds after the last activity when no sync sets a
    listen window.
    Other wakes wait for `listen_s` (20 seconds after input or a motion wake,
    0 for a timer wake), which overrides the local idle timeout, and poll touch (Sticky and
    E1003), buttons and serial. A pending one-shot wake shortens `listen_s`;
    the device then sleeps for the remaining wake delay. The wake consumes the
    one-shot delay, and a failed wake clears it and backs off from 60 to 900
    seconds (ADR 0251). The device web UI has
    a *Device Actions* card. *Sleep now* forces the sleep path and *Signal*
    plays the beep and blink at once. *Restart* restarts the firmware with its
    settings kept. *Factory reset* clears NVS and the RTC state, then restarts
    into setup. The HTTP server stops before deep sleep. A battery device then
    puts the panel to sleep, holds the board rails/pins, waits up to three
    seconds for a held button to release and leaves a pin that stays low out
    of the EXT1 mask, then deep-sleeps for `refresh_s` (or the one-shot
    `wake.after_s`). With `touch_wake` enabled, it
    clears the GT911 status and adds INT to EXT1 only when INT is idle high;
    otherwise touch wake is skipped for that sleep. With `motion_wake` enabled,
    the Sticky arms the LSM6DS3TR-C wake-up interrupt on GPIO7 unless the last
    wake was motion and no input followed; otherwise the IMU is powered down.
    A mains device with `sleep: false` stays awake with Wi-Fi and syncs again
    after `refresh_s`. The next wake reports `timer`, `button`, `touch`,
    `motion`, `powercycle` or the stored one-shot reason.

Timing lines have the ESPHome format:

```text
timing boot-start: 120 ms (+120)
timing boot-display: 1050 ms (+930)
timing boot-panel: 1040 ms (+910)
timing boot-sensors: 1100 ms (+50)
timing boot-touch: 1200 ms (+100)
timing boot-net: 1300 ms (+100)
timing boot-ota: 1310 ms (+10)
timing boot: 1310 ms (+0)
timing wifi: 2500 ms (+1190)
timing sync: 2600 ms (+100)
timing image-download: 2800 ms (+200)
timing image-decode: 3380 ms (+580)
timing image: 3380 ms (+780)
timing paint: 5580 ms (+2200)
```

A part line reports the same absolute time and its own duration in
parentheses. It does not move the boundary of the next phase line, and
`boot-panel` nests inside `boot-display`. On image boards `boot-net` includes
the join wait for the parallel Wi-Fi reconnect. When the reconnect finished
during panel init, `timing wifi` covers only the check and clock work. A
button emits `timing button: ...`, and an unchanged page emits `timing
unchanged: ...`.

### Text cycle (esp32-lcd2004)

The esp32-lcd2004 uses the same register, pairing, signed OTA, provisioning and log
ring, but stays awake on mains power and never sleeps:

1. **Boot** — `board_init`, text panel init, `ota_boot_check`,
   `pb_note_boot` and `timing boot`. The panel shows `Paperboy`, the version
   and `starting ...` briefly. `pb_note_boot` writes the reset reason into the
   log ring on every boot except a deep-sleep wake.
2. **Setup and register** — missing Wi-Fi opens the setup hotspot and shows
   `Setup: join Wi-Fi` with the hotspot name. A missing URL shows
   `Setup: open`, the device address and `enter Paperboy URL`. Registration
   shows the pairing code or unknown-display text. Provisioning changes from
   the portal, web UI or UART restart the cycle without a reset.
3. **Wi-Fi and clock** — connects from NVS, logs `timing wifi`, waits for SNTP
   for `https://` URLs and shows `No clock for https` while the clock is
   missing.
4. **Sync** — `POST /api/device/sync` with `reason: powercycle` on the first
   attempt and `timer` later, `power: mains`, no battery or readings, and the
   RTC log ring. It logs `timing sync`, applies `time`, `refresh_s`, `beep`,
   `blink` and `text`. The next sync runs after `max(refresh_s, 60)` seconds;
   a failed sync retries after 30 seconds.
5. **Text poll** — `GET /api/device/text?shown=<hash>` every `refresh_s` and
   logs `timing poll`. A 204 or 304 leaves the panel unchanged; 200 parses the
   text object and repaints on a new hash or a scroll reset. A text repaint
   logs `timing text`.
6. **Scroll** — the main loop wakes at each box `step_ms` and advances offsets
   for horizontal, vertical or both directions without blocking Wi-Fi, the web
   UI or OTA.
7. **Firmware offer** — the signed own-family offer shows `Installing update`
   and the offered version, verifies the manifest, flashes and restarts. An
   offer of another family is refused and logged.
8. **Signals** — `beep` does nothing; `blink` flashes the PCF8574 backlight
   after the text paint, also when the text is unchanged.

## Panel and frame path

### Sticky panel

The panel is initialised with the vendored `seeed_epaper` component in
`components/seeed_epaper`. Sticky selects SSD1677 (SSD2677 is auto-detected and
supported by the component), `mirror_x = true`, 10 MHz half-duplex 3-wire SPI.
E1001 selects UC8179, `mirror_x = false`, 10 MHz half-duplex 3-wire SPI on a
write-only bus. The panel buffer is 96,000 bytes in PSRAM (2 bpp gray4,
800 × 480, 4 pixels per byte MSB first, values 0/1/2/3 =
black/dark/light/white). A second 96 KiB PSRAM buffer is used for
diagnostic/selftest page drawing.

The page frame arrives in page orientation. The firmware applies `rotation =
(board compiled rotation + server rotation) mod 360` clockwise into the panel
buffer. Sticky compiles rotation `180` and uses the Seeed dashboard's 180-degree
byte/pixel-reversal convention because its driver has `mirror_x = true`; E1001
compiles rotation `0`. For total 90°/270° the expected page is 480 × 800; for
0°/180° it is 800 × 480. QOI dimensions are checked against the rotated display
before decoding. A wrong size or a broken QOI leaves the old panel picture. It
writes a `warn` line to the RTC log ring. The panel is not touched on a rejected
frame.

The QOI decoder uses luma `(r*77 + g*150 + b*29) >> 8` and thresholds
`43/128/213` for the four levels. It validates the stream by decoder iteration:
`qoif`, channels 3/4, colorspace ≤ 1 and complete pixel count. Normal pages
always use QOI and a full gray4 refresh. The raw gray4 spike path is not part of
the production firmware.

On the E1001, `seeed_epaper_panel_write_bitmap_gray4` builds the two 1 bpp
controller planes from the 2 bpp page buffer, and
`seeed_epaper_panel_commit(..., SEEED_EPAPER_REFRESH_GRAY4)` runs the selected
four-level waveform. `register` loads the five Seeed_GFX `LUT_*_GRAY` banks
(`0x20`–`0x24`); `otp` selects the panel internal OTP waveform (`0x00 = 0x1F`).
Polarity is applied by complementing both planes. The 1 bpp overlay uses its
own mono waveform (`register` binary LUT or `otp`) and the UC8179 partial init
(`E0 = 2`, `E5 = 0x6E`) for rectangles. There is no partial gray4 path.

The `timing image` boundary ends after download, decode and rotation into the
panel buffer; `timing paint` covers the panel write and refresh.

The SHT4x temperature is passed to `seeed_epaper_panel_set_external_temperature`
when a reading succeeds. The vendored SSD1677 gray4 refresh currently writes
fixed temperature compensation (`0x67 0x00`) and does not consume the external
value. The vendored UC8179 register-LUT path does not consume it either. The
API call is in place for both panel components. This is a hardware point to
verify (#768).

### E1003 panel

The E1003 panel is an ED103TC2 1872 × 1404 16-level panel behind an IT8951
controller. The own ESP-IDF driver is in `src/boards/e1003/panel.cpp`; it uses
two SPI devices on SPI2 (4 MHz for commands/register reads, 10 MHz for image
data) with manual CS and 16-bit big-endian words:

- **Framebuffer:** 4 bpp packed, two pixels per byte, high nibble for the even
  X pixel, `0x0` = black through `0xF` = white; 1,314,144 bytes in PSRAM.
- **Protocol:** command preamble `0x6000`, data preamble `0x0000`, read
  preamble `0x1000` plus dummy; HRDY GPIO13 is HIGH when ready. Initialisation
  always power-cycles the controller with CS, reset and both rail enables
  driven low while the rails are off, so the controller discharges instead of
  staying powered through its input diodes. The first init skips the off
  window because deep sleep and `board_init` already left the rails off. The
  rails come up with reset low for 200 ms, then reset is released and the
  driver polls HRDY. The 1.5 s long-off retry stays as a fallback. It settles
  10 ms after `SYS_RUN`, validates `GET_DEV_INFO` against 1872 × 1404, and
  stores the image buffer address. A failed attach writes the failed step
  into the log ring. It does not soft-attach to a controller whose HRDY is
  high: a wedged IT8951 still answers `GET_DEV_INFO`, then every paint times
  out at `LD_IMG_END`. It writes VCOM with selector `0x0002` at 1400 mV,
  checks the read-back, falls back to selector `0x0001`, and fails panel init
  (cutting the rails) if no selector reads back 1400 mV. It then enables
  packed writes (`REG_I80CPCR=1`) and forces the waveform temperature to
  16 °C (`CMD_TEMP`, matching `e1003.yaml`). A failure after power-up cuts
  both panel rails. The SHT4x reading is reported to Paperboy and does not
  change the forced LUT temperature.
- **Mirror and rotation:** the panel batch mirrors X, so rows stream reversed
  with nibbles swapped and partial rectangles align in mirrored controller X
  coordinates. The framebuffer is in the compiled orientation 0; QOI pages
  apply `(compiled 0 + server rotation) mod 360` into it and validate the
  rotated dimensions (1872 × 1404 or 1404 × 1872).
- **Full refresh:** every page uses a full-screen GC16 refresh (mode 2)
  through `LD_IMG_AREA`, `LD_IMG_END` and `DPY_AREA`, then polls `REG_LUTAFSR`
  until idle (30 s bound) instead of a fixed paint wait. A failed full paint
  power-cycles and resets the IT8951, then retries once. The controller is
  left in STANDBY between updates; `panel_sleep()` sends SLEEP and cuts both
  panel rails (GPIO11/21).
- **QOI mapping:** 16-level QOI pages map the same luma
  `(r*77 + g*150 + b*29) >> 8` to nibble `(luma * 15 + 127) / 255`, so
  Paperboy's 0/85/170/255 four-level palette becomes 0/5/10/15 and 16-level
  pages keep their tones. Rotation 0 and 180 write each packed byte directly
  without a white clear, per-pixel rotation or read-modify-write. The page has
  no raw gray4 path. The 1 MiB download buffer matches the server's QOI limit
  (ADR 0105).
- **Partial refresh:** partial updates use GC16 only (the reduced grayscale
  waveforms render incorrectly on these panels). The driver snaps X to
  32-pixel chunks in controller coordinates: with the mirrored X axis logical
  `[x0, x1)` maps to controller `[W - x1, W - x0)`, which is aligned down and
  up, clamped to the 1872-pixel panel edge, and mapped back to logical
  coordinates for the framebuffer stream. Because 1872 is 16 mod 32, a box
  touching the panel edge clamps at 1872 instead of extending past it. For
  example, `x=900, w=400` becomes controller `544..992` and logical `880..1328`;
  `x=250, w=300` becomes controller `1312..1632` and logical `240..560`. DU is
  an explicit selftest-only two-level fast refresh, not a production path.

## Overlay updates (expose view)

Sticky, E1001 and E1003 implement partial overlay updates for the open expose
view (ADR 0226, 0229). Normal pages keep QOI and a full refresh. E1001 partial
updates cover the mono overlay only.

### Sticky and E1001 mono overlay

Sticky and E1001 use a 1 bpp mono buffer and paint partial mono rectangles.
E1001 runs the UC8179 partial path for changed rectangles.

- **Sync capability:** every Sticky or E1001 image wake sends `partial: true`
  and `buffer: true|false`. `buffer` is true only while the local mono
  framebuffer holds the image named by `shown` since boot. It is false after
  boot, after a deep sleep wake and after any gray4 paint.
- **Mono framebuffer:** `display.cpp` keeps a 48,000-byte 1-bpp buffer in PSRAM
  (800 × 480, stride 100 bytes, 1 = white). The full overlay QOI is converted
  to 1 bpp and mapped through the board compiled rotation plus the server
  rotation. Patches are applied opaquely at their page `x`/`y` without clearing
  the rest of the buffer. A full mono refresh writes the buffer through the
  panel's mono path; E1001 uses its configured mono waveform. The UC8179
  Mono1 path compensates the gray4 polarity convention before the panel batch
  setting applies, so the overlay matches the page.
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
  overlay QOI. The display resets partial state on boot and display init. Both
  Sticky and E1001 force a full mono refresh after 20 partial refreshes.
- **Timing:** `timing image` covers the overlay or patch downloads and decode.
  `timing paint` covers the panel refresh. A full overlay logs the
  `image-download` and `image-decode` part lines; the patch path does not. The
  timing line format is unchanged.

### E1003 gray16 overlay

The E1003 keeps the overlay in its persistent 16-level page buffer. The server
still labels the expose overlay `image.mode: "mono"` for every image device
(ADR 0232); E1003 treats that mode as the expose overlay and renders the QOI at
16 levels instead of dithering it to 1 bpp.

- **Full overlay:** the full overlay QOI is decoded into the gray16 panel
  buffer at 16 levels and painted with a full GC16 refresh. Opening the view, a
  window change, a failed patch or a deep-sleep wake uses this path.
- **Patches:** a selection move within one window with `partial` and `buffer`
  set sends QOI `patches`. The firmware downloads each patch into the shared
  1 MiB buffer, validates its bounds and QOI dimensions against the rotated
  page, and writes every pixel opaquely (including white) into the persistent
  gray16 buffer at its page `x`/`y`. It then refreshes the union of the patch
  rectangles with one partial GC16 `DPY_AREA` update; the IT8951 driver applies
  the 32-pixel controller alignment.
- **Buffer capability:** `buffer` is true while the persistent gray16 page
  buffer holds the image named by `shown` since boot. E1003 sets it after a
  successful normal or overlay full paint; it is false after boot, a deep-sleep
  wake, a failed paint, an OTA screen or a diagnostic screen.
- **Fallback and hygiene:** a malformed patch list, a failed patch download or
  decode, an out-of-bounds patch or a false `buffer` falls back to the full
  overlay QOI. After 30 partial updates (`BOARD_PARTIAL_LIMIT`) the firmware
  runs a full GC16 refresh of the current overlay to clean ghosting.

The E1003 paint path waits for the controller's LUT idle status instead of the
ESPHome fixed 3 s wait; the refresh timing on real hardware still needs a
measurement.

## Input, sensors and power

Sticky and E1003 use the same GT911 tap/swipe state machine; E1001 has no
touch controller and compiles no-op touch stubs. A contact queues one event at
release. A tap under 800 ms without movement is
`{"type":"touch","x":...,"y":...}`. A horizontal movement of at least 48 px is
a swipe `left`/`right` when its horizontal part is larger. The firmware sends
the swipe in the top-level `swipes` list. Other movement sends nothing. A
contact with no report for 10 s is dropped. The page rotation applies to page
coordinates after the board transform.

### Wake on touch

The Sticky and E1003 have a `touch_wake` NVS switch in the device web UI and
the operator device editor. It is off by default. A device-file `touch_wake`
field wins on every sync (ADR 0241). When enabled, the GT911 stays in normal scan mode during deep
sleep and its active-low INT pin joins the three buttons in the EXT1 ANY_LOW
mask. The GT911 draws mA-class current in this mode, so battery runtime drops.

Before sleep the firmware clears the GT911 status register and checks that INT
is high. If INT stays low for 100 ms, touch wake is skipped for that sleep.
The Sticky keeps TOUCH_EN GPIO42 and TP_RST GPIO41 high through deep sleep.
The E1003 leaves TP_RST GPIO48 to its external pull-up and keeps I²C off.

The RTC wake stub runs from RTC IRAM in `esp_wake_deep_sleep()` before the
bootloader. It bit-bangs I2C to the saved GT911 address and reads status and
the first point into RTC memory. On a touch wake, `touch_init()` waits up to
120 ms for a live point. Without a live point it replays the capture through
the shared touch engine as a tap. A live point continues as a normal contact.
The RTC block keeps the last server rotation, so the event uses the displayed
orientation. The GT911 runs at 100 kHz on both boards.

### Wake on motion

The Sticky has a `motion_wake` NVS switch in the device web UI and the
operator device editor. It is off by default. A device-file `motion_wake`
field wins on every sync (ADR 0242). When enabled, the firmware configures the
LSM6DS3TR-C accelerometer in low-power mode at 26 Hz and ±2 g. The wake-up
interrupt uses the high-pass filter with HPCF_XL = ODR / 9, a 154 mg threshold
and two consecutive samples, active low and latched on INT1 (GPIO7) (ADR 0245,
0247). GPIO7 joins EXT1 ANY_LOW as an RTC input with a pull-up.

Before sleep the firmware waits 700 ms for the filter to settle, clears the
latched status and routes the interrupt to INT1. It then requires three high
checks 20 ms apart. If INT stays low, motion wake is skipped for that sleep.
The firmware writes the arming result to the device log ring. On a motion wake
the sync reports `reason: "motion"`. The page is hash-gated like every sync,
so it repaints only when its content changed. After a motion wake, motion wake
stays disarmed for the next sleep until local input or a non-motion wake.
Other boards ignore the setting.

### Sticky

- **Touch**: GT911 through the vendored `gt911` component on I2C0 GPIO2/3,
  power GPIO42, INT GPIO21, RST GPIO41. The point transform is the
  Seeed/ESPHome Sticky transform (`swap_xy`, `mirror_x`, `mirror_y` → compiled
  coordinates 0..799/0..479).
- **BQ27220**: 0x55 on GPIO0/1 at 400 kHz using the vendored `bq27220`
  component. Registers match `sticky.yaml`: 0x08 volts/1000, 0x2C percent
  (≤100), 0x0C current signed /10, 0x10 remaining capacity /10. `charging`
  comes from BQ25616 `STAT` GPIO40 (low = charging).
- **SHT40**: 0x44 on the sensor buses, command 0xFD, 15 ms wait, CRC-8 (poly
  0x31, init 0xFF) on both words, temperature −45 + 175·t/65535, humidity −6
  + 125·h/65535 clamped 0–100. A failed read adds no reading.
- **LSM6DS3TR-C**: 0x6A on the sensor bus. WHO_AM_I 0x6A on init. Motion wake
  uses CTRL6_C XL_HM_MODE, CTRL1_XL 26 Hz ±2 g, CTRL8_XL high-pass path
  HP_SLOPE_XL_EN with HPCF_XL = ODR / 9, TAP_CFG latched high-pass wake-up,
  WAKE_UP_THS WK_THS = 2 (154 mg), WAKE_UP_DUR with two consecutive samples,
  active-low INT1 and MD1_CFG INT1_WU. The gyro stays powered down.
- **Power**: GPIO9 ADC 12 dB × divider 2 is above 3.0 V for `power: "mains"`,
  otherwise `"battery"`.

### E1001

- **Touch**: no touch controller; the board compiles no-op touch stubs.
- **Battery**: ADC1 channel 0 on GPIO1, 12 dB attenuation, ×2 divider. GPIO21
  enables the divider high while awake and low in deep sleep. The firmware
  averages eight samples 5 ms apart, converts with ADC calibration (3100 mV
  full-scale fallback) and
  applies Seeed's E10xx curve linearly interpolated and clamped 0–100 %. There
  is no fuel gauge and no charger state, so `battery.charging` is omitted, no
  `mah` or `ma` is sent, and `power` is always `"battery"`.
- **SHT4x**: 0x44 on I²C0 GPIO20 SCL / GPIO19 SDA at 100 kHz, same command,
  CRC-8 and conversion as the Sticky SHT40.
- **Power**: `board_usb_power()` returns false and the sync always reports
  `"battery"`; an E1001 on a charger needs `power: mains` in its device file.
- **Signals**: buzzer GPIO45 triple tone; green LED GPIO6 active low blinks
  when the sync asks for `blink`.

### E1003

- **Touch**: GT911 through the vendored `gt911` component on the shared I2C0
  bus, INT GPIO2, RST GPIO48, no touch power pin. No swap or mirror transform
  is applied: measurements with ESPHome gave the correct top-left corner in the
  unmirrored 1872 × 1404 logical space with the identity transform.
- **Shared I²C0**: SDA GPIO19, SCL GPIO20. The SHT4x and GT911 keep a 100 kHz
  device clock; the SY6974B uses 400 kHz. Sensor reads use a recursive mutex;
  the ESP-IDF I2C master locks bus transactions.
- **SHT4x**: 0x44, same command, CRC-8 and conversion as the Sticky SHT40.
- **Battery**: ADC1 channel 0 on GPIO1, 12 dB, divider 1:2, 5 samples averaged,
  enabled by GPIO40. `percent` uses Seeed's E10xx curve (`3.27 V = 0 %` …
  `4.15 V = 100 %`, linearly interpolated); no fuel gauge.
- **Charger**: SY6974B at 0x6B. The driver reads REG08 (BUS_STAT bits 7:5,
  CHRG_STAT bits 4:3: 0 not charging, 1 precharge, 2 fast charge, 3 done) and
  REG0A bit 7 (BUS_GD). `mains` is true when either reports a cable; `charging`
  is true for precharge or fast charge. `e1003.yaml` names only REG0A; using
  REG08 for CHRG_STAT follows the SY6974B register map and needs hardware
  confirmation. A failed read logs a warning, reports `battery`, and leaves
  `charging` unknown. Results are cached for 500 ms.
- **PCF8563**: probed once at 0x51 during sensor init and logged; the time path
  still uses SNTP, the RTC memory across deep sleep and the sync answer.
- **Signals**: buzzer GPIO45 triple tone; green LED GPIO16 active low blinks
  when the sync asks for `blink`.

### Battery JSON

Same shape as `paperboy.h` (`volts` 3 decimals, `percent` 0 decimals, `mah` 1
decimal, `ma` 1 decimal, `charging`), included only when a positive voltage was
measured. E1003 sends no `mah` or `ma` because it has no fuel gauge.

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
version: 0.5.8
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
because ESP-IDF 5.5's mbedTLS 3.6 has no Ed25519. All three board builds compile
and a host check covers RFC 8032 vectors; the signed OTA verification path has
not run on hardware yet. E1001 and E1003 use the same partition table, manifest
`hardware` check and rollback path, but no E1001 or E1003 hardware test exists.

The main task reserves a 24 KiB stack (`CONFIG_ESP_MAIN_TASK_STACK_SIZE`)
because the Ed25519 manifest verifier has a deep call chain and the OTA
download runs on the same task. The 2 KiB download chunk sits in BSS.

Before restarting, the firmware stores the offered version in NVS, because a
bootloader rollback resets the RTC block. On boot:

- If a pending version matches the running version and the basic health check
  succeeds (NVS/RTC init and panel init), the new app stays unconfirmed and
  waits for its first successful sync (ADR 0249). The sync calls
  `esp_ota_mark_app_valid_cancel_rollback()` and writes `firmware update to <v>
  ok` to the log ring.
- Before a sleep without a sync, the firmware retries the cycle. After three
  unconfirmed starts it confirms the image without a sync and writes
  `firmware update to <v> confirmed without sync` as a warning. A pure Wi-Fi
  outage therefore does not roll the update back.
- If the health check fails, it restarts without confirming, so the bootloader
  rolls back. A power loss or crash before confirmation rolls back too.
- If the pending version differs from the running version (the old image
  booted after rollback), or the running partition state is invalid/aborted, it
  writes `firmware update to <v> failed` to the RTC log ring and clears the
  pending version.

## Selftest

Build and flash `sticky-selftest`, `e1001-selftest`, `e1003-selftest` or
`esp32-lcd2004-selftest`. They initialise board power, NVS/RTC, panel and sensors,
but no networking or touch.

- **`sticky-selftest`** paints two full-screen patterns and logs `selftest pass
  1/2`:
  1. Pass 1: 8 vertical color bars cycling black/dark/light/white with a
     heading and level legend.
  2. Pass 2 (after 2 s): four large gray blocks, 32 narrow repeated four-level
     ramp stripes, an 8-pixel checker patch and a white block with a black
     border. Pass 2's white areas expose migration/ghosting from pass 1.
- **`e1001-selftest`** paints gray4 patterns and mono overlay updates:
  1. Pass 1: 8 vertical color bars cycling black/dark/light/white with a
     heading and level legend on the UC8179 gray4 path.
  2. Pass 2 (after 2 s): four large gray blocks, 32 narrow repeated four-level
     ramp stripes, an 8-pixel checker patch and a white block with a black
     border. Pass 2's white areas expose migration/ghosting from pass 1.
  3. Pass 3 (after 2 s): a full mono overlay baseline, then one partial mono
     rectangle over a checker patch. It checks the selected mono waveform and
     the UC8179 partial path.
- **`e1003-selftest`** exercises 16 levels and partial rectangles:
  1. Pass 1: a 16-level vertical ramp from black (0) to white (15), labels and
     legend on a full GC16 refresh, to verify tones, X-mirror orientation and
     contrast.
  2. Pass 2 (after 2 s): 16 gray blocks, repeated ramp stripes, an 8-pixel
     checker patch and a white bordered block to expose migration/ghosting.
  3. Pass 3 (after 2 s): a partial GC16 rectangle (`x=900, w=400`, aligned to
     controller `544..992`) and an explicit partial DU binary rectangle (`x=250,
     w=300`, aligned to controller `1312..1632`), both from the persistent
     framebuffer, logging `partial GC16` and `partial DU`. This checks the
     partial policy, 32-pixel controller alignment and gives timing points on
     real hardware.
- **`esp32-lcd2004-selftest`** shows four rows on the 20 × 4 panel:
  `PAPERBOY LCD2004`, `SELFTEST 20x4`, `äöüß °µ ←→↑↓` and
  `✓ ABCDEFGHIJKLMNOPQR`. It checks the row addressing, the A00 characters and
  the five CGRAM glyphs.

Each image selftest shows the patterns for 2 s each and then stays idle; reset
or power-cycle to repeat. The esp32-lcd2004 selftest leaves its rows on the panel.

## Limitations and open work

- The device UI has no Wi-Fi edit form beyond forget; new credentials come
  from the setup hotspot or serial paths.
- The captive portal and device web UI ran on the first Sticky flash. Improv
  Serial awaits a hardware run. The own E1001 and E1003 ports ran on hardware
  since 0.5.1.
- Signed OTA verification builds and passes the host RFC 8032 check, but the
  signed update path has not run on hardware yet (#766).
- Wake on touch is implemented as the opt-in `touch_wake` setting, default off.
  The RTC GT911 stub, EXT1 wake on INT, the sleep pins and the 100 kHz bus still
  need hardware verification on the Sticky and E1003 (#769).
- Wake on motion is implemented as the opt-in `motion_wake` setting, default
  off. INT1 wiring, active-low polarity, pickup sensitivity and the sleep
  current still need hardware verification on the Sticky (#815).
- Deep-sleep current is not measured yet (#770). The E1003 deep-sleep rails and
  holds follow `e1003.yaml` and community measurements and need a current and
  wake check on the device.
- The vendored Seeed SSD1677 gray4 driver writes fixed temperature
  compensation; temperature compensation and partial hygiene need hardware
  work (#768).
- The E1001 port compiles (`e1001`, `e1001-selftest`) and has run on one unit;
  runtime panel settings (`invert_colors`, `panel_gray4_lut`,
  `panel_mono_lut`) are available in the device web UI. Register Gray4 LUTs,
  the mono waveform choice and partial mono updates need hardware confirmation.
  It has no touch controller, no charger-state or USB-power detect and an
  unverified GPIO38 microphone-rail sleep state. Its deep-sleep current is not
  measured.
- E1003 hardware bring-up remains open: first boot and IT8951 init/VCOM
  readback, 16-level ramp and ghost selftest, GC16 full and partial refresh
  timing and 32-pixel alignment, touch transform at rotation 0, ADC battery
  curve, SY6974B REG08/REG0A charger state, PCF8563 probe, buttons, buzzer, LED
  and deep-sleep wake. The overlay patch path has not run on the device and
  uses the controller's LUT idle wait instead of a fixed paint delay.
- The CI build, cache and signing path is defined and builds locally for Sticky,
  E1001, E1003 and esp32-lcd2004; the first GitHub Actions run is pending.
- The esp32-lcd2004 port builds (`esp32-lcd2004`, `esp32-lcd2004-selftest`) and the factory
  script merges its classic ESP32 image. Hardware verification of the PCF8574
  wiring, the 20 × 4 row addressing, the CGRAM glyphs, the backlight blink and
  signed OTA on the installed `lcd1` remains open (#811). The first flash from
  ESPHome needs USB and loses Wi-Fi settings and pairing.

### E1001 hardware bring-up checklist

No E1001 hardware test ran for this port. Bring-up must check:

- **Panel:** `e1001-selftest` color bars and four-level ramp show four distinct
  levels, not a negative, washed-out or swapped picture; orientation and X
  mirror suit compiled rotation 0; full refresh time and ghosting are measured.
  Check both Gray4 values (`register` and `otp`) and both mono values
  (`register` and `otp`) in the device web UI (ADR 0087, 0239). Confirm the
  pass 3 partial mono rectangle changes cleanly. Measure the full and partial
  refresh times. The settings persist in NVS. Apply repaints the current frame
  immediately.
- **Battery:** ADC1 GPIO1 with GPIO21 enable matches the E10xx voltage and
  percentage curve under battery and USB load; calibration and divider
  tolerance are checked.
- **Sensors and console:** SHT4x at 0x44 on GPIO19/20 reads temperature and
  humidity while UART0 provisioning and the USB-C serial bridge still work.
- **Input, beep and LED:** GPIO5 `previous`, GPIO4 `next` and GPIO3 `home`
  report the right roles, EXT1 `ANY_LOW` wakes from all three buttons, and the
  GPIO45 buzzer and active-low GPIO6 LED pulses match `e1001.yaml`.
- **Sleep and rails:** measure deep-sleep current with the battery divider,
  GPIO38 microphone rail, LED, buzzer and UC8179 in sleep; verify the panel
  wakes and repaints without artefacts.
- **OTA and timing:** confirm sync, download, paint timing lines and the signed
  OTA update path on an E1001.

## Signing key and manifests

The private signing key stays outside the repository and the Paperboy server.
The operator tool is `server/cmd/ota-sign`:

```sh
GOTOOLCHAIN=go1.27.0 go run ./server/cmd/ota-sign keygen -out ~/.config/paperboy/ota-signing-key
GOTOOLCHAIN=go1.27.0 go run ./server/cmd/ota-sign sign -key ~/.config/paperboy/ota-signing-key -image bin/firmware/sticky-idf-v0.5.8.bin
scripts/sign-idf-firmware.sh <firmware-dir> ~/.config/paperboy/ota-signing-key
```

The public keys are pinned in `src/core/ota_keys.h`. The first operator key id
is `bdd7adf57c8b93ab`. See [Releases and downloads](../../docs/releases.md#signing-own-firmware-images)
for key storage, the GitHub Actions secret, rotation and revocation.
