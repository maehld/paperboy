# 0230: Select departures by direction and simplify the locality format

- Status: Accepted, implemented
- Date: 2026-12-18
- Builds on: [0053](0053-departures-from-efa.md) (departures plugin), [0100](0100-one-stop-per-departures-widget.md) (one stop per widget), [0226](0226-derive-travel-directions-from-efa-stop-sequences.md) (derived directions), [0228](0228-departures-use-the-configured-stop-pool.md) (stop pool)
- Answers: issue #755

## Context

[ADR 0228](0228-departures-use-the-configured-stop-pool.md) removed the
`direction` argument and added a `destination` filter for configured stops.
That filter was a mistake. A widget selects the direction of travel, which
is a platform group, and it may select several directions.

The separate `locality` and `locality_order` arguments were hard to
understand. The automatic same-town exception was not obvious. In a narrow
cell the locality always dropped first, whatever the chosen order.

## Decision

1. Remove the `destination` argument from the `departures` and `next` widgets
   and from all values.
2. Add the widget and value argument `direction`. It is a multi-select list of
   the direction labels of the platform groups. An empty value selects all
   directions.
3. The direction filter keeps only the selected platform groups. It runs
   before `max` and the balancing. The `departures` widget, the `next` widget
   and the values apply the same rule.
4. Keep `via`, `groups` and the two-line rows. `arrival-at` and `arrival-in`
   give the arrival at the route end of the next matching departure.
5. Remove `locality_order`. `locality` becomes one combo with `city_stop`
   (default), `stop_city` and `stop`. The editor labels them `City, Stop`,
   `Stop, City` and `Stop`.
6. Remove the same-town exception and the automatic order. The chosen format
   applies to the header, destinations, direction labels, via stops, the
   `next` widget and the values.
7. In a narrow row the last element of the chosen format drops first.
   `city_stop` leaves the town; `stop_city` and `stop` leave the stop. An
   ellipsis follows when the rest does not fit.
8. Raise the plugin version. Configuration with `targets` or `directions`
   still fails with a hint.

## Consequences

- Operators can select one or several directions (platform groups) directly.
- The destination filter and its arrival target are gone.
- The locality format is explicit and has no hidden own-town rule.
- The direction labels in the editor use the default `city_stop` format. A
  widget with another `locality` format shows the heading in that format, but
  the selected value stays the default label.
- Narrow `city_stop` rows show only the town. Operators who need the stop in a
  narrow cell choose `stop_city` or `stop`.
- The plugin keeps the direction label from the configured pool and the
  terminus fallback of [ADR 0228](0228-departures-use-the-configured-stop-pool.md).
