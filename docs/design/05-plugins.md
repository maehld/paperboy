[← Design documents](README.md) · [Paperboy](../../README.md)

# Plugins

A plugin is a long-running program that draws widgets. Paperboy starts it, configures it once and then asks it for widgets and values. Every value on a page comes from a plugin; Paperboy itself holds no data.

The reference of the protocol is [`../plugins/protocol.md`](../plugins/protocol.md), and every shipped plugin has its own page under [`../plugins/`](../plugins/README.md). This document describes how the parts fit together.

## A plugin in the instance

A program is found in `bin/plugins/` first and on `PATH` second ([ADR 0060](../adr/0060-download-from-releases.md), [0075](../adr/0075-plugin-versions.md)). Within one directory:

1. an unversioned `<plugin>` wins,
2. then the pinned version,
3. then the highest `<plugin>-v<version>`.

The resolved path is part of the plugin's specification, so installing a new version restarts the plugin and drops its cached widgets. The name `paperboy` is reserved for the built-in plugin.

## The protocol

Paperboy and the plugin exchange one JSON object per line: a request on stdin, an answer on stdout with the same `id`. The protocol version is 20 ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md), [0125](../adr/0125-remove-the-text-widget-path.md), [0126](../adr/0126-a-schedule-event-for-plugin-demand.md), [0127](../adr/0127-plan-conditions-are-values.md), [0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md), [0218](../adr/0218-the-display-type-sets-the-list-density.md), [0224](../adr/0224-remove-widget-actions.md), [0231](../adr/0231-argument-choices-can-depend-on-another-argument.md), [0265](../adr/0265-plugin-change-hints-bound-the-device-sleep.md), [0267](../adr/0267-a-plugin-config-form-and-a-validation-request.md), [0269](../adr/0269-a-schema-for-plugin-config-arrays-and-maps.md), [0274](../adr/0274-preferred-widget-sizes-are-editor-hints.md), [0280](../adr/0280-measure-widget-fit-sizes-in-the-editor.md)). Paperboy requires protocol 13 and rejects older plugins at the version check ([ADR 0058](../adr/0058-plugin-protocol-version-check.md), [0081](../adr/0081-plugin-state-over-the-protocol.md)). It accepts a newer version. The protocol grew additively until version 8. Version 5 introduced state and blobs. Version 8 removed the text action. Version 9 adds an inbound schedule event and the `enum` value type, and removes conditions. Version 10 added the complete options of an action with an `active` flag; version 13 removes plugin actions. Version 11 replaces the widget `style` block with the `layout` block and removes `page.ppi`. Version 12 adds the display's list row size as `row_px`. Version 14 adds argument choices that depend on another argument. Version 15 removes the widget `sizes` spans and the `Span` type ([ADR 0261](../adr/0261-a-split-layout-for-image-pages.md)). Version 16 adds the optional `next_change` hint to a widget result and a value ([ADR 0265](../adr/0265-plugin-change-hints-bound-the-device-sleep.md)). Version 17 adds `validate_config`, `config_errors` and `Arg.secret` ([ADR 0267](../adr/0267-a-plugin-config-form-and-a-validation-request.md)). Version 18 adds the recursive `Arg` schema for list items, map values, object fields and one-of choices ([ADR 0269](../adr/0269-a-schema-for-plugin-config-arrays-and-maps.md)). Version 19 adds the optional `preferred_width` and `preferred_height` widget hints ([ADR 0274](../adr/0274-preferred-widget-sizes-are-editor-hints.md)). Version 20 removes the static widget size hints and adds the optional `complete` result flag and `FitRenderer` ([ADR 0280](../adr/0280-measure-widget-fit-sizes-in-the-editor.md)). An older plugin cannot draw a logical layout, so rebuild every plugin against the current SDK. `Message.CheckVersion` runs on every answer; a wrong version fails that plugin with one clear log line instead of a broken page.

Besides answers, Paperboy may send a line without `id`: the schedule event names when it next needs the plugin's data. An event without `next_refresh` means no demand now. It goes only to a plugin that reports version 9 or newer. A plugin that relies on the schedule requires version 9 and refuses an older host. A plugin ignores events it does not know. `sdk/plugin.Demand` receives the event. `Wait(ctx, floor)` sleeps until the named moment minus 30 seconds, wakes on a new schedule, and never returns earlier than `floor` after the call. A plugin calls it after each fetch, so the floor counts from the end of the fetch. The event format is `{"event":"schedule","next_refresh":"…"}`.

Paperboy computes the demand per plugin from the configured devices. It takes the expected contact (`last_seen + refresh` of the last sync). It also takes the candidate pages that fit the display type. These are the cursor page, the cycle successor or first page, trigger targets and a valid queued page. It covers the values of every trigger condition. A device that is late or never seen adds no demand until it contacts again, so a powered-off device cannot keep a plugin polling. Previews and the virtual display add no demand either.

| Action | Request carries | Answer carries |
|---|---|---|
| `configure` | The plugin's `config`, `env`, `language`, `timezone` | Nothing, or an error |
| `validate_config` | A candidate `config` (expanded), `language`, `timezone`, `now` | Nothing, or `config_errors` (protocol 17) |
| `state` | The stored state and the declared blobs | New state and changed blobs |
| `describe` | – | Widgets, values, config keys, blob names, version |
| `render` | Widgets with their `layout` block and `args` | One base64 PNG per widget |
| `values` | The value keys a text page needs and `value_args`, the arguments of that set | `values` per key |

`validate_config` checks a candidate config through an optional `ConfigValidator` interface ([ADR 0267](../adr/0267-a-plugin-config-form-and-a-validation-request.md)). It performs no network operation, writes no state or blob, starts no background work and changes nothing in the running plugin. Paperboy sends it to a fresh process with no `configure` and no state request. `Configure` calls the same validation function. The answer carries `config_errors` as a list of `{key, message}` objects; an empty key is a form-level message. `Message.error` stays a request failure. A plugin below protocol 17 cannot answer the request; Paperboy keeps its static checks and the current configure path.

Every request carries `language`, `timezone`, `now` and `levels`, the tone count of the display. The plugin rejects a request whose `timezone` cannot be loaded. `sdk/plugin` embeds `time/tzdata`, so no system timezone data is needed. `levels` is 1 to 256; a canvas falls back to 2, 4 or 16 tones when it cannot draw the value ([ADR 0107](../adr/0107-plugin-builds-reach-installations.md)). The request also carries the `page` with title, number, count and display size. It carries no `ppi`. A widget gets a `layout` block with its `cell` in panel pixels, `body_px`, `padding_px`, `rule_px` and `units`, the text budget in base-text cells ([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)). `layout.row_px` is one list row size per display type, so every list on a page shares it ([ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)).

`server_status` is Paperboy's own view of the devices (ADR 0115). It holds `current_device_status`, the device the page is rendered for, and `selected_devices_status`, a map of only the devices the page names in its widget arguments. A status names the id, display type, plan, hardware and firmware. It also names the contact state, last contact, power source, signal and battery reading. The measured values of the room follow as `readings`, keyed by the reading catalog ([ADR 0163](../adr/0163-the-readings-in-the-device-status-and-a-reading-widget.md)). The estimated runtime and the last page or error follow. It carries no key, MAC or address. A preview without a device gets the sample device `preview` with fixed values ([ADR 0123](../adr/0123-a-sample-device-in-previews.md)). Only the built-in plugin receives the object; a plugin process would cache stale rows.

A plugin answers with `version`, optionally `state`, `blobs`, `widgets`, `values`, `max_age`, `description`, `config_errors`, or a `changed` event.

A widget result and a value may carry the optional RFC 3339 `next_change` hint (ADR 0265). It names the earliest moment that answer may change. A Go plugin returns a value hint with `Value.WithNextChange` and a widget hint from the optional `NextChanger` interface after a successful render. A missing field means no statement; Paperboy ignores a malformed hint and a hint from a stale result. The plugin owns deterministic change moments from its data: a lesson boundary, a rotation slot, a departure countdown bucket. Unpredictable source changes stay under the plan ceiling.

## What a plugin declares

`describe` is how the editors learn what a plugin offers:

- **Widgets** with their arguments and optional completeness reporting. The editor measures sizes with render probes ([ADR 0280](../adr/0280-measure-widget-fit-sizes-in-the-editor.md)). There are no declared size hints or grid sizes.
- **Values** with name, title, type, unit, precision, progression, kind, enum keys and args. A text cell and a plan condition read them ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md), [0120](../adr/0120-arguments-for-values.md), [0122](../adr/0122-hide-and-progress-a-unit.md), [0127](../adr/0127-plan-conditions-are-values.md)). The unit is the base unit the plugin answers in; the progression names the larger steps Paperboy may use. An `enum` value declares its allowed keys. Paperboy rejects an answer outside them. The declaration carries no labels; a text cell labels the keys it shows.
- **Config keys**, the **blob names** that Paperboy stores for it, and its own **version**.

An argument declares its type, default, whether it is required and its description. It can also declare an `enum` of allowed values with `enum_labels` for the display text ([ADR 0055](../adr/0055-allowed-arg-values-and-gallery-form.md)). The stored value is the key; an editor without a label shows the key. `plugin.Values.Check` rejects a value outside the declared set, so a typo in a page fails loudly instead of drawing something unexpected. An argument with `depends_on` and `enum_by` takes its choices from the value of a sibling argument ([ADR 0231](../adr/0231-argument-choices-can-depend-on-another-argument.md)). Paperboy fills the `enum` of `paperboy/battery.device` and `paperboy/device-status.devices` with the configured device ids on every `/api/plugins` answer. An empty `enum_labels` key names the empty value for the editor. The built-in `Describe` stays enum-free, so a page that names a removed device still renders ([ADR 0123](../adr/0123-a-sample-device-in-previews.md)).

A configuration key can set `secret` on its `Arg` ([ADR 0267](../adr/0267-a-plugin-config-form-and-a-validation-request.md)). The editor then offers `Unset`, an `Env` reference or a `Plain` literal ([ADR 0285](../adr/0285-choose-unset-env-or-plain-for-a-config-secret.md)). It never shows a literal value. A structured key declares list `items`, map `values`, object `fields` and `one_of` choices ([ADR 0269](../adr/0269-a-schema-for-plugin-config-arrays-and-maps.md)). `Arg.order` puts related config keys together in the form. The form renders structured keys as recursive entry and map rows; the YAML textarea stays the no-JavaScript fallback. `plugin.CheckConfig` checks unknown keys, required keys, declared types, enums and nested schema values with one keyed `ConfigError` per failure. A plugin's `ValidateConfig` starts with that check and adds its cross-field rules. A key in `config/plugins/<name>.yaml` that the declaration does not name stays in the file and stays visible in the editor.

A widget that cannot draw anything in its cell reports `ErrTooSmall` with the cell size instead of leaving the cell empty. Paperboy draws its hatched notice with that reason, and every shipped plugin does this.

A Go plugin draws with `sdk/render` and can use the shared type scale, graphic scale and components of `sdk/design` ([design language](07-design-language.md), [ADR 0151](../adr/0151-a-shared-design-language-for-plugin-widgets.md), [ADR 0206](../adr/0206-scale-a-diagram-with-a-graphic-scale.md)). A photograph goes through `render.Dither`, which spreads the error onto the palette's tones. Text and line art go through `render.Quantize`, which keeps their edges crisp ([ADR 0221](../adr/0221-one-shared-dither-for-photographs.md)). The battery icon comes from `sdk/shopicons` ([ADR 0219](../adr/0219-the-battery-icon-is-a-shopicons-pictogram.md)). The packages are optional. A plugin keeps its own layout and can paint anything itself. Numbers come from `sdk/format.Number`, so one value never gets two spellings.

The four pilot plugins `weather`, `evcc`, `vicare` and `dexcom` offer a `values` widget. Its arguments are `title`, which may be empty, and an ordered `values` list of value keys; the order is the priority. The plugin formats each value and draws the cell with `design.Values`, so a wide cell gets tiles and a narrow cell a list ([ADR 0203](../adr/0203-a-shared-values-widget.md)). The shared component has no density, column or font-size argument. Old plugin arguments such as `columns` remain valid and are ignored for compatibility. The other plugins follow later.

## The plugin host

`server/internal/widget` owns the processes ([ADR 0049](../adr/0049-plugin-widgets.md)).

- A plugin starts on first use. After an exit, after its `timeout` (default 30 seconds, killed) and after a change of its specification it is started again. A new process may be another program, so it drops the describe answer and the cached results of the plugin. Removed plugins drop their cached results. A changed configuration invalidates in-flight requests. Their results never enter the cache. An unchanged configuration leaves in-flight requests and their generation alone. A removed plugin does not start from an old snapshot. The same timeout bounds writes to the plugin's stdin and kills a process that stops reading.
- A plugin starts without the host lock. Other plugins, statistics and shutdown continue while it configures. Only one start per plugin runs at a time. `describe` respects the failure pause.
- A plugin inherits an allowlist, not the environment of Paperboy ([ADR 0135](../adr/0135-a-minimal-environment-for-plugins.md)). The allowlist holds `PATH`, `HOME`, `USER`, `LOGNAME`, `SHELL`, `TMPDIR`, the locale and proxy variables, and what Windows needs to start a program. The configured `env` and `PAPERBOY_LANGUAGE`/`PAPERBOY_TIMEZONE` follow and replace an inherited value of the same name. A plugin never sees `PAPERBOY_UI_PASSWORD` or the release token.
- Paperboy does not sandbox a plugin: it runs with the rights of the operator and can read the instance directory. Install only plugins you trust. The environment allowlist limits what a compromised plugin reads first, not what it can reach.
- The cache is keyed by plugin, widget, arguments, layout, gray levels, page, language, timezone and device. An entry lives until the plugin's `max_age` (default 5 minutes). It is also not reused at or after its `next_change` hint (ADR 0265); such a miss counts as expired. The hint stored with an entry never extends its life.
- A warm pass every 5 seconds seeds the cache of pages the next sync can select. It sends their normal cell or value batches (ADR 0225).
- A background loop every 5 seconds refreshes only entries whose warm page names the approaching contact and whose cell is still on that page. It refreshes at most once per contact and only when the result stays fresh at that contact. A background refresh does not renew the idle timestamp. Preview entries and unselected pages are not refreshed. Otherwise the entry stays expired until a device asks; the plugin answers from memory, so no device waits. The loop also sends the schedule event when the plugin demand changes by more than a minute. Entries idle for an hour are evicted, and the cache holds at most 1000 entries.
- Debug logging records each cache hit, miss with reason, creation, expiry, eviction, drop, changed invalidation and stale fallback. The Stats Cache page counts the named cache events, and each entry carries a use count.
- A failing plugin serves its stale results and is not asked again for a minute. Paperboy pauses it only after a transport or process failure. A plugin-reported error or a canceled request fails only the affected cells. Other groups of the batch keep their results. A canceled caller and a stale configuration do not count as plugin errors in the Stats counters. The next successful answer clears the plugin's last error.
- A plugin's optional `stale_after` limits how long it serves data after the latest refresh failed. Data that is old only because the plugin idled between demand stays current (ADR 0126).
- The plugins of a page are asked in parallel, at most eight at once. The page waits for its slowest plugin, not for the sum of all.
- The built-in plugin runs in process and is never cached.
- Values get the same cache and the same `changed` event as widgets. A describe answer lives for five minutes, because it carries the declarations a text page uses to format a value. An unchanged specification keeps it across configuration reloads; only a changed one drops it. A cached value belongs to the declaration it was made with. A describe answer with different values drops the cached values of that plugin, so a unit never comes from an older program.

The values of a plan's conditions use the normal value cache. Paperboy reads them before it selects a page, outside the state lock. The warm pass reads them before the contact, so a condition plugin starts early. It omits a missing, stale or failing answer, so the condition does not match. A text display that polls every second and a condition that names the same value share that entry. Plugin demand names the plugins of candidate pages and of every trigger condition (ADR 0225).

The server collects the earliest `next_change` hint of the shown image's non-stale widgets and of the plan's condition values. The shown page gets the earliest hint of its widget results; a reused pixel render takes the hint of the current composition. The sync caps `refresh_s` at the earliest hint after the floor (ADR 0265). The wake event records the widget or value reference of the winning hint (ADR 0292). The capped sleep is the expected next contact, so plugin demand, the schedule event and the warm pass follow it without a protocol request.

## State and blobs

A plugin that needs to survive a restart sends its state with every answer ([ADR 0081](../adr/0081-plugin-state-over-the-protocol.md)). Paperboy writes it to `state/plugins/<id>/state.json` and the blobs to `state/plugins/<id>/blobs/<name>`, atomically and readable by the owner only. Paperboy reads them before `configure` and sends them once in the `state` request that follows. A plugin's background work starts after that request, so it sees the restored state.

The limits are 256 KiB per state, 1 MiB per blob and four blobs. A protocol
line fits one maximum state and four maximum blobs, so the SDK accepts lines
up to 8 MiB. A missing `state` means "unchanged" and `null` means "forget". An
invalid name or an oversized value is logged and ignored; nothing is deleted
automatically.

### What a plugin keeps

A plugin keeps state only for what a restart must not lose **and** cannot rebuild cheaply. All four conditions must hold:

- A restart would lose a quota, a session, a token or a long history.
- The restored value stays a cache that the plugin refreshes, not a live reading.
- A restored state can only make a page older, never wrong.
- The state is a cache bound to the config: it carries a version or a fingerprint, and a changed config discards it.

State must not hold live data. A restored departure view would claim trips that already left. A stateless plugin keeps nothing, because every input is an argument. The state must not hold a secret that the config does not already hold. A value that one cheap request rebuilds belongs in memory, not on disk. A blob is the exception: it holds what a fetch cannot rebuild.

Only [`dexcom`](../plugins/dexcom.md), [`myskoda`](../plugins/myskoda.md),
[`fuel`](../plugins/fuel.md) and [`vicare`](../plugins/vicare.md) keep state
today. `dexcom` keeps the session, the readings of 24 hours and a compact
history of 35 days. The login and the readings are quota-limited, and the
trend, the graph and a profile over several days need the history. The service
answers only 24 hours, so no request rebuilds the older days. `myskoda` keeps
the last vehicle fetch, its fetch times and the render blob. The API has a
quota, and the render image is not cheap. `fuel` keeps the price history of the
cheapest station per fuel. No request rebuilds the past, and the API allows
only one request per minute. `vicare` keeps the snapshot, the fetch times and
the rotating tokens, because the API replaces the refresh token and the
configuration cannot ([ADR 0182](../adr/0182-vicare-authenticates-with-a-refresh-token-in-plugin-state.md)).
No other shipped plugin keeps state, because one fetch or a short refresh
rebuilds its data. A restart within the refresh interval therefore costs no
request.

The readings of Dexcom in `state/` are acceptable: the operator owns the directory and can delete it. Paperboy exposes no age of a restored state, because `max_age` and the `changed` event set the refresh. No shared helper checks the config fingerprint; each plugin compares its own. An e-paper device polls every 5 to 10 minutes, so a restart rarely shows a gap on the page. That argues against broad state use.

## Traffic

The host counts the requests and answers of every plugin process per protocol action ([ADR 0220](../adr/0220-inspect-plugin-state-and-traffic.md)). It records requests, answers, errors, sent and received bytes, and the average and maximum answer time. The counters include `configure` and `state`, start with the first use and survive a process restart. They sit next to the process, so they never run under the state lock.

The operator can start a payload capture for one plugin in its Stats detail. The capture runs for 15 minutes, keeps the last 100 lines and starts off. A preview turns the configuration, state, blobs and PNG data into their sizes. A secret does not land in a second place. Starting the capture again drops the old lines; stopping it keeps them. The built-in plugin runs no process, so it has no traffic.

## Versions

Every plugin has its own version in `plugins/cmd/<plugin>/VERSION`, embedded in the program ([ADR 0075](../adr/0075-plugin-versions.md)). The plugin zip names the programs `<plugin>-v<version>`. A change to a plugin raises the version in the same commit. The *Plugins* workflow fails a pull request that changes `plugins/cmd/<plugin>` without raising it.

`sdk/plugin` and `sdk/render` are part of every plugin binary, so a change there raises the version of every plugin ([ADR 0107](../adr/0107-plugin-builds-reach-installations.md)). `sdk/design`, `sdk/format` and `sdk/shopicons` are optional: only a plugin that imports them raises its own version. Other shared code under `sdk/`, `plugins/go.mod` and `plugins/go.sum` only warn.

`describe` reports the plugin's own version. When it differs from the version in the program's file name, Paperboy logs one warning per plugin.

## The built-in plugin

`server/internal/builtin` provides the plugin `paperboy`: `status-bar`, `title`, `text`, `clock`, `logo`, `battery`, `device-status` and `reading` for image displays ([ADR 0049](../adr/0049-plugin-widgets.md), [0095](../adr/0095-the-logo-on-pages-and-devices.md), [0115](../adr/0115-device-status-in-a-widget.md), [0163](../adr/0163-the-readings-in-the-device-status-and-a-reading-widget.md)). It draws from `sdk/render`, `sdk/design` and `sdk/shopicons` and needs no data source, so it is always available and never cached. Its values `title`, `time`, `now`, `date`, `long`, `block`, `temperature` and `humidity` give a text page data without another plugin ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md)). It is the only plugin that receives `server_status`; a page that shows its own device is cached per device.

## The shipped plugins

| Plugin | Data source | Widgets |
|---|---|---|
| [`calendar`](../plugins/calendar.md) | CalDAV, CardDAV, iCalendar links and files, computed German holidays | `agenda`, `birthdays`, `month`, `week` |
| [`weather`](../plugins/weather.md) | Open-Meteo | `current`, `days`, `hours`, `sun`, `moon` |
| [`fuel`](../plugins/fuel.md) | Tankerkönig (MTS-K) | `prices`, `cheapest`, `history`, values `price`, `station`, `distance`, `open`, `list`, `updated` |
| [`flight`](../plugins/flight.md) | adsb.fi open data API | `overhead`, `radar`, values `count`, `nearest`, `altitude`, `distance` |
| [`evcc`](../plugins/evcc.md) | evcc `/api/state` and its energy history | `site`, `flow` and `balance` (with `period`), `loadpoint`, `forecast`, `history`, `chart`, `values` |
| [`departures`](../plugins/departures.md) | EFA rapidJSON | `departures`, `next` |
| [`myskoda`](../plugins/myskoda.md) | MyŠkoda Public API and unofficial account API | `values`, `profiles`, `car` |
| [`dexcom`](../plugins/dexcom.md) | Dexcom Share | `glucose` (with the child-friendly `sign` smiley, outline or solid), `graph`, `values`, value `state` with the keys `normal`, `low`, `high`, `urgent` |
| [`vicare`](../plugins/vicare.md) | ViCare cloud API | `heating`, `values`, `dhw`, `burner`, `overview`, `curve` |
| [`rss`](../plugins/rss.md) | RSS 2.0, RSS 1.0 and Atom | `feed`, `headline` |
| [`github`](../plugins/github.md) | GitHub REST API | `repo`, `issues`, `pulls`, `runs`, `commits`, values `open-issues`, `open-pulls`, `failed-runs`, `last-commit`, `last-run`, `state` |
| [`prusalink`](../plugins/prusalink.md) | PrusaLink API of a Prusa printer | `printer`, `progress`, `temperatures`, values `state`, `progress`, `time-remaining`, `time-printing`, `nozzle`, `bed`, `job` |
| [`unifi`](../plugins/unifi.md) | UniFi controller integration API and the private `stat/health` | `status`, values `state`, `clients`, `devices`, `offline`, `worst`, `latency` |
| [`xkcd`](../plugins/xkcd.md) | xkcd | `comic` |
| [`countdown`](../plugins/countdown.md) | none, every date is an argument | `countdown` |
| [`qr`](../plugins/qr.md) | none, every payload is a widget argument | `text`, `url`, `wifi`, `contact` |
| [`timetable`](../plugins/timetable.md) | none, the subjects are in the plugin config | `week`, values `today`, `tomorrow` |
| [`pokedex`](../plugins/pokedex.md) | PokéAPI | `card` |
| [`magic`](../plugins/magic.md) | Scryfall | `card` (the printed scan), `panel` (drawn) |
| [`armory`](../plugins/armory.md) | Blizzard profile API and Raider.IO | `character`, `portrait`, `stats`, `mythic`, `raid`, `gear`, values `name`, `level`, `class`, `spec`, `guild`, `item-level`, `achievements`, `mythic-score`, `raid-progress`, `last-login` |

Every widget is for an image display. A plugin with data for a text page declares values instead ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md)). The [plugin pages](../plugins/README.md) describe arguments, config keys, values, refresh rules and the data source of each one.

## Decisions

[ADR 0048](../adr/0048-calendar-provider-and-agenda.md) (calendar) · [0049](../adr/0049-plugin-widgets.md) (plugin widgets) · [0111](../adr/0111-text-pages-from-plugin-values.md) (values for text pages, amended by [ADR-0118](../adr/0118-text-boxes-and-overflow.md), arguments by [ADR-0120](../adr/0120-arguments-for-values.md), units by [ADR-0122](../adr/0122-hide-and-progress-a-unit.md), the text action removed by [ADR-0125](../adr/0125-remove-the-text-widget-path.md)) · [0053](../adr/0053-departures-from-efa.md), [0100](../adr/0100-one-stop-per-departures-widget.md), [0226](../adr/0226-derive-travel-directions-from-efa-stop-sequences.md), [0228](../adr/0228-departures-use-the-configured-stop-pool.md) (departures) · [0055](../adr/0055-allowed-arg-values-and-gallery-form.md) (argument values) · [0058](../adr/0058-plugin-protocol-version-check.md) (protocol version check) · [0065](../adr/0065-plugin-state-directory.md) → [0081](../adr/0081-plugin-state-over-the-protocol.md) (state) · [0075](../adr/0075-plugin-versions.md), [0107](../adr/0107-plugin-builds-reach-installations.md) (a version per plugin) · [0099](../adr/0099-glucose-readings-from-the-dexcom-share-service.md) (Dexcom) · [0127](../adr/0127-plan-conditions-are-values.md) (conditions are values) · [0123](../adr/0123-a-sample-device-in-previews.md) (device ids as choices) · [0126](../adr/0126-a-schedule-event-for-plugin-demand.md) (schedule event) · [0143](../adr/0143-a-fuel-price-plugin-with-its-own-history.md) (fuel prices and their history) · [0263](../adr/0263-a-flight-tracker-plugin.md) (flight tracker) · [0149](../adr/0149-a-prusalink-plugin-for-printer-status.md) (PrusaLink) · [0151](../adr/0151-a-shared-design-language-for-plugin-widgets.md) (design language) · [0224](../adr/0224-remove-widget-actions.md) (plugin actions removed) · [0178](../adr/0178-use-the-private-unifi-controller-api.md) (the UniFi WAN summary) · [0183](../adr/0183-a-role-based-instance-layout-and-the-v3-migration.md) (one plugin config file, programs in `bin/plugins/`) · [0199](../adr/0199-a-timetable-from-static-configuration.md) (a timetable from static configuration) · [0203](../adr/0203-a-shared-values-widget.md) (the shared values widget) · [0206](../adr/0206-scale-a-diagram-with-a-graphic-scale.md) (the graphic scale) · [0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (protocol 11 and the layout block) · [0218](../adr/0218-the-display-type-sets-the-list-density.md) (protocol 12 and the display's row size) · [0220](../adr/0220-inspect-plugin-state-and-traffic.md) (plugin state and traffic in the Stats detail) · [0267](../adr/0267-a-plugin-config-form-and-a-validation-request.md) (protocol 17 and the plugin config form) · [0269](../adr/0269-a-schema-for-plugin-config-arrays-and-maps.md) (protocol 18 and the config element schema) · [0290](../adr/0290-a-qr-code-plugin.md) (the QR code plugin)
