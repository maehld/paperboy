# Spike: own ESP-IDF firmware for the Sticky

- Branches: `spike/idf-sticky` (Sticky), `spike/idf-e1001` (#759) and
  `spike/idf-e1003` (#760); not for `main` as is
- Date: 2026-12-20
- Answers: issue #754
- Follows: the deferred broad spike in issue #135, limited to the reTerminal Sticky
- Status: complete. The Sticky spike ran on one unit and is restored to ESPHome
  2.17.0 on the productive instance. The verdict is an own ESP-IDF firmware family.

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
  version in NVS, restarts into the new slot and confirms only after its basic
  health check. The `sticky-broken` environment fails before confirmation to test
  rollback; the old image writes `firmware update to <version> failed` to its log
  ring for the next sync. The verification decision is plain SHA-256/ESP image
  validation plus the existing MD5 offer, without Ed25519 because the spike has no
  key management. The device protocol does not change.

Build and test commands are in `firmware/idf/README.md`. All four environments
compile with the pin in `platformio.ini`:

| Environment | RAM | Flash image | Result |
|---|---|---|---|
| `sticky` | 41,572 B (12.7 %) | 1,151,545 B | builds |
| `sticky-raw` | 41,572 B (12.7 %) | 1,150,997 B | builds |
| `sticky-selftest` | 18,800 B (5.7 %) | 362,213 B | builds |
| `sticky-broken` | 17,920 B (5.5 %) | 231,793 B | builds |

The firmware sources under `src/` total 4,578 lines; the vendored Seeed
driver and header files are 5,373 lines and are not maintained by Paperboy.

### Server change on the same spike branch

`writePageImage` serves `?format=gray4` next to `?format=qoi`, behind the same device
key. The body is row-major 2 bpp gray4, four pixels per byte MSB first, with the four
levels 0/1/2/3 for black/dark gray/light gray/white. An 800×480 page is exactly
96,000 bytes. The bytes stay in page orientation; the device applies its rotation.
PNG and QOI answers are unchanged. The sync answer also adds `expose: true` when it
serves the open expose overlay. The spike firmware uses the flag to route the overlay
through the mono partial path. Both server additions are spike-only; a winning raw
format would need an ADR 0072 successor and a firmware rollout.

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
  `firmware/idf/components/`. One documented local change fixes the software
  framebuffer coordinates in `epaper_panel.c` per controller model. The MIT licence
  text is in `firmware/idf/THIRD_PARTY.md`.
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

## Other firmware survey

I read these projects on 2026-12-19 as behaviour references only. No code from them
was copied.

- **Tesserae device firmware** (`dmellok/tesserae-device-firmware`, commit `0b75050`,
  AGPL-3.0, ~58.6k lines in `src/`): one codebase drives 30+ boards. Board headers
  hold pins and panel data, and a driver vtable binds the panel. Its Sticky driver
  autodetects SSD1677 and SSD2677 and has measured partial refresh paths. The native
  partial takes ~620 ms. Short custom LUT pulses take ~250–320 ms. Those pulses can
  keep four gray levels, but they are not temperature compensated and can be uneven.
  Tesserae uses local overlay partials for tap echo, patches and touch UI. It also
  bit-bangs GT911 in an RTC wake stub to catch quick taps. It takes time from the
  HTTP `Date` header. It verifies Ed25519 OTA manifests with pinned Monocypher.
- **OpenDisplay Firmware_Unified** (`OpenDisplay/Firmware_Unified`, commit `136ac64`,
  GPL-3.0): one codebase shares ~80 % of protocol and state logic across ESP32, nRF
  and EFR32 targets. Panel capabilities, including rectangle partial support, are
  configuration. Its verification notes record partial refreshes that erase areas
  outside the rectangle on some panels. Host tests use ASan, UBSan and TSan.
- **FrameOS** (`FrameOS/frameos`, commit `e4faab1`, AGPL-3.0, ~81k lines in its ESP32
  tree): one ESP32-S3 image carries 120+ panel drivers and picks the panel at runtime.
  Board presets and waveform options live in configuration. Its on-device scene
  renderer and JavaScript runtime exceed Paperboy's thin-client model.

The AGPL/GPL licences forbid copying into Paperboy's MIT firmware. The measurements
and patterns are reference only. Tesserae names the MIT open-x4-epaper SDK as a source
for its SSD1677 pulse waveform. A later Paperboy implementation must trace every
source and licence itself.

## Reuse across the four display types

The Sticky spike has 4,578 own lines after the partial path. The reuse table was
estimated on the 4,124-line base before it; the estimates are not a refactored
layout.

| Part | Lines | Sticky/E1001/E1003 | LCD2004 |
|---|---:|---:|---:|
| `proto.cpp/h` – protocol, RTC queue, log ring, session, JSON | 843 | ~95–100 % | ~95 % |
| `net.cpp/h` – Wi-Fi, HTTP, TLS, SNTP | 442 | ~100 % | ~100 % |
| `provision.cpp/h` – serial NVS provisioning | 302 | ~100 % | ~100 % |
| `ota.cpp/h` – OTA, NVS pending, rollback | 254 | ~80–90 % | ~80–90 % |
| `font5x7.h` + `version.h` | 129 | 100 % | 100 % |
| `main.cpp` – cycle, sync, retry, sleep | 734 | ~65–75 % | ~35–45 % |
| `display.cpp/h` – QOI, rotation, diagnostics, panel | 573 | ~45–55 % | ~20 % |
| `board.cpp/h` – pins, wake, buttons, power, buzzer | 458 | ~35–50 % | ~40 % |
| `touch.cpp/h` – GT911, tap and swipe | 247 | ~55–65 % (Sticky/E1003) | 0 % |
| `sensors.cpp/h` – BQ27220, SHT40, ADC, charger | 142 | ~40–60 % (SHT4x shared) | 0 % |

- **Shared core for all four:** about 1,900–2,200 lines, or 45–55 %, carry protocol,
  network, provisioning, OTA, logging and basic UI helpers.
- **Image displays:** after a split into common, board and panel-driver layers,
  roughly 60–70 % of the app code is reusable between Sticky, E1001 and E1003.
- **New work per image display:** a board header of ~100–200 lines, a sensor and
  charger adapter of ~60–150 lines, and a panel driver. `seeed_epaper` already carries
  UC8179 for E1001 and SSD1677/SSD2677 for Sticky. `gt911` serves Sticky and E1003.
  The IT8951 driver for E1003 is missing and is the largest new piece (~600–1,000
  lines).
- **LCD2004:** the protocol, network, provisioning and OTA core stays. The image path
  disappears, and a text poll, scroll engine and HD44780/PCF8574 output take its place.
  Reuse is roughly 45–55 %.
- **Rough family size:** Sticky plus E1001, E1003 and LCD2004 would land near
  7.5k–9.5k own lines plus panel drivers. Tesserae has ~58.6k lines for 30+ boards
  and FrameOS ~81k lines, with larger feature sets.

## Measurements

The ESPHome column uses the existing notes in `firmware/esphome/README.md` and ADR
0072, plus the productive instance log of `sticky-dominik` with ESPHome 2.17.0 on real
pages. The exact three spike pages were not measured on ESPHome because the unit
returned to production. The own column comes from one Sticky, test instance and plan
`spike`.

On ESPHome, `timing image` ends after the download and `timing paint` includes decode
plus refresh. On the spike, `timing image` includes download, decode and rotation and
`timing paint` is the panel refresh only. Compare the totals or account for this
difference.

| Metric | ESPHome 2.16.x–2.17.0 | own firmware | Note |
|---|---|---|---|
| Wake to first painted pixel (changed) | about 3.7 s | 4.35 s QOI, 4.09–4.21 s raw | button wake, battery |
| — boot | 228 ms | 0.87–0.92 s | `timing boot` after init |
| — Wi-Fi | 1.2 s | 1.19–1.32 s | `timing wifi` |
| — sync | 0.1 s; 0.11–0.21 s on production | 0.07–0.25 s | `timing sync` |
| — image (QOI) | 0.07–0.11 s; 0.10–0.21 s on production | text 0.37–0.56 s, artwork 1.03–1.10 s, ramp 0.56–0.59 s | own includes decode and rotation |
| — image (raw gray4) | not available | text 0.25–0.30 s, artwork 0.51 s, ramp 0.47 s | 96,000 bytes, no decode |
| — paint | 2.0 s; 1.62–1.64 s on production | 1.46–1.47 s | own panel refresh only |
| Unchanged page | no download, no paint | no download, no paint | `timing unchanged`, 5–7 ms |
| Gray ramp | clean four levels | clean four levels | operator visual check, no dither |
| Ghosting and partial update | full refresh; partial not used for pages | expose partials: 44–101 ms image, 487–558 ms paint; full mono open 708 ms image, 1,809 ms paint | operator checked edges; 20-partial hygiene not run |
| Buttons: wake, hold, IDs, retry | works | works | all three wake roles, expose and page keys; no retry fault test |
| Touch: tap, swipe, transform | works | works | taps, tile selection, swipe left and right |
| Battery and sensors | BQ27220, STAT, SHT40 | BQ27220, STAT, SHT40 | 21.97 °C, 41.6 %, charging and idle verified |
| `power` detect | GPIO9, mains/battery | GPIO9, mains/battery | USB and battery verified |
| Deep-sleep current | pending | not measured | no ammeter |
| Battery run | pending | 22 h 45 min tested | 99 % to 92 %, 4.11 V to 4.00 V, 685.5 mAh |
| Battery rate | pending | ~2.4 mAh/h, ~7.5 %/day | full redraw every ~4:57, ~12–13 days rough estimate |
| OTA good update | about 16 s; 2.16.1 to 2.17.0 in ~14 s to reset and ~20 s to sync | about 20 s | no USB; ESPHome on productive instance, own logs `ok` |
| OTA broken rollback and next `log` | untested | verified | 3 attempts, each logged `failed`, then withheld |
| Binary and free heap | 1,090,107 B app | 1,151,545 B app, 41,572 B static RAM | own is +5.6 % flash |
| Build time and toolchain weight | not re-measured | 105–118 s per env, 13–31 s incremental | toolchain cache 5.8 GB vs 1.9 GB |
| Lines of firmware code | 3,076 (YAML/C++) | 4,578 own + 122 config + 5,373 vendor | raw line counts |

## Hardware runs and checks

Completed on one Sticky with the test instance on `10.1.1.2:8091`, plan `spike`, and
the productive instance on `10.1.1.2:8090`:

- USB bring-up, serial provisioning and all three test pages.
- Buttons: short and long next/previous, home, expose open and confirm.
- Deep-sleep wake from all three buttons and timer wakes over many hours.
- Touch: taps, tile selection and swipes left and right.
- Sensors, battery, charging state and power-source detection on USB and battery.
- QOI and raw gray4 paths on the same three pages.
- OTA good updates to `0.2.0`, `0.2.2` and `0.3.0`, plus a three-attempt broken rollback.
- Battery run from 19.12. 01:45 to 20.12. 00:30, with 273 timer redraws.
- Partial expose run on `0.3.0`: mono overlay open and repeated selection moves.
- USB restore to ESPHome `2.16.1` with the factory image built with ESPHome `2026.11.1`.
- ESPHome OTA update `2.16.1` to `2.17.0` from the productive instance in about 20 s.
- Production logs for ESPHome `2.17.0`: image 97–210 ms, sync 106–209 ms, paint 1.617–1.639 s.

Checks not done before restore:

1. **Hygiene and ghosting:** repeat the expose selection past 20 partials to trigger
   the full mono refresh. The first run looked clean, but the trigger was not run.
2. **Exact ESPHome same-page baseline:** the Sticky returned to production after the
   restore. The ESPHome numbers come from the firmware README and production logs.
3. **Deep-sleep current:** measure with a meter if one becomes available.

The restore is complete: the Sticky runs ESPHome `2.17.0` on the productive instance.
The E1001 and E1003 spike branches compiled but never flashed a unit.

## Verdict

The operator rejects staying on ESPHome. The decision is an own ESP-IDF firmware
family with a shared core for Sticky, E1001 and E1003. The Sticky spike proves the
core path, OTA rollback, input, sensors and sleep on real hardware. Raw frames cut
the image step but change the full wake only by ~0.2–0.5 s. The gray4 QOI path stays
the default.

The mono partial overlay works for the expose view. Repeated selection moves take
44–101 ms for image and 487–558 ms for paint. The total is about 0.55–0.65 s instead
of ~1.5 s for a full gray4 refresh. The first full mono open takes 708 ms image and
1.809 s paint. The operator checked the edges and saw no visible seams. The 20-partial
hygiene trigger and long-term ghosting remain open.

Reuse makes the family practical. The shared core is ~45–55 % today and ~60–70 % of
app code across the three image displays after a board and driver split. E1001 comes
next because `uc8179.c` and the gray4 panel format are already present. E1003 follows
as a larger step for IT8951, 16 grays and partial overlays. LCD2004 stays last or on
ESPHome during the transition.

That outcome needs an ADR. It supersedes ADR 0041 and amends ADR 0043, ADR 0051 and
ADR 0072 if raw frames stay. Production work also includes captive portal, web UI,
Improv, device settings, signed OTA and CI. The partial experiment comes first.

## Open points

- **Partial updates:** the mono overlay path uses the Seeed partial refresh and ran
  on the Sticky. The 20-partial hygiene trigger was not run before restore. A fast LUT
  pulse needs an independent implementation and licence review. Normal pages still
  use full gray4 refresh.
- **Started family work:** the E1001 (#759) and E1003 (#760) spikes have compiling
  ports on `spike/idf-e1001` and `spike/idf-e1003`. Both have only build checks and
  no hardware verification.
- **Ghosting:** define a hygiene rule after N partial updates. Tesserae uses 8 for
  E1003 rectangles and full refreshes after its partial counter. Measure Sticky too.
- **Touch wake:** Tesserae bit-bangs GT911 in an RTC wake stub to catch quick taps.
  Our firmware wakes only from buttons today. Add this for Sticky and E1003.
- **Waveform temperature:** the vendored Seeed SSD1677 driver writes fixed `0x67 00`
  and ignores the SHT40 value. Tesserae uses temperature buckets for SSD2677 and
  measured the compensation per glass. Verify both Sticky controllers.
- **Late hardware:** Tesserae reports later Sticky units with SSD2677. Our vendored
  Seeed component supports both, but measured partial and waveform data exist for
  SSD1677 only. Test an SSD2677 unit if one is available.
- **GT911 rate:** the vendored component runs I2C0 at 400 kHz where ESPHome uses
  100 kHz. Touch worked in the spike, but long-term reliability needs a check.
- **Production features:** captive portal, Improv, web UI, device settings and
  diagnostics are missing. Price them in the firmware ADR.
- **Signed OTA:** the spike uses MD5 plus ESP-IDF image SHA-256. Tesserae shows
  Ed25519 manifests are practical, but key management is new work.
- **Build weight:** local PlatformIO builds need 5.8 GB of cache and ~2 min per env
  from scratch. CI time and matrix cost are not measured yet.
- **Setup state:** an unprovisioned device stays awake for serial provisioning. This
  is a bring-up choice, not a production battery behaviour.
- **Reuse first:** split common, board and panel-driver layers before porting E1001.
  Measure the real reuse instead of keeping the estimate above.
