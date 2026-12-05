# Spike: the Familie page with fixed slots

- Status: prototype, not merged
- Date: 2026-12-05
- Issue: [#596](https://github.com/maehld/paperboy/issues/596)
- Design: issue [#594](https://github.com/maehld/paperboy/issues/594)
- Decision: [ADR 0202](../adr/0202-a-widget-receives-its-layout-context.md)

## What this spike shows

One page, `familie-spike`, serves the Sticky, the e1001 and the e1003. The page
names slots and the content. Three layout templates own the geometry. The
server sends `units`, `role`, `policy` and the chosen `level` to each widget.
Weather, calendar and departures draw their level and return `fit`.

![The spike on all three displays](../images/spikes/fixed-slots/render/spike-sticky.png)

## Real and simulated

| Part | State |
|---|---|
| Page, layout templates and slot resolution | Real server code |
| Protocol 11 (`layout`, roles, levels, `fit`) | Real `sdk/plugin` code |
| Widget render path | Real plugin host and plugin processes |
| Weather, calendar, departures levels | Real plugin code |
| Weather, calendar, departures, RSS, evcc, fuel data | Simulated upstream services of `scripts/screenshots.sh` |
| Display types and Familie pages | Copied from `/srv/paperboy/config/` into the mock instance |
| Calendar data | The mock calendars `Privat` and `Arbeit`; the copied pages name them instead of `Familie` and `Kontakte` |
| Fit report | Server log line `widget fit` from the real plugin answer |

The operator instance itself was not modified. The editor, the migration and
auto packing are not part of this spike.

## The model in this branch

```yaml
# examples/pages/familie-spike.yaml
title: Familie (Spike)
kind: image
layout: familie-spike
cells:
  - {slot: calendar, widget: calendar/agenda, role: list, policy: content, args: {age: true}}
  - {slot: weather, widget: weather/current, role: hero, policy: size}
  - {slot: departures, widget: departures/departures, role: list, policy: content, optional: true}
  - {slot: news, widget: rss/feed, role: list, policy: content, optional: true}
  - {slot: days, widget: weather/days, role: tiles, policy: content, optional: true, args: {days: 3}}
  - {slot: evcc, widget: evcc/site, role: tiles, policy: content, optional: true}
  - {slot: fuel, widget: fuel/cheapest, role: hero, policy: size, optional: true, args: {fuel: e5}}
  - {slot: loadpoint, widget: evcc/loadpoint, role: detail, policy: balanced, optional: true}
```

`examples/layouts/familie-spike.yaml` is the base variant for the Sticky.
`familie-spike.e1001.yaml` and `familie-spike.e1003.yaml` change the slots. The
page file stays the same. A required cell without a slot is a load error; an
optional cell without one is skipped.

The server computes the inner text area after padding in base-text cells and
rounds it to whole cells. It picks the highest level whose `min_units` fit.
The plugin gets `layout.level` and draws that level.

## Slot table

The render used `at=2026-12-05T08:00` for every display.

| Display | Slot | Units | Level | Result |
|---|---|---|---:|---|
| Sticky | calendar | 7 × 7 | compact | kept, 6 lines |
| Sticky | weather | 7 × 3 | minimal | kept |
| Sticky | departures | 7 × 3 | compact | kept, 3 rows |
| Sticky | news, days, evcc, fuel, loadpoint | – | – | skipped: no slot |
| e1001 | calendar | 14 × 15 | full | kept |
| e1001 | weather | 14 × 4 | compact | kept |
| e1001 | departures | 14 × 4 | compact | kept, 3 rows |
| e1001 | news | 14 × 6 | – | kept; RSS has no levels |
| e1001 | days, evcc, fuel, loadpoint | – | – | skipped: no slot |
| e1003 | calendar | 12 × 19 | full | kept |
| e1003 | weather | 12 × 6 | full | kept |
| e1003 | days | 12 × 6 | – | kept; weather/days has no levels |
| e1003 | news | 24 × 12 | – | kept; RSS has no levels |
| e1003 | fuel, evcc, loadpoint | 12 × 6 | – | kept; no levels |
| e1003 | departures | – | – | skipped: no slot |

No cells overlap and every required slot is present in every variant.

## Fit results

The plugins return `fit`. The server logs it at info level. Lines from the
screenshot run:

```text
widget fit page=familie-spike profile=sticky slot=weather widget=weather/current level=minimal  needed=[6 4]  units=7x3
widget fit page=familie-spike profile=e1001  slot=weather widget=weather/current level=compact  needed=[10 6] units=14x4
widget fit page=familie-spike profile=e1003  slot=weather widget=weather/current level=full     needed=[0 0]  units=12x6
widget fit page=familie-spike profile=sticky slot=calendar widget=calendar/agenda level=compact units=7x7
widget fit page=familie-spike profile=e1001  slot=calendar widget=calendar/agenda level=full    units=14x15
widget fit page=familie-spike profile=e1003  slot=calendar widget=calendar/agenda level=full    units=12x19
widget fit page=familie-spike profile=sticky slot=departures widget=departures/departures level=compact units=7x3
widget fit page=familie-spike profile=e1001  slot=departures widget=departures/departures level=compact units=14x4
```

`truncated` is false in every line. For weather, `needed` names the units of
the next higher level; it is not a cut line. Calendar and departures report
their level without a larger need. The other widgets keep their current
rendering and report no fit.

## Today and the spike

The left image is the current page file of the instance, the right image is
`familie-spike` with the same data and time. The current pages keep their
calendar names in the instance; the mock instance replaced `Familie` and
`Kontakte` with `Privat` and `Arbeit`.

### Sticky

| Today | Spike |
|---|---|
| <img src="../images/spikes/fixed-slots/render/today-sticky.png" width="400"> | <img src="../images/spikes/fixed-slots/render/spike-sticky.png" width="400"> |

Today draws the full weather detail with feels-like and wind and truncates it.
The spike draws `minimal`: value, condition and rain. Departures goes from four
rows to three, and the calendar from the current layout to `compact`.

### e1001

| Today | Spike |
|---|---|
| <img src="../images/spikes/fixed-slots/render/today-e1001.png" width="400"> | <img src="../images/spikes/fixed-slots/render/spike-e1001.png" width="400"> |

Today draws the full weather detail. The spike draws `compact` with the felt
temperature and no wind. The calendar uses `full` and fills the taller slot;
today leaves rows empty because its page sets a larger text size.

### e1003

| Today | Spike |
|---|---|
| <img src="../images/spikes/fixed-slots/render/today-e1003.png" width="620"> | <img src="../images/spikes/fixed-slots/render/spike-e1003.png" width="620"> |

The e1003 template mirrors the hand-tuned page, so today and the spike look
almost the same. The spike proves that one page and one template produce this
layout and that weather draws `full` with wind.

## Findings

- One page serves all three display types. The page has no display variant and
  no coordinates.
- The three template variants hold the required slots. Optional cells for
  news, days, evcc, fuel and loadpoint are skipped without an error.
- Weather visibly changes with the slot: `minimal` on the Sticky, `compact` on
  the e1001 and `full` on the e1003.
- A 7 × 3 slot still cuts the condition and the rain text horizontally on the
  Sticky. The level removes rows, not characters. A later level may need a
  shorter text or fewer details for a narrow slot.
- The server picks a level from declared minimums. Units are rounded to whole
  cells, so the 14 × 3.93 cell of the e1001 reaches the 6 × 4 minimum of
  `compact`.
- The fit line reaches the server log. A later editor can show the same object
  without a second render.
- Existing grid pages are untouched: the current Familie files render through
  the same server binary and send no `layout` block. Old plugins ignore the new
  fields because the change is additive.

## Limits and open work

- The page parser, `config/layouts/` and the context are a prototype. The
  editor, the instance migration and slot validation in the UI do not exist.
- Only weather, calendar and departures declare levels. RSS, evcc, fuel and
  evcc/loadpoint keep their current rendering.
- A change to a layout variant alone does not invalidate the layout cache until
  the base layout or the page changes. The spike documents this instead of
  hiding it.
- The mock replaces the real upstream services. Dates, prices, news and energy
  values are demo data, not the operator's data.
- No default page, plan, device or the device API changed.

## Reproduce

```sh
GOTOOLCHAIN=go1.27.0 ./scripts/screenshots.sh -serve -keep
# Copy the display types and the Familie pages from the instance into the
# printed mock instance, then render with one time:
curl -o today-sticky.png 'http://127.0.0.1:PORT/api/preview/sticky/familie?at=2026-12-05T08:00'
curl -o spike-sticky.png 'http://127.0.0.1:PORT/api/preview/sticky/familie-spike?at=2026-12-05T08:00'
```

The mock instance already carries `examples/layouts/` and
`examples/pages/familie-spike.yaml`. The pages of the operator instance are
copied by hand, because the spike must not change them.
