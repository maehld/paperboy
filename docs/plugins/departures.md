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
| `lines`, `directions` | Filters; `directions` matches words in the destination |
| `max` | Number of departures per stop, default 8 |
| `refresh` | Default `60s`, at least `30s` |

**Demand:** Paperboy names the next moment a display needs the departures and the plugin polls then, never more often than `refresh` ([ADR 0126](../adr/0126-a-schedule-event-for-plugin-demand.md)). A page that no display polls costs no request. The plugin requires Paperboy protocol 9.
| `walk_minutes` | Hide departures you can no longer reach |
| `base` | Another EFA installation, e.g. `https://efa.vrr.de/standard` |
| `backend` | Only `efa` |

```yaml
plugins:
  departures:
    command: [departures]
    config:
      stops:
        - { name: Marktplatz, stop: "Beispielstadt, Marktplatz" }
        - { name: Hauptbahnhof, stop: "Beispielstadt, Hauptbahnhof" }
```

One plugin polls every configured stop in parallel and keeps a failing stop's
last departures, so the other stops and their widgets stay unaffected. A
widget that has no `stop` shows the first configured stop.

## Widget `departures`

The arg `stop` picks one of the configured stops by name (a choice of the
configured names, no "all"): two widgets on one page may show two stops.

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
| `never` | Always keep it; the destination shrinks and ends with an ellipsis instead |

`locality_order: none` suppresses the town in every destination, whatever `locality` says. The widget and the values follow the same rules, and `directions` still matches the full name including the town.

On image displays the rows fill the cell at the row role of the cell: Micro in a compact cell below 120 pt, Body in a taller one ([ADR 0050](../adr/0050-physical-scaling-by-display-ppi.md), [0202](../adr/0202-set-the-page-typography-from-the-display-text-scale.md), [0207](../adr/0207-compact-list-rows-and-value-first-tiles.md)). The widget shows as many departures as fit; a block with few rows is centered and a row never grows beyond twice its natural height. The town is detail: a narrow cell drops the delay first, then the town, and only then shrinks or shortens the destination. With `locality: never` the town stays; the destination shrinks and ends with an ellipsis. The line, the destination and the time always stay. All destinations of a widget share one font size: the smallest size any of them needs to fit, but not below 0.8 of the base text; a name still too long ends with an ellipsis.

The arg `count` stays as an advanced override for an exact page. A positive count shows that many rows and shrinks their text until they fit; `count: 0` fills the cell like an absent argument. The configured `max` caps the rows.

## Values

A text page reads these values ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md), [0120](../adr/0120-arguments-for-values.md)). The value arguments pick the stop and the format like the widget's arguments: `stop` (one of the configured stops by name, default the first), `time`, `locality` and `locality_order`. Without `stop` they describe the first configured stop.

| Value | Type | Meaning |
|---|---|---|
| `stop` | text | name of the stop as EFA writes it |
| `departures` | text | one line per departure: line, destination, delay and minutes; `examples/pages/abfahrten.lcd2004.yaml` |
| `next` | text | line and destination of the next departure |
| `next-at` | timestamp | time of the next departure |
| `next-in` | duration | seconds until the next departure |

The plugin reports a change when a departure, a delay or a cancellation changes
at any stop.

A direction is EFA's `transportation.destination.name`, the headsign of the
trip; the API has no separate direction field. `directions` therefore filters
on the destination.

The Westfalenfahrplan publishes no terms of use for this interface. Keep the refresh moderate and check the terms of any other installation you point it at.
