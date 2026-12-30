[← Design documents](README.md) · [Paperboy](../../README.md)

# Devices

A device is one panel with Paperboy's firmware. It identifies itself by MAC, keeps a key, and asks for a page every time it wakes.

## Display types

A display type is a file under `config/displays/<name>.yaml` ([ADR 0071](../adr/0071-display-types-in-files-of-their-own.md)). The file name is the stable name that pages and devices use.

| Key | Meaning |
|---|---|
| `kind` | `image` or `text` |
| `size` | Width and height, in pixels for image types and in characters for text types |
| `gray_levels` | 1, 4 or 16 for image types ([ADR 0105](../adr/0105-sixteen-gray-levels.md)) |
| `ppi` | Pixels per inch, 20–1000, for image types: the hardware density |
| `text_scale` | Factor of the 16 logical-pixel base text for image types, 0.5–10.0, default 1.0 ([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)) |
| `row_density` | Rows per 100 base pixels for image types, 2–12, default 4: the list density ([ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)) |
| `column_density` | Characters per 100 base pixels for image types, 2–20, default 6: the list density ([ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)) |
| `charset` | `utf8`, `ascii` or `hd44780` for text types; `hd44780` also carries the CGRAM glyphs of [ADR 0155](../adr/0155-cgram-glyphs-on-hd44780-text-displays.md) |
| `min_refresh` | Fastest refresh the panel accepts, in seconds |
| `power` | `auto`, `battery` or `mains` ([ADR 0051](../adr/0051-power-source-refresh-policy.md)) |
| `rotation` | 0, 90, 180 or 270 for image types: the quarter turn from the page to the panel ([ADR 0102](../adr/0102-rotate-pages-onto-the-panel.md)) |
| `status_bar` | The status bar of every page, present on every image type: `height` in base pixels at 100 %, default 24, `page_indicator` (default true), `temperature`, `humidity`, `clock` (`time`, `date`, `datetime` or `none`) and `battery` ([ADR 0168](../adr/0168-a-header-band-per-display-type.md), [0195](../adr/0195-a-status-bar-above-or-below-the-grid.md), [0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)). The old `header` and `status_line` keys read as `status_bar`. |

The loader and the API validate with the same function. An image type needs `ppi` and rejects `charset`. A text type allows at most 80 × 24 characters and rejects `ppi`, `text_scale`, `row_density`, `column_density`, `gray_levels` and `status_bar`. A `grid` key is rejected with a hint; format 6 removed it ([ADR 0261](../adr/0261-a-split-layout-for-image-pages.md)). A `hd44780` display draws the CGRAM glyphs of [ADR 0155](../adr/0155-cgram-glyphs-on-hd44780-text-displays.md); an older firmware shows `?` for them until it updates. A leftover `width_mm` is rejected with a hint: the physical size follows from `ppi` ([ADR 0050](../adr/0050-physical-scaling-by-display-ppi.md)).

`text_scale` is the factor of the 16 logical-pixel base text. The default is 1.0 (100 %) and the range is 0.5 to 10.0. The file stores only the factor; there is no view distance field and no stored default scale. An image type without the key uses 100 %. The format 5 migration clamps a converted factor to this range, and `ppi` accepts 20 to 1000 ([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).

`row_density` and `column_density` set the list density of an image type
([ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)).
`row_density` counts list rows per 100 base pixels, 4 by default and 2 to 12.
`column_density` counts characters per 100 base pixels, 6 by default and 2 to
20. An image type without the keys uses 4 and 6. Base pixels are
`text_scale × 16`, capped at 0.12 of the height. From
them the server resolves one row role for every list of the type:

```text
targetPitch = 100 × effective text scale / row_density
targetWidth = 100 × effective text scale / column_density
```

It takes the largest of `Body`, `Micro` and `Tiny` whose width and row pitch
stay within both, and falls back to `Tiny`. The layout sends that role as
`row_px` to the plugins. Neither a page nor a cell sets the density.

`ppi` is hardware only. It converts pixels to millimetres and suggests the scale. It is not in the widget rendering path ([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).

## Device files

A device is a file under `config/devices/<id>.yaml` ([ADR 0070](../adr/0070-devices-in-their-own-files.md)). The file name is the stable ID.

| Key | Meaning |
|---|---|
| `display_type` | Name of a file under `config/displays/` |
| `protocol` | `paperboy`, the only protocol |
| `mac` | The MAC the device registers with; one device per MAC. An EUI-48 or EUI-64 address is valid; a 20-byte address is rejected |
| `plan` | Name of a file under `config/plans/` |
| `refresh` | Seconds between syncs, down to 1 |
| `power` | Overrides the display type ([ADR 0051](../adr/0051-power-source-refresh-policy.md)) |
| `alert_methods` | The methods an alert may use: a list of `beep` and `blink`; omitted or empty = silent ([ADR 0132](../adr/0132-alert-methods-per-device.md)) |
| `touch` | The device has a digitiser; a tap chooses a tile and a swipe moves between page windows in the expose view ([ADR 0226](../adr/0226-an-expose-view.md), [0227](../adr/0227-swipe-gestures-on-the-expose-view.md)) |
| `rotation` | Overrides the display type's rotation ([ADR 0102](../adr/0102-rotate-pages-onto-the-panel.md)) |
| `status_bar` | `header` (default) puts the display type's status bar above the page; `footer` puts it below. The old `status_line` key reads as `status_bar` ([ADR 0195](../adr/0195-a-status-bar-above-or-below-the-grid.md)) |
| `panel_invert` | Optional E1001 panel polarity override; absent keeps the device setting ([ADR 0241](../adr/0241-serve-panel-and-touch-settings-from-the-device-file.md)) |
| `panel_gray4_waveform` | Optional E1001 Gray4 waveform: `register` or `otp`; absent keeps the device setting ([ADR 0241](../adr/0241-serve-panel-and-touch-settings-from-the-device-file.md)) |
| `panel_mono_waveform` | Optional E1001 mono waveform: `register` or `otp`; absent keeps the device setting ([ADR 0241](../adr/0241-serve-panel-and-touch-settings-from-the-device-file.md)) |
| `touch_wake` | Optional Sticky/E1003 wake-on-touch switch; absent keeps the device setting ([ADR 0241](../adr/0241-serve-panel-and-touch-settings-from-the-device-file.md)) |
| `motion_wake` | Optional Sticky wake-on-motion switch; absent keeps the device setting ([ADR 0242](../adr/0242-wake-on-motion-on-the-sticky.md)) |
| `firmware` | `hold` keeps the device on its firmware; `v1.2.3` pins an image; empty offers the newest ([ADR 0188](../adr/0188-a-firmware-pin-per-device.md)) |

A device pins one image of its own hardware and firmware family with `firmware: v1.2.3`. The sync offers that image, also when a newer image lies in `bin/firmware/`. An empty field offers the newest image of its family, and `hold` keeps the device on its version. A pin whose image is missing logs a line and offers nothing. The instance-wide `firmware.version` of [ADR 0060](../adr/0060-download-from-releases.md) has no effect any more ([ADR 0188](../adr/0188-a-firmware-pin-per-device.md)).

A device whose `display_type` is not configured still loads, with a `Problem` set ([ADR 0079](../adr/0079-rename-config-items.md)). Its sync and text poll answer 503 with the reason, never 401, so the firmware keeps its key and cannot loop through registration.

## The device API

Both routes are open; a device proves itself with the key from registration ([ADR 0042](../adr/0042-device-protocol.md), [0064](../adr/0064-device-protocol-v4.md)).

### Protocol states

A device moves through registration and sync. Paperboy keeps the key in the
device state, the firmware only uses it.

```mermaid
stateDiagram-v2
    direction LR
    [*] --> Unregistered: boot without a key

    Unregistered --> Unclaimed: register, unknown MAC → 403
    Unclaimed --> Pairing: operator claims the device
    Unregistered --> Pairing: register, known MAC → 403 with code
    Pairing --> Registered: operator enters the code, next register → 200
    Registered --> Unregistered: sync → 401, firmware drops the key
    Registered --> Unavailable: register, sync or text poll → 503
    Unavailable --> Registered: next request after the fix

    Registered --> Sleeping: sync answer with image and refresh_s
    Sleeping --> Registered: timer or input
    Registered --> Polling: text display after the sync
    Polling --> Polling: text poll every refresh_s
```

- **Unregistered** means the firmware has no key. It calls `register` with its
  MAC and hardware.
- **Unclaimed** is an unknown MAC. Paperboy writes a state file without a key
  and shows the device as unclaimed hardware. The answer is 403 without a code.
- **Pairing** is a configured display before its first key. The answer is 403
  with a six-character code, and the panel shows it ([ADR 0109](../adr/0109-pair-a-display.md)).
  The operator enters the code in the device editor. The next register takes
  the key.
- **Registered** is a device with a key. Each wake sends one `sync` and gets
  the image, `refresh_s` and the other fields below.
- **Unavailable** answers 503, never 401, so the firmware keeps its key. A
  device with a `Problem`, a broken configuration and a degraded start cause
  this state ([ADR 0079](../adr/0079-rename-config-items.md)).
- **Sleeping** is a battery device after a successful sync. A timer, an input
  or an armed IMU motion wake wakes it ([ADR 0051](../adr/0051-power-source-refresh-policy.md), [ADR 0242](../adr/0242-wake-on-motion-on-the-sticky.md)).
- **Polling** is a text display. It stays awake and asks
  `GET /api/device/text` every `refresh_s` ([ADR 0044](../adr/0044-text-displays-on-the-device-api.md)).
- A firmware offer in the sync answer sends the device to an update. It
  downloads the image, flashes it and registers again ([ADR 0043](../adr/0043-firmware-distribution.md)).

**`POST /api/device/register`** takes `mac`, `hardware` and `firmware`, plus the optional `family` marker. Own firmware sends `family: idf`; ESPHome sends `family: esphome`; older ESPHome firmware omits the field and reads as `esphome` ([ADR 0233](../adr/0233-every-firmware-sends-its-family.md)). A configured MAC gets `{key, device}`, and an existing key stays. An unknown MAC gets 403, but only after Paperboy wrote `state/devices/<MAC>.json` with hardware, firmware and the first and last contact. The devices tab shows it as unclaimed hardware ([ADR 0080](../adr/0080-device-state-per-mac.md)). `DELETE /api/state/devices/{mac}` forgets it. The unclaimed list holds at most ten entries ([ADR 0137](../adr/0137-bound-unclaimed-device-registration.md)). An eleventh MAC gets 403 without a state file, and the journal logs each unknown MAC once per hour.

The register of a configured display answers 403 with a six-character code until the operator confirmed it ([ADR 0109](../adr/0109-pair-a-display.md)). The panel shows the code. The operator enters it in the device editor, which posts it to `POST /api/state/devices/{mac}/pair`, a UI route. The confirmation authorizes exactly the next register. `Forget` requires a new pairing. A configured display takes its hardware, firmware, family, address and reported power only after the pairing authorizes the register. A register without that authorization changes none of these fields and preserves a waiting pairing code.

While the manifest is unusable (a degraded start), register, sync and text poll answer 503. The firmware keeps its key and retries, so a server problem never forces a pairing ([ADR 0047](../adr/0047-config-reload.md), [0079](../adr/0079-rename-config-items.md)).

**`POST /api/device/sync`** requires the bearer key and answers 401 without it; the firmware then drops its key and registers again. It checks the key before it reads the firmware directory. The body is strict:

| Field | Content |
|---|---|
| `reason` | `timer`, `button`, `touch`, `motion`, `powercycle` or `expose`; `menu`, `result` and `action` stay accepted from old one-shot wakes |
| `session` | Monotonic run counter from NVS, stored in the noinit RTC block; it advances with the event counter and the register sends it ([ADR 0211](../adr/0211-a-device-session-identifies-a-restarted-event-counter.md), [0252](../adr/0252-keep-the-rtc-block-with-rtc-noinit.md)) |
| `events` | Button roles `next`, `previous` and `home`, in order, each with a monotonic `id`; `hold_ms` is the measured press duration in milliseconds, capped at five seconds ([ADR 0172](../adr/0172-the-firmware-measures-a-press-for-five-seconds.md)) |
| `swipes` | Horizontal swipes with `direction` `left` or `right` and an `id`; the firmware sends them outside `events` so older servers ignore the field ([ADR 0227](../adr/0227-swipe-gestures-on-the-expose-view.md)) |
| `shown` | Hash of the page the device displays |
| `battery` | `volts` (required), `percent`, `mah`, `ma` (positive while charging) and `charging` |
| `readings` | Measured values of this wake as `{name, value}`; the name comes from Paperboy's reading catalog ([ADR 0134](../adr/0134-readings-from-the-device.md)) |
| `rssi` | Signal strength |
| `log` | Lines from the device's log ring (24 lines in RTC, [ADR 0171](../adr/0171-a-ring-buffer-of-device-log-lines.md)); each entry carries `id`, `time` and `level`, Paperboy writes it to the debug log once and keeps the newest 100 in the state for the device editor |
| `power` | `battery` or `mains`, if the device can tell |
| `family` | `esphome` or `idf`; older ESPHome firmware omits it and Paperboy reads it as `esphome`; any other value is rejected ([ADR 0232](../adr/0232-own-idf-firmware-family.md), [ADR 0233](../adr/0233-every-firmware-sends-its-family.md)) |
| `partial` | `true` when the hardware paints partial overlay patches ([ADR 0229](../adr/0229-partial-overlay-updates-on-the-e1003.md)); absent or false otherwise |
| `buffer` | `true` when the local framebuffer still holds the image named by `shown` since boot; sent with `partial` |
| `awake_ms` | How long the display was awake in the phase that ended with the last sleep, in milliseconds; the own firmware sends it, older firmware and ESPHome omit it ([ADR 0282](../adr/0282-a-bounded-wake-event-ring.md)) |

Events are applied in order before the page is chosen. `previous` and `next` page while the expose view is closed. A short `home` opens the expose view on an image device with a plan. A tap chooses a tile directly. A swipe left or right moves the selection to the next or previous page window and wraps, keeping the tile position ([ADR 0227](../adr/0227-swipe-gestures-on-the-expose-view.md)). A swipe outside the expose view does nothing. `next` and `previous` move the selection in reading order and wrap. A long press jumps to the first or last page. A short `home` confirms the selected page ([ADR 0226](../adr/0226-an-expose-view.md)). A long `previous` jumps to the first page of the extended list while the view is closed. A long `next` goes to its last page (ADR 0161, 0170). A long `home` does nothing. Paperboy logs every touch and swipe and ignores a tap that does not target the shown overlay. It drops an event `id` that is not newer than `last_event_id` in the state file, so a repeated request cannot move the cursor twice ([ADR 0064](../adr/0064-device-protocol-v4.md)). A request whose `session` is higher than the stored one starts a new run: Paperboy resets the stored ID and applies the events. A lower session is stale and changes nothing. After a pairing, the old session is a floor. A lower session starts the new run, and a request at or above the floor is stale. A pairing register with an equal or higher session starts the run in place and resets the event counter ([ADR 0211](../adr/0211-a-device-session-identifies-a-restarted-event-counter.md), [ADR 0238](../adr/0238-pairing-resets-a-reused-session.md)). A stale request gets the last page and no render. Without a `session` (older firmware or no NVS), a request whose highest `id` is below `last_event_id` resets the counter. A `powercycle` request resets it when it carries no `id` or a lower one ([ADR 0211](../adr/0211-a-device-session-identifies-a-restarted-event-counter.md)).

`readings` carries a bare number per name. Paperboy discards a name its catalog does not know, a reading without a value and a value outside the sensor range. Such a reading never fails the sync, so a broken sensor cannot cost the device its page ([ADR 0134](../adr/0134-readings-from-the-device.md)).

The answer carries `image` with a relative `path`, its `hash` and `mode`, plus `refresh_s`, `listen_s`, `sleep` and `time`. `image.mode` is `gray4`, `gray16` or `mono`; a missing field means the panel's normal mode ([ADR 0232](../adr/0232-own-idf-firmware-family.md)). Normal pages use `gray4` or `gray16`; an open or changed expose overlay uses `mono`. It also carries `rotation` when it is not 0. The optional `settings` object carries only the panel, touch and motion fields that the device file sets: `panel_invert`, `panel_gray4_waveform`, `panel_mono_waveform`, `touch_wake` and `motion_wake` ([ADR 0241](../adr/0241-serve-panel-and-touch-settings-from-the-device-file.md), [0242](../adr/0242-wake-on-motion-on-the-sticky.md)). An absent field leaves the value stored on the device unchanged. An open expose view adds a one-shot `wake` with reason `expose`; `listen_s` and the wake cover its 20-second window ([ADR 0226](../adr/0226-an-expose-view.md)). `patches` lists up to four title-strip rectangles with `path`, `x`, `y`, `width` and `height` ([ADR 0229](../adr/0229-partial-overlay-updates-on-the-e1003.md)). Paperboy sends them when the selection moves inside one expose window and the device reported `partial` and `buffer` with a matching `shown` hash. A union above one third of the panel falls back to `image`, the full overlay. A trigger with an alert asks the device to signal with `beep` and `blink` ([ADR 0131](../adr/0131-a-plan-rule-alerts-the-device.md)). A manual alert of the operator takes the same path ([ADR 0142](../adr/0142-a-manual-alert-waits-for-the-next-sync.md)). The answer carries the firmware offer of [ADR 0043](../adr/0043-firmware-distribution.md) or `null`; an offer names its image family and, for the own family, its signed manifest ([ADR 0234](../adr/0234-signed-ota-manifests.md)). The offer's `manifest` object carries `schema`, `hardware`, `family`, `version`, `sha256`, `key_id` and `signature`; ESPHome offers omit it.

## Timing

The refresh has a floor per power source ([ADR 0051](../adr/0051-power-source-refresh-policy.md)):

- Battery: at least one minute, and at least `min_refresh`.
- Mains: `min_refresh`, which defaults to 1 second for text types and 10 seconds for image types.

A device's `refresh` may go down to one second and is clamped at runtime. `sleep: false` tells a mains device to stay awake and sync again after `refresh_s`.

`refresh_s` is the sleep until the next sync, and a timer sync lands on the grid of its interval ([ADR 0129](../adr/0129-align-timer-syncs.md)). Ten minutes give :00, :10 and :20 in the instance timezone. The device paints before it sleeps, so it syncs a few seconds after the slot. A refresh window edge that changes the interval or the mode, a trigger edge or a visibility edge caps the sleep. That cap wins and is not stretched, and the next sync aligns again. A visibility edge caps only when the shown page leaves the rotation (ADR 0192). A slot closer than the floor is skipped, and a slot is never in the past. The grid counts from local midnight, so an interval that does not divide the hour walks through the clock.

A plugin's `next_change` hint also caps the sleep ([ADR 0265](../adr/0265-plugin-change-hints-bound-the-device-sleep.md)). It comes from the shown image's non-stale widgets and from the plan's trigger condition values. The earliest hint wins like another edge: it shortens the sleep and never extends it. The plan refresh is the ceiling and `min_refresh` is the floor. A hint at or before the sync keeps the floor. Text displays poll and ignore the hint for sleep.

`listen_s` is 0 for a timer wake and 20 seconds after input or a motion wake. The window serves the next key press, a tap, a swipe and the open expose view (ADR 0161, 0224, 0226, 0227). The firmware then waits for a tap, a swipe or the next press without registering again. Paperboy shortens `listen_s` when a one-shot wake must fire before it ends (`fitWakeToListen`). After a successful sync, `listen_s` overrides the local 120-second idle timeout. The local timeout applies only when no sync set the listen window. A failed wake consumes the one-shot delay and sleeps with a bounded backoff from 60 to 900 seconds until a sync succeeds ([ADR 0251](../adr/0251-failed-syncs-use-a-bounded-retry-sleep.md)).

`on_refresh` decides what a timed refresh shows: the mode of the containing refresh window, else the plan value ([ADR 0130](../adr/0130-what-a-plan-refresh-does.md), [0193](../adr/0193-a-refresh-window-names-its-own-mode.md)). A `next` or `previous` press pages the extended list while the expose view is closed: the visible pages plus the page of the active trigger. On an image device with a plan a short `home` opens the expose view. The confirming input serves the selected page without a refresh step ([ADR 0226](../adr/0226-an-expose-view.md)). An edit keeps the device on its page: the cursor holds the page name ([ADR 0133](../adr/0133-the-page-cursor-holds-the-page.md)). A page that leaves the list is resolved by the mode. `cycle` and `current` take the next page at its declared position, `first` the first page. `current` also takes the page a trigger displaced. The cursor resolves the same way when a `show: once` trigger stops forcing its page on the next sync without a button role ([ADR 0200](../adr/0200-a-trigger-shows-its-page-once-or-always.md)). A page the plan no longer names falls back to the first page ([ADR 0158](../adr/0158-plans-are-pages-refresh-windows-and-triggers.md), [0192](../adr/0192-visible-windows-give-a-plan-its-rotation.md)).

## State

`state/devices/<MAC>.json` holds everything the service knows about a device ([ADR 0080](../adr/0080-device-state-per-mac.md)):

- the page cursor: the index, the page name it holds ([ADR 0133](../adr/0133-the-page-cursor-holds-the-page.md)) and the active trigger
- the flag of a `show: once` page that waits for its restore ([ADR 0200](../adr/0200-a-trigger-shows-its-page-once-or-always.md))
- the last battery reading, the last charging episode and the hourly battery samples of the last 30 days
- the daily battery averages of the last year
- the daily wake counters of the last 30 days and the monthly counters of the older year ([ADR 0198](../adr/0198-the-device-editor-shows-a-month-of-battery-history.md))
- the wake event ring: the newest 600 syncs with their time, reason, sleep, awake time, served page and redraw ([ADR 0282](../adr/0282-a-bounded-wake-event-ring.md))
- the last value of every reading, with the time it was taken
- a manual alert that waits for the next sync, with its expiry ([ADR 0142](../adr/0142-a-manual-alert-waits-for-the-next-sync.md))
- a queued page that waits for the next sync, with its expiry ([ADR 0214](../adr/0214-a-queued-page-waits-for-the-next-sync.md))
- an open expose view: the selected page, the visible page list, the hash of the shown overlay and its deadline ([ADR 0226](../adr/0226-an-expose-view.md), [0229](../adr/0229-partial-overlay-updates-on-the-e1003.md))
- the address of the last contact ([ADR 0083](../adr/0083-device-address.md))
- `last_event_id`, the current `event_session` and its floor after a pairing, the reported power source and the key

State belongs to the MAC, not to the file name. A renamed device keeps its cursor and its battery reading ([ADR 0079](../adr/0079-rename-config-items.md)). A lost `state/devices/` costs only that: the device registers again and starts at its first page.

## Power and battery

The charger and the power source drive three things: the refresh floor, the charge state on the dashboard, and how long the device lasts.

- `power: auto` uses the report of the device and falls back to `battery`. The report is stored as `reported_power`.
- A change of the report or of the charger state gets one `power changed` journal line instead of one per sync.
- The battery warning uses the code profile of the hardware type ([ADR 0183](../adr/0183-a-role-based-instance-layout-and-the-v3-migration.md)). On an image plan page below 20 % it puts a message in the status bar. The message reads *Battery low – about 2 d left* (*Akku schwach – noch ca. 2 Tage*) and names the estimated runtime when the history has one ([ADR 0184](../adr/0184-the-battery-warning-names-the-remaining-runtime.md), [0196](../adr/0196-the-status-bar-carries-the-messages.md), [0202](../adr/0202-the-weak-battery-carries-a-badge.md)). Below 10 % it replaces the page with a full-screen warning that draws the Shopicons quarter icon ([ADR 0219](../adr/0219-the-battery-icon-is-a-shopicons-pictogram.md)). `esp32-lcd2004` and the legacy `lcd2004` run on mains and have no warning. Unknown hardware uses 3.45 V and 3.3 V. A percentage wins over voltage; old firmware without one falls back to the profile's voltage values. The hysteresis is 2 percentage points or 0.1 V, so a reading around a threshold does not make the warning flicker.
- The firmware update gate is part of the same profile: no offer below 30 % or 3.6 V. A wrong device file cannot lower it. The gate uses only the battery reading of the current sync; a stored percentage does not open it.
- The device card reads the last charge from the charger state or the gauge current (`charge.go`). Hardware with neither (the E1001) takes the newest rise of the hourly series (`runtime.go`); the card marks that value as estimated. It estimates the runtime from the last seven days of hourly samples (`runtime.go`). The estimate follows the gauge's capacity first, then its percentage, then the voltage with a least-squares slope.
- The device editor draws the last 30 days of hourly samples as a curve. A collapsed chart shows the daily averages of the last year. The same panel counts wakes and redraws per day, then per month for the older year ([ADR 0198](../adr/0198-the-device-editor-shows-a-month-of-battery-history.md)). A redraw covers image pages; a text display only counts its wakes. A charge stays in the hourly series. The runtime estimate follows the samples after the last charge.

## Readings

Every reTerminal E series device and the Sticky carry a Sensirion SHT4x temperature and humidity sensor. The firmware takes one measurement per wake, before the sync, and reports it as `temperature` and `humidity` ([ADR 0134](../adr/0134-readings-from-the-device.md)). A failed read sends no value, and the last value with its old time stays.

The catalog in `server/internal/reading` owns the unit, the precision and the plausible range of every reading. A device sends bare numbers, so a wrong firmware offset cannot label a value falsely. Paperboy stores the last value per device and MAC ([ADR 0080](../adr/0080-device-state-per-mac.md)). The device card shows the values as a `Readings` row in its details, with the catalog names as the tooltip. A reading the last sync did not bring shows its age.

A page shows the values through `paperboy/reading`, or through the values `paperboy/temperature` and `paperboy/humidity` on a text page ([ADR 0163](../adr/0163-the-readings-in-the-device-status-and-a-reading-widget.md)). Both read the device that renders the page, unless the widget names another device. A reading older than an hour shows its age, so a fresh page never implies a fresh measurement.

The sensor sits next to the panel and the battery, so it reads slightly warm. There is no calibration yet. A later device-file offset applies to the stored value, not to the widget ([ADR 0134](../adr/0134-readings-from-the-device.md)).

## Device status in widgets

`paperboy/battery`, `paperboy/device-status`, `paperboy/reading` and the status bar read `server_status` from the plugin request ([ADR 0115](../adr/0115-device-status-in-a-widget.md), [0168](../adr/0168-a-header-band-per-display-type.md), [0195](../adr/0195-a-status-bar-above-or-below-the-grid.md)). Paperboy fills it from the device the page is rendered for.

A preview without a device gets a sample device ([ADR 0123](../adr/0123-a-sample-device-in-previews.md)). Its id is `preview`; its status is `ok` and its display type the previewed one. It shows 78 %, 4.05 V, not charging, a runtime of about 12 days, 21.5 °C and 45 %. It reads no state file and writes no render cache, so every preview shows the same row.

`GET /api/preview/{display}/{page}?device=<id>` draws the page for that device, so the widgets show its real values. The card fallback passes the parameter. The plan preview uses the saved page preview and its sample device ([ADR 0266](../adr/0266-pre-rendered-page-previews-across-the-operator-ui.md)). A page that names an unknown id keeps its `unknown` row.

## Pages to the device

A composed page is served as `/pages/{display type}/{page}/{hash}.png`, or as QOI with `?format=qoi` for the firmware ([ADR 0072](../adr/0072-pages-as-qoi.md)). Both carry the device key. They only serve a render of the downloading device's display type and the named page, and a device-scoped render only that device ([ADR 0097](../adr/0097-page-downloads-take-the-device-key.md), [0115](../adr/0115-device-status-in-a-widget.md)). A notice is `/hints/{hash}.png` in the same two formats.

- Rendered pages live in memory only. After a restart the card omits `last_page_url` and falls back to the page preview.
- QOI fits the firmware's response buffer: 512 KiB for the 800 × 480 panels and 1 MiB for the E1003 ([ADR 0088](../adr/0088-pages-that-do-not-fit-the-buffer.md), [0105](../adr/0105-sixteen-gray-levels.md)). A paletted page costs at most one QOI byte per pixel, so the 800 × 480 pages fit. A page above the limit loses its dither and logs a line.
- `rotation` turns the page onto the panel: 0, 90, 180 or 270 degrees clockwise, omitted when 0 ([ADR 0102](../adr/0102-rotate-pages-onto-the-panel.md)). The firmware applies it to the image and to the touch coordinates.

Text displays poll instead: they fetch their lines every `refresh_s`, and an unchanged page answers 304 ([ADR 0044](../adr/0044-text-displays-on-the-device-api.md), [0045](../adr/0045-text-poll-interval-from-the-plan.md)).

A text page also carries `scrolls`: one entry per scrolling box. Each entry names `row`, `col`, `width`, `height`, the full `text`, the first `window`, `direction`, `step_ms` and `align`. `scroll_changed` says whether the scrolling text changed. The firmware keeps its offsets while it is false and starts at the first window when it is true ([ADR 0118](../adr/0118-text-boxes-and-overflow.md)). Horizontal moves a wider line by characters. Vertical moves extra lines down by one line per step. Both move vertically first. Static rows stay as they are. The step comes from the display type's `scroll.step`, not from the firmware. The legacy `scroll` rows remain for older firmware. A text answer is at most 12 KiB; the firmware reads it into a 16 KiB response buffer. A page above the limit becomes a notice page.

## Firmware

Installed displays run the firmware in `firmware/esphome/`, built on ESPHome ([ADR 0041](../adr/0041-esphome-firmware.md), superseded by [ADR 0232](../adr/0232-own-idf-firmware-family.md)). Own firmware runs directly on ESP-IDF from `firmware/idf/` for the Sticky, E1001, E1003 and esp32-lcd2004 ([ADR 0232](../adr/0232-own-idf-firmware-family.md), [ADR 0243](../adr/0243-port-lcd2004-to-the-own-idf-firmware.md), [ADR 0283](../adr/0283-name-the-diy-text-board-and-configure-its-i2c-bus.md)). Installed displays stay on ESPHome until an operator flashes the own firmware over USB. The ESPHome LCD2004 image keeps the legacy hardware name `lcd2004` and stays buildable until that flash.

The ESPHome firmware table:

| File | Content |
|---|---|
| `common.yaml` | Register, sync, download, listen, beep and blink, deep sleep |
| `paperboy.h` | Sync body with the readings, event queue, log ring, wake helpers, rotation, QOI paint, the lockup of the setup screens, text rows and the scroll engine |
| `sticky.yaml`, `e1001.yaml`, `e1003.yaml` | Hardware, buttons, panel driver, buzzer, LED, battery, charger and the room sensor |
| `text-common.yaml`, `lcd2004.yaml` | Text displays, text poll and the marquee script |
| `build.ps1` | Build with a pinned ESPHome (2026.11.1); `-Instance` publishes to `bin/firmware/<hardware>-esphome-v<version>.bin` |

The ESP-IDF firmware lives in `firmware/idf/` and builds one image per board through PlatformIO ([ADR 0232](../adr/0232-own-idf-firmware-family.md)). Sticky, E1001, E1003 and esp32-lcd2004 are the boards. `src/core/` holds protocol, network, provisioning, the web UI, OTA, logging, QOI, the shared text model (`src/core/text.*`) and the wake or text cycle. `src/display.cpp` holds rotation, gray4/gray16 mapping, overlay patches, the splash, setup and update screens and the selftest. `src/text_display.cpp` draws the text model on the esp32-lcd2004. The status screens draw the Paperboy lockup with Go Mono Bold and the firmware version (ADR 0095, 0098). The onboarding pages show one step each. They carry a left lockup header, a rule, a footer with the MAC and a short hint, and a black rounded value block. Wi-Fi missing shows the hotspot network and portal address as two numbered steps. A missing Paperboy URL shows the device web address and the connected network. Pairing shows the six-character code in the largest type. Other diagnostics keep the dense text screen. The setup text uses Inter; the onboarding pages add generated title, label, body, badge and value subsets. The E1003 scales the 800 x 480 layout and its generated fonts by 2.5 and spreads the extra height across the page. `src/boards/sticky/`, `src/boards/e1001/`, `src/boards/e1003/` and `src/boards/esp32-lcd2004/` hold pins, power, buttons, panel backends, touch and sensors. The build selects one board with `-DPAPERBOY_BOARD_STICKY=1`, `-DPAPERBOY_BOARD_E1001=1`, `-DPAPERBOY_BOARD_E1003=1` or `-DPAPERBOY_BOARD_ESP32_LCD2004=1`. One source tree builds one image per hardware type, with no universal runtime detection. Before deep sleep, the firmware waits up to three seconds for held buttons and leaves a stuck pin out of the EXT1 mask. Every setup page also shows the device web code next to the title. Own firmware sends `family: idf` with register and sync and accepts only firmware offers of its own family. ESPHome sends `family: esphome`; older ESPHome firmware omits the field and reads as `esphome` ([ADR 0233](../adr/0233-every-firmware-sends-its-family.md)). Own firmware reads `image.mode` to choose gray4 or gray16 pages or the expose overlay. Sticky and E1001 advertise partial mono updates; E1001 partial covers the mono overlay only; E1003 uses partial GC16 rectangles. The Sticky and E1003 keep `touch_wake` in NVS, default off and set in the device web UI or device file. When enabled, the GT911 keeps scanning during deep sleep and INT joins the button EXT1 mask. An RTC wake stub captures quick taps ([ADR 0240](../adr/0240-wake-on-touch-on-the-sticky-and-e1003.md)). The GT911 runs at 100 kHz. The Sticky also keeps `motion_wake` in NVS, default off ([ADR 0242](../adr/0242-wake-on-motion-on-the-sticky.md)). When enabled, the LSM6DS3TR-C wake-up interrupt on INT1 joins EXT1. The wake syncs with reason `motion`. A motion wake disarms motion until the next non-motion wake or local input. The esp32-lcd2004 board sets `BOARD_TEXT_DISPLAY`. Its text cycle stays awake on mains power and syncs every `max(refresh_s, 60)` seconds. It polls `GET /api/device/text?shown=<hash>` every `refresh_s` and keeps scroll boxes moving. It blinks its backlight for `blink`; `beep` stays a no-op. It reports `hardware: esp32-lcd2004`, `family: idf` and `power: mains`. The legacy ESPHome LCD2004 reports `hardware: lcd2004`. It maps the HD44780 A00 characters and the ADR 0155 CGRAM glyphs. It logs boot, reset, Wi-Fi, sync, poll and text timing lines into the log ring ([ADR 0044](../adr/0044-text-displays-on-the-device-api.md), [ADR 0155](../adr/0155-cgram-glyphs-on-hd44780-text-displays.md), [ADR 0171](../adr/0171-a-ring-buffer-of-device-log-lines.md), [ADR 0243](../adr/0243-port-lcd2004-to-the-own-idf-firmware.md)). Paperboy accepts these additive fields and keys images by hardware and family. It offers `<hardware>-esphome-v<version>.bin` to ESPHome devices and `<hardware>-idf-v<version>.bin` to the own family ([ADR 0232](../adr/0232-own-idf-firmware-family.md), [ADR 0236](../adr/0236-name-firmware-images-by-family.md)). Legacy `<hardware>-v<version>.bin` images stay readable as ESPHome ([ADR 0236](../adr/0236-name-firmware-images-by-family.md)).

Own-family images carry a signed manifest `<image>.manifest` next to the image ([ADR 0234](../adr/0234-signed-ota-manifests.md)). The manifest is a fixed LF text format. It holds schema, hardware, family, version, SHA-256, key id and signature. The Ed25519 signature covers the canonical header through the `key_id` lines. Paperboy validates the format, fields, image SHA-256 and signature format. It withholds an own-family image whose manifest is missing or invalid and logs once. The sync offer adds the manifest fields in `firmware.manifest`; ESPHome offers omit the field and keep their old behavior. The firmware pins public keys in `src/core/ota_keys.h`. It refuses an own-family offer without a valid manifest. It checks the key id, signature, hardware, family, version, MD5 and SHA-256 before it sets the boot partition. The main task keeps a 24 KiB stack for the Ed25519 verification chain and the OTA download. The A/B rollback and the pending version in NVS stay. A healthy new image confirms only after its first successful sync, or after three unconfirmed starts without a sync ([ADR 0249](../adr/0249-confirm-a-new-firmware-image-after-the-first-sync.md)). The Ed25519 and SHA-512 verification is a small own implementation because mbedTLS 3.6 has no Ed25519. The private signing key stays outside the repository and the Paperboy server; only public keys are pinned.

A sync answer with `beep` or `blink` runs the script of that method after the paint, also when the page did not change ([ADR 0131](../adr/0131-a-plan-rule-alerts-the-device.md)). The device file's `alert_methods` selects the two flags; without the key the device stays silent ([ADR 0132](../adr/0132-alert-methods-per-device.md)). The Sticky beeps. The E1001 and E1003 beep and blink the green LED. The esp32-lcd2004 and the legacy LCD2004 blink the backlight and have no beep. The beep is three tones of 90 ms with 70 ms gaps. The cycle waits for the scripts, so deep sleep does not cut the signal off. The buzzer pins are GPIO48 on the Sticky and GPIO45 on the E1001 and E1003; the green LED is on GPIO6 and GPIO16.

A manual alert uses this path on the next sync, also without a plan. One sync consumes it, and the request expires after one hour. The battery warning drops it, because that page carries no alert ([ADR 0142](../adr/0142-a-manual-alert-waits-for-the-next-sync.md)).

A cycle runs one at a time; a second trigger is dropped, so it cannot move the page cursor behind a running download. With complete provisioning, the image firmware starts the Wi-Fi reconnect in a task while the panel initialises and joins it before the sync. The firmware connects to the saved BSSID and channel without a scan. It decodes QOI itself into the panel buffer, because ESPHome's decoders spend 2.2–2.6 seconds on 384k pixels. Input during sync or paint is queued for one follow-up sync with a 150 ms settle, so a burst of presses becomes one sync. Failures and the cycle timings go into an RTC ring and reach Paperboy with the next sync's `log` ([ADR 0171](../adr/0171-a-ring-buffer-of-device-log-lines.md)).

The ESPHome E1003 paints partial expose patches without a fill into its persistent framebuffer ([ADR 0229](../adr/0229-partial-overlay-updates-on-the-e1003.md)). It disables `auto_clear_enabled`, validates and draws each patch from the shared HTTP buffer, then runs one update. `full_update_every: 30` requests a periodic full GC16 against ghosting. A failed patch falls back to the full image. The driver exposes no refresh completion, so the 3 s wait applies to every paint. The own ESP-IDF E1003 firmware keeps its gray16 page buffer, paints patches opaquely and refreshes their union with one partial GC16 area. It cleans ghosting with a full GC16 refresh after 30 partial updates and polls the controller's LUT status instead of waiting 3 s.

The firmware keeps Wi-Fi, URL and key in NVS (`wifi_ssid`, `wifi_pass`, `url`, `key`, `web_code`, `session`, `pending_ota`). It also keeps the crash-loop counter `crash_count` and the E1001 panel settings `panel_invert`, `panel_gray4_lut` and `panel_mono_lut`. The esp32-lcd2004 keeps the I2C settings `lcd_sda`, `lcd_scl` and `lcd_addr`. The Sticky and E1003 keep `touch_wake`; the Sticky keeps `motion_wake`. In the setup window with missing `wifi_ssid`, the device opens the open hotspot `paperboy-<last three MAC bytes>` in lowercase hex. A DNS hijack answers every IPv4 query with the hotspot address. A shared HTTP server on port 80 serves the captive provisioning page while the setup hotspot runs. In station mode it serves the device UI. The setup screens and the serial `show` command show the eight-character device web code. The firmware generates it at first boot and keeps it in NVS. The UI edits the Paperboy URL, validates it and saves it to NVS. A saved URL starts a cycle at once when the device is connected and idle. The UI also forgets Wi-Fi credentials and returns the device to the setup hotspot. On the E1001 it edits the panel polarity plus the Gray4 and mono waveforms and repaints the current frame on apply ([ADR 0087](../adr/0087-panel-settings-live-on-the-device.md), [ADR 0239](../adr/0239-e1001-waveforms-and-partial-mono-overlay-updates.md)). Its *Wake settings* card edits `touch_wake` on the Sticky and E1003 and `motion_wake` on the Sticky ([ADR 0240](../adr/0240-wake-on-touch-on-the-sticky-and-e1003.md), [ADR 0242](../adr/0242-wake-on-motion-on-the-sticky.md)). The device file and its operator editor set the same five values through the sync `settings` object ([ADR 0241](../adr/0241-serve-panel-and-touch-settings-from-the-device-file.md)). A field in the device file wins on every sync; a local change lasts until the next sync. On the esp32-lcd2004 it shows a *Display settings* card for `lcd_sda`, `lcd_scl` and `lcd_addr` ([ADR 0283](../adr/0283-name-the-diy-text-board-and-configure-its-i2c-bus.md)). The form validates the pins and address, stores them in NVS and re-initialises the panel without a reboot. Valid pins are output GPIOs 4, 5, 13, 14 and 16 to 33. Invalid stored values fall back to the defaults SDA GPIO21, SCL GPIO22 and address 0x27. It shows diagnostics: firmware version, family, hardware, MAC, IP, Wi-Fi SSID and RSSI, battery and room readings, pairing code, touch wake and motion wake. The esp32-lcd2004 adds its I2C pins, address and panel state. It also shows the log ring and boot reason. The esp32-lcd2004 and the legacy LCD2004 omit battery and room readings. It never shows the device key, Wi-Fi password, device web code or an upload route. The device UI requires a CSRF token on every write. Each form carries the token in a hidden `csrf` field. A POST also needs the device web code, a matching `Origin` or `Referer` and no `Sec-Fetch-Site: cross-site`. The station device page sends the code as HTTP Basic authentication, so the browser caches it. A missing or wrong code gets `401` there, and a missing token or header gets `403`. The captive portal forms include a *Device web code* field and send the code as `web_code`. The captive portal accepts this field or HTTP Basic authentication ([ADR 0284](../adr/0284-accept-the-device-web-code-in-the-captive-portal.md)). A missing or wrong code on the captive portal gets `403` with an error page and leaves the settings unchanged. A changed Paperboy URL clears the stored device key before the next sync. Rotation, power and refresh stay server-driven. The device pages embed a compact stylesheet with the operator UI tokens and load no external assets. They show short labels without explanatory hint paragraphs.

The captive page scans WLANs for optional suggestions and saves `wifi_ssid` and `wifi_pass`. The SSID field accepts a typed name when the browser shows no suggestions. A UART0 line CLI (`wifi`, `url`, `show`, `clear`) stays as fallback. UART0 also implements Improv Serial version 1 over the same port. It reports current state and device information, scans networks and accepts Send Wi-Fi. It saves credentials only after the station connects. Unknown commands return error state 0x02.

Setting the URL before or after Wi-Fi saves the same device state. After Wi-Fi is saved, the station connect retries up to three times within its 15 s timeout before it shows the no-Wi-Fi diagnostic.

With Wi-Fi configured and the URL missing, the device connects and shows its web address on the setup screen. A display in setup repeats its register every 15 seconds for 15 minutes, and missing configuration uses the same window. A claim or a pairing then reaches it without a reset. After that the footer says `RETRYING IN 5 MINUTES` and it asks on a five-minute wake. A missing-configuration five-minute wake keeps the portal and serial open for one minute. A registration retry wake sends one register attempt and then sleeps. An unchanged setup screen does not repaint, and a new reason (unknown MAC to pairing) starts the fast window again. A normal power-on wake shows the splash and stays awake for three minutes after boot for the web UI. Crashes, watchdogs, brownouts and software restarts skip the splash and the three-minute window ([ADR 0250](../adr/0250-crashes-and-brownouts-are-not-a-normal-boot.md)). After three consecutive crash resets a crash loop sleeps for its normal interval before it retries. Any local button, touch, serial command or web request keeps the device awake for 120 seconds after the last input. A successful sync's `listen_s` overrides that local timeout. The device web UI has a *Device Actions* card. *Sleep now* enters deep sleep at once and stops the HTTP server. *Signal* plays the beep and blinks the LED. *Restart* puts the panel to sleep and restarts the firmware with its settings and noinit RTC state ([ADR 0252](../adr/0252-keep-the-rtc-block-with-rtc-noinit.md)). *Factory reset* clears all `paperboy` NVS keys and the RTC state, then restarts into setup. The browser asks before it posts the factory reset. The own esp32-lcd2004 text display omits *Sleep now* and never sleeps. It keeps the HTTP server open and retries registration every 15 seconds for 15 minutes, then once every five minutes.

An `https://` Paperboy URL is verified against the ESP-IDF CA bundle, which contains the Let's Encrypt roots ([ADR 0108](../adr/0108-verify-the-tls-certificate.md)). `http://` in the LAN stays unencrypted. The check needs a clock. SNTP provides it after a power-on, the RTC keeps it across deep sleep, and the sync answer sets it from `time`. A device without a clock logs a warning. It shows the setup screen only when no page was ever shown.

The only update path is `ota: http_request` with the offer from Paperboy. There is no native ESPHome OTA and no upload in the web UI; a rescue needs USB. Before the flash the panel draws the update screen: the lockup, the offered version and *Installing update…*. A text display prints `Installing update` with the version in its lines. The device stays quiet until it reboots, so the screen says why.

The offer carries the image the device's pin selects, or the newest image of its hardware ([ADR 0188](../adr/0188-a-firmware-pin-per-device.md)). The battery gate and the failure limit apply as before. A pin does not change which bundle Paperboy downloads.

## Hardware findings

Facts from the hardware, kept because they cost time to find.

**E1001** (7.5 in, 800 × 480): the panel is a GDEY075T7 with a UC8179 controller and four gray levels. ESPHome's preset drives it in black and white with a fixed 2 × 2 dither. That puts a dot ring around every antialiased glyph. Since firmware 2.4.0 the pinned external component `uc8179_gray4` draws the four levels directly ([ADR 0086](../adr/0086-four-gray-levels-on-the-e1001.md)). Data polarity and LUT bank differ per batch and are set per device in the web UI ([ADR 0087](../adr/0087-panel-settings-live-on-the-device.md)). Buttons left to right: GPIO5 `previous`, GPIO4 `next`, GPIO3 (green) `home`. Battery on ADC GPIO1 ×2 with enable GPIO21, mapped with Seeed's E10xx curve. USB power is not visible to the ESP32, so an E1001 on a charger needs `power: mains`. Since firmware 2.14.0 the SHT4x sits on a new I2C bus on GPIO19/20 at 0x44. The console moved to UART0, because those pins are the USB pair. The deep sleep current with the bus is not measured yet.

The own ESP-IDF E1001 image uses the vendored Seeed UC8179 gray4 driver. Data polarity (`panel_invert`), Gray4 waveform (`panel_gray4_lut`) and mono waveform (`panel_mono_lut`) are per-device NVS settings from ADR 0087 and ADR 0239. The Gray4 `register` mode loads the Seeed_GFX four-level LUTs; `otp` uses the panel OTP waveform. The mono overlay defaults to its short register binary LUT and can use OTP instead. The E1001 updates partial mono overlay rectangles and runs a full mono refresh after 20 partial updates; gray4 pages stay full refresh only. The gray4 page and the mono expose overlay use the same polarity setting. The device web UI edits the settings and repaints the current frame immediately. The image defaults to normal polarity, register Gray4 LUT and register mono LUT.

**E1003** (10.3 in, 1872 × 1404, 227 ppi): 16 gray levels, IT8951 controller with a 3 s full refresh. ESP32-S3 with 8 MB PSRAM. Buttons: green GPIO3 `home`, right white GPIO4 `next`, left white GPIO5 `previous`. Battery on ADC GPIO1 ×2 with enable GPIO40, SY6974B charger on I2C 0x6B for `power` and `charging`. Touch is a GT911 on I2C GPIO19/20 without a transform. Since firmware 1.6.0 the SHT4x reports the room on the same bus at 0x44. The preset forces 16 °C and a mirrored X. Deep sleep needs GPIO10/11/12/21/38/39/40/45/48 held low and I2C disabled, otherwise the device draws about 4 mA. Touch wake leaves GPIO48 to its external pull-up and keeps the GT911 scanning. The image sets `CONFIG_SPIRAM_USE_MALLOC` so that the response copy fits. Measured since 0.1.2: nine pages cycled, sync 0.7 s, paint 1.9–2.7 s. Since 1.11.0 the firmware paints gray16 QOI rows through `draw_pixels_at` and waits 3 s for the panel because the driver exposes no completion state. The wait covers the measured 2.7 s refresh bound; the new write path still needs a device measurement. Since 1.12.0 the expose selection paints the changed title strips as partial GC16 areas in one update. The own firmware reads SY6974B REG08 for the charge state and REG0A bit 7 for the cable. The own ESP-IDF E1003 port runs on hardware since 0.5.1. The panel driver always power-cycles and resets the IT8951 at init; a soft attach could leave a wedged controller whose HRDY is high. CS, reset and both rail enables stay low while the rails are off, so the controller discharges. The first init skips the off window because deep sleep and `board_init` already left the rails off. The rails come up with reset low for 200 ms, and the 1.5 s long-off retry stays as a fallback. A failed attach logs the failed step. A failed full paint resets the controller and retries once. The E1003 image runs at 240 MHz with performance optimisation, a 64 KB data cache with 64-byte lines and a 32 KB instruction cache. QOI pages with rotation 0 or 180 write their packed bytes directly without a white clear or per-pixel read-modify-write. OTA puts the panel to sleep and cuts its rails before it restarts. Its status screens scale the 800 x 480 layout and fonts by 2.5. It uses UART0 and disables USB Serial/JTAG because GPIO19/20 carry the shared I²C bus. Open bring-up checks cover IT8951 init and VCOM readback, 16-level ramp and ghosting, partial GC16 timing, touch, charger registers and deep-sleep current. With touch wake enabled, TP_RST GPIO48 stays on its external pull-up and INT GPIO2 joins EXT1. The GT911 runs at 100 kHz.

**Sticky**: gray4 panel that bands luma at 32/96/160, so the firmware maps 0/85/170/255 into the bands. Touch needs `swap_xy`, `mirror_x`, `mirror_y` and rotation 180. With touch wake enabled, TOUCH_EN GPIO42 and TP_RST GPIO41 stay high in deep sleep and INT GPIO21 joins EXT1. The GT911 runs at 100 kHz. The LSM6DS3TR-C IMU sits at 0x6A on the sensor bus, with INT1 on RTC GPIO7. With motion wake enabled, the accelerometer runs at 26 Hz in low-power mode. It uses the high-pass filter at ODR / 9, 154 mg and two consecutive samples. GPIO7 then joins EXT1 ANY_LOW. Power latch on GPIO45/46 through deep sleep, BQ27220 gauge with currents and capacities ×10, BQ25616 `STAT` on GPIO40 reported as `charging`, charge enable GPIO39. Since firmware 2.13.0 the SHT40 reports the room on the sensor bus GPIO0/1 at 0x44, next to the gauge and the PCF8563.

**esp32-lcd2004** (20 × 4 characters): a classic ESP32 dev board with a 20 × 4 HD44780 text display behind a PCF8574 I2C expander. The own firmware targets a classic ESP32 with at least 4 MB flash and no PSRAM. It does not target ESP32-S2, ESP32-S3 or ESP32-C3. On a WROVER module, GPIO16 and GPIO17 connect to PSRAM. The default wiring is SDA GPIO21, SCL GPIO22 and address 0x27. The device web UI can change the pins and address in NVS. It runs on mains power and has no buttons, touch, battery, sensors or deep sleep. The legacy ESPHome image `lcd2004` uses the same wiring and reports `hardware: lcd2004`. The ESPHome image shows setup, pairing and update screens as text and blinks the backlight. The own board uses two 1.9 MB OTA slots and the shared text cycle. Its first flash from ESPHome needs USB and loses Wi-Fi settings and pairing.

**Battery readings** for calibration: the Sticky "Küche" reads 3.40 V after a long time without charging. The E1001 "Wohnzimmer" reads 3.75 V. Both fluctuate by about 0.02 V.

## Decisions

[ADR 0020](../adr/0020-akkuwarnung-trmnl.md) (battery warning) · [0041](../adr/0041-esphome-firmware.md) (firmware) · [0042](../adr/0042-device-protocol.md) (device protocol) · [0043](../adr/0043-firmware-distribution.md) (firmware distribution) · [0044](../adr/0044-text-displays-on-the-device-api.md), [0045](../adr/0045-text-poll-interval-from-the-plan.md) (text displays) · [0051](../adr/0051-power-source-refresh-policy.md) (power source) · [0064](../adr/0064-device-protocol-v4.md) (protocol v4) · [0070](../adr/0070-devices-in-their-own-files.md), [0071](../adr/0071-display-types-in-files-of-their-own.md) (device and display type files) · [0072](../adr/0072-pages-as-qoi.md), [0088](../adr/0088-pages-that-do-not-fit-the-buffer.md) (QOI and the buffer) · [0079](../adr/0079-rename-config-items.md) (a missing display type) · [0080](../adr/0080-device-state-per-mac.md) (state per MAC) · [0083](../adr/0083-device-address.md) (address) · [0086](../adr/0086-four-gray-levels-on-the-e1001.md), [0087](../adr/0087-panel-settings-live-on-the-device.md) (gray levels and panel settings on the E1001) · [0097](../adr/0097-page-downloads-take-the-device-key.md) (the device key on downloads) · [0098](../adr/0098-the-device-shows-the-lockup-and-its-version.md) (lockup and version) · [0102](../adr/0102-rotate-pages-onto-the-panel.md) (rotation) · [0105](../adr/0105-sixteen-gray-levels.md) (16 gray levels) · [0123](../adr/0123-a-sample-device-in-previews.md) (the sample device in previews) · [0131](../adr/0131-a-plan-rule-alerts-the-device.md) (the alert) · [0132](../adr/0132-alert-methods-per-device.md) (alert methods per device) · [0134](../adr/0134-readings-from-the-device.md) (readings from the device) · [0137](../adr/0137-bound-unclaimed-device-registration.md) (bounded unclaimed registration) · [0142](../adr/0142-a-manual-alert-waits-for-the-next-sync.md) (a manual alert) · [0183](../adr/0183-a-role-based-instance-layout-and-the-v3-migration.md) (battery profiles) · [0196](../adr/0196-the-status-bar-carries-the-messages.md) (messages in the status bar) · [0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (the logical layout, text scale and status bar) · [0232](../adr/0232-own-idf-firmware-family.md) (own firmware family) · [0233](../adr/0233-every-firmware-sends-its-family.md) (explicit firmware family) · [0234](../adr/0234-signed-ota-manifests.md) (signed OTA manifests) · [0239](../adr/0239-e1001-waveforms-and-partial-mono-overlay-updates.md) (E1001 waveforms and partial mono overlay updates) · [0240](../adr/0240-wake-on-touch-on-the-sticky-and-e1003.md) (wake on touch) · [0241](../adr/0241-serve-panel-and-touch-settings-from-the-device-file.md) (panel and touch settings in the device file) · [0242](../adr/0242-wake-on-motion-on-the-sticky.md) (wake on motion) · [0283](../adr/0283-name-the-diy-text-board-and-configure-its-i2c-bus.md) (the DIY text board name and I2C bus settings)
