# Plugin protocol

Paperboy and its plugins talk over standard input and standard output, one
JSON object per line ([ADR 0049](../adr/0049-plugin-widgets.md)). This document is the reference for the wire
format; the Go types live in [`sdk/plugin`](../../sdk/plugin/plugin.go).

- Current version: **20** ([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md), [ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md), [ADR 0224](../adr/0224-remove-widget-actions.md), [ADR 0231](../adr/0231-argument-choices-can-depend-on-another-argument.md), [ADR 0261](../adr/0261-a-split-layout-for-image-pages.md), [ADR 0265](../adr/0265-plugin-change-hints-bound-the-device-sleep.md), [ADR 0267](../adr/0267-a-plugin-config-form-and-a-validation-request.md), [ADR 0269](../adr/0269-a-schema-for-plugin-config-arrays-and-maps.md), [ADR 0274](../adr/0274-preferred-widget-sizes-are-editor-hints.md), [ADR 0280](../adr/0280-measure-widget-fit-sizes-in-the-editor.md)).
  The version history below lists the changes.
  From version 5 to 10 the protocol grew additively. Version 8 removed the text action. Version 9 adds an inbound event and the `enum` value type, and removes the conditions of version 6. Version 10 added the `action_options` request with the `active` flag; version 13 removes plugin actions. Version 11 replaces the `style` block with the logical `layout` block and removes `page.ppi`. Version 12 adds the display's list row size as `row_px`. Version 14 adds `depends_on` and `enum_by` to an argument. Version 15 removes the widget `sizes` spans ([ADR 0261](../adr/0261-a-split-layout-for-image-pages.md)). Version 16 adds optional `next_change` hints to widget results and values ([ADR 0265](../adr/0265-plugin-change-hints-bound-the-device-sleep.md)). Version 17 adds `validate_config`, `config_errors`, `ConfigValidator` and `Arg.secret` ([ADR 0267](../adr/0267-a-plugin-config-form-and-a-validation-request.md)). Version 18 adds the recursive `Arg` schema (`items`, `values`, `fields`, `one_of`, `title`, `order`) ([ADR 0269](../adr/0269-a-schema-for-plugin-config-arrays-and-maps.md)). Version 19 adds the optional preferred widget hints. Version 20 removes the static widget size hints, adds the optional `complete` flag on a widget result and the `FitRenderer` interface ([ADR 0280](../adr/0280-measure-widget-fit-sizes-in-the-editor.md)). Paperboy requires version 13 and rejects an older plugin at the version check; rebuild every plugin against the current SDK.
  `server_status` is additive and keeps version 6
  ([ADR 0115](../adr/0115-device-status-in-a-widget.md)).
- Paperboy starts a plugin on first use and keeps it running.
- Paperboy writes one request line; the plugin writes exactly one answer line
  with the same `id`. Between answers the plugin may write events without an
  `id`.
- The plugin exits when standard input closes.
- Unknown request or answer fields must be ignored, so later additions stay
  compatible.

## Lifecycle

The host runs a plugin in four states: stopped, starting, ready and failed.
It keeps one process per plugin.

```mermaid
stateDiagram-v2
    direction LR
    [*] --> Stopped

    Stopped --> Starting: a page needs a widget or a value
    Starting --> Loading: configure accepted
    Starting --> Failed: configure rejected, version too old
    Loading --> Ready: state request answered
    Loading --> Failed: state request failed
    Ready --> Ready: describe, render, values
    Ready --> Ready: changed event drops cached results
    Ready --> Ready: schedule event sets the next moment
    Ready --> Failed: exit, timeout, broken answer
    Failed --> Stopped: retry after one minute
    Ready --> Stopped: stdin closes, Paperboy stops

    note right of Failed
        Paperboy keeps the last results
        and serves them as stale.
    end note
```

- **Starting** sends `configure` once. Paperboy sends the plugin its section of
  `paperboy.yaml`.
- **Loading** sends `state` with the stored state and blobs. A plugin gets its
  data back before the first widget request ([ADR 0081](../adr/0081-plugin-state-over-the-protocol.md)).
- **Ready** answers the requests of a page: `describe`, `render` and
  `values`. One request per plugin runs at a time.
- **Failed** means the process exited, a request timed out or the answer was
  invalid. Paperboy kills a hanging process after `timeout` (default 30 s).
  The last results stay as stale in the widget cache. The host asks a failed
  plugin again after one minute.
- A plugin without a version or below version 13 fails at its first answer
  ([ADR 0058](../adr/0058-plugin-protocol-version-check.md)). A newer version is
  accepted.
- A change of the plugin configuration replaces the process on its next
  request. Paperboy reads the state files before `configure`, so the new
  process gets the same state.
- A `changed` event is no request and needs no answer. It drops the named
  results, or all results of the plugin. The `schedule` event sets the next
  moment the host needs data; it also needs no answer.

## Requests

Every request carries:

| Field | Meaning |
|---|---|
| `id` | Request identifier; the answer repeats it |
| `version` | Protocol version, currently `19` |
| `action` | `configure`, `validate_config`, `state`, `describe`, `render` or `values` |
| `language` | `"de"` or `"en"` |
| `timezone` | IANA name such as `Europe/Berlin` |
| `now` | Time of the request, RFC 3339 |
| `page` | `title`, `number` (1-based), `count` and the display `width`/`height` (pixels for image displays, columns and rows for text displays) |
| `widgets` | For `render`: the widgets to draw, each with its `layout` and `args` |
| `values` | For `values`: the declared value keys the page needs |
| `device` | For `values`: `id`, `name`, `hardware`; absent for a preview |
| `server_status` | For `render`, built-in plugin only: `current_device_status` and `selected_devices_status` (ADR 0115) |
| `levels` | For `render`: gray levels of the display, 1–256; the canvas falls back to 2, 4 or 16 tones |
| `config` | For `configure` and `validate_config`: the plugin's section of `paperboy.yaml` or a candidate config |
| `state` | For `state`: the JSON object the plugin stored last time; missing when there is none ([ADR 0081](../adr/0081-plugin-state-over-the-protocol.md)) |
| `blobs` | For `state`: the stored blobs by name, base64 in JSON ([ADR 0081](../adr/0081-plugin-state-over-the-protocol.md)) |

### `configure`

The first request after the start, once. `config` is the plugin's section of
`paperboy.yaml` with `${VAR}` already expanded from the environment. A plugin
rejects unknown keys and missing required keys, usually with
`Values.Check`. An error answer stops the plugin; Paperboy reports the error in
the cells that use it.

```json
{"id":"1","version":20,"action":"configure","language":"de","timezone":"Europe/Berlin","now":"2026-11-07T12:00:00+01:00","config":{"lat":52.5,"lon":13.4}}
```

### `validate_config`

Checks a candidate config for the operator editor ([ADR 0267](../adr/0267-a-plugin-config-form-and-a-validation-request.md)). The request carries the candidate `config` expanded like `configure`, plus `language`, `timezone` and `now`. Paperboy sends it to a fresh process without `configure` or `state` and without a state directory. The process stops after the answer. The validation performs no network operation, writes no state or blob, starts no background work and changes nothing in a running plugin. An optional `ConfigValidator` interface implements `ValidateConfig(cfg, req)`; `Configure` uses the same validation function.

```json
{"id":"8","version":20,"action":"validate_config","language":"de","timezone":"Europe/Berlin","now":"2026-12-26T12:00:00+01:00","config":{"email":"a@example.com"}}
```

The answer carries `config_errors` when the candidate is invalid. Each item is `{key, message}`; `key` names a config key and an empty key is a form-level message. An empty list and no `error` mean valid. `error` stays a request failure such as a missing validator, process failure or timeout. A plugin below protocol 17 cannot answer the request; Paperboy keeps the static checks and the current configure path.

```json
{"id":"8","version":20,"config_errors":[{"key":"password","message":"required when email is set"},{"message":"one source is required"}]}
```

### `state`

Sent once, right after a successful `configure`. It carries `state` (the
stored object) and `blobs`
(the stored files), so the plugin has its data before the first widget
request. The answer may return `state` and `blobs` to store; an empty answer is
enough.

```json
{"id":"2","version":20,"action":"state","language":"de","timezone":"Europe/Berlin","now":"2026-11-07T12:00:00+01:00","state":{"fetched_at":"2026-11-07T11:00:00Z"},"blobs":{"render.png":"iVBORw0…"}}
```

### `describe`

Answers with `description`. It feeds `GET /api/plugins`, the Playground
and the page editor.

```json
{
  "id": "2",
  "description": {
    "title": "evcc",
    "version": "1.2.0",
    "widgets": [
      {
        "widget": "site",
        "title": "Site",
        "kinds": ["image"],
        "args": {"short": {"type": "bool", "default": false}}
      }
    ],
    "values": [
      {
        "name": "pv",
        "title": "PV power",
        "type": "number",
        "unit": "W",
        "precision": 0,
        "progression": [
          {"unit": "kW", "factor": 1000, "precision": 1},
          {"unit": "MW", "factor": 1000000, "precision": 2}
        ]
      }
    ],
    "config": {"url": {"type": "string", "required": true}},
    "blobs": ["render.png"]
  }
}
```

- `widgets[].kinds` is `image`. A widget is for an image display; text pages read values ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md), [ADR 0125](../adr/0125-remove-the-text-widget-path.md)).
- `values[]` declares the data a text page can lay out ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md), [0120](../adr/0120-arguments-for-values.md), [0122](../adr/0122-hide-and-progress-a-unit.md)): `name`, `title`, `type`, `unit`, `precision`, `progression`, `kind` and `args`.
  `type` is `number`, `text`, `duration`, `timestamp`, `direction` or `enum`. `unit` is the base unit the plugin answers a number in, and `precision` its number of decimals.
  An `enum` value declares its allowed keys in `enum`, for example `["normal", "low", "high", "urgent"]`; the plugin answers one key and Paperboy rejects any other. The declaration carries no labels: a text cell labels the keys it shows ([ADR 0127](../adr/0127-plan-conditions-are-values.md)).
  A plan condition names an enum value and its matching keys. Paperboy sends an ordinary values request before it selects a page; the plugin does not see the plan.
  `progression` names the larger units Paperboy may use, each with its `factor` to the base unit and its `precision`. An empty or missing list keeps the base unit. The plugin always answers in the base unit.
  `kind` is `value` (default) or `list`; protocol 7 answers only single values. A value is data, not text: the plugin never pads or formats it.
  `args` uses the same [argument schema](#arguments) as a widget; an empty or missing map means the value reads none.
- `version` is the plugin's own version, matching the `-v<version>` of its program name ([ADR 0075](../adr/0075-plugin-versions.md)). It is optional; Paperboy compares it with the file name and logs one warning when they differ.
- Widget descriptions carry no static size hints since protocol 20 ([ADR 0280](../adr/0280-measure-widget-fit-sizes-in-the-editor.md)). The editor measures the minimum and preferred base-pixel sizes with render probes. A widget draws from its actual cell and reports `ErrTooSmall` when it cannot. The old `sizes` spans are gone in protocol 15 ([ADR 0261](../adr/0261-a-split-layout-for-image-pages.md)).
- `args` use the same [argument schema](#arguments) as configuration keys.
- `blobs` names the files the plugin keeps besides its state, such as a
  downloaded image ([ADR 0081](../adr/0081-plugin-state-over-the-protocol.md)). Paperboy logs files below `blobs/` that the
  plugin does not declare.

### `render`

`render` draws each widget inside the cell of its `layout` with `levels` gray
levels and returns a PNG. A text page of values does not use widgets
([ADR 0111](../adr/0111-text-pages-from-plugin-values.md)); version 8 removed the text action
([ADR 0125](../adr/0125-remove-the-text-widget-path.md)). Widgets get the page's logical
layout in `layout` and their arguments in `args`:

| `layout` field | Meaning |
|---|---|
| `cell.width`, `cell.height` | Native size of the cell in panel pixels |
| `body_px` | Base text height in logical pixels, 16 × the display's `text_scale`, capped at 0.12 of the display height |
| `padding_px` | Inner margin in logical pixels |
| `rule_px` | Separator line width in logical pixels, at least 1 |
| `row_px` | Size of a list row in logical pixels, one role per display type ([ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)) |
| `units.columns`, `units.rows` | Text budget inside the padding, in base-text cells |

One logical pixel is one panel pixel ([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).
The request carries no `ppi`, no scale and no `text_px`. A widget sizes its
text from `layout.body_px`, its list rows from `layout.row_px` and its margins
and lines from `layout.padding_px` and `layout.rule_px`. `design.Pen` turns
`rule_px` into `hairline` (1), `rule` (`rule_px`) and `frame` (at least 2 ×
`rule_px`). A graphic widget uses its own design-canvas scale
([ADR 0206](../adr/0206-scale-a-diagram-with-a-graphic-scale.md)). A widget never
draws on a text display; text pages read values instead.

```json
{"id":"3","version":20,"action":"render","levels":4,"page":{"title":"Overview","number":1,"count":3,"width":800,"height":480},"widgets":[{"widget":"site","layout":{"cell":{"width":400,"height":240},"body_px":40,"padding_px":11,"rule_px":2,"row_px":40,"units":{"columns":9,"rows":5}},"args":{"short":true}}]}
```

```json
{"id":"3","widgets":[{"png":"…base64…","next_change":"2026-12-23T10:15:00+01:00"}],"max_age":300}
```

An answer carries one result per widget, in the request's order. A widget that
fails sets `error`; the other widgets still draw. Paperboy draws the error as a
hatched notice in the widget's cell. A widget must report a cell it cannot draw
in instead of leaving it blank. `plugin.TooSmall(w)` wraps `plugin.ErrTooSmall`
with the cell's pixel size. It reads `cell too small: 800x180`. `max_age`
(seconds) tells Paperboy how long it may reuse the results; `0` means its
default of five minutes.

A result may carry the optional `complete` Boolean (protocol 20,
[ADR 0280](../adr/0280-measure-widget-fit-sizes-in-the-editor.md)). It reports
whether the widget drew all its content at this cell size. A missing field
means the plugin does not say. Paperboy uses the flag only for the editor
sizing probe.

A result may also carry the optional RFC 3339 `next_change` hint (protocol 16,
[ADR 0265](../adr/0265-plugin-change-hints-bound-the-device-sleep.md)). It names
the earliest moment the widget's output may change. Paperboy uses it only to
shorten the device sleep: it caps `refresh_s` at the earliest hint over the
shown page and over the plan's trigger condition values. It never extends the
sleep past the plan ceiling or goes below the power floor. A missing field
means no hint, and Paperboy ignores a malformed hint or a hint on a stale
result. A plugin returns the hint from the optional `NextChanger` interface.

### `values`

Answers the values of a text page ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md), [0120](../adr/0120-arguments-for-values.md)). One request covers every key of the page that belongs to this plugin and has the same arguments. It carries the usual `page`, optional `device`, `language`, `timezone` and `now`, the names in `values` and their arguments in `value_args`.

```json
{"id":"7","version":20,"action":"values","language":"de","timezone":"Europe/Berlin","now":"2026-11-15T12:00:00+01:00","device":{"id":"kueche"},"page":{"title":"Werte","number":1,"count":1,"width":20,"height":4},"values":["stop","next"],"value_args":{"stop":"Rathaus"}}
```

```json
{"id":"7","version":20,"values":{"stop":{"text":"Bielefeld, Rathaus"},"next":{"text":"4 Sieker 3","next_change":"2026-11-15T12:05:00+01:00"}},"max_age":60}
```

- The answer is a map from the requested name to one value. Exactly one field carries the value:
  `{"number": 12.5}`, `{"text": "…"}`, `{"duration": 3600}` in seconds, `{"timestamp": "2026-11-15T12:00:00+01:00"}` in RFC 3339 and `{"direction": 1}` with 1 up, 0 flat and -1 down. An enum value answers `{"enum": "low"}` with one key of the declaration.
- A value may also carry the optional RFC 3339 `next_change` hint (protocol 16,
  [ADR 0265](../adr/0265-plugin-change-hints-bound-the-device-sleep.md)). It
  names the earliest moment the answer may change and has the same sleep cap
  as a widget hint. A plan condition value's hint can wake the device even
  when the trigger currently does not match.
- An enum value may answer an empty object, `{}`, when it has no key now, such as a stale reading. A plan condition does not match then, and a text cell shows `?`.
- A missing name is an error for that cell; Paperboy shows a `? …` cell. The other values still reach the page.
- `value_args` holds the arguments of every name in `values`; a value without arguments omits the field. The plugin checks them with `plugin.Values.Check`, like a widget's arguments.
- Paperboy sends one request per plugin and argument set, so two boxes with different arguments are two requests. The cache holds them separately.
- `max_age` works like for widgets: it tells Paperboy how long it may reuse the answer, and a `changed` event drops it.
- A plugin that does not declare a requested name is not asked; the cell shows the error instead.
- Paperboy formats the value: a number with the precision of its chosen step and the global language, a duration, a timestamp or a direction. A number with a progression takes the largest step whose rounded absolute value is at least 1, unless the cell forces a step. The plugin decides neither width nor alignment.
- A text value may carry several lines, one per record, such as an agenda or a list of departures. Paperboy shows them line by line; the label opens the first line and the unit closes the last. List values with named fields arrive in a later version.

### `server_status`

`server_status` is Paperboy's privileged view of its devices (ADR 0115). Only
the built-in plugin receives it; every other plugin gets no field, because its
cached widgets would show stale rows. The object carries no key, no MAC and no
address.

```json
{
  "server_status": {
    "current_device_status": {
      "id": "kueche",
      "display": "sticky",
      "plan": "standard",
      "status": "ok",
      "last_seen": "2026-11-15T09:04:30+01:00",
      "seen_s": 30,
      "power": "battery",
      "battery": {"volts": 3.75, "percent": 84, "charging": false},
      "readings": {"temperature": {"value": 21.5, "taken": "2026-11-15T09:04:30+01:00"},
                   "humidity": {"value": 45, "taken": "2026-11-15T09:04:30+01:00"}},
      "runtime_s": 1036800,
      "runtime_span_s": 172800
    },
    "selected_devices_status": {
      "wohnzimmer": {"id": "wohnzimmer", "status": "late", "seen_s": 7440}
    }
  }
}
```

- `current_device_status` is the device the page is rendered for; it is
  missing in a preview without a device.
- `selected_devices_status` is a map from id to status. It holds only the
  devices a page names in its widget arguments, not every configured device.
  An id that no device file has appears with `status: "unknown"`.
- `status` is `ok`, `late`, `never`, `unregistered` or `unknown`.
- `battery` carries `volts`, `percent`, `mah`, `ma`, `charging` and `level`
  (`warn` or `critical`). `runtime_s` is the estimated battery runtime; `0`
  means no estimate or a mains device.
- `readings` maps a key of Paperboy's reading catalog to the last measured value
  and the moment it was taken ([ADR 0134](../adr/0134-readings-from-the-device.md),
  [0163](../adr/0163-the-readings-in-the-device-status-and-a-reading-widget.md)).
  The value is a bare number in the catalog's unit; a device without a reading
  has no key. The field is additive and does not change the protocol version,
  because only the built-in plugin receives `server_status` (ADR 0115).

## Answers and events

An answer carries `id`, its `version` and optionally `error`, plus the payload
for its request: `widgets`, `values`, `description`, `config_errors` or
`max_age`.
`Handle` fills `version` with the protocol version the plugin was built
against, in every answer and in the `changed` event. Paperboy calls
`Message.CheckVersion` on every answer and refuses the plugin when the version
is missing or older than 13 ([ADR 0058](../adr/0058-plugin-protocol-version-check.md), [ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md), [ADR 0224](../adr/0224-remove-widget-actions.md)). The cells show the error
and the plugin is dropped with one log line. Plugins written by hand in another
language must print the field themselves.

An answer may also carry `state` and `blobs` to store (see [state between
restarts](#state-between-restarts)).

An event has no `id`:

```json
{"event":"changed","changed":["agenda"]}
```

`changed` invalidates the named widgets, or all widgets of the plugin when the
list is empty or missing. Plugins must send it when a shown value changes.

An event may carry `state` and `blobs` as well, and a line with only `state`
stores it without touching the widget cache.

## Events from Paperboy

Paperboy may send a line without `id` to a running plugin. Version 9 adds the
schedule ([ADR 0126](../adr/0126-a-schedule-event-for-plugin-demand.md)):

```json
{"event":"schedule","next_refresh":"2026-11-16T18:00:00+01:00"}
{"event":"schedule"}
```

- `next_refresh` names the next moment Paperboy needs the plugin's data.
  Missing or null means no display needs it now.
- Paperboy sends the event when the plugin starts and when the moment changes
  by more than about a minute.
- Paperboy requires protocol 13, so every accepted plugin understands the
  event.
- A plugin ignores events it does not know.
- `sdk/plugin.Demand` receives the event. `Wait(ctx, floor)` sleeps until
  `next_refresh` minus 30 seconds, wakes on a new schedule, and never returns
  earlier than `floor` after the call. A plugin calls it after each fetch, so
  the floor counts from the end of the fetch. With no demand it blocks.
- A plugin that uses the schedule checks the request `version` and refuses an
  older host; otherwise it would idle forever.

## Arguments

`Arg` describes one widget argument, value argument or configuration key:

| Field | Meaning |
|---|---|
| `type` | `string`, `int`, `float`, `bool`, `duration`, `list`, `map`, `object` or `one_of` |
| `title` | Label of a `one_of` alternative or object field ([ADR 0269](../adr/0269-a-schema-for-plugin-config-arrays-and-maps.md)) |
| `order` | Form position of a config key; smaller values come first, unordered keys follow alphabetically ([ADR 0269](../adr/0269-a-schema-for-plugin-config-arrays-and-maps.md)) |
| `default` | Default value |
| `required` | The key or object field must be set |
| `secret` | A top-level string config key the editor hides; a pure `${VAR}` reference is not a secret ([ADR 0267](../adr/0267-a-plugin-config-form-and-a-validation-request.md)) |
| `description` | Help text for an editor |
| `items` | Schema of each `list` element ([ADR 0269](../adr/0269-a-schema-for-plugin-config-arrays-and-maps.md)) |
| `values` | Schema of each value in a `map` with arbitrary string keys ([ADR 0269](../adr/0269-a-schema-for-plugin-config-arrays-and-maps.md)) |
| `fields` | Fixed keys of an `object` ([ADR 0269](../adr/0269-a-schema-for-plugin-config-arrays-and-maps.md)) |
| `one_of` | Alternatives of a `one_of` value ([ADR 0269](../adr/0269-a-schema-for-plugin-config-arrays-and-maps.md)) |
| `enum` | Allowed values, or allowed elements of a list ([ADR 0055](../adr/0055-allowed-arg-values-and-gallery-form.md)); with `enum_by`, a fallback for older clients |
| `enum_labels` | Display text per enum value, keyed by `fmt.Sprint` of the value; the stored value stays the key |
| `depends_on` | Name of a scalar sibling argument whose value selects this argument's choices ([ADR 0231](../adr/0231-argument-choices-can-depend-on-another-argument.md)) |
| `enum_by` | Allowed values per value of `depends_on`, keyed by `fmt.Sprint`; takes precedence over `enum` |

`Values.Check(known)` rejects unknown keys, missing required keys and values
outside `enum`. `Values.CheckEnums(known)` only checks the enums and leaves
unknown keys alone; `Handle` applies it per widget before calling `Render` or
`Text`. `describe` is answered on demand, so a plugin may compute `enum` from
the data it has loaded. The calendar plugin offers the discovered calendar
names as check boxes. Paperboy validates against the answer current at that
moment.

An argument with `enum_by` uses the entry for the sibling argument's value; an
absent sibling uses its declared default. The sibling must have a scalar type:
`string`, `int`, `float`, `bool` or `duration`. An absent entry or an empty
list allows no value except an empty list. A non-nil empty `enum_by` map is
constrained the same way; a nil map falls back to `enum`. The editor shows the
dependency field before its dependents. It rerenders when that value changes.
A stored value outside the current choices stays marked as not available.

`CheckConfig(cfg, known)` checks unknown keys, required keys, declared types,
enums and nested schema values and returns a keyed `ConfigError` per failure.
A nested message names the path inside the key, such as `entry 1: url: is
required`. A `list` with `items` checks every element and a legacy list
without `items` still accepts a string, map or unchecked array. A `map`
checks every value and an `object` checks its fixed fields, required fields
and unknown keys. `ValidateConfig` starts with it and adds cross-field rules.
A plain `error` becomes one unkeyed `ConfigError`; a `ConfigErrors` value
keeps its keys in `Message.config_errors`. A config form sorts fields by
`order` ascending and puts keys without `order` after them alphabetically.

## State between restarts

A plugin process ends when it exits, when a request times out, and when its
configuration changes; Paperboy itself restarts on every deployment. Everything
a plugin keeps in memory is lost then, and Paperboy's widget cache is no help
because it holds drawn results, not data.

State is part of the protocol ([ADR 0081](../adr/0081-plugin-state-over-the-protocol.md)). Paperboy keeps it, and a
plugin never writes a file. Paperboy reads the stored state before `configure`,
so an answer to `configure` cannot replace it. A plugin starts its background
work after the `state` request and sees the restored state there. The SDK sends
the answer before it calls `Start`, so an early `changed` event follows the answer.

- **`state`** is a JSON object of at most 256 KiB. The `state` request carries
  the stored one; every answer and event may send a new one. A missing `state`
  field means unchanged, `state: null` forgets it. A plugin returns the whole
  object, not a diff.
- **`blobs`** are larger values, such as a downloaded image. `describe`
  declares their names, the `state` request carries the stored ones
  base64-coded, and any answer or event may write changed ones. A blob is at
  most 1 MiB; a plugin keeps at most four.

Paperboy stores them in the plugin's directory, `<instance>/state/plugins/<id>/`:
`state.json` and `blobs/<name>`, both readable by the owner only. A file a
plugin no longer declares stays until the operator removes it; deleting the
directory resets the plugin.

A plugin never writes these files; `PAPERBOY_STATE_DIR` and
`sdk/plugin.StateDir()` are gone ([ADR 0081](../adr/0081-plugin-state-over-the-protocol.md)).

Keep no secrets in the state (a fingerprint of a key is enough). Version the
object so a later plugin can discard a format it does not know. Treat the blobs
as a cache that can be rebuilt.

A plugin is a separate program, but Paperboy does not sandbox it. It runs
with the rights of the operator. Install only plugins you trust. A plugin
also inherits only an allowlist of the Paperboy environment
([ADR 0135](../adr/0135-a-minimal-environment-for-plugins.md)).

## Go helper

A Go plugin implements `plugin.Handler`:

```go
type Handler interface {
    Describe() Description
    Configure(cfg Values, req *Request) error
    Render(req *Request, w WidgetRequest, canvas *image.Paletted) error
}
```

Optional interfaces:

| Interface | Purpose |
|---|---|
| `Valuer` | `Values(req) (map[string]Value, error)` for the declared values of a text page |
| `Eventer` | `Event(Event)` receives a schedule; embed `Demand` instead of writing it |
| `Preparer` | `Prepare(req) error` once per request, before its widgets |
| `Starter` | `Start(ctx, notify)` for background work; `notify` sends `changed` |
| `Ager` | `MaxAge(req) time.Duration` for widget and value caching |
| `NextChanger` | `NextChange(req, w) time.Time` gives a rendered widget's optional `next_change` hint; a zero time omits it |
| `FitRenderer` | `RenderFit(req, w, canvas) (complete, known bool, err error)` draws like `Render` and reports whether all content was drawn |
| `Stater` | `LoadState(state, blobs)` when the `state` request arrives and `State() json.RawMessage`: the object to store, nil when unchanged |
| `Blober` | `Blobs() map[string][]byte`: changed blobs, nil when none; clear the marks |

A plugin calls `plugin.Serve(handler)` and draws with `sdk/render`, so its
widgets use the same fonts, gray levels and scalings as Paperboy's own. It can
add the shared type scale and components of `sdk/design` ([ADR 0151](../adr/0151-a-shared-design-language-for-plugin-widgets.md)).
`Request.TextPx(w)` returns `layout.body_px`, or 16 when no layout is set.
`Request.RowPx(w)` returns `layout.row_px`, or the text size when no layout
sets it. Every list passes it to `Rows` as the role, so all lists match.
`design.NewPen(layout.RulePx)` returns the `Hairline`, `Rule` and `Frame`
tokens.

A plugin with background work embeds `plugin.Demand` and calls `Wait` in its
`Start` loop:

```go
type weather struct{ plugin.Demand }

func (w *weather) Start(ctx context.Context, notify func(...string)) {
    for {
        if !w.Wait(ctx, w.refresh) {
            return
        }
        if err := w.fetch(ctx); err != nil {
            continue
        }
        notify()
    }
}
```

`Demand` implements `Eventer`, so `ServeIO` feeds it the schedule event. The
`refresh` argument is the plugin's own floor. With no demand `Wait` blocks
until Paperboy sends one; a request is still answered from memory.

Call `notify` without the plugin's own mutex. The host answers the callback
with `State` and `Blobs`, so a held lock deadlocks the plugin.

## Version history

| Version | Change |
|---|---|
| 3 | `page.ppi` and `style.text_px` in pixels; `style.text_size` removed ([ADR 0050](../adr/0050-physical-scaling-by-display-ppi.md)) |
| 4 | Actions: `describe.actions`, `actions`, `action`, `actions`/`result` answers, `device` ([ADR 0057](../adr/0057-plugin-actions-from-the-plan.md)) |
| 5 | Plugin state and blobs: the `state` request, `answer.state`/`answer.blobs`, `describe.blobs`; `PAPERBOY_STATE_DIR` removed ([ADR 0081](../adr/0081-plugin-state-over-the-protocol.md)) |
| 6 | Conditions: `describe.conditions`, the `conditions` request and `answer.conditions` ([ADR 0103](../adr/0103-plugin-conditions-in-plans.md)); removed in version 9 ([ADR 0127](../adr/0127-plan-conditions-are-values.md)) |
| 7 | Values: `describe.values` with `args` and `progression`, the `values` request with `value_args` and `answer.values` ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md), [0120](../adr/0120-arguments-for-values.md), [0122](../adr/0122-hide-and-progress-a-unit.md)) |
| 8 | The text action is removed: `text`, `Texter`, `answer.widgets[].lines`, `widgets[].scroll` and the `text` widget kind ([ADR 0125](../adr/0125-remove-the-text-widget-path.md)) |
| 9 | The inbound `schedule` event and `sdk/plugin.Demand` ([ADR 0126](../adr/0126-a-schedule-event-for-plugin-demand.md)); the `enum` value type with `ValueSpec.enum` and `Value.enum`, and the removal of conditions ([ADR 0127](../adr/0127-plan-conditions-are-values.md)) |
| 10 | The `action_options` request with `answer.options`, and `ActionOptioner` with `ActionOptions`, `ActionOptions` and `ActionOption`; `active` and `disabled` per option ([ADR 0165](../adr/0165-a-plugin-describes-its-action-options.md)) |
| 11 | The logical `layout` block with `cell`, `body_px`, `padding_px`, `rule_px` and `units` replaces `style`; `page.ppi`, `Request.PtPx` and `Request.MMPx` are gone; `design.Pen` provides the line tokens; version 11 becomes the minimum ([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)) |
| 12 | The display's list row size arrives as `layout.row_px`, one role for every list of a display type; version 12 becomes the minimum ([ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)) |
| 13 | Plugin actions are removed: `describe.actions`, the `actions`, `action_options` and `action` requests, `Answer.actions`/`options`/`result`, the `Actioner` and `ActionOptioner` interfaces and their types; version 13 becomes the minimum ([ADR 0224](../adr/0224-remove-widget-actions.md)) |
| 14 | Argument choices that depend on another argument: `Arg.depends_on` and `Arg.enum_by` ([ADR 0231](../adr/0231-argument-choices-can-depend-on-another-argument.md)); additive, the minimum stays 13 |
| 15 | Widget `sizes` and the `Span` type are removed; `min_width` and `min_height` are pixel minimums ([ADR 0261](../adr/0261-a-split-layout-for-image-pages.md)); additive, the minimum stays 13 |
| 16 | Optional `next_change` hint on widget results and values, with `Value.WithNextChange` and the optional `NextChanger` interface ([ADR 0265](../adr/0265-plugin-change-hints-bound-the-device-sleep.md)); additive, the minimum stays 13 |
| 17 | `validate_config`, `config_errors`, `ConfigValidator` and `Arg.secret` ([ADR 0267](../adr/0267-a-plugin-config-form-and-a-validation-request.md)); additive, the minimum stays 13 |
| 18 | Recursive argument schema: `Arg.title`, `Arg.order`, `Arg.items`, `Arg.values`, `Arg.fields`, `Arg.one_of` and the types `map`, `object` and `one_of` ([ADR 0269](../adr/0269-a-schema-for-plugin-config-arrays-and-maps.md)); additive, the minimum stays 13 |
| 19 | Optional `preferred_width` and `preferred_height` widget hints in base pixels ([ADR 0274](../adr/0274-preferred-widget-sizes-are-editor-hints.md)); additive, the minimum stays 13 |
| 20 | Static widget size hints are removed; optional `complete` on a widget result and the `FitRenderer` interface ([ADR 0280](../adr/0280-measure-widget-fit-sizes-in-the-editor.md)); the minimum stays 13, every plugin rebuilds |

A plugin is used as a whole or not at all ([ADR 0058](../adr/0058-plugin-protocol-version-check.md)). The check is a floor,
not equality: Paperboy requires version 13 and accepts newer ones.
Version 8 removed the text action. Version 9 adds the schedule event and the
`enum` value type and removes conditions. Version 10 added the action options;
version 13 removes plugin actions. Version 11 replaces `style` with `layout`.
Version 12 adds `row_px` to the layout. Version 13 removes the action requests
and interfaces. Version 14 adds argument choices that depend on another
argument. Version 15 removes widget sizes. Version 16 adds the optional
`next_change` hint. Version 17 adds the pure `validate_config` request,
`config_errors` and `Arg.secret`. Version 18 adds the recursive `Arg` schema
for list items, map values, object fields and one-of choices. Version 19 adds
the optional preferred widget hints. Version 20 removes the static size hints
and adds `complete` and `FitRenderer` ([ADR 0280](../adr/0280-measure-widget-fit-sizes-in-the-editor.md)). Paperboy
rejects an older plugin at its first answer. Rebuild
every plugin against the current SDK. That version is the only thing a plugin
has to announce; there is no separate capability list.
