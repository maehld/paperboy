# departures plugin

Real-time public transport departures from an EFA installation ([ADR 0053](../adr/0053-departures-from-efa.md)). The default is the Westfalenfahrplan (Lippe Mobil, OWL), which needs no API key.

## Screenshots

The example page `abfahrten` with the stop name above the departures:

![The departures page](../images/plugins/departures/page-abfahrten.png)

![The departures widget](../images/plugins/departures/departures.png)

The `next` widget:

![The next widget](../images/plugins/departures/next.png)

The `abfahrten` text page on a 20 × 4 display:

```text
Abfahrten           
Demo, Marktplatz    
1 Demo, Rathaus ab 1
S 5 Demo, Zentralsta
```

## Configuration

| Key | Description |
|---|---|
| `stops` | Required: the stop pool for widgets and values, as `{name, stop}` entries. `stop` is a stop name (resolved once) or an ID like `de:00000:1001`. `name` is the enum key, not the display name. A plain string entry uses itself as the name. Names must be unique |
| `lines` | Optional filter: only these lines (e.g. `[355, R82]`) |
| `max` | Number of departures the plugin keeps per stop, default 8 |
| `refresh` | Default `60s`, at least `30s` |
| `stale_after` | Maximum age of loaded data after a failed refresh before the stop answers an error, default `3 × refresh` |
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
widget that has no `stop` shows the first configured stop. After a failed
refresh its widgets answer an error once that stop's data is older than
`stale_after`. Paperboy marks them stale then.

The `stops` list is the stop pool for `via` and the direction labels
([ADR 0228](../adr/0228-departures-use-the-configured-stop-pool.md)). The
configured `name` is only the enum key. Display names come from EFA's resolved
stop names and follow the `locality` format. The plugin requests more events
than it shows so the filters do not miss entries.

## Widget `departures`

The arg `stop` picks one of the configured stops by name. This choice has no
"all", so two widgets on one page may show two stops.

The arg `limit` caps the entries shown; `0` (default) shows all that fit. It
does not force a row count or a size; the list lays out the entries it shows.
The former `count` is now `limit`.

The arg `direction` is a multi-select list of direction labels. It selects
platform groups of the selected `stop`. The editor offers only the directions
of that stop ([ADR 0231](../adr/0231-argument-choices-can-depend-on-another-argument.md)).
An empty value shows all directions. The label of
a group is the farthest configured stop that the group's routes pass.
Short-turners on the same platform inherit the label. Without a passed
configured stop, the farthest EFA terminus names the group. A single platform
group or missing coordinates falls back to the stop name. The direction filter
runs before `max` caps the list and before the balancing ([ADR 0230](../adr/0230-departures-select-direction-and-locality-format.md)).

The arg `via` is a list of configured stop names. It attributes the route and
never filters. The plugin mentions a via stop only when the departure passes
it. It names the passed stops in route order and only before the route end.

The arg `to` names a configured stop as the destination. It keeps only
departures whose route passes or ends at that stop. The filter runs before
`max` and the balancing. The `direction` and `to` filters combine. `via` stays
an attribution.

The plugin groups the departures by platform. The selection balances the
departures across direction groups. Each group gets its next departure first
when the rows allow. Remaining rows go to the earliest next departure across
the groups. With fewer rows than groups, the groups with the earliest next
departure come first. This applies to the merged list and to `groups: true`.
The merged list keeps one time order. With `groups: true`, each group gets a
section with its label as heading. Each heading uses one row. All groups appear
when a heading and one departure fit. The selection respects `limit`, `max` and
the rows of the cell. With `header: true` the header shows the stop name.

The widget is for image displays. A departure uses two lines on the shared list
row ([ADR 0214](../adr/0214-one-shared-list-row.md), [ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)).
All rows use the display type's row size. The rows have no divider rules
between them ([ADR 0277](../adr/0277-departure-rows-have-no-divider-rules.md)).
The widget shows as many departures as fit; a short block keeps its natural
pitch and aligns to the top.

The primary line shows the line number as white bold text in a filled rounded
badge, the destination, the departure time and the delay as `+N`. The departure
time is the minutes until departure or a clock time from one hour on. A clock
time starts with `ab` (`from` in English): `ab 14:35`
([ADR 0275](../adr/0275-departure-labels-use-ab-and-an-and-list-lines-draw-as-badges.md)).
The arg `time` selects `auto` (default), `minutes` or `clock`. In a narrow cell
the delay drops first. Then the last element of the `locality` format drops. An
ellipsis follows when the rest does not fit. The line, the destination and the
departure time always stay. Cancelled trips are struck through with „Ausfall“.
`header: true` adds the stop name.

The second line is the route detail. It names the passed via stops with their
arrival times, followed by the arrival at the route end, for example `über
Hauptbahnhof 12:45 · an 14:52`. Without passed via stops it reads `direkt · an
14:52`. Arrival times use `an` (`at` in English). The `ab`/`an` pair is the
same in both widgets. A narrow cell shortens the second line with an ellipsis.
The arrival is `arrivalTimeEstimated` when present, else `arrivalTimePlanned`.
A real arrival delay follows as `+3`. A cancelled departure keeps its strike
and the `Ausfall` mark, shows the planned arrival and no delay.

EFA names stops and destinations `<town>, <stop>`, such as „Bielefeld, Sieker“.
The arg `locality` is one combo with three formats:

| Value | Editor label | Effect |
|---|---|---|
| `city_stop` (default) | `City, Stop` | `<town>, <stop>`: „Beispielstadt, Marktplatz“ |
| `stop_city` | `Stop, City` | `<stop>, <town>`: „Marktplatz, Beispielstadt“ |
| `stop` | `Stop` | only the stop: „Marktplatz“ |

The format applies to the header, destinations, direction labels and via
stops. In a narrow row the last element goes first. `city_stop` leaves the
town; `stop_city` and `stop` leave the stop. There is no same-town exception
and no automatic order ([ADR 0230](../adr/0230-departures-select-direction-and-locality-format.md)).

The header takes the stop from EFA's `disassembledName`. The town comes from
`parent`. Without them the part after the comma is the stop and the part before
it is the town. A name without a comma keeps EFA's text.

## Widget `next`

The image widget `next` shows one departure prominently with `DrawHero`.
It is left-aligned. The line number is white bold text in a filled rounded
badge before the large destination value
([ADR 0271](../adr/0271-a-hero-badge-before-the-value.md)). The caption reads
`in 5 min · ab 14:35`. A clock time starts with `ab` (`from` in English):
`ab 11:17` from one hour on, `ab 12:40` for a cancelled departure and `in 5 min
· ab 14:35` below one hour. A relative caption reads `in 5 min` or `jetzt`
without a label
([ADR 0275](../adr/0275-departure-labels-use-ab-and-an-and-list-lines-draw-as-badges.md)).
When the caption with `ab` is wider than the cell, `ab` drops first and the
time stays. The caption stays on a short cell: the hero shrinks below its
usual floor to keep the departure time and the cancellation note
([ADR 0270](../adr/0270-the-hero-keeps-a-caption-without-a-note.md)). The hero
never drops the departure time or the cancellation note; a cell too small for
them answers `ErrTooSmall`. Muted details show the route detail, the delay and
the direction label of the departure's platform group when present. The route
detail names the passed via stops with their arrival times and ends with the
arrival at the route end: `über ... · an 14:52` or `direkt · an 14:52`. The
hero drops details that do not fit the cell.
The direction uses the same label as the `direction` argument choices and
follows `locality`. With `platform: auto` (default) the detail is hidden when
`direction` already selects one platform group. Without a derived direction
the detail falls back to a localized `Gleis`/`Platform` plus the platform id.
A cancelled departure stays visible and gets the bold note `Ausfall`. Without
a matching departure the widget shows `Keine Abfahrten`. Its preferred cell is
240 × 100 px at text scale 100 %
([ADR 0278](../adr/0278-reduce-the-first-preferred-widget-sizes.md)).

The arguments:

| Arg | Effect |
|---|---|
| `stop` | Optional origin stop by name. Empty picks the earliest next departure across all configured stops |
| `header` | Show the stop name above the hero |
| `time` | `auto` (default) shows `in 5 min · ab 14:35` below one hour and `ab 11:17` from one hour on; `minutes` shows `in 5 min` or `jetzt`; `clock` shows `ab 11:17`. A cancelled departure shows `ab` and its clock time. `ab` drops when the caption with it is wider than the cell |
| `locality` | Format the destination, via stops and header like the list |
| `direction` | Optional multi-select list of direction labels of the selected stop; needs a `stop` |
| `to` | Optional destination stop by name; keeps departures whose route reaches it |
| `via` | Configured via stops named in the route detail when the chosen departure passes them |
| `platform` | `auto` (default) hides the platform/direction detail when `direction` selects one platform group; `always` shows it; `never` hides it |

With `stop`, the `direction` filter applies to that stop. Without `stop` there
are no direction choices, and a direction is an error. The `to` filter keeps
only departures whose route reaches that configured stop. It combines with
`stop` and `direction`. Without `stop`, the widget searches all configured
stops. The route detail follows the destination. The departure delay and the
platform/direction detail follow. A cancelled departure keeps the `Ausfall` note.

## Values

A text page reads these values ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md), [0120](../adr/0120-arguments-for-values.md)). The value arguments pick the stop, direction, destination stop and format like the widget's arguments. The `departures` and `next` values also take `via`, the configured stops for the route detail. `stop` picks one of the configured stops by name; the default is the first. `direction` takes one or more direction labels. `to` names a configured destination stop; every value except `stop` accepts it. `time` and `locality` format the output. Without `stop` the values describe the first configured stop. The `stop` value takes only the `stop` argument. The values use the same balanced selection as the merged list.

The `departures` and `next` values append the route detail as `über ... · an 14:52` or `direkt · an 14:52`. They include the arrival delay when real-time data exists. A clock time in the `departures` value starts with `ab` like the list. A cancelled `next` value appends `Ausfall` and the `departures` line keeps `Ausf.`. `next-at` and `next-in` stay the departure time and duration of the next matching departure. `arrival-at` and `arrival-in` give the arrival at the route end and return `–` without a matching departure. The direction choices follow the selected stop like the widgets. The `to` filter applies to every value except `stop`.

| Value | Type | Meaning |
|---|---|---|
| `stop` | text | name of the stop as EFA writes it |
| `departures` | text | one line per departure: line, destination, delay, minutes and route detail; `examples/pages/abfahrten-text.yaml` |
| `next` | text | line, destination and route detail of the next departure |
| `next-at` | timestamp | time of the next departure |
| `next-in` | duration | seconds until the next departure |
| `arrival-at` | timestamp | time of arrival at the route end of the next matching departure |
| `arrival-in` | duration | seconds until the arrival at the route end of the next matching departure |

The plugin reports a change when a departure, a delay or a cancellation changes
at any stop.

EFA has no separate direction field. The plugin requests the complete stop
sequence (`includeCompleteStopSeq=1`) with every departure. It groups the
departures by platform and labels each group from the configured stop pool
([ADR 0228](../adr/0228-departures-use-the-configured-stop-pool.md)). The
`direction` argument selects platform groups of the selected stop.

The Westfalenfahrplan publishes no terms of use for this interface. Keep the refresh moderate and check the terms of any other installation you point it at.
