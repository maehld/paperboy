# 0263: A flight tracker plugin from adsb.fi

- Status: Accepted, implemented
- Date: 2026-12-25
- Builds on: [ADR 0049](0049-plugin-widgets.md) (plugin widgets), [0111](0111-text-pages-from-plugin-values.md) (values for text pages), [0120](0120-arguments-for-values.md) (arguments for values), [0126](0126-a-schedule-event-for-plugin-demand.md) (schedule event), [0151](0151-a-shared-design-language-for-plugin-widgets.md) (design language), [0261](0261-a-split-layout-for-image-pages.md) (image page panes)
- Answers: issue #950

## Context

A display near an airport or under a flight path can show which aircraft fly
overhead. Paperboy has no aircraft data source. [adsb.fi](https://adsb.fi)
offers a community ADS-B network with a documented open data API. The public
endpoints need no key. They allow one request per second and ask for personal,
non-commercial use with a citation and a link to the site. The answer is
readsb JSON with callsign, registration, type, position, altitude, speed, track
and vertical rate. It carries no route, airline, airport or schedule.

The OpenSky Network needs OAuth2 client credentials and credits. Its state
vectors have fewer fields, and its airport flight endpoints update only after
the day. adsb.lol has a compatible JSON shape but another endpoint path.
airplanes.live asks for a key, and ADS-B Exchange is commercial.

The display needs two views: a readable list of the nearest aircraft and a
small top-down radar. The data is live and cheap to fetch again, so a restart
must not restore an old picture.

## Decision

1. **One plugin `flight` uses the adsb.fi open data API.** It reads
   `/v3/lat/{lat}/lon/{lon}/dist/{distance}` and accepts `base` for tests or a
   compatible mirror. No API key is stored.
2. **The configuration names the centre, the radius and the rings.** `lat` and
   `lon` are required. `radius` is in km with a default of 25 and a maximum of
   463 km, which is 250 NM. The plugin rounds the radius up to the next nautical
   mile for the request and filters by the exact km radius. `rings` sets the
   number of radar rings including the outer ring, from 1 to 10 with a default
   of 3.
3. **The plugin fetches once at start and then on demand.** It uses the
   schedule event of ADR 0126 and never fetches more often than `refresh`,
   which defaults to 10m and is at least 2m. A failed refresh keeps the last
   answer until `stale_after`, which defaults to 3 × `refresh`. A failed fetch
   with no earlier answer is an error.
4. **The plugin keeps no state.** The latest answer lives in memory only. A
   restart fetches again, because old aircraft positions are not continuity
   ([ADR 0081](0081-plugin-state-over-the-protocol.md) keeps live data out of
   the state).
5. **The parser ignores unusable entries.** It drops aircraft on the ground and
   aircraft without a position. It computes great-circle distance and bearing
   from the configured centre, drops aircraft outside the radius and sorts the
   rest by distance. It converts feet to metres, knots to km/h and feet per
   minute to m/s.
6. **`overhead` lists the nearest aircraft with the shared rows.** The `count`
   argument picks 1 to 5 rows, default 3. A row names the callsign or
   registration, the type, distance, bearing, speed and altitude and marks the
   vertical trend with an arrow. An empty radius shows a notice.
7. **`radar` draws a north-up top view.** It shows `rings` equally spaced
   range rings including the outer ring, crosshair lines with N, E, S and W
   labels, and aircraft family icons that follow the track. Every aircraft
   carries its callsign or registration label; the nearest is bold black and
   the others use muted ink. It uses the graphic scale and needs an inner side
   of at least 4 × the body text. A smaller cell answers `ErrTooSmall`.
8. **The plugin declares four values.** `count`, `nearest`, `altitude` in
   metres and `distance` in kilometres serve text pages and plan conditions
   ([ADR 0111](0111-text-pages-from-plugin-values.md)). Without aircraft the
   count is zero and the other values answer a dash.
9. **Attribution stays off the widget.** Paperboy names adsb.fi with a link on
   the About page and in `docs/plugins/flight.md`. A widget line would spend
   e-paper space on every page.
10. **The radar draws family icons from ADS-B Radar.** The plugin maps the ICAO
    type designator to about 40 family icons, falls back to the emitter
    category and then to the generic silhouette. A generator flattens the
    source SVGs into contours. Their licence asks for a backlink to
    <https://adsb-radar.com>, which Paperboy adds to the About page and to
    `docs/plugins/flight.md`. A later set with 2,615 type-code icons under
    CC BY 4.0 is recorded in issue #950.

## Consequences

- Coverage depends on the adsb.fi feeders at the location. A gap in coverage
  looks like an empty sky, not like an error.
- The plugin shows live traffic, not flight status. Delays, gates and routes
  need another data source and another decision.
- A display that refreshes every 10 minutes costs one request per contact. With
  no demand the plugin makes no request after the first fetch.
- The answer has no history and no state. A restart costs one request.
- The API has no SLA. A changed answer shape fails the fetch, keeps the last
  answer and logs the error once.
- The metric units match consumer expectations, while aviation tools often use
  feet and knots. The plugin keeps one spelling for both widgets and values.

## Alternatives

- **OpenSky Network.** Rejected for this plugin: it needs OAuth2 credentials,
  uses daily credits and returns fewer aircraft fields. Its historical airport
  endpoints do not fit a live view.
- **adsb.lol.** Rejected as the default because adsb.fi documents the v3
  distance endpoint and returns the same fields. `base` accepts another
  adsb.fi-compatible address.
- **Flight status APIs.** Rejected for this scope. They cost a subscription for
  few requests, and the plugin targets aircraft near the display, not one
  booked flight.
- **Storing the last answer in state.** Rejected. Live positions would come
  back stale after a restart, and one request rebuilds them.
- **A widget attribution line.** Rejected. The About page and the plugin
  documentation carry the citation and link without a permanent cost on the
  display.
- **Flyt Wingsuit icons for all 2,615 type codes.** Deferred in issue #950.
  The set is CC BY 4.0 and exact per type code, but the black variant is about
  16 MB of detailed SVG and needs a larger conversion step. Family icons cover
  the radar size for now.
