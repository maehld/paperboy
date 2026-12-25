[← Plugins](README.md) · [Paperboy](../../README.md)

# flight plugin

Live aircraft from the [adsb.fi](https://adsb.fi) open data API. The plugin
shows the nearest aircraft and a radar view around a location. It offers values
for text pages ([ADR 0263](../adr/0263-a-flight-tracker-plugin.md)).

The API needs no key. Its terms allow personal, non-commercial use and ask for
a citation with a link to <https://adsb.fi>. Paperboy names the source on the
About page and in this document.

## Screenshots

The example page `flug` shows the nearest aircraft beside the radar:

![The flight page](../images/plugins/flight/page-flug.png)

| `overhead` | `radar` |
|---|---|
| ![overhead](../images/plugins/flight/overhead.png) | ![radar](../images/plugins/flight/radar.png) |

The `flug-text` example page on a 20 × 4 display:

```text
Flug
Nächstes DLH123
Höhe 8687 m       4,6 km
Flugzeuge 4
```

## Configuration

| Key | Description |
|---|---|
| `lat`, `lon` | Required. The centre of the search. |
| `radius` | Search radius in km, default `25`, at most `463`. |
| `rings` | Number of radar rings including the outer ring, default `3`, 1 to 10. |
| `locations` | Places to mark on the radar, as `{label, lat, lon}` entries. Only places inside the radius show. |
| `refresh` | How often the plugin fetches, default `10m`, at least `2m`. |
| `base` | Another adsb.fi-compatible API address. |
| `stale_after` | Maximum age of loaded data after a failed refresh before the plugin answers an error, default `3 × refresh`. |

```yaml
plugins:
  flight:
    config:
      lat: 52.52
      lon: 13.40
      radius: 25
      locations:
        - {label: BER, lat: 52.3667, lon: 13.5033}
        - {label: Alexanderplatz, lat: 52.5219, lon: 13.4132}
```

**Demand:** The plugin reads once at start. Then Paperboy names the next moment
a display needs the aircraft and the plugin fetches then, never more often than
`refresh`
([ADR 0126](../adr/0126-a-schedule-event-for-plugin-demand.md)). A page that no
display shows costs no request after the start.

After a failed refresh the plugin answers an error once its data is older than
`stale_after`. Paperboy marks its widgets stale then. The plugin stores no state;
a restart fetches again.

## Data source

The plugin reads `GET /v3/lat/{lat}/lon/{lon}/dist/{distance}` from the adsb.fi
open data API. The API takes the distance in nautical miles, so the plugin
rounds the configured km radius up to the next nautical mile. The API allows at
most 250 NM. The plugin then filters by the exact km radius with its own
great-circle distance and bearing from the configured centre.

The plugin reads the `ac` array of the answer. It ignores aircraft on the
ground, aircraft without a position and aircraft outside the radius. It sorts
the rest by distance. The widgets and values use metric units: altitude in
metres, distance in kilometres and speed in km/h. The API reports altitude in
feet, speed in knots and vertical rate in feet per minute; the plugin converts
them.

ADS-B data carries the callsign, registration, aircraft type, position,
altitude, speed, track and vertical rate. It carries no route, airline,
airport or schedule. The callsign is the primary label; the registration and
the transponder address replace it when the callsign is empty.

## Icons

The radar uses family icons from [ADS-B Radar](https://www.adsb-radar.com/help/icons.html).
The icon set is free for personal and commercial use with a backlink to
<https://adsb-radar.com>. Paperboy names the source on the About page. The
plugin maps the ICAO type designator to an icon family. Unknown types use the
emitter category and then the generic airplane silhouette.

## Widget `overhead`

The nearest aircraft as a list. A row shows the callsign or registration, the
aircraft type, distance, bearing and speed, the altitude and a climb or descent
arrow. `↑` marks a climb, `↓` a descent and `→` level flight. Without aircraft
the widget shows `Keine Flugzeuge in der Nähe` or `No aircraft nearby`.

| Argument | Description |
|---|---|
| `count` | Number of aircraft to show, 1 to 5, default `3` |

The widget uses the shared list rows of the design language, so the display
type sets its row size. The declared minimum is 200 × 80 px. A cell that cannot
hold one row answers `ErrTooSmall`.

## Widget `radar`

A north-up top view of the configured radius. The `rings` count divides the
radius into equal steps, and the outer ring is the radius. The default `3`
draws rings at one third, two thirds and the radius, so radius 75 km gives
rings at 25, 50 and 75 km. Each ring has a range label in kilometres.
Crosshair lines through the centre mark north, east, south and west, with N,
E, S and W labels outside the outer ring. Each aircraft draws its family icon
and points along its track. Every aircraft carries its callsign or
registration label around the symbol with a leader line. The nearest aircraft
is bold black and the others use the muted ink. Labels prefer a far spot
outside the radar circle when the square cell has room there. A label that
would overlap another label, a symbol or a ring label is left out. A label
and its leader line stay in the aircraft's quadrant. Crossing leader lines
are not drawn. Configured `locations` inside the radius show as a small dot
with their label.

| Argument | Description |
|---|---|
| `scale` | Range scale: `inline` labels the rings, `left` or `right` draws a vertical scale at that edge, default `inline` |

The edge scale shows the ring distances from top to bottom, for example `75`,
`50`, `25`, `0`, `25`, `50` and `75` for radius 75 km. The inline labels clear
a small margin around their text on the ring.

The radar uses the smaller side of the inner cell for a square and centres it.
It needs an inner side of at least 4 × the body text, so 64 px at a body of
16 px. The declared minimum is 120 × 120 px. A smaller cell answers
`ErrTooSmall`. Without aircraft the radar still draws its rings, crosshair,
compass labels, range labels and configured locations, and no aircraft symbols
or labels.

## Values

A text page reads these values
([ADR 0111](../adr/0111-text-pages-from-plugin-values.md)). Without aircraft
`count` is zero and the other values answer a dash.

| Value | Type | Unit | Precision | Meaning |
|---|---|---|---|---|
| `count` | number | | 0 | aircraft in the radius |
| `nearest` | text | | | callsign, registration or address of the nearest aircraft |
| `altitude` | number | m | 0 | altitude of the nearest aircraft |
| `distance` | number | km | 1 | distance to the nearest aircraft |
