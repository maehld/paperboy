# Spike: own ESP-IDF firmware for the Sticky

- Branch: `spike/idf-sticky` (not for `main` as is)
- Date: 2026-12-18
- Follows: the deferred broad spike in issue #135, limited to the reTerminal Sticky
- Status: implementation and build checks complete; hardware measurements and the
  verdict are open because no Sticky unit was attached to the development machine

## Question

Can a small own ESP-IDF firmware for the Sticky match or beat the current ESPHome
firmware at a maintenance cost one person can carry? The spike produces numbers
and a verdict, and it may end with "stay on ESPHome".

It compares the ESPHome Sticky firmware and the spike on the same pages, plan and
server:

| Area | Metric or check |
|---|---|
| Wake to painted page | boot, Wi-Fi, sync, image and paint with changed and unchanged pages |
| Panel | 800×480 SSD1677, four gray levels at 2 bpp, clean gray ramp, no 2×2 dither |
| Frame path | QOI as today against a raw 2 bpp gray4 frame (96 KiB) for download time |
| Input | buttons GPIO4/5/6 with `hold_ms`, EXT1 wake, event IDs and retry; GT911 taps and swipes |
| Power | BQ27220, BQ25616 charge enable and `STAT`, SHT40, `power` and deep-sleep current |
| Sleep and battery | deep sleep and EXT1 wake, battery over 24 h on the same plan |
| OTA | offer from sync, A/B slots, verification, broken image rollback and good image again |
| Cost | binary and RAM use, lines of code, build time and toolchain weight in CI |

## What the spike builds

### Firmware under `firmware/idf/` on `spike/idf-sticky`

The project is an ESP-IDF 5.5.3 project through PlatformIO (`espressif32 @ 6.13.0`)
for the Sticky only. It has no ESPHome dependency.

- **Board header and power:** `src/board.h` holds pins, geometry, the `sticky`
  hardware name and the compiled rotation 180. The power latch GPIO45/46 and the
  active-low BQ25616 charge enable GPIO39 are driven and held through deep sleep.
  Buttons wake with EXT1 `ANY_LOW` on GPIO4/5/6; the firmware measures `hold_ms`
  until release or five seconds.
- **Provisioning:** Wi-Fi, Paperboy URL and device key live in NVS. A UART0 line
  CLI sets Wi-Fi and URL during the spike (`wifi`, `url`, `show`, `clear`). There is
  no captive portal, Improv or web UI.
- **Cycle and protocol:** register, sync, register retry on 401, unchanged check,
  QOI or raw gray4 download, and paint. Timing lines use the ESPHome format. The
  event queue and the 24 × 80 log ring live in RTC memory. One-shot wake, listen
  window, mains mode and deep sleep are included. Swipes travel in the top-level
  `swipes` list (ADR 0227).
- **Panel and frame path:** the vendored Seeed `seeed_epaper` component drives the
  SSD1677 gray4 panel on SPI2 at 10 MHz. `sticky` asks for `?format=qoi`; `sticky-raw`
  asks for `?format=gray4` and rotates the 96,000-byte frame into the PSRAM panel
  buffer without QOI decoding. The 180° convention follows Seeed's dashboard example
  with `mirror_x = true`. The QOI decoder uses the same thresholds as `paperboy.h`.
- **Selftest:** `sticky-selftest` paints color bars and a four-level gray ramp with a
  ghosting pattern, without networking.
- **Input and sensors:** GT911 touch uses the measured Sticky transform and the tap
  and swipe rules of ADR 0227. The BQ27220 gauge, BQ25616 `STAT`, SHT40 room sensor
  and GPIO9 USB-power ADC report the existing sync fields and readings.
- **OTA:** `partitions.csv` defines two 4 MB app slots and the ESP-IDF rollback flag.
  The device verifies the offer MD5 over the streamed image and the ESP-IDF app
  validation (magic and appended SHA-256) in `esp_ota_end`. It stores the pending
  version in RTC memory, restarts into the new slot and confirms only after its basic
  health check. The `sticky-broken` environment fails before confirmation to test
  rollback; the old image writes `firmware update to <version> failed` to its log
  ring for the next sync. The verification decision is plain SHA-256/ESP image
  validation plus the existing MD5 offer, without Ed25519 because the spike has no
  key management. The device protocol does not change.

Build and test commands are in `firmware/idf/README.md`. All four environments
compile with the pin in `platformio.ini`:

| Environment | RAM | Flash image | Result |
|---|---|---|---|
| `sticky` | 41,212 B (12.6 %) | 1,142,525 B | builds |
| `sticky-raw` | 41,212 B (12.6 %) | 1,141,613 B | builds |
| `sticky-selftest` | 18,472 B (5.6 %) | 361,897 B | builds |
| `sticky-broken` | 17,600 B (5.4 %) | 231,697 B | builds |

The firmware sources under `src/` total 4,070 lines; the vendored Seeed
driver and header files are 5,350 lines and are not maintained by Paperboy.

### Server change on the same spike branch

`writePageImage` serves `?format=gray4` next to `?format=qoi`, behind the same device
key. The body is row-major 2 bpp gray4, four pixels per byte MSB first, with the four
levels 0/1/2/3 for black/dark gray/light gray/white. An 800×480 page is exactly
96,000 bytes. The bytes stay in page orientation; the device applies its rotation.
PNG and QOI answers are unchanged. This experiment is spike-only and changes no ADR
yet; a winning raw format would need an ADR 0072 successor and a firmware rollout.

### Test pages

The fixed set is the text-heavy example `examples/pages/uebersicht.sticky.yaml`, the
artwork and dither example `examples/pages/pokemon.yaml`, and the selftest pass 2
four-level ramp. The selftest ramp is the panel reference; the two server pages
cover the frame path and refresh timing on the same plan.

## Sources and licences

- Seeed Studio `OSHW-reTerminal-Sticky`, repository
  `https://github.com/Seeed-Projects/OSHW-reTerminal-Sticky.git`, commit
  `53b67d8536bb187f5a456912ef1a6912155e01d3`, MIT licence. The vendored files are the
  `seeed_epaper`, `gt911`, `bq27220` and `debug_logging` components under
  `firmware/idf/components/`. Their files stay unchanged. The MIT licence text is in
  `firmware/idf/THIRD_PARTY.md`.
- Adapted functions and their source files are listed in
  `firmware/idf/THIRD_PARTY.md`: display rotation and panel init from
  `sticky_display.cpp`, touch transform from `sticky_touch.cpp`, power and buzzer
  structure from `sticky_power.cpp` and `sticky_buzzer.cpp`, and pins from
  `pin_config.h`. The SHT40 formula and BQ27220 scaling follow the Seeed examples and
  Paperboy's `sticky.yaml`.
- Paperboy's own `firmware/esphome/paperboy.h` supplies the plain C++ protocol
  helpers. They were ported to ESP-IDF without ESPHome types; the UI helpers and
  ESPHome-specific display code were dropped. `firmware/esphome/sticky.yaml`,
  `common.yaml` and the README were read as behaviour references; no ESPHome GPL code
  was copied.
- `src/font5x7.h` is new for the spike and contains no third-party font data.

## Measurements

The ESPHome numbers come from the existing firmware notes in
`firmware/esphome/README.md` and ADR 0072. The spike column is filled on real Sticky
units with the same pages, plan and server. On ESPHome, `timing image` ends after the
download and `timing paint` includes decode plus refresh. On the spike, `timing image`
includes download, decode and rotation and `timing paint` is the panel refresh only.
Compare the total or read both boundaries with this difference in mind.

| Metric | ESPHome 2.16.x | own firmware | Note |
|---|---|---|---|
| Wake to first painted pixel (changed) | about 3.7 s | pending | button wake |
| — boot | 228 ms | pending | `timing boot` |
| — Wi-Fi | 1.2 s | pending | `timing wifi` |
| — sync | 0.1 s | pending | `timing sync` |
| — image (QOI) | 0.07–0.11 s | pending | `timing image`, download and decode |
| — image (raw gray4) | not available | pending | 96,000 bytes, no QOI decode |
| — paint | 2.0 s | pending | physical panel refresh |
| Unchanged page | no download, no paint | pending | `timing unchanged` |
| Gray ramp | clean four levels | pending | photo and SHT40 temperature note |
| Ghosting and partial update | full refresh; partial not used for pages | pending | selftest passes |
| Buttons: wake, hold, IDs, retry | works | pending | real button press and failed sync |
| Touch: tap, swipe, transform | works | pending | corners and expose-view swipe |
| Battery and sensors | BQ27220, STAT, SHT40 | pending | compare sync body |
| `power` detect | GPIO9, mains/battery | pending | USB and battery |
| Deep-sleep current | pending | pending | if measurable |
| Battery over 24 h | pending | pending | same plan |
| OTA good update | about 16 s | pending | without USB |
| OTA broken rollback and next `log` | untested | pending | `sticky-broken` then good image |
| Binary and free heap | ESPHome app | 1.14 MB app, RAM table above | boot log and `idf.py size` |
| Build time and toolchain weight in CI | ESPHome + ESP-IDF | pending | measure cold and warm builds |
| Lines of firmware code | about 2.1 k | 4,070 plus 5,350 vendor lines | maintenance cost |

## Hardware checks still open

No Sticky unit was connected to the machine that prepared this branch. These steps
need real hardware before the verdict:

1. **P0 baseline:** record the current ESPHome Sticky `timing` lines for a changed and
   an unchanged wake, battery per wake, and deep-sleep current on the same plan.
2. **P1/P2 bring-up:** flash `sticky-selftest` over USB-C, provision Wi-Fi and URL
   over serial, then flash `sticky` and verify a real page, buttons, touch, sensors
   and deep sleep. Take photos of the selftest ramp and the ESPHome page.
3. **P3 frame path:** measure `sticky` (QOI) and `sticky-raw` (`?format=gray4`) on the
   same pages and plan. Compare image time, bytes and paint output.
4. **P4 OTA:** place `sticky-broken` in the instance firmware directory, verify the
   rollback and the failure line in the next sync `log`, then offer a good higher
   version and verify the update without USB.
5. **P5 verdict:** fill the table, measure battery over 24 h and build cost, and
   restore all four Sticky units to the working ESPHome firmware.

## Verdict

Open until the hardware checks above produce numbers. The branch builds and passes
the server tests, but build results are not a verdict on wake time, panel quality,
battery life or OTA rollback. The decision needs one outcome:

- **Stay on ESPHome:** no firmware takeover. The spike numbers must show no material
  gain in wake time, panel quality or maintainability.
- **Own Sticky panel and input code as an ESPHome component:** keep the shared cycle
  and only replace the Sticky hardware parts if the spike isolates a driver problem.
- **Move to own ESP-IDF firmware:** only if the measured wake, panel, OTA and battery
  results beat ESPHome enough to justify the additional code, toolchain and proof
  work. That outcome needs an ADR that supersedes ADR 0041 and amends ADR 0043 and,
  if raw frames win, ADR 0072. E1001, E1003 and LCD2004 stay separate decisions; no
  E1001, E1003 or LCD2004 port is part of this spike.

## Open points

- The vendored Seeed SSD1677 gray4 driver writes fixed temperature compensation
  (`0x67 0x00`); the SHT40 value is passed to the component but that backend does not
  use it. Verify the waveform temperature and quality on hardware.
- The GT911 component runs I2C0 at 400 kHz where the ESPHome Sticky uses 100 kHz.
  Check touch reliability before trusting the rate.
- No captive portal, Improv, web UI or device settings UI exists; production cost
  includes those axes if the own firmware wins.
- Touch does not wake from deep sleep. A production firmware may need it for the
  expose view and menu.
- Ed25519 over the OTA descriptor would add key management. The spike uses MD5 plus
  the ESP-IDF image SHA-256 only.
- Tools and builds on Python 3.14 needed extra IDF Python packages in the local
  PlatformIO environment; CI cost needs a clean measurement on the supported matrix.
- An unprovisioned device stays awake for serial provisioning. This is a bring-up
  choice and would not be acceptable battery behaviour in production.
