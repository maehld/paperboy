[← Paperboy](../README.md)

# Setup

## Instance directory

Paperboy is configured with one instance directory, `-instance <dir>` (default `.`). Its layout is fixed ([ADR 0183](adr/0183-a-role-based-instance-layout-and-the-v3-migration.md)):

```text
<dir>/
  config/            yours; back it up
    paperboy.yaml    the manifest, with format: 6
    displays/        display types <name>.yaml (ADR 0071)
    pages/           pages <page>.yaml
    plans/           plans <name>.yaml
    devices/         devices <id>.yaml (ADR 0070)
    plugins/         one plugin configuration per file <name>.yaml
  bin/               installation; recreate it from a release or a build
    plugins/         plugin programs <plugin>-v<version>, e.g. from paperboy-plugins-<os>-<arch>.zip
    firmware/        OTA images <hardware>-idf-v<version>.bin with signed <image>.manifest (ADR 0043, 0060, 0232, 0234, 0236)
  state/             written by Paperboy only; back it up
    devices/         state of every MAC: <MAC>.json with API key, page cursor, battery and the address of the last contact (ADR 0080, 0083)
    plugins/         plugin state <id>/state.json and the declared blobs <id>/blobs/<name> (ADR 0081)
    history/         versions Paperboy wrote: <kind>/<label>/ with content and metadata (ADR 0183)
    logs/server/     server log in daily UTC files, 7 days and at most 8 MiB per day (ADR 0288)
    migrations/      snapshot of a v3, format 4 or format 5 migration
  cache/             never back it up
    previews/        saved page previews: one PNG per display type and image page, one JSON of lines per text page (ADR 0230, 0266)
    releases/        cache per train: plugins/ and firmware/ with cache.json and one archive each, paperboy/ with cache.json only (ADR 0060, 0090, 0101)
    tmp/             download staging, emptied at startup
```

- `config/` is yours. Paperboy reads it, and the editor writes display types, pages, plans and devices through the API ([ADR 0066](adr/0066-page-and-plan-api.md), [0070](adr/0070-devices-in-their-own-files.md), [0071](adr/0071-display-types-in-files-of-their-own.md)). The download feature ([ADR 0060](adr/0060-download-from-releases.md)) writes into `bin/`, never into `config/`.
- `bin/` is an installation: a release or a build creates it. The backup needs it only when it holds hand-built programs or images.
- `state/` is created at startup. Back up `state/devices/`: it holds the API keys, page cursors, battery levels and history, the wake counters, the address of the last contact and last served pages. Without it, the devices get new keys on their next sync (401, then registration by MAC). A state file whose MAC no device file uses is unclaimed hardware. The devices tab of the editor shows it with *Claim* (asks first) and *Forget*. The state follows the MAC, so renaming or deleting a device file does not touch it.
- `cache/` holds only time: release lists, archives, saved previews and the staging of a download. Paperboy empties `cache/tmp/` at every start. The saved previews may be deleted at any time.
- A v3 instance has no `config/` and no `format`. A format 4 instance carries `format: 4`; a format 5 instance carries `format: 5`. Paperboy starts such an instance in migration mode. The browser opens `/ui/migrate` behind the old UI password. The page shows the dry-run report and migrates after a confirmation. Device routes answer `503` until the migration finishes. On success the server loads the new configuration without a restart. The command `paperboy migrate -instance <dir>` stays for scripts and recovery. It needs the stopped server, prints a report and keeps the old config content under `state/migrations/`. Add `--with-state` to copy `state/devices/` and `state/plugins/` into a v3 snapshot too; the migration itself does not change them. The steps are in [Upgrading to format 6](releases.md#upgrading-to-format-6).

## Configuration

`config/paperboy.yaml` is the manifest ([ADR 0026](adr/0026-konfiguration-als-yaml.md), [ADR 0183](adr/0183-a-role-based-instance-layout-and-the-v3-migration.md)). Paperboy parses the file strictly: an unknown key, a duplicate MAC address and an unsupported protocol reject the configuration. A plan that is missing or broken does not: Paperboy logs it and the device gets a notice page, because plan files may be added while the server runs ([ADR 0047](adr/0047-config-reload.md)).

```yaml
format: 6               # required; 6 is the current layout
language: de            # de or en; default: system language
timezone: Europe/Berlin # IANA zone; default: system timezone
preview_max_age: 24h    # optional: freshness limit of saved page previews; default 24h (ADR 0266)
defaults:
  refresh: 5m          # regular interval; a plan refresh window may override it (ADR 0129 aligns the sleep)
firmware:
  update: auto         # auto or off (default); offers the images in bin/firmware/ (ADR 0043); a pin belongs to the device file (ADR 0188)
download:              # optional: fetch plugins and firmware from the releases and name a newer Paperboy (ADR 0060, 0101)
  source: https://github.com/maehld/paperboy
  token: ${GITHUB_TOKEN}
  interval: 24h        # optional: the Paperboy hint and the default of both train intervals, at least 1h (ADR 0062, 0190)
  plugin_interval: 24h # optional: the plugin train's interval (default: interval)
  firmware_interval: 24h # optional: the firmware train's interval (default: interval)
  plugin_channel: stable    # optional: stable (default) or latest (ADR 0089)
  firmware_channel: stable  # optional: stable or latest
ui:                    # optional: the password of the operator UI (ADR 0096)
  password: ${PAPERBOY_UI_PASSWORD}
  hosts: [paperboy.local, 192.168.1.20]  # optional: host names the UI answers to (ADR 0136)
```

Each plugin has its own file, `config/plugins/<name>.yaml` ([ADR 0183](adr/0183-a-role-based-instance-layout-and-the-v3-migration.md)):

```yaml
# config/plugins/calendar.yaml
version: v1.0.0      # optional: pin bin/plugins/calendar-v1.0.0, else the highest version
timeout: 1m          # per request; default 30s
env: { HTTPS_PROXY: "http://proxy:3128" }   # optional extra environment
config:              # sent to the plugin once after its start
  caldav: https://caldav.icloud.com
  user: me@icloud.com
  password: ${PAPERBOY_CALDAV_PASSWORD}
```

- The file name is the plugin name ([ADR 0049](adr/0049-plugin-widgets.md)). An empty file or one with comments only loads the plugin with its default config, like an empty `plugins:` entry did in v3. `config` is the plugin's own section. String values expand `${VAR}` from the environment of Paperboy: an unset variable rejects the configuration, `$$` is a literal `$`, so secrets stay out of the file. The plugin checks its keys and rejects unknown ones. A rejected configuration appears as a notice in the cells of that plugin and in the log. The name `paperboy` is reserved for the built-in plugin.
- Battery thresholds are no longer configurable. The warning and the firmware update gate are code profiles per hardware type ([ADR 0183](adr/0183-a-role-based-instance-layout-and-the-v3-migration.md)).
- `preview_max_age` is how long a saved page preview stays fresh. A page or display type change invalidates it sooner. The default is 24h and the minimum is 1m ([ADR 0266](adr/0266-pre-rendered-page-previews-across-the-operator-ui.md)).
- `language` (`de` or `en`) selects the language of the built-in image texts, the number format and the language plugins draw in. Without it, Paperboy uses the system language (Windows UI language, otherwise `LANG`/`LC_ALL`/`LC_MESSAGES`) and falls back to English. `timezone` (IANA name) applies to plans and built-in dates; without it, Paperboy uses the system timezone.
- `-instance` names the instance directory (default `.`). `-config` stays as a deprecated alias for one release. Paperboy reads `<dir>/config/paperboy.yaml` and finds all other directories there. Paperboy rejects a file argument with an explanation and does not read a `.json` configuration.
- Paperboy reloads the configuration on change without a restart ([ADR 0047](adr/0047-config-reload.md)). Handlers pick up a modified manifest, a changed file under `config/displays/`, `config/devices/` or `config/plugins/` on the next request. Plugins whose section changed are restarted, and their cached widgets are dropped. A broken file keeps the last valid configuration. If the manifest is not usable at startup in an existing instance directory, the server still starts in degraded mode. It serves no display types and no devices, and applies the file as soon as it loads, also when its mod time did not change. A wrong `-instance` stays fatal. During a degraded start the `ui` section keeps its password and host list; if it cannot be read, only loopback clients reach the UI ([ADR 0253](adr/0253-the-degraded-start-keeps-ui-authentication.md)).
- The config editor writes the manifest at `/ui/config` and one plugin file at `/ui/config/plugins/<name>` ([ADR 0184](adr/0184-a-config-editor.md), [ADR 0267](adr/0267-a-plugin-config-form-and-a-validation-request.md)). A form save keeps comments and `${VAR}` references, validates with the loader and keeps the content it overwrites as a version with source `ui`. A secret field chooses `Unset`, an `Env` variable or a `Plain` literal ([ADR 0285](adr/0285-choose-unset-env-or-plain-for-a-config-secret.md)). `Unset` removes the key; `Env` offers Paperboy's variable names; `Plain` enters a literal. An unset variable fails the save. An empty field removes its key; an empty secret keeps its stored literal. The plugin page builds its fields from the plugin's `describe.Config` declaration. Keys marked `secret` use the same `Unset`, `Env` or `Plain` choice. Lists, maps and objects with an element schema open a recursive editor; without JavaScript they keep a YAML textarea. A save validates declared types, nested schema fields, required keys and enums in Paperboy, and cross-field rules in the plugin through `validate_config` in protocol 17. A keyed error names the field; a rejected save leaves the file and history unchanged. A plugin without a declaration or program keeps the raw YAML block. *New plugin* offers the programs without a config file and the plugins of the last plugin check, and it takes any name. The next plugin check installs a program that the release ships ([ADR 0197](adr/0197-a-new-plugin-file-needs-no-program.md)). *Delete* removes a plugin file after a confirmation that names the pages and plans which use it; a copy stays in the history. A read-only `config/` shows a read-only state, and a save or delete answers `403`.
- `firmware.version` moved to the device files ([ADR 0188](adr/0188-a-firmware-pin-per-device.md)). A manifest that still carries the key loads, but the key has no effect. The manifest page offers *Move the pin to the devices*: it writes the pin into every device file without one and removes the key. A v3 migration does the same.

## Operator UI

The dashboard, the editors and their API are operator business: they show the instance's content (calendars, departures, energy, the displays' MAC addresses) and they write pages, plans, devices and display types ([ADR 0096](adr/0096-a-password-for-the-operator-ui.md)). `ui.password` protects all of it:

```yaml
ui:
  password: ${PAPERBOY_UI_PASSWORD}
```

- The password goes into `config/paperboy.yaml` through the environment, like every other secret; without `${…}` it would sit in the file in plain text.
- The browser shows its own login prompt, the user name is ignored. `curl -u :password http://…/api/devices` works for scripts. Requests without credentials answer `401` with a hint that names `ui.password`.
- Without the `ui` section the UI stays open, as it was before this option existed. Paperboy warns at startup when the listener is not loopback and no password is set. A password added or changed later applies to the next request, without a restart.
- A changed password ends the sessions of open tabs: their next request answers `401` and the browser asks again. There is no logout, because the browser keeps Basic credentials until it is closed; use a private window on a shared machine.
- The UI password is not the device key. A display keeps registering, syncing and downloading its pages with its own key ([ADR 0042](adr/0042-device-protocol.md), [ADR 0097](adr/0097-page-downloads-take-the-device-key.md)); the firmware images on `/firmware/` stay open, because they are public release artifacts. Requests from another site cannot write: they are refused with `403` even when the browser would send the password along.
- `ui.hosts` (optional) names the host names you type to reach the UI ([ADR 0136](adr/0136-harden-the-operator-ui.md)). Paperboy then answers no other `Host`; a request with another host gets `403`. This stops DNS rebinding, where a web page points its own name at Paperboy's address. List every name and IP address you use, including the name of a reverse proxy. The port does not matter. Without `ui.hosts` the UI accepts every host, and Paperboy warns at startup when the listener is not loopback.
- **Expose beyond the LAN:** Paperboy does not terminate TLS. The password and the page images of the displays travel through the LAN in clear text. Put a reverse proxy in front that terminates HTTPS and forwards to Paperboy's `-listen` address. A display in another network needs that public address as its Paperboy URL (`https://…`). The firmware verifies the certificate against the public CAs ([ADR 0108](adr/0108-verify-the-tls-certificate.md)), so a proxy with a Let's Encrypt certificate is enough. A self-signed certificate only works in the LAN over `http://`. The device needs a clock for the check. It gets one from NTP (`ntp_server`, default `pool.ntp.org`) after a power-on. A display in the trusted LAN can keep `http://<host>:<port>`. The device card shows the proxy's address as the last contact of the device ([ADR 0083](adr/0083-device-address.md)).


## Display types

A display type is `config/displays/<name>.yaml` ([ADR 0071](adr/0071-display-types-in-files-of-their-own.md)). The file name is the name that a device uses as `display_type:`. A page serves every type of its kind by its base layout, or one type through an entry in its `variants` map ([ADR 0264](adr/0264-variants-inside-the-page-file.md)). Paperboy parses the file as strictly as pages and plans. A broken file rejects the configuration and names the file.

```yaml
kind: image
size: [800, 480]
gray_levels: 4     # 1, 4 or 16 (16 needs a panel and firmware that draw it)
ppi: 125           # pixels per inch, required for image displays (800 px / 163 mm)
text_scale: 1.0    # optional: factor of the 16 px base text, 0.5–10.0 (default 1.0)
row_density: 4     # optional: list rows per 100 base pixels, 2–12 (default 4)
column_density: 6  # optional: characters per 100 base pixels, 2–20 (default 6)
min_refresh: 60s   # never report a shorter interval
power: auto        # auto (default), battery or mains (ADR 0051)
rotation: 0        # optional: page → panel, 0, 90, 180 or 270 (ADR 0102)
status_bar:        # every image display type has a status bar (ADR 0168, 0195)
  height: 24        # base pixels at 100 %; follows text_scale
  page_indicator: true  # 3/7 behind the title; true by default
  temperature: true # the device's room temperature, when it measures one
  humidity: true    # the device's room humidity, when it measures one
  clock: time       # time, date, datetime or none
  battery: true     # the battery icon of the device that shows the page
```

- A display type with `kind: text` is a text display ([ADR 0044](adr/0044-text-displays-on-the-device-api.md)). `size: [columns, rows]` is in characters and at most 80 × 24. `charset: utf8|ascii|hd44780` defaults to `utf8`. Paperboy rejects `gray_levels`, `ppi`, `text_scale`, `row_density` and `column_density` for a text display.
- An image display type needs `ppi`, its pixel density (pixels per inch, 20–1000; [ADR 0050](adr/0050-physical-scaling-by-display-ppi.md)). The density does not depend on the orientation: compute it from either side, `ppi = pixels × 25.4 / millimetres` of the active area. It stays the true hardware density: it converts pixels to millimetres and suggests the text scale. It does not set the text size ([ADR 0208](adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).
- `text_scale` is the factor of the 16 logical-pixel base text, from 0.5 to 10.0, default 1.0 (100 %). A file without the key uses 100 %. The base text is capped at 0.12 of the display height and floored at 8 px ([ADR 0208](adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)). The display type editor shows a percentage and a dialog calculator. The calculator suggests `ppi / 72`, which keeps 16 pt physical; *Apply* writes it. There is no view distance field and no stored default scale. The file keeps only `text_scale` ([ADR 0209](adr/0209-the-display-scale-calculator-uses-ppi.md)). A page and a cell cannot override the text size, the padding or the rule.
- `row_density` and `column_density` set the density of the lists on an image display type ([ADR 0218](adr/0218-the-display-type-sets-the-list-density.md)). `row_density` counts list rows per 100 base pixels, default 4 and range 2 to 12. `column_density` counts characters per 100 base pixels, default 6 and range 2 to 20. Base pixels are `text_scale × 16`, capped at 0.12 of the height. Paperboy resolves one row role for every list of the type: `targetPitch = 100 × effective text scale / row_density` and `targetWidth = 100 × effective text scale / column_density`. It takes the largest of `Body`, `Micro` and `Tiny` within both and falls back to `Tiny`. A page and a cell cannot set the density.
- A page style has one key, `divider: true`. It draws a rule at every split boundary at the rule width. Format 5 removed `text_size`, `padding` and `rule` from the page style and every cell style block. Format 6 replaced the page grid with a weighted split layout and removed the display type `grid` ([ADR 0261](adr/0261-a-split-layout-for-image-pages.md), [0262](adr/0262-n-ary-layouts-and-no-variants.md)). `paperboy migrate` converts an old instance.
- The status bar height, padding, rule and text follow `text_scale`. `height` is in base pixels at 100 %.
- `size` is the page Paperboy composes, not necessarily the panel's native orientation. A portrait page on the STICKY or the E1001 is a display type with `size: [480, 800]` at the same `ppi`, plus `rotation: 90` or `270` ([ADR 0102](adr/0102-rotate-pages-onto-the-panel.md)). The rotation is the default for devices of the type; a device overrides it for its mounting. Text displays have no rotation.
- `rotation` turns the composed page clockwise before the firmware paints it: `0` keeps the orientation the firmware was built for, `90` and `270` suit a portrait page on a landscape panel, `180` turns a landscape page upside down. The value belongs to the physical mounting, so a device may override it in its own file.
- Every image display type has a `status_bar` ([ADR 0168](adr/0168-a-header-band-per-display-type.md), [0195](adr/0195-a-status-bar-above-or-below-the-grid.md), [0208](adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)). `height` is in base pixels at 100 %, 24 by default; the rendered height follows `text_scale`. The title and its `page_indicator` (default `true`) sit on the left. The right group is right-aligned: `temperature` and `humidity` (each a switch, shown when the device measures it), `clock` (`time`, `date`, `datetime` or `none`, default `time`) and `battery` (the icon without a percentage). A page hides the bar with `status_bar: false`. The old `header` and `status_line` keys stay readable. A device puts the bar above or below its grid with `status_bar: header` (default) or `status_bar: footer`.
- Create, edit and rename display types at `/ui/display-types` ([ADR 0071](adr/0071-display-types-in-files-of-their-own.md), [0079](adr/0079-rename-config-items.md)). The files stay the source of truth, so Paperboy picks up a hand edit on the next request. A rename moves `config/displays/<name>.yaml` and nothing else. The pages and devices that keep the old name stay editable. A device whose display type is missing answers with 503 until its file is fixed. Delete works in the editor ([ADR 0073](adr/0073-edit-creates-and-deletes.md)). The confirmation names the devices that keep pointing at the missing type, and a version stays under `state/history/`.
- Paperboy needs at least one display type. Without one it rejects the configuration (see [Configuration](#configuration)). Several devices can share a display type. No device has to use a type.

## Devices

A device is `config/devices/<id>.yaml` ([ADR 0070](adr/0070-devices-in-their-own-files.md)). The file name is the stable device ID (a-z, 0-9, `-`). It appears in logs and in `GET /api/devices`, while its state lives under its MAC in `state/devices/` ([ADR 0080](adr/0080-device-state-per-mac.md)). Paperboy parses the file as strictly as pages and plans. A broken file rejects the configuration and names the file.

```yaml
display_type: e1001
protocol: paperboy      # the default; devices running the Paperboy firmware (ADR 0042)
mac: "AA:BB:CC:DD:EE:01"
plan: standard          # config/plans/standard.yaml; without one a notice page
refresh: 10m            # optional, else defaults.refresh
power: mains            # optional, overrides the display type (E1001 on USB, ADR 0051)
rotation: 0             # optional, overrides the display type (ADR 0102)
status_bar: footer     # optional: header (default) or footer (ADR 0195)
firmware: v1.2.3        # optional: hold, or pin an image of this hardware (ADR 0188)
touch: false            # optional: the device has a digitiser (ADR 0226)
```

- `protocol` accepts only `paperboy` (the default): devices running the Paperboy firmware ([ADR 0042](adr/0042-device-protocol.md)). Paperboy rejects `trmnl` and `opendisplay` (both removed) and `text-http`/`image-http` (the device API replaced them, [ADR 0044](adr/0044-text-displays-on-the-device-api.md)).
- `plan` should name an existing `config/plans/<name>.yaml`. Paperboy logs a missing or broken plan and shows a notice page instead of rejecting the configuration, so you can add a plan file while the server runs ([ADR 0047](adr/0047-config-reload.md)). Without `plan`, the device shows a notice page in the configured language (*No plan configured* / *Kein Plan konfiguriert*).
- Create and assign devices in the editor at `/ui/devices` ([ADR 0070](adr/0070-devices-in-their-own-files.md)). The files stay the source of truth, so Paperboy picks up a hand edit on the next request.
- Paperboy keeps the source address of the last register, sync or text poll in the state file of the device (`client_ip`, [ADR 0083](adr/0083-device-address.md)). It shows the address on the device card, in the devices tab and in `GET /api/devices`. The address comes from the connection, never from a header, so a reverse proxy in front of Paperboy would show its own address.
- Pages and notice pages go only to a device that identifies itself with its key ([ADR 0097](adr/0097-page-downloads-take-the-device-key.md)); the firmware sends it with the image download. A key only reaches pages of its own display type. The device card shows the last served image through the UI route `/api/devices/<id>/image`, which needs `ui.password` like the rest of the operator UI.
- A display that registers without a key shows a six-character code on its panel. Press *Pair* in the device editor and type the code; the display takes its key within seconds while its setup screen is up ([ADR 0109](adr/0109-pair-a-display.md)). The display repeats its register, so no reset is needed. The code is valid for ten minutes and five attempts. A display that is forgotten with *Forget* pairs again.
- `firmware` accepts `hold` or a version like `v1.2.3`. A version pins the image of the device's own hardware, so a newer image in `bin/firmware/` is not offered. An empty field offers the newest image. A pin whose image is missing offers nothing and logs a line ([ADR 0188](adr/0188-a-firmware-pin-per-device.md)).
- `touch` marks whether the device has a digitiser; a tap then chooses a tile and a swipe moves between page windows in the expose view ([ADR 0226](adr/0226-an-expose-view.md), [0227](adr/0227-swipe-gestures-on-the-expose-view.md)). The expose view opens on every image device with a plan. If the key is absent, the value the firmware reported counts.
- `rotation: 0|90|180|270` overrides the rotation of the display type for one mounting ([ADR 0102](adr/0102-rotate-pages-onto-the-panel.md)): the same `sticky-portrait` type serves a panel that hangs the other way up with `rotation: 270` on its device file. Absent inherits the display type's value; text displays reject a rotation. The firmware applies it while painting and maps touches into the same page, so a tap lands on the point it shows.
- `status_bar: header|footer` places the display type's status bar above or below the page ([ADR 0195](adr/0195-a-status-bar-above-or-below-the-grid.md)). `header` is the default. A text display has no status bar. The old `status_line` key stays readable.
