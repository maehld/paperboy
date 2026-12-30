# Paperboy firmware on ESPHome

Firmware for the Seeed reTerminal **Sticky**, **E1001** and **E1003**
([ADR 0041](../../docs/adr/0041-esphome-firmware.md)) and for the legacy HD44780 **text display** image `lcd2004` ([ADR 0044](../../docs/adr/0044-text-displays-on-the-device-api.md), [ADR 0283](../../docs/adr/0283-name-the-diy-text-board-and-configure-its-i2c-bus.md)). It speaks
Paperboy's device API ([ADR 0042](../../docs/adr/0042-device-protocol.md)); one image per hardware type serves every
installation, nothing installation-specific is compiled in.

| File | Content |
|---|---|
| `common.yaml` | Shared cycle and device API (register, sync, download, beep and blink, sleep), included as a package |
| `paperboy.h` | C++ helpers: sync body with the readings, event queue and log ring, RTC state, the SHT4x read, gray-level mapping, dithering (mono fallback), text rows, the scroll engine and HD44780 character mapping |
| `sticky.yaml` | reTerminal Sticky: pins, gray4 panel, touch, BQ27220 fuel gauge, SHT40, buzzer, beep and blink scripts |
| `e1001.yaml` | reTerminal E1001: pins, four-level UC8179 panel via `uc8179_gray4`, ADC battery, SHT4x on GPIO19/20, buzzer, green LED, beep and blink scripts |
| `e1003.yaml` | reTerminal E1003: pins, 16-level IT8951 panel, GT911 touch, ADC battery, SHT4x, deep-sleep pin holds, buzzer, green LED, beep and blink scripts |
| `text-common.yaml` | Shared cycle of text displays: register, sync, text poll at the plan's `refresh_s`, no sleep; scrolling boxes move on the `step_ms` of the sync answer, horizontally, vertically or both ([ADR 0118](../../docs/adr/0118-text-boxes-and-overflow.md)); the hardware file supplies the beep and blink scripts |
| `lcd2004.yaml` | Legacy ESPHome image of the DIY ESP32 board with a 20×4 HD44780 LCD behind a PCF8574 (I²C 0x27, SDA GPIO21, SCL GPIO22); prints every row through `pb_row`, so every scrolling box shows its window; a blink flashes the backlight; the own ESP-IDF image is `esp32-lcd2004` ([ADR 0283](../../docs/adr/0283-name-the-diy-text-board-and-configure-its-i2c-bus.md)) |
| `fonts/` | Go Mono Bold as a subset, the face of the logo's wordmark and the firmware version ([ADR 0098](../../docs/adr/0098-the-device-shows-the-lockup-and-its-version.md)), with its licence |
| `build.ps1` | Builds one hardware type with the pinned ESPHome version, optionally publishes it to an instance |

## Cycle

| Step | Request | Notes |
|---|---|---|
| Power-on | none | the lockup of the logo and the firmware version in the middle of the panel for 5 s ([ADR 0095](../../docs/adr/0095-the-logo-on-pages-and-devices.md), [0098](../../docs/adr/0098-the-device-shows-the-lockup-and-its-version.md)); a timer or button wake gets no splash, so a page change stays as fast as it is |
| First contact | `POST /api/device/register` with `mac`, `hardware`, `family: esphome` and `firmware` | the key is kept in flash; `403` shows "Paperboy does not know this display" with the MAC and the claim route |
| Every wake | `POST /api/device/sync` with `reason`, `events`, `shown`, `battery`, `readings`, `rssi`, `power`, `log` | `401` drops the key, registers again and repeats the sync; a failed request keeps the event queue and is retried up to three times ([ADR 0064](../../docs/adr/0064-device-protocol-v4.md)) |
| Room sensor | one SHT4x measurement per wake, before the sync | the firmware sends `temperature` and `humidity` in `readings`; a failed read sends no value, so the last one stays ([ADR 0134](../../docs/adr/0134-readings-from-the-device.md)) |
| No key | `POST /api/device/register` is retried three times as well | without a key and with an unreachable server the device shows the setup screen with its address and the URL it has, instead of sleeping silently |
| Setup retry | while the setup screen is up | the register repeats every 15 seconds for 15 minutes, so a claim or a pairing in the editor reaches the display without a reset. Then the screen says `Retrying in 5 minutes` and the register repeats on a five-minute wake. An unchanged setup text does not repaint |
| Pairing needed | the register answers `403` with a `code` ([ADR 0109](../../docs/adr/0109-pair-a-display.md)) | the panel shows `Pairing code` and the code instead of the setup instructions; the operator enters it in the device editor, and the next retry takes the key. A repeated identical code does not repaint |
| Unchanged content | `image.hash` equals the hash on the panel | no download, no paint |
| Firmware offer | `firmware` in the sync answer ([ADR 0043](../../docs/adr/0043-firmware-distribution.md)) | the panel shows the update screen — the lockup, the new version and *Installing update…* — flash `<Paperboy URL><path>` with its MD5 and reboot; a failure is reported in the next sync's `log` |
| Changed content | `GET <Paperboy URL><image.path>?format=qoi` with the device key ([ADR 0097](../../docs/adr/0097-page-downloads-take-the-device-key.md)) | QOI, decoded into the panel buffer and painted with the panel's gray mapping ([ADR 0072](../../docs/adr/0072-pages-as-qoi.md)); an E1003 open expose view receives up to two `patches` instead and falls back to `image` ([ADR 0229](../../docs/adr/0229-partial-overlay-updates-on-the-e1003.md)) |
| After painting | the shown hash is stored only now, and input that arrived meanwhile is sent in one more sync | a confirmation screen can only be confirmed after the panel really shows it |
| Beep / Blink | `beep: true` and `blink: true` in the sync answer ([ADR 0131](../../docs/adr/0131-a-plan-rule-alerts-the-device.md)) | runs the matching script after the paint, also when the content did not change; the beep is a triple tone of 90 ms with 70 ms gaps; the cycle waits for the signal before it sleeps; the Sticky beeps, the E1001 and E1003 beep and blink, the LCD2004 blinks its backlight; a repeated signal arrives on every timed refresh |
| Settle | presses that arrived during a paint wait 150 ms before that follow-up sync | a burst of presses becomes one sync instead of two cycles (issue #136) |
| Sleep | stay awake `listen_s`, then deep sleep for `refresh_s` or a one-shot `wake` | wake on any button (EXT1) |
| Mains power | the sync answers `sleep: false` ([ADR 0051](../../docs/adr/0051-power-source-refresh-policy.md)) | stay awake with Wi-Fi up, sync again after `refresh_s` as a `timer` wake; input syncs at once |

Every step of a cycle is logged with its time:
`timing boot: 412 ms (+0)`, then `wifi`, `sync`, `image` (download and decode)
and `paint` (panel done), each with the milliseconds since boot and the delta
to the line before. A button press wakes the chip from deep sleep, so these
numbers start at the press and show where a page change spends its time;
`unchanged` replaces `image`/`paint` when the hash still matches the panel.
The same lines go into the log ring and reach Paperboy with the next sync
([ADR 0171](../../docs/adr/0171-a-ring-buffer-of-device-log-lines.md)).

Measured on the Sticky (firmware 2.1.0, 2026-11-08): boot 228 ms, Wi-Fi 4.0 s,
sync 0.2 s, image 2.6 s, paint 2.1 s — about 4.9 s per page change. Wi-Fi and
image dominated. A plain GET of the same page took 34–61 ms while the same bytes
through `online_image` took 2.6 s whatever their size, and QOI through it still
took 2.26 s: the per-pixel work of ESPHome's decoders was the cost, not the
transfer or the format (the frame is always 800×480). The firmware therefore
fetches the page itself (`http_request.get` into its QOI buffer in PSRAM) and
decodes it into the panel buffer with `pb_paint_qoi_gray4`/`pb_paint_qoi_dithered`
([ADR 0072](../../docs/adr/0072-pages-as-qoi.md), [0088](../../docs/adr/0088-pages-that-do-not-fit-the-buffer.md)); `online_image` and its 384 KB image buffer are gone. Together with
`fast_connect` (saves BSSID and channel, no scan before every wake) a page
change is now: Wi-Fi 1.2 s, sync 0.1 s, image 0.07–0.11 s, paint 2.0 s — 3.7 s
from a battery wake instead of 9.5 s, and the panel refresh is 90 % of it. The
page travels as QOI, 22–50 KB for a four-level 800×480 page.

The buffer is a compile-time constant, 512 KiB for the 800×480 panels and 1 MiB
for the E1003 (`qoi_buffer` in the hardware file), since the firmware reads the
answer into it before painting. ESPHome allocates the whole size before it reads
a byte, so a larger buffer costs memory on every download, not only for a large
page; on the E1003 both the buffer and the copy live in PSRAM. A page of
Paperboy's palette costs at most one QOI byte per pixel, so even an 800×480 page
of alternating black and white (the worst case, measured 384 KB) fits; Paperboy
keeps its own `qoiLimit` in step and only has to simplify a page for a display
with many more pixels ([ADR 0088](../../docs/adr/0088-pages-that-do-not-fit-the-buffer.md)). The E1003's 1872×1404 page can reach about
2.6 MB, which exceeds the buffer; the server simplifies such a page instead of
sending one the device would truncate ([ADR 0088](../../docs/adr/0088-pages-that-do-not-fit-the-buffer.md), [0104](../../docs/adr/0104-runtime-stats-in-the-web-ui.md)). The response is moved into `pb_page_qoi`
(`std::move(body)`), which keeps the peak at twice the buffer: the raw read
buffer plus the string.

Only one cycle runs at a time. A second trigger — the flash-restored Paperboy
URL at boot used to start one while `on_boot` was already running the cycle —
is dropped with `a cycle is already running, keeping its page`. Otherwise the
second sync moves Paperboy's page cursor (with `on_refresh: cycle` in the
plan) while the first image is still downloading, and the panel never shows
that page.

The firmware reports its power source in every sync ([ADR 0051](../../docs/adr/0051-power-source-refresh-policy.md)). The Sticky
measures USB power on GPIO9 (`PWR_IN_VOLT`, 5.1k/5.1k divider: about 2.5 V
with USB) and reports `mains` above 1.5 V at the pin; the E1001 has no pin that
sees USB power and always reports `battery`, so an E1001 on a charger needs
`power: mains` in `paperboy.yaml`. The first E1003 image does the same: its
SY6974B charger could report the cable over I2C, but the firmware does not read
it yet, so an E1003 on a charger also needs `power: mains`. Text displays report
`mains`.

Buttons are sent by role. Sticky: **down = `next`, up = `previous`, ok =
`home`**. E1001 from left to right: **`previous`, `next`, `home` (green)**.
E1003: **left white = `previous`, right white = `next`, green = `home`**.
Every event carries a monotonically increasing `id` and stays in an RTC queue
until Paperboy confirms the sync ([ADR 0064](../../docs/adr/0064-device-protocol-v4.md)), so a retry is applied exactly
once. The queue is appended to while a request is in flight, and only the
events that request carried are dropped from the answer — a press made during
the sync is not swallowed (issue #136). A press is queued when the button is
released or after five seconds while it is held, with the measured `hold_ms`
([ADR 0172](../../docs/adr/0172-the-firmware-measures-a-press-for-five-seconds.md)).
Paperboy decides what counts as a long press ([ADR 0067](../../docs/adr/0067-buttons-and-the-menu.md)). The touch digitiser reports a continuous stream of points: `on_touch` starts a contact with `pb_touch`, `on_update` feeds movement to `pb_touch_update`, and `on_release` queues exactly one event. A short contact without movement is a tap and sends the existing `touch` event. A horizontal movement above the threshold sends a swipe left or right in the separate `swipes` list ([ADR 0227](../../docs/adr/0227-swipe-gestures-on-the-expose-view.md)). A deliberate second tap is not swallowed; Paperboy logs each touch and swipe. A failed download, sync or
Wi-Fi connection is kept in RTC memory and reported in the next sync's `log`.
After power-on the device stays awake 3 minutes so its web UI can be used; a
limit of 120 s after the last input forces deep sleep otherwise.

## Rotation

A page is composed in the display type's orientation, while the ePaper buffers
are landscape and the firmware is built for one mounting. The sync carries
`rotation` (0, 90, 180 or 270 degrees, omitted when 0, [ADR 0102](../../docs/adr/0102-rotate-pages-onto-the-panel.md)): the relative
turn on top of the compiled orientation. The display lambda calls
`pb_rotate_display` with the compiled value (`180` for the Sticky, `0` for the
E1001 and E1003) before every paint, because the display component starts from
the compiled rotation after each wake and the firmware deep-sleeps.

The touch transform is measured in the compiled orientation, so `pb_touch` and
`pb_touch_update` turn every point by the same relative rotation into page
coordinates before the release decides between tap and swipe. The Sticky passes
the panel's native dimensions to them. The E1003's GT911 uses no transform and
currently assumes rotation 0. The splash and setup screens appear before the
first sync and stay in the compiled orientation. A QOI whose dimensions do not match the rotated display is refused
with a note (`pb_qoi_fits`) instead of being clipped over the previous picture.

## TLS and the clock

An `https://` Paperboy URL is verified against the ESP-IDF CA bundle, the
Mozilla roots that include the Let's Encrypt ones ([ADR 0108](../../docs/adr/0108-verify-the-tls-certificate.md)); `http://` in the
LAN is unaffected, because `verify_ssl` only applies to `https://` requests.
The bundle comes with ESP-IDF, so no certificate file sits in the repository.

Verification compares the certificate's validity with the system clock, and the
device has none after a power-on:

- `time:` with the SNTP platform asks `pool.ntp.org` (substitution `ntp_server`,
  e.g. the router of a network that blocks the pool) and
  `time.cloudflare.com`. `wait_for_clock` waits up to 10 s for a plausible time
  before the first request, but only for an `https://` URL.
- Deep sleep keeps the RTC time, so a wake is already clocked.
  `pb_stop_sntp_if_clocked()` stops the poll ESPHome started during boot, which
  saves a name lookup and one NTP exchange per wake.
- The `time` of the sync answer sets the clock on every sync ([ADR 0042](../../docs/adr/0042-device-protocol.md)), so
  drift between cycles never accumulates.
- Without a clock the image firmware shows the setup screen with the reason,
  a text display prints `No clock for https / check NTP or use http`.

The page download and the firmware image use the same client, so both are
verified: the device key and the OTA image are authentic on a public proxy
([ADR 0097](../../docs/adr/0097-page-downloads-take-the-device-key.md), [0043](../../docs/adr/0043-firmware-distribution.md)).

## Settings on the device

| Setting | Source | Kept in |
|---|---|---|
| Wi-Fi | captive portal on the hotspot `paperboy-<id>`, or Improv over USB | flash (ESPHome) |
| Paperboy URL | device web UI `http://<device>/`, field "Paperboy URL" (`default_paperboy_url` can preset it); saving it starts the cycle at once | flash |
| Device key | `POST /api/device/register` by MAC | flash |
| NTP server | build substitution `ntp_server`, default `pool.ntp.org`; only used for an `https://` URL after a power-on | image |

While Wi-Fi or the Paperboy URL is missing, Paperboy does not know the MAC, or
the instance asks to pair the display,
the display shows instructions with the device's address and MAC, the lockup of
Paperboy's logo and the firmware version above them. It repeats the register
every 15 seconds for 15 minutes, then says `Retrying in 5 minutes` and repeats
it on a five-minute wake. The same screen appears when the URL is
set but no server answers there; it then also prints the URL the device has, so a
typo is visible without a serial log. A power-on shows the lockup and the version
alone for 5 s before the cycle starts ([ADR 0095](../../docs/adr/0095-the-logo-on-pages-and-devices.md), [0098](../../docs/adr/0098-the-device-shows-the-lockup-and-its-version.md)); the mark comes from
`pb_logo_ink` in `paperboy.h`, the same geometry the `logo` widget of the
built-in plugin draws, so no bitmap sits in flash. The wordmark and the version
use Go Mono Bold from `fonts/` (a subset, see [`fonts/README.md`](fonts/README.md))
because the face is not on Google Fonts. The splash drops the shown hash on
purpose: after a firmware update the RTC memory survives the reboot, and an
unchanged page must still repaint over the lockup.

## Text displays

`lcd2004` is the legacy hardware name of the DIY board; the own ESP-IDF image reports `esp32-lcd2004` ([ADR 0283](../../docs/adr/0283-name-the-diy-text-board-and-configure-its-i2c-bus.md)). It runs on mains power and never sleeps. After registering it syncs at
boot and every `refresh_s`, at most once a minute (paging, log, firmware
offers), and polls `GET /api/device/text?shown=<hash>` every `refresh_s`, which
the plan decides ([ADR 0045](../../docs/adr/0045-text-poll-interval-from-the-plan.md); one minute until the first sync, registration is
retried once a minute). Unchanged text is a `204` and leaves the LCD alone;
ESPHome would log any non-2xx answer as a failure. Setup instructions (Wi-Fi hotspot, address for
the Paperboy URL, unknown MAC, the pairing code) appear on the LCD itself. Paperboy converts the
text for `charset: hd44780` and keeps `ä ö ü ß ° µ`, which the firmware maps
to the A00 character ROM (`pb_hd44780`); a display with the A02 ROM would show
other glyphs for them. `←`, `→`, `↑`, `↓` and `✓` come from the five CGRAM
characters that `lcd2004.yaml` loads at boot ([ADR 0155](../../docs/adr/0155-cgram-glyphs-on-hd44780-text-displays.md)). An older firmware shows `?` for these five glyphs until it updates; the new firmware still draws ASCII `<`, `>`, `^` and `v` from an older server.

A text page sends `scrolls` with every scrolling box: `row`, `col`, `width`,
`height`, the full `text`, the first `window`, `direction` (`horizontal`,
`vertical` or `both`), `step_ms` and `align`. `scroll_changed` says whether the
scrolling text changed; a sync with the same text keeps the running offset,
while a changed text, a moved box or another page starts at the first window.
Horizontal moves a wider line by characters, vertical moves extra lines down by
one line per step, and both move vertically first. Static rows keep standing.
The YAML script `text_scroll` waits each step with a `delay`, so Wi-Fi, the web
server and OTA keep running. An older server without `scrolls` still works
through the legacy `scroll` rows with a 300 ms step ([ADR 0092](../../docs/adr/0092-scrolling-text-lines.md)).

The display type as `displays/lcd2004.yaml` ([ADR 0071](../../docs/adr/0071-display-types-in-files-of-their-own.md)):

```yaml
kind: text
size: [20, 4]
charset: hd44780
```

A display that still runs a Home Assistant configuration with native ESPHome
OTA can take `firmware.ota.bin` once through that OTA (`esphome upload` with
the old configuration's address and password) or over USB; afterwards only
Paperboy's offers update it.

## Building and flashing

ESPHome is pinned to **2026.11.1** and runs through `uvx`, outside Paperboy.

```powershell
cd firmware/esphome
.\build.ps1 -Hardware sticky                      # or e1001/e1003; image in .esphome/build/<hardware>/build/
uvx esphome==2026.11.1 run sticky.yaml            # first flash over USB-C
.\build.ps1 -Hardware sticky -Instance <dir>      # publish to <dir>/firmware/sticky-esphome-v<version>.bin (ADR 0043, 0060, 0236)
```

The build needs no secrets. Over the network the firmware only installs images
that Paperboy offers in the sync ([ADR 0043](../../docs/adr/0043-firmware-distribution.md)); there is no native ESPHome OTA and
no upload in the web UI, so nobody on the LAN can push an image. Everything
else, including the rescue of a device that no longer syncs, goes over USB-C.

`e1001.yaml` pulls the `uc8179_gray4` component from GitHub ([ADR 0086](../../docs/adr/0086-four-gray-levels-on-the-e1001.md)), so its
build needs network access once; ESPHome keeps the checkout under
`~/.cache/esphome` and reuses it for a day (`refresh`). The component is pinned
to a commit.

The *Firmware* workflow compiles only `lcd2004` with the same pinned version
whenever its files change, so a broken configuration fails on a pull request.
The ESPHome builds for Sticky, E1001 and E1003 are disabled while ESPHome is
phased out. A release tag attaches the images as one bundle,
`paperboy-firmware.zip`: unpacked in the instance directory it creates
`firmware/lcd2004-esphome-v<version>.bin` ([ADR 0043](../../docs/adr/0043-firmware-distribution.md), [0059](../../docs/adr/0059-firmware-bundle.md),
0060, 0063, 0236). `fw_version` in `lcd2004.yaml` names the image inside the bundle,
the release tag names the release.

A device that runs the TRMNL firmware is flashed over USB-C once. A device on
the ESPHome experiment can switch without a cable through the experiment's own
manifest update: serve the built `firmware.ota.bin` together with a
`manifest.json` (`{"version": "0.4.0", "builds": [{"ota": {"path":
"firmware.ota.bin", "md5": "<md5>"}}]}`), enter its URL as "Firmware manifest
URL" in the device's web UI and press a button. Its key stays valid: Paperboy
hands out the existing key for the MAC.

After flashing, join the hotspot `paperboy-<id>`, pick the Wi-Fi network, then
open the address shown on the display and enter the Paperboy URL (for example
`http://10.1.1.2:8090`). Configure the device in `paperboy.yaml` with
`protocol: paperboy` and its `mac`.

Raise `fw_version` in `<hardware>.yaml` for every release and publish it with
`-Instance`; Paperboy offers it in the sync once `firmware.update: auto` is set
([ADR 0043](../../docs/adr/0043-firmware-distribution.md)). ESPHome keeps the previous image and `safe_mode` rolls back one
that does not boot; that was tested with a deliberately broken image. Restoring the original firmware: Seeed's playground (Sticky) or the SenseCraft/TRMNL flasher
(E1001, E1003).

## Hardware facts

**Sticky**: ESP32-S3R8, 8 MB PSRAM, 32 MB flash; panel SSD1677 800×480, ESPHome
model `Seeed-reTerminal-Sticky-gray4`. ESPHome bands gray4 luma at 32/96/160,
so Paperboy's 0/85/170/255 are drawn inside the bands (`pb_paint_qoi_gray4`).
Buttons OK GPIO4, Up GPIO5, Down GPIO6 (active low). Touch GT911 on I²C
GPIO2/3, INT GPIO21, RST GPIO41, power GPIO42; needs `swap_xy`, `mirror_x` and
`mirror_y` with `rotation: 180`. Power latch GPIO45/GPIO46 held through deep
sleep. BQ27220 fuel gauge at 0x55 on I²C GPIO0/1: state of charge 0x2C,
voltage 0x08, current 0x0C, remaining capacity 0x10; currents and capacities
read ten times too large and are divided by ten. The BQ25616's charge enable
(`EN_BAT_CHGn`, GPIO39) is active low: the firmware drives it low at boot and
holds it through deep sleep (like the power latch), because Seeed's Arduino and
ESPHome examples do the same and a floating pin leaves charging to chance. Its
`STAT` (GPIO40) is read with a pull-up and reported as `battery.charging`, so
Paperboy can cross-check the fuel gauge current.

**E1001**: ESP32-S3, octal PSRAM; panel GDEY075T7 (UC8179) 800×480 with four gray
levels (2 bpp, LUTs, full refresh only, a few seconds). Seeed's ESPHome model
`Seeed-reTerminal-E1001` drives it in black and white, so the firmware uses the
external component `uc8179_gray4` instead ([ADR 0086](../../docs/adr/0086-four-gray-levels-on-the-e1001.md)): it takes Paperboy's
0/85/170/255 as black, dark gray, light gray and white, and the antialiased font
edges of a page survive. That component is fetched at build time and pinned to a
commit in `e1001.yaml`.

The battery is read through the ADC on the divider (GPIO1, enabled by GPIO21).
The firmware averages eight samples before each sync: one sample carries the
ADC noise, and the Wi-Fi bursts sag the cell. Tesserae and Seeed's SenseCraft HMI average
eight to ten samples for the same reason. There is no fuel gauge, so the
firmware maps the voltage to a percentage with Seeed's discharge curve for the
E10xx (`3.27 V` = 0 % … `4.15 V` = 100 %, linearly interpolated) and sends it as
`battery.percent`. The ADC measures under the device's own load, so the
percentage reads a little low while it is awake; the voltage stays in the sync
for the battery warning and the runtime estimate.

Two properties differ between panel batches and belong to the device, not the
image ([ADR 0087](../../docs/adr/0087-panel-settings-live-on-the-device.md)); both are set in the device's web UI and survive a wake:

| Setting | When |
|---|---|
| *Invert colors* (off by default) | The page is a negative: some batches drive the data planes with the opposite polarity. |
| *LUT mode* (`otp`, or `custom` when the image was built with that) | The four levels look washed out, swapped or inverted with one bank. |
| *Apply display settings* (button) | Repaints the current page, so a change is visible at once. |

An unchanged page is not repainted by Paperboy, so without the button a changed
setting would wait for the next page change. The driver refreshes
synchronously, so the main loop pauses during a paint and presses in that window
are not queued, and it has no partial-update mode.
Buttons left to right GPIO5 (`previous`),
GPIO4 (`next`), GPIO3 (green, `home`). Battery voltage on ADC GPIO1 through a 1:2 divider,
enabled by GPIO21; no fuel gauge.

**E1003** (runs on hardware since 0.1.2, issue #192): ESP32-S3, 8 MB PSRAM, 32 MB flash; panel
ED103TC2 1872×1404 at 227 ppi with 16 gray levels, driven by an IT8951
controller through ESPHome's `it8951` component (2026.7.0 or newer). The
framebuffer is 4 bpp and takes 1.31 MB of PSRAM; a GC16 full refresh takes about
3 s, black-and-white area updates are faster. The model preset supplies CS
GPIO10, reset GPIO12, busy GPIO13, the panel rails GPIO11/GPIO21, VCOM 1.40 V
with selector `0x0002`, and the mirrored X axis of this panel batch. SPI: clock
GPIO7, MOSI GPIO9, MISO GPIO8. Buttons: left white GPIO5 = `previous`, right
white GPIO4 = `next`, green GPIO3 = `home`.

Battery voltage on ADC GPIO1 through a 1:2 divider, enabled by GPIO40; no fuel
gauge, so `e1003.yaml` uses the same E10xx curve as the E1001. No pin reports
USB power in this image; the SY6974B charger could answer it over I2C at 0x6B
(register 0x0A, bit 7), but that is not read yet, so an E1003 on a charger
needs `power: mains`. Touch: GT911 on I2C GPIO19/20, interrupt GPIO2, reset
GPIO48, with `mirror_x` like Seeed's example; it assumes rotation 0.

Deep sleep keeps the GT911, the SD card controller and the display rails from
drawing power: shutdown drives GPIO11/21/38/39/40/45/48 low and holds them,
disables the I2C pins GPIO19/20, and switches the battery divider off. That
follows a community measurement of the E1003's deep-sleep current and still has
to be verified on the device.

The first image uses `it8951` with `force_temperature: 16`, paints QOI pages
with `pb_paint_qoi_gray16` through row-wise `draw_pixels_at` spans and reads
1 MiB per download. Since 1.12.0 it advertises `partial`, disables
`auto_clear_enabled`, sets `full_update_every: 30` for ghosting and paints
expose-view title-strip patches opaquely without a fill. It validates and
draws each patch directly into the persistent framebuffer, then runs one
update for their union. A failed patch downloads the full image ([ADR 0229](../../docs/adr/0229-partial-overlay-updates-on-the-e1003.md)).
Paperboy supports
16-level display types since [ADR 0105](../../docs/adr/0105-sixteen-gray-levels.md):

```yaml
kind: image
size: [1872, 1404]
ppi: 227
gray_levels: 16
```

A 16-level page of this size is composed at 16 tones and sent within the 1 MiB
QOI limit ([ADR 0105](../../docs/adr/0105-sixteen-gray-levels.md)); a dithered photograph is simplified. A display type with
`gray_levels: 4` still works and uses four of the panel's 16 levels.

**A page aborts without `SPIRAM_USE_MALLOC`.** ESPHome's `psram` component
selects `CONFIG_SPIRAM_USE_CAPS_ALLOC`, so `malloc` and `operator new` never
return PSRAM. `http_request` reads a captured response into a buffer from
`heap_caps_malloc(MALLOC_CAP_SPIRAM)` and then copies it into a `std::string`
through `operator new` (`http_request.h`: `response_body.reserve(read_index)`),
so the page has to fit the internal RAM. A 204 KB page does not: the device
aborts in `__cxa_allocate_exception` with `reset reason: panic` (PC in
`__wrap___cxa_allocate_exception`, caller `operator new` →
`basic_string::reserve` → `HttpRequestSendAction::play`). `e1003.yaml` therefore
sets `CONFIG_SPIRAM_USE_MALLOC`, drops `CONFIG_SPIRAM_USE_CAPS_ALLOC` and keeps
`CONFIG_SPIRAM_MALLOC_RESERVE_INTERNAL` at 32 KiB for DMA-able memory. That
also lets a larger `qoi_buffer` work later.

Measured on the device (0.1.2, 2026-11-14): sync 0.7 s, image 0.4-0.9 s for a
75-204 KB page, and paint 1.9-2.7 s from `paint start` to a finished GC16 —
all nine example pages cycled without a reset. Since 1.11.0
`pb_paint_qoi_gray16` decodes rows and paints non-white spans through
`draw_pixels_at`. The wait starts after that loop, so the refresh phase stays
below the measured 2.7 s and `wait_paint` waits 3 s. The row-wise write path
still needs a measurement on the device. The partial expose patch timing also
needs a device measurement. The driver exposes no completion state.

Battery and charger: the voltage divider is on ADC GPIO1 (enable GPIO40,
1:2, five samples) with Seeed's E10xx curve, and the SY6974B charger on I2C
0x6B answers REG0A: bit 7 = cable attached, bits 4:3 = 00 not charging,
01 precharge, 10 fast charge, 11 done. The firmware reports `mains` while the
cable is attached and `charging` from the state, so a device on USB stays awake
([ADR 0051](../../docs/adr/0051-power-source-refresh-policy.md)) and the dashboard shows the charge; with a full cell (4.06 V) the
cable set `power=mains` while `charging` stayed false (state 0/3), which is
right. A failed read logs a warning and falls back to `battery`.

Touch: GT911 without a transform. Seeed's example uses `mirror_x`, but the
it8951 preset already mirrors the panel and the digitizer reports in the
unmirrored logical space: four taps at the corners (2026-11-14) gave x=1820 for
the top-left with `mirror_x` and x=27 without it, the four taps read
27/1784 x and 75-141/1329-1363 y. Every tap is logged as
`touch x,y (display 1872x1404, rotation 0)`, so a wrong transform stays visible
by tapping the four corners. Assumes rotation 0.

A page the firmware cannot show becomes a full-screen notice in the layout of
the setup screen (lockup, version, reason) instead of a silent stale picture:
`Page not shown` with the QOI size in bytes when the answer was truncated or is
not QOI, the page and display dimensions when the size does not fit, and
`download failed` when the request failed. The text goes to the sync log as
well (`page not paintable`, `page does not fit the rotated display`). If a paint times out in the log, try
`use_legacy_dpy_area: true` on the display: some E1003 batches ignore
`DPY_BUF_AREA` (0x0037).

Measured on the experiment: paint 2.7 s, PNG decode about 1.8 s for 5 KB,
timer wakes reliable over 10 h on the Sticky.
