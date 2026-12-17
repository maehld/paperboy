# 0226: Derive travel directions from EFA stop sequences

- Status: Accepted, implemented
- Date: 2026-12-17
- Builds on: [ADR 0053](0053-departures-from-efa.md), [ADR 0100](0100-one-stop-per-departures-widget.md)
- Related: [ADR 0055](0055-allowed-arg-values-and-gallery-form.md), [ADR 0120](0120-arguments-for-values.md)

## Context

EFA has no separate direction field. `transportation.destination.name` is the
headsign and already serves as the destination. A stop often has two platforms
for opposite directions. At a large interchange it can have many platforms.

EFA returns the platform coordinate with every departure. With
`depType=stopEvents&includeCompleteStopSeq=1`, it also returns the complete stop
sequence with coordinates. The plugin can group departures by platform and
name each group from its destinations.

## Decision

- The departures plugin requests `includeCompleteStopSeq=1` and
  `depType=stopEvents` in its departure monitor request.
- It groups the departures by platform id, with the platform properties as
  fallback.
- For each group it collects the destination localities from the stop
  sequence. A locality qualifies only when it occurs in exactly one group.
- The description names the farthest qualifying locality.
- The description appends the 8-sector compass direction as a short German
  code (`N`, `NO`, `O`, `SO`, `S`, `SW`, `W`, `NW`).
- With one group or without a qualifying locality, the stop name is the
  description. Colliding fallback descriptions add the platform name or key.
- The widget and the values take a list argument `direction`. It selects one or
  more descriptions and uses the derived labels as its enum. An empty value
  selects all directions.
- The widget argument `groups: true` renders one section per selected platform
  with the description as heading. Without it the selected departures keep one
  merged time order.
- The header appends a single selected direction when `groups` is false.

## Consequences

- The plugin derives useful direction names without extra HTTP requests.
- The departure monitor answer grows with the complete stop sequences of all
  requested departures.
- Descriptions depend on the currently fetched departures. A rare line can
  change the name of a group when it appears or disappears.
- A stop with one shared platform cannot split its directions. The stop name
  is the single fallback description.
