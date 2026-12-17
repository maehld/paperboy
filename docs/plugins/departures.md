# departures plugin

Real-time public transport departures from an EFA installation ([ADR 0053](../adr/0053-departures-from-efa.md)). The default is the Westfalenfahrplan (Lippe Mobil, OWL), which needs no API key.

## Screenshots

The example page `abfahrten` with the stop name above the departures:

![The departures page](../images/plugins/departures/page-abfahrten.png)

![The departures widget](../images/plugins/departures/departures.png)

The `abfahrten` text page on a 20 × 4 display:

```text
Abfahrten           
Demo, Marktplatz    
1 Rathaus 00:25     
S 5 Zentralstation +
```

## Configuration

| Key | Description |
|---|---|
| `stops` | Required: the stops a widget can pick, as `{name, stop}` entries. `stop` is a stop name (resolved once) or a stop ID like `de:00000:1001`, `name` is what the widget selects; a plain string entry uses itself as the name. Names must be unique |
| `targets` | Optional destination stops for the `target` argument of widgets and values, as `{name, stop}` entries like `stops`. A name is resolved once through the stop finder; an ID needs no request. Names must be unique |
| `lines`, `directions` | Filters; `directions` matches words in the destination |
| `max` | Number of departures the plugin keeps per stop, default 8 |
| `refresh` | Default `60s`, at least `30s` |
| `walk_minutes` | Hide departures you can no longer reach |
| `base` | Another EFA installation, e.g. `https://efa.vrr.de/standard` |
| `backend` | Only `efa` |

**Demand:** Paperboy names the next moment a display needs the departures and the plugin polls then, never more often than `refresh` ([ADR 0126](../adr/0126-a-schedule-event-for-plugin-demand.md)). A page that no display polls costs no request.

```yaml
plugins:
  departures:
    command: [departures]
    config:
      stops:
        - { name: Marktplatz, stop: "Beispielstadt, Marktplatz" }
        - { name: Hauptbahnhof, stop: "Beispielstadt, Hauptbahnhof" }
      targets:
        - { name: Zentralstation, stop: "Beispielstadt, Zentralstation" }
```

One plugin polls every configured stop in parallel and keeps a failing stop's
last departures, so the other stops and their widgets stay unaffected. A
widget that has no `stop` shows the first configured stop.

## Widget `departures`

The arg `stop` picks one of the configured stops by name (a choice of the
configured names, no "all"): two widgets on one page may show two stops.

The arg `limit` caps the entries shown; `0` (default) shows all that fit. It
does not force a row count or a size; the list lays out the entries it shows.
The former `count` is now `limit`.

The arg `direction` selects one or more derived directions of the stop. It is a multi-select list of the direction descriptions. An empty value shows all directions. The plugin groups the departures by platform. Each group gets a description from the locality that only this group serves and that lies farthest from the stop. The plugin appends the 8-sector compass direction in short form (`N`, `NO`, `O`, `SO`, `S`, `SW`, `W`, `NW`). Without a unique locality, or with only one platform, the description is the stop name. The selection balances the departures across direction groups. Each group gets its next departure first when the rows allow. Remaining rows go to the earliest next departure across the groups. With fewer rows than groups, the groups with the earliest next departure come first. This applies to the merged list and to `groups: true`. The merged list keeps one time order. With `groups: true`, each selected direction gets a section with its description as heading. Each heading uses one row. All groups appear when a heading and one departure fit. The selection respects `limit`, `max` and the rows of the cell. With `header: true` the header shows the stop name. A single selected direction without `groups` follows it after `·`.

The arg `target` picks one of the configured targets by name. The list keeps only departures whose complete stop sequence reaches that target. It matches the target's global stop id or numeric `stopId`. The target filter runs before `max` caps the list.

The widget is for image displays. Each line shows the line number, the destination, the minutes until departure (a clock time from one hour on; `time`: `auto` (default), `minutes` or `clock`) and the delay as `+N`. Cancelled trips are struck through with „Ausfall“. `header: true` adds the stop name.

EFA names stops and destinations `<town>, <stop>` (e.g. „Bielefeld, Sieker“). The arg `locality_order` decides where the town sits, both in the header and in the destinations:

| Value | Effect |
|---|---|
| `after` (default) | `<stop>, <town>`: „Marktplatz, Beispielstadt“, „Bahnhof, Nachbarstadt“ |
| `before` | EFA's order: „Beispielstadt, Marktplatz“, „Nachbarstadt, Bahnhof“ |
| `none` | Only the stop: „Marktplatz“, „Bahnhof“ |

The header takes the stop from EFA's `disassembledName` and its town from `parent`; without them the part after the comma is the stop and the part before it the town.

The arg `locality` decides whether a destination shows its town at all:

| Value | Effect |
|---|---|
| `auto` (default) | Drop the town when it is the monitored stop's own town: „Sieker“ for „Bielefeld, Sieker“, but „Bahnhof, Herford“ for „Herford, Bahnhof“ (with `locality_order: before` both keep EFA's order) |
| `always` | Always drop it: „Bielefeld, Sieker“ becomes „Sieker“ |
| `never` | Always keep it; a long destination ends with an ellipsis |

`locality_order: none` suppresses the town in every destination, whatever `locality` says. The widget and the values follow the same rules, and `directions` still matches the full name including the town.

On image displays the list uses the shared list row ([ADR 0214](../adr/0214-one-shared-list-row.md)). All rows use the display type's row size ([ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)). The widget shows as many departures as fit; a short block keeps its natural pitch and aligns to the top. The town is detail: a narrow cell drops the delay first, then the town, and only then shortens the destination with an ellipsis. With `locality: never` the town stays; a long destination ends with an ellipsis. The line, the destination and the time always stay.

With `target`, the right detail shows the arrival at the target as `an 14:52` (`at 14:52` in English). It is always a clock time. The arrival is `arrivalTimeEstimated` when present, else `arrivalTimePlanned`. A real arrival delay follows as `+3`. The right column keeps the departure time. The arrival delay drops first, then the town, and only then the destination ends with an ellipsis. A cancelled departure keeps its strike and the `Ausfall` mark, shows the planned arrival and no delay. Without `target` the list is unchanged.

## Widget `next`

The image widget `next` shows one departure prominently with `DrawHero`.
It is left-aligned. The line is the label (`Linie 4`), the destination the
large value, and the caption reads `in 5 min · 14:35`. Muted details show the
delay and the platform when present. A cancelled departure stays visible and
gets the bold note `Ausfall`. Without a matching departure the widget shows
`Keine Abfahrten`. A cell too small for the hero answers `ErrTooSmall`.

The arguments:

| Arg | Effect |
|---|---|
| `stop` | Optional origin stop by name. Empty picks the earliest next departure across all configured stops |
| `direction` | One or more derived direction descriptions, like the list. Empty selects all |
| `header` | Show the stop name above the hero. With one selected direction, the header appends it after `·`, like the departures header |
| `time` | `auto` (default) shows `in 5 min · 14:35` below one hour and the clock time from one hour on; `minutes` shows relative minutes only; `clock` shows the clock time only. A cancelled departure shows its clock time |
| `locality`, `locality_order` | Format the destination like the list and the header |
| `target` | Optional configured target stop by name |

With `target`, the widget picks the next departure whose complete stop sequence
reaches that target. It matches the target's global stop id or numeric
`stopId`. The large value is the target name from the config. The caption shows
the departure and the arrival at the target, such as `ab 14:35 · an 14:52`.
The arrival is `arrivalTimeEstimated` when present, else `arrivalTimePlanned`. In
`auto` the departure is relative below one hour (`ab in 5 min · an 14:52`). In
`minutes` both are relative (`ab in 5 min · an in 20 min`). When the headsign
differs from the target name, the hero shows it as the first detail line. The
departure delay and the platform follow. A cancelled departure keeps the
`Ausfall` note and shows the planned arrival.

## Values

A text page reads these values ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md), [0120](../adr/0120-arguments-for-values.md)). The value arguments pick the stop, the direction, the target and the format like the widget's arguments. `stop` picks one of the configured stops by name; the default is the first. `direction` takes one or more derived direction descriptions. `target` picks one of the configured targets by name. `time`, `locality` and `locality_order` format the output. Without `stop` the values describe the first configured stop. The `stop` value takes only the `stop` argument. The values use the same balanced selection as the merged list.

With `target`, every value uses only departures whose route reaches the target. The `departures` and `next` values append the arrival as `an 14:52` and the arrival delay as `+3` when real-time data exists. A cancelled `next` value appends `Ausfall` and the `departures` line keeps `Ausf.`. `next-at` and `next-in` stay the departure time and duration of the next matching departure. `arrival-at` and `arrival-in` give the arrival at the target and return `–` without a target or matching departure.

| Value | Type | Meaning |
|---|---|---|
| `stop` | text | name of the stop as EFA writes it |
| `departures` | text | one line per departure: line, destination, delay and minutes; `examples/pages/abfahrten.lcd2004.yaml` |
| `next` | text | line and destination of the next departure |
| `next-at` | timestamp | time of the next departure |
| `next-in` | duration | seconds until the next departure |
| `arrival-at` | timestamp | time of arrival at the target of the next matching departure |
| `arrival-in` | duration | seconds until the arrival at the target of the next matching departure |

The plugin reports a change when a departure, a delay or a cancellation changes
at any stop.

EFA has no separate direction field. The plugin requests the complete stop
sequence (`includeCompleteStopSeq=1`) with every departure. It groups the
departures by platform and derives the direction descriptions from the
destination localities and coordinates ([ADR 0226](../adr/0226-derive-travel-directions-from-efa-stop-sequences.md)). The config key `directions` still filters on words in the destination name, including the locality.

The Westfalenfahrplan publishes no terms of use for this interface. Keep the refresh moderate and check the terms of any other installation you point it at.
