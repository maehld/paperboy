# 0228: Select and label departures from the configured stop pool

- Status: Accepted, implemented
- Date: 2026-12-18
- Builds on: [0053](0053-departures-from-efa.md) (departures plugin), [0100](0100-one-stop-per-departures-widget.md) (one stop per widget), [0226](0226-derive-travel-directions-from-efa-stop-sequences.md) (derived directions)
- Answers: issue #749

## Context

The departures plugin derived a platform group's direction label from the
farthest unique destination locality and a compass code. That label changed
when a rare line appeared or disappeared. The plugin also had a separate
`targets` list and a `target` argument, while `directions` matched words in a
destination.

EFA returns the complete stop sequence with arrival times for every departure.
The configured stops already hold the places an instance knows. A second stop
list and free-text direction filters duplicate that knowledge.

## Decision

1. `stops` is the stop pool for widgets and values. The configured `name` is
   only the enum key. Display names come from EFA's resolved stop names and
   follow the existing `locality` and `locality_order` rules.
2. Remove the `targets` config, the `target` argument, the `directions` word
   filter and the `direction` argument. `lines` stays an optional plugin-config
   filter.
3. `groups` keeps grouping by `PlatformKey`. A group label is the farthest
   configured stop that the group's routes pass. Short-turners on the same
   platform inherit the label.
4. Without a passed configured stop, the farthest EFA terminus names the group.
   A single platform group or missing coordinates fall back to the stop name.
   Pool stop beats terminus; terminus beats stop name.
5. The widget and value argument `destination` defaults to `all`. A configured
   stop name keeps only departures whose route reaches it. Route stops match by
   global stop id or numeric `stopId`.
6. The widget and value argument `via` lists configured stops. It attributes
   the route and never filters. Passed via stops appear in route order before
   the destination, or before the route end with `destination: all`.
7. A departure row uses two lines. The primary line keeps line number,
   destination, departure time and delay. The meta line names passed via stops
   with their arrival times, then the arrival at the destination. Without
   passed via stops it starts with `direkt` (`direct`).
8. The arrival is the estimated time when present, else the planned time. A
   cancelled departure shows the planned arrival and no delay. A narrow cell
   shortens the meta line with an ellipsis.
9. The plugin requests more events than it shows so line and destination
   filters do not miss entries. The destination filter runs before `max` caps
   the list.
10. The `next` widget and the values follow the same destination, via and
    arrival rules.

## Consequences

- Direction labels become stable and follow the stops the operator configured.
- Short-turners share a platform group with through services and inherit their
  direction label.
- A shared platform cannot split different directions. This limitation stays.
- Every pool stop is polled. A reference stop costs one departure monitor
  request per refresh.
- Two-line rows have a larger pitch than one-line rows, so fewer rows fit in a
  cell.
- The plugin raises its version. Configuration with `targets` or `directions`
  fails with a hint to use `stops` and the new arguments.
