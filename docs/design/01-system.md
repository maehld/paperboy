[← Design documents](README.md) · [Paperboy](../../README.md)

# System

## What Paperboy is

Paperboy is a display service for e-paper and text displays. It composes pages from widgets, selects a page by a plan and delivers it to a device.

The service holds no data of its own. Every value on a page comes from a plugin: a long-running program that draws a widget into exactly the size of its cell. Paperboy composes the pages, caches them and delivers them.

Paperboy's own firmware runs on the devices ([ADR 0232](../adr/0232-own-idf-firmware-family.md), [ADR 0286](../adr/0286-remove-the-esphome-firmware-family.md)). The ESP-IDF family under `firmware/idf/` covers Sticky, E1001, E1003 and esp32-lcd2004 ([ADR 0243](../adr/0243-port-lcd2004-to-the-own-idf-firmware.md), [ADR 0283](../adr/0283-name-the-diy-text-board-and-configure-its-i2c-bus.md)). An image device sleeps, wakes for one cycle, asks for the next page, paints it and sleeps again. The esp32-lcd2004 stays awake on mains power and polls its text.

Version 2 ([ADR 0049](../adr/0049-plugin-widgets.md)) replaced the data document of version 1: that document held values, and a layout put them on a page. Now a plugin draws its widget itself. The old ADRs stay as history; this documentation describes only version 2.

## Parts

| Part | Runs as | Job |
|---|---|---|
| Paperboy | one Go binary | configuration, plans, page composition, device API, operator UI, downloads |
| Plugins | one child process per plugin | fetch data and draw widgets |
| Firmware | on the device | register, sync, download, paint, sleep |
| Instance directory | files on disk | configuration, content, plugin programs and state |

Paperboy imports no package of another service. A plugin that needs another service talks to it itself. Paperboy talks only to its plugins, over stdin and stdout.

## Process model

Paperboy is a single process with a single HTTP listener. The device API and the operator UI share that listener. The routes decide which of the two a request belongs to. So the device API stays open while the UI has a password ([ADR 0096](../adr/0096-a-password-for-the-operator-ui.md)). HTTP responses use a 30 s write deadline by default. Routes that wait for plugins raise it to two plugin timeouts plus a margin. File streams such as firmware and page downloads use a 15-minute deadline.

A plugin is a child process. Paperboy starts it on first use, sends its configuration once and keeps it running. A plugin that exits or does not answer within its `timeout` is killed and started again ([ADR 0049](../adr/0049-plugin-widgets.md)).

Background loops keep the service warm:

- The configuration watcher reloads `config/paperboy.yaml` when it changes ([ADR 0047](../adr/0047-config-reload.md)).
- A stamp of name, size and modification time reloads when a file under `config/displays/`, `config/devices/` or `config/plugins/` changes.
- The widget host evicts idle entries and refreshes warm pages before they expire ([ADR 0049](../adr/0049-plugin-widgets.md), [0224](../adr/0225-per-page-demand-and-warm-pages.md)).
- The warm pass starts shortly before a contact and seeds the plugin cache for the pages the next sync can select ([ADR 0225](../adr/0225-per-page-demand-and-warm-pages.md)).
- At startup, one background pass loads saved page previews and renders only missing, changed, invalid or expired targets ([ADR 0230](../adr/0230-cache-expose-previews-on-disk.md), [0266](../adr/0266-pre-rendered-page-previews-across-the-operator-ui.md)).
- Each release train checks at startup and then once per its own interval ([ADR 0190](../adr/0190-check-the-release-trains-separately.md)).
- The metrics sampler records one server and plugin sample per minute and rolls it up into five-minute and hourly rows ([ADR 0288](../adr/0288-a-daily-jsonl-metric-store.md)).

Concurrency rule: a device request takes the configuration before it locks the state. It resolves the plan, its rule and the pages that fit before the lock ([ADR 0138](../adr/0138-resolve-plans-outside-the-state-lock.md)) and applies the page cursor under it. It renders, draws and writes without the lock. The values of a plan condition are read before the lock too ([ADR 0127](../adr/0127-plan-conditions-are-values.md)). A plugin request therefore never runs while the state lock is held, and a slow plugin cannot block the other devices. Every change to one device state, including a queued page or a manual alert, holds that device's state lock from the snapshot through the write.

Paperboy replaces its state files through a unique temporary file and a rename. The writer syncs the temporary file before the rename and the directory after it. A power loss leaves the old file or the new one, never empty or truncated. Two editors, a repeated sync or a plugin that saves at the same time therefore leave a complete file, never a mix. The server log appends complete lines to its daily files instead ([ADR 0288](../adr/0288-a-daily-jsonl-metric-store.md)). The metric day files under `state/metrics/` and the device log day files under `state/logs/devices/` are append-only too ([ADR 0288](../adr/0288-a-daily-jsonl-metric-store.md)). A sync appends one line outside the state lock, and a torn last line is ignored. Retention deletes whole day files when a new day file opens.

Three memory caches hold composed pages ([ADR 0139](../adr/0139-bound-the-page-caches.md), [0230](../adr/0230-cache-expose-previews-on-disk.md)). The rendered pages hold at most 256 entries, and an entry older than 24 hours goes. A reused render refreshes its timestamp, so a page in use does not age out. The notice pages hold at most 500 entries and drop the least recently used. The saved image previews hold at most 32 entries and drop the least recently used; their files stay under `cache/previews/`. A dropped page is composed again on the next request, and a dropped preview is read from its file. Text preview lines are read from their files and have no memory entry. A device that asks for a dropped notice gets `404` and keeps its screen until the next sync. The notes that suppress repeated refusal logs keep at most 256 paths.

## Data flow

1. A device wakes and calls `POST /api/device/sync`. The operator UI can ask the same questions for a plan preview or for the virtual display instead.
2. Paperboy reads the values that the plan's conditions name, one request per plugin, and keys them by `plugin/value`. The normal value cache answers a poll that repeats them.
3. The plan selects a page: the first rule whose time window, weekdays and value conditions match, else its fallback. A page that does not fit the device's display type is skipped ([ADR 0049](../adr/0049-plugin-widgets.md)).
4. The page composes its cells. All widgets of an image page or all values of a text page go to the plugin host in one request per plugin. The render therefore costs one round trip per plugin, not one per cell.
5. The plugin host answers from its cache. A missing or expired entry is drawn or answered by the plugin process.
6. Paperboy quantizes every widget image to the gray levels of the display type, pastes it one to one into the page and hashes the pixels. A text page formats its values and lays them into its boxes (ADR 0118).
7. The finished page is kept in memory as PNG and as its hash. A device downloads it from `/pages/{display type}/{page}/{hash}.png`, or as QOI with `?format=qoi` for the firmware ([ADR 0072](../adr/0072-pages-as-qoi.md)). A shared image render also updates its saved page preview ([ADR 0230](../adr/0230-cache-expose-previews-on-disk.md), [0266](../adr/0266-pre-rendered-page-previews-across-the-operator-ui.md)).
8. The device paints the page, reports its battery and goes back to sleep, or stays awake for further input.
9. A page that cannot be composed becomes a notice page (`/hints/{hash}.png`), never an error.

## Instance directory

All content lives in one directory, selected with `-instance <dir>`; the default is `.` ([ADR 0183](../adr/0183-a-role-based-instance-layout-and-the-v3-migration.md)). Four roots separate the files by what a loss means.

```text
config/paperboy.yaml                       the instance manifest, with format: 6
config/displays/<name>.yaml                display types
config/devices/<id>.yaml                   devices
config/pages/<page>.yaml                   a page for its kind, with its optional variants (ADR 0264)
config/plans/<name>.yaml                   plans
config/plugins/<name>.yaml                 one plugin: version, timeout, env, config
bin/plugins/<plugin>[-v<version>]          plugin programs, optional
bin/firmware/<hardware>-idf-v<version>.bin firmware images (ADR 0232)
bin/firmware/<image>.manifest              signed OTA manifest of an image (ADR 0234)
state/devices/<MAC>.json                   device state
state/metrics/devices/<MAC>/wake/<YYYY-MM-DD>.jsonl  wake events, 28 days (ADR 0288)
state/metrics/devices/<MAC>/battery/hours/<YYYY-MM-DD>.jsonl  hourly battery samples, 30 days (ADR 0288)
state/metrics/devices/<MAC>/battery/days/<YYYY-MM-DD>.jsonl  daily battery averages, 366 days (ADR 0288)
state/metrics/devices/<MAC>/battery/charges/<YYYY-MM-DD>.jsonl  finished reported charges, 366 days (ADR 0288, 0293)
state/metrics/server/minutes/<YYYY-MM-DD>.jsonl      server samples, 7 days (ADR 0288)
state/metrics/server/five-minutes/<YYYY-MM-DD>.jsonl five-minute rollups, 28 days (ADR 0288)
state/metrics/server/hours/<YYYY-MM-DD>.jsonl        hourly rollups, 366 days (ADR 0288)
state/logs/devices/<MAC>/<YYYY-MM-DD>.jsonl device log lines, 28 days (ADR 0288)
state/plugins/<plugin>/state.json          plugin state Paperboy writes (ADR 0081)
state/plugins/<plugin>/blobs/<name>        files a plugin hands to Paperboy
state/history/<kind>/<label>/               versions Paperboy wrote, with metadata
state/history/config/<version>              the manifest versions, without a label (ADR 0183)
state/logs/server/<YYYY-MM-DD>[.<part>].log server log: 7 days, at most 8 MiB per UTC day (ADR 0288)
state/migrations/v3-<stamp>/               snapshot of a v3 migration
state/migrations/v4-<stamp>/               snapshot of a format 4 migration
state/migrations/v5-<stamp>/               snapshot of a format 5 migration
cache/previews/<display type>/<page>.png      saved page previews for image pages (ADR 0230, 0266)
cache/previews/<display type>/<page>.json     saved text preview lines for text pages (ADR 0266)
cache/releases/<train>/cache.json          release lists per release train (ADR 0090)
cache/tmp/                                 download staging, emptied at startup
```

`config/` is a decision, `state/` is continuity, `bin/` is function and `cache/` is time. The backup is `config/` and `state/`; `cache/` is never backed up. `bin/` is backed up only for hand-built programs and images.

The file name is the stable name. A page file is named by its page name; its variants live in the same file and use the display type name as their key. A device file is named after the device ID. A display type file carries the name that pages and devices refer to. Renaming a file therefore means renaming a reference; the editor names the references and moves the file only ([ADR 0079](../adr/0079-rename-config-items.md), [0262](../adr/0262-n-ary-layouts-and-no-variants.md), [0264](../adr/0264-variants-inside-the-page-file.md)).

`bin/` is optional. Paperboy finds a program in `bin/plugins/` first and on `PATH` second. A pin and the highest downloaded version decide between several programs ([ADR 0060](../adr/0060-download-from-releases.md), [0075](../adr/0075-plugin-versions.md)).

A v3 instance has no `config/` and no `format`. A format 4 instance has `config/` and `format: 4`; a format 5 instance carries `format: 5`. The loader rejects them as `ErrLayout`. The server then starts in migration mode when the binary can convert that format ([ADR 0261](../adr/0261-a-split-layout-for-image-pages.md)). In migration mode it serves only `/ui/migrate` behind the old UI password and host checks. Device routes answer `503`, and plugins and background loops do not start. The page shows a dry-run report. The operator confirms the migration there, or runs `paperboy migrate -instance <dir>` for recovery or automation.

The migration snapshots `config/` under `state/migrations/` before it writes ([ADR 0183](../adr/0183-a-role-based-instance-layout-and-the-v3-migration.md), [0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md), [0261](../adr/0261-a-split-layout-for-image-pages.md)). A v3 or format 4 tree converts in one run to format 6. A format 5 tree converts directly to format 6. A dry run converts a staged copy and loads it, so it reports the errors of the real run. On success the server loads the new configuration and returns to the normal UI without a restart. The operator steps are in [releases](../releases.md#upgrading-to-format-6).

Old instances from version 1 still carry `providers/` and `icons/`. Nothing reads them, and they can be deleted by hand.

## Server log

Paperboy writes its log to stderr and to `state/logs/server/` ([ADR 0288](../adr/0288-a-daily-jsonl-metric-store.md)). The command opens the file writer at startup, before the configuration loads. A failed open keeps stderr and logs the error once. The writer starts at `info`.

The log uses the `slog` text format with time, level, message, source and attributes. Each line is plain text, so `device=living-room` stays searchable. The log files use mode `0600` and their directories `0700`. The writer appends complete lines to the current UTC day file. It rotates within a day into 1 MiB parts. The base file counts among at most eight files per UTC day. The writer drops the oldest part of that day first. The log keeps seven UTC days and stays within 56 MiB. Retention runs only when the writer opens a new UTC-day file, never at startup.

The top-level `log` block of `config/paperboy.yaml` sets `console` (stderr) and `file`. Each value is `info` or `debug`; a missing block or key means `info`. The loaded levels apply after the configuration loads. The Server page under Configuration edits both levels through the manifest write rules and applies them on reload ([ADR 0290](../adr/0290-battery-stats-and-operator-ui-follow-ups.md)).

A redacting handler wraps both destinations and replaces registered secret literals with `***`. The configuration registers `ui.password`, `download.token` and expanded plugin secrets on every load. The device state registers device keys. Secret values therefore do not reach stderr or the log file. The operator UI shows the newest server lines and one display's device log at `/ui/system/logs` ([ADR 0290](../adr/0290-battery-stats-and-operator-ui-follow-ups.md)).

## Server metrics

The server sampler starts with `Server.Start` and stops when its context ends. It samples once per minute into a small buffer and appends one minute row to `state/metrics/server/minutes/` ([ADR 0288](../adr/0288-a-daily-jsonl-metric-store.md)). A five-minute row and an hourly row carry the same fields with `at` at the start of their interval. The sampler closes them from its buffered minute rows when the interval ends. A gap in the samples writes no fake row. A crash loses the last interval, not the file.

A row carries process numbers, cache and storage sizes, work counters and event counters. The `process` block holds RSS, heap, goroutines, GC cycles and pauses, CPU seconds and percentage and `GOMAXPROCS`. The `storage` block holds widget and page cache entries and bytes, the download cache size and the size of `state/`. The `work` block holds syncs, renders, plugin calls, failed syncs and online devices. The `events` block holds the server start time and counts of plugin starts and restarts, configuration reloads, firmware offers and cache evictions. The `plugins` object maps each plugin to its cumulative counters and cache hits and misses. Each plugin row carries its generation, `started_at`, starts and restarts and last exit with a bounded stderr tail. It also carries latency p50 and p95, memory, CPU and the cache miss reasons.

The sampler reads a snapshot of the caches and the plugin host, then writes outside the state lock and the host lock. A sampling error logs once and never stops the server. The minute tier keeps 7 days, the five-minute tier 28 days and the hourly tier 366 days. Retention deletes whole day files when a new UTC day file opens. The reader opens the covering day files and skips malformed or torn lines; a missing tier reads as empty.

## Configuration

`config/paperboy.yaml` is the manifest. It is parsed strictly: an unknown key is an error with its line. The top level holds singletons only:

| Key | Content |
|---|---|
| `format` | `6`; a missing value is a v3 instance, a lower value needs the migration, a higher value needs a newer Paperboy |
| `language`, `timezone` | Language and zone for every page, plan and plugin ([ADR 0033](../adr/0033-global-language-and-timezone.md)) |
| `download` | `source`, `token`, `interval`, `plugin_interval`, `firmware_interval`, `plugin_channel`, `firmware_channel` ([ADR 0060](../adr/0060-download-from-releases.md), [0062](../adr/0062-plugin-updates-and-download-control.md), [0089](../adr/0089-release-channels.md), [0190](../adr/0190-check-the-release-trains-separately.md)) |
| `defaults` | `refresh` |
| `preview_max_age` | Freshness limit of a saved page preview; default 24h, at least 1m ([ADR 0266](../adr/0266-pre-rendered-page-previews-across-the-operator-ui.md)) |
| `log` | `console` and `file` levels, `info` or `debug`; default `info` ([ADR 0288](../adr/0288-a-daily-jsonl-metric-store.md)) |
| `firmware` | `update`; a pin belongs to the device file ([ADR 0188](../adr/0188-a-firmware-pin-per-device.md)) |
| `ui` | `password` and `hosts` for the operator UI ([ADR 0096](../adr/0096-a-password-for-the-operator-ui.md), [0136](../adr/0136-harden-the-operator-ui.md)) |

Each plugin has its own file, `config/plugins/<name>.yaml`, with `version`, `timeout`, `env` and `config` ([ADR 0183](../adr/0183-a-role-based-instance-layout-and-the-v3-migration.md)). The file name is the plugin name. An empty file loads the plugin with its default config. The values expand `${VAR}` from the environment, `$$` becomes `$`, and an unset variable is an error. Secrets therefore stay out of the file. The plugin name `paperboy` is reserved for the built-in plugin, and a `command` key is rejected with a hint.

`GET /ui/config` is named Server in the rail and edits the manifest; `GET /ui/config/plugins/<name>` edits one plugin file ([ADR 0184](../adr/0184-a-config-editor.md), [0290](../adr/0290-battery-stats-and-operator-ui-follow-ups.md)). A form save changes the `yaml.Node` of the file, so comments and `${VAR}` references survive. The editor validates with the loader's reader. It keeps `format` at 6, replaces the file atomically and keeps the content it overwrites as a version with source `ui`. A read-only `config/` shows a read-only state, and a save answers `403`.

The sections `plugins`, `display_types` and `devices` of v3 are rejected with a hint. Display types are files under `config/displays/` ([ADR 0071](../adr/0071-display-types-in-files-of-their-own.md)), devices are files under `config/devices/` ([ADR 0070](../adr/0070-devices-in-their-own-files.md)). `server` and `providers` are rejected the same way. The removed battery keys `defaults.battery`, a device `battery` block and `firmware.min_battery_volts` are rejected with a hint to the code profiles ([ADR 0183](../adr/0183-a-role-based-instance-layout-and-the-v3-migration.md)).

## Reload

The whole configuration reloads on change ([ADR 0047](../adr/0047-config-reload.md)). Each handler reads a snapshot through `Server.config()`, so a request that runs during a reload works on one consistent view. The file check runs outside the reload lock, and an unchanged request reads the immutable snapshot without locking.

A save through the config editor is a file change like a hand edit. The watcher applies it without a reload endpoint ([ADR 0184](../adr/0184-a-config-editor.md)).

- A broken file keeps the last valid configuration and logs the error. The service never stops because of a typo.
- A start with a broken file serves an empty configuration until the file loads.
- The background loop hands the plugin files to the widget host every two seconds. A changed specification restarts the plugin, and a removed one drops its cached results.
- A reload refreshes saved page previews whose page or display type file changed ([ADR 0266](../adr/0266-pre-rendered-page-previews-across-the-operator-ui.md)).
- A named plan that is missing no longer aborts the start.
- A device whose display type is not configured still loads, but carries a `Problem`. Its sync and text poll answer 503 with the reason ([ADR 0079](../adr/0079-rename-config-items.md)).

## Code map

The repository has three Go modules ([ADR 0146](../adr/0146-server-plugins-and-firmware-in-their-own-directories.md)). `server/` is the service. `plugins/` holds the shipped plugin programs. `sdk/` holds the public plugin protocol and the shared drawing. `go.work` binds them for local builds.

| Path | Responsibility |
|---|---|
| `server/cmd/paperboy/` | Startup, `migrate`, options and the example configuration |
| `server/cmd/ota-sign/` | OTA manifest key generation, signing and verification (ADR 0234) |
| `server/internal/paperboy/` | Configuration, layout and migration, device API, plans, state and history, operator UI, downloads |
| `server/internal/atomicfile/` | Replace a file in one step |
| `server/internal/page/` | Page parsing and composition from widgets and values |
| `server/internal/plan/` | Plans: windows, pages, refresh windows and triggers |
| `server/internal/widget/` | Plugin processes, widget and value cache, background refresh |
| `server/internal/builtin/` | Built-in plugin `paperboy`: status bar, title, text, clock, logo, battery, device status, readings |
| `server/internal/download/` | Release lists, archives and verification |
| `server/internal/duration/` | Durations in the configuration and in plans |
| `server/internal/format/` | Text helpers shared with the built-in plugin |
| `server/internal/ident/` | The name rule of pages, plans, displays, plugins and devices |
| `server/internal/otamanifest/` | Signed OTA manifest format and Ed25519 helpers (ADR 0234) |
| `server/internal/reading/` | Catalog of the readings a device may report |
| `server/internal/semver/` | Version grammar of programs and images |
| `server/internal/stats/` | Timers, gauges and process numbers for the Stats pages |
| `server/internal/strictyaml/` | One YAML document with known fields only |
| `plugins/cmd/<plugin>/` | The shipped plugin programs, one program per plugin |
| `plugins/internal/imagelimit/` | Pixel budget for an image from an untrusted source |
| `sdk/plugin/` | Public plugin protocol and its Go helper |
| `sdk/render/` | Fonts, palettes and drawing shared by Paperboy and plugins |
| `sdk/shopicons/` | The Shopicons paths and rasterizer shared by the built-in plugin and evcc |
| `firmware/idf/` | The ESP-IDF firmware family: shared core and the Sticky, E1001, E1003 and esp32-lcd2004 board layers |
| `docs/` | These documents, the ADRs, the topic pages and the plugin reference |

## Decisions

[ADR 0028](../adr/0028-paperboy-eigenes-repository.md), [0029](../adr/0029-repository-trennung-umgesetzt.md) (own repository) · [0031](../adr/0031-everything-in-english.md) (English) · [0033](../adr/0033-global-language-and-timezone.md) (language and timezone) · [0037](../adr/0037-instance-directory-layout.md) (instance directory, layout superseded by [ADR-0183](../adr/0183-a-role-based-instance-layout-and-the-v3-migration.md)) · [0047](../adr/0047-config-reload.md) (reload) · [0049](../adr/0049-plugin-widgets.md) (v2 and plugin widgets) · [0056](../adr/0056-repository-layout-and-release-trains.md) (repository and release trains) · [0070](../adr/0070-devices-in-their-own-files.md), [0071](../adr/0071-display-types-in-files-of-their-own.md) (device and display type files) · [0079](../adr/0079-rename-config-items.md) (renaming) · [0096](../adr/0096-a-password-for-the-operator-ui.md) (UI password) · [0127](../adr/0127-plan-conditions-are-values.md) (conditions are values) · [0138](../adr/0138-resolve-plans-outside-the-state-lock.md) (plans outside the state lock) · [0139](../adr/0139-bound-the-page-caches.md) (bounded page caches) · [0146](../adr/0146-server-plugins-and-firmware-in-their-own-directories.md) (one directory per deliverable) · [0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (format 5 and the format 4 migration), [0261](../adr/0261-a-split-layout-for-image-pages.md) (format 6, the split layout and the migration UI) · [0234](../adr/0234-signed-ota-manifests.md) (signed OTA manifests) · [0286](../adr/0286-remove-the-esphome-firmware-family.md) (the ESPHome removal)
