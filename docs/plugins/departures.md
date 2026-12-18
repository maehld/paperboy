# departures plugin

Real-time public transport departures from an EFA installation ([ADR 0053](../adr/0053-departures-from-efa.md)). The default is the Westfalenfahrplan (Lippe Mobil, OWL), which needs no API key.

## Screenshots

The example page `abfahrten` with the stop name above the departures:

![The departures page](../images/plugins/departures/page-abfahrten.png)

![The departures widget](../images/plugins/departures/departures.png)

The `next` widget with `destination: Hauptbahnhof`:

![The next widget](../images/plugins/departures/next.png)

The `abfahrten` text page on a 20 × 4 display:

```text
Abfahrten           
Demo, Marktplatz    
1 Rathaus 10:34 dire
S 5 Zentralstation +
```

## Configuration

| Key | Description |
|---|---|
| `stops` | Required: the stop pool for widgets and values, as `{name, stop}` entries. `stop` is a stop name (resolved once) or an ID like `de:00000:1001`. `name` is the enum key, not the display name. A plain string entry uses itself as the name. Names must be unique |
| `lines` | Optional filter: only these lines (e.g. `[355, R82]`) |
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
        - { name: Zentralstation, stop: "Beispielstadt, Zentralstation" }
```

One plugin polls every configured stop in parallel and keeps a failing stop's
last departures, so the other stops and their widgets stay unaffected. A
widget that has no `stop` shows the first configured stop.

The `stops` list is also the reference pool for `destination`, `via` and the
direction labels ([ADR 0228](../adr/0228-departures-use-the-configured-stop-pool.md)).
The configured `name` is only the enum key. Display names come from EFA's
resolved stop names and follow the `locality` and `locality_order` rules. The
plugin requests more events than it shows so the filters do not miss entries.

## Widget `departures`

The arg `stop` picks one of the configured stops by name. This choice has no
"all", so two widgets on one page may show two stops.

The arg `limit` caps the entries shown; `0` (default) shows all that fit. It
does not force a row count or a size; the list lays out the entries it shows.
The former `count` is now `limit`.

The arg `destination` is `all` by default or one configured stop name. With a
name, the list keeps only departures whose complete stop sequence reaches that
stop. It matches the stop's global id or numeric `stopId`. The filter runs
before `max` caps the list.

The arg `via` is a list of configured stop names. It attributes the route and
never filters. The plugin mentions a via stop only when the departure passes
it. It names the passed stops in route order and only before the destination
(or before the route end when `destination` is `all`).

The plugin groups the departures by platform. The label of a group is the
farthest configured stop that the group's routes pass. Short-turners on the
same platform inherit the label. Without a passed configured stop, the farthest
EFA terminus names the group. A single platform group or missing coordinates
falls back to the stop name. The selection balances the departures across
direction groups. Each group gets its next departure first when the rows allow.
Remaining rows go to the earliest next departure across the groups. With fewer
rows than groups, the groups with the earliest next departure come first. This
applies to the merged list and to `groups: true`. The merged list keeps one
time order. With `groups: true`, each group gets a section with its label as
heading. Each heading uses one row. All groups appear when a heading and one
departure fit. The selection respects `limit`, `max` and the rows of the cell.
With `header: true` the header shows the stop name.

The widget is for image displays. A departure uses two lines on the shared list
row ([ADR 0214](../adr/0214-one-shared-list-row.md), [ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)).
All rows use the display type's row size. The widget shows as many departures
as fit; a short block keeps its natural pitch and aligns to the top.

The primary line shows the line number, the destination, the departure time
and the delay as `+N`. The departure time is the minutes until departure or a
clock time from one hour on. The arg `time` selects `auto` (default), `minutes`
or `clock`. The town is detail: a narrow cell drops the delay first, then the
town, and only then shortens the destination with an ellipsis. With `locality:
never` the town stays; a long destination ends with an ellipsis. The line, the
destination and the departure time always stay. Cancelled trips are struck
through with „Ausfall“. `header: true` adds the stop name.

The second line is the route detail. It names the passed via stops with their
arrival times, followed by the arrival at the destination, for example `über
Hauptbahnhof 12:45 · an 14:52`. Without passed via stops it reads `direkt · an
14:52`. A narrow cell shortens the second line with an ellipsis. The arrival is
`arrivalTimeEstimated` when present, else `arrivalTimePlanned`. A real arrival
delay follows as `+3`. A cancelled departure keeps its strike and the `Ausfall`
mark, shows the planned arrival and no delay.

EFA names stops and destinations `<town>, <stop>`, such as „Bielefeld, Sieker“. The arg `locality_order` decides where the town sits, both in the header and in the destinations:

| Value | Effect |
|---|---|
| `after` (default) | `<stop>, <town>`: „Marktplatz, Beispielstadt“, „Bahnhof, Nachbarstadt“ |
| `before` | EFA's order: „Beispielstadt, Marktplatz“, „Nachbarstadt, Bahnhof“ |
| `none` | Only the stop: „Marktplatz“, „Bahnhof“ |

The header takes the stop from EFA's `disassembledName`. The town comes from `parent`. Without them the part after the comma is the stop; the part before it is the town.

The arg `locality` decides whether a destination shows its town at all:

| Value | Effect |
|---|---|
| `auto` (default) | Drop the town when it is the monitored stop's own town: „Sieker“ for „Bielefeld, Sieker“, but „Bahnhof, Herford“ for „Herford, Bahnhof“ (with `locality_order: before` both keep EFA's order) |
| `always` | Always drop it: „Bielefeld, Sieker“ becomes „Sieker“ |
| `never` | Always keep it; a long destination ends with an ellipsis |

`locality_order: none` suppresses the town in every destination, whatever
`locality` says. The widget and the values follow the same rules.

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
| `header` | Show the stop name above the hero |
| `time` | `auto` (default) shows `in 5 min · 14:35` below one hour and the clock time from one hour on; `minutes` shows relative minutes only; `clock` shows the clock time only. A cancelled departure shows its clock time |
| `locality`, `locality_order` | Format the destination and the header like the list |
| `destination` | Optional configured destination stop by name, default `all` |
| `via` | Configured via stops named in the details when the chosen departure passes them |

With a destination, the widget picks the next departure whose complete stop
sequence reaches that stop. It matches the stop's global stop id or numeric
`stopId`. The large value is the EFA name of the configured destination. The
caption shows the departure and the arrival, such as `ab 14:35 · an 14:52`.
The arrival is `arrivalTimeEstimated` when present, else `arrivalTimePlanned`.
In `auto` the departure is relative below one hour (`ab in 5 min · an 14:52`).
In `minutes` both are relative (`ab in 5 min · an in 20 min`). When the headsign
differs from the destination name, the hero shows it as the first detail line.
Passed via stops follow as `über ...`. The departure delay and the platform
follow. A cancelled departure keeps the `Ausfall` note and shows the planned
arrival.

## Values

A text page reads these values ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md), [0120](../adr/0120-arguments-for-values.md)). The value arguments pick the stop, destination and format like the widget's arguments. The `departures` and `next` values also take `via`, the configured stops for the route detail. `stop` picks one of the configured stops by name; the default is the first. `destination` picks one of the configured stops by name or `all`. `time`, `locality` and `locality_order` format the output. Without `stop` the values describe the first configured stop. The `stop` value takes only the `stop` argument. The values use the same balanced selection as the merged list.

With a destination, every value uses only departures whose route reaches the
destination. The `departures` and `next` values append the route detail as
`über ... · an 14:52` or `direkt · an 14:52`, including the arrival delay when
real-time data exists. A cancelled `next` value appends `Ausfall` and the
`departures` line keeps `Ausf.`. `next-at` and `next-in` stay the departure
time and duration of the next matching departure. `arrival-at` and `arrival-in`
give the arrival at the destination and return `–` without a destination or
matching departure.

| Value | Type | Meaning |
|---|---|---|
| `stop` | text | name of the stop as EFA writes it |
| `departures` | text | one line per departure: line, destination, delay, minutes and route detail; `examples/pages/abfahrten.lcd2004.yaml` |
| `next` | text | line, destination and route detail of the next departure |
| `next-at` | timestamp | time of the next departure |
| `next-in` | duration | seconds until the next departure |
| `arrival-at` | timestamp | time of arrival at the destination of the next matching departure |
| `arrival-in` | duration | seconds until the arrival at the destination of the next matching departure |

The plugin reports a change when a departure, a delay or a cancellation changes
at any stop.

EFA has no separate direction field. The plugin requests the complete stop
sequence (`includeCompleteStopSeq=1`) with every departure. It groups the
departures by platform and labels each group from the configured stop pool
([ADR 0228](../adr/0228-departures-use-the-configured-stop-pool.md)). The
naming and the `direction` argument replace the locality and compass naming of
[ADR 0226](../adr/0226-derive-travel-directions-from-efa-stop-sequences.md).

The Westfalenfahrplan publishes no terms of use for this interface. Keep the refresh moderate and check the terms of any other installation you point it at.
