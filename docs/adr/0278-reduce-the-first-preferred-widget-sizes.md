# 0278: Reduce the first preferred widget sizes

- Status: Accepted, implemented
- Date: 2026-12-26
- Builds on: [ADR 0263](0263-scale-the-palette-minimums-with-the-text-scale.md) (scaled palette minimums), [ADR 0274](0274-preferred-widget-sizes-are-editor-hints.md) (preferred widget sizes)
- Amends: decision 5 of [ADR 0274](0274-preferred-widget-sizes-are-editor-hints.md) (the declared value of the first preferred cells)
- Answers: issue #987

## Context

ADR 0274 declared 320 × 160 px for `weather/current` and 360 × 180 px for
`departures/next` in base pixels at text scale 100 %. Both values were larger
than needed. At text scale 100 %, both widgets show all their content in
240 × 100 px.

Preferred sizes are base pixels at text scale 100 %. A display at text scale
1.85 renders them at 1.85 times the declared size. The old value for `next`
became 666 × 333 px there. In a column split the click set only the height.
The cell then stayed 476 px wide and grew to 333 px high with much empty space.

## Decision

1. `weather/current` declares 240 × 100 px.
2. `departures/next` declares 240 × 100 px.
3. The values stay in base pixels at text scale 100 %. The editor scales them
   with the display type, as before.
4. The weather and departures plugins raise their versions. No plugin in
   `sdk/plugin` changes, so their versions alone rise.

## Alternatives

- **Keep the old values.** Rejected: they produce a tall cell with whitespace
  on displays with a larger text scale.
- **Use actual pixels of one display type.** Rejected: a widget description is
  shared by every display type, and the layout stores base pixels.
- **Remove the preferred hints.** Rejected: the inspector shows a useful
  target size when it matches the base text scale.

## Consequences

- On a display at text scale 1.85, the preferred cell of `next` becomes
  444 × 185 px instead of 666 × 333 px.
- Both widgets still show their full content at text scale 100 %.
- The values remain hints. A larger cell stays valid.
