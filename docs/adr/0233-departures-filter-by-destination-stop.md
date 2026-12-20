# 0233: Filter departures by destination stop

- Status: Accepted, implemented
- Date: 2026-12-20
- Builds on: [0053](0053-departures-from-efa.md) (departures plugin), [0100](0100-one-stop-per-departures-widget.md) (one stop per widget), [0228](0228-departures-use-the-configured-stop-pool.md) (stop pool), [0230](0230-departures-select-direction-and-locality-format.md) (direction and locality format)
- Answers: issue #775

## Context

An operator sometimes wants the next bus from a stop. Sometimes the operator wants the next bus from that stop to a specific destination, such as from Sommerberg to Paderborn. The `next` widget shows the next departure with the line, destination and time. The display stays the same for both questions.

[ADR 0230](0230-departures-select-direction-and-locality-format.md) removed the `destination` filter of [ADR 0228](0228-departures-use-the-configured-stop-pool.md). That filter did not have a clear role next to the direction filter. A destination stop is a different question from the travel direction of a platform group.

## Decision

1. The `departures` and `next` widgets and all values except `stop` take the argument `to`. It names a configured stop from the stop pool. An empty value keeps all destinations. An unknown name fails loudly.
2. The plugin keeps only departures whose route reaches the destination stop. The route may pass or end at the stop. The onward stop sequence matches the configured stop by global id or numeric `stopId`, like `via`.
3. `direction` and `to` are separate filters and combine. Both filters run before `max` caps the list and before the balancing. `via` stays an attribution and never filters.
4. The `next` widget applies the same filter. Without `stop`, it searches all configured stops. The hero layout and details do not change.
5. The values `departures`, `next`, `next-at`, `next-in`, `arrival-at` and `arrival-in` apply the filter. The arrival values keep the arrival at the route end of the next matching departure.
6. Raise the departures plugin version.

## Consequences

- Operators can ask for the next departure from a stop to a destination with one widget. No second widget duplicates the hero.
- The destination stop needs an entry in `stops`. Every configured stop is still polled, so that entry costs one departure monitor request per refresh.
- The removed `destination` argument of [ADR 0228](0228-departures-use-the-configured-stop-pool.md) stays gone. `to` is optional, matches any stop on the route and combines with `direction`.
