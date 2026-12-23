# 0259: The shared meter marks a target

- Status: Accepted, implemented; the tick size and position superseded by [ADR 0260](0260-keep-the-meter-target-inside-the-bar.md)
- Date: 2026-12-23
- Builds on: [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) (shared design language), [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (pen tokens)
- Answers: issue #934

## Context

The evcc loadpoint draws its state-of-charge bar by hand. It uses a thicker
wall from the frame token, a shaded fill while idle and a solid fill while
charging. A tick at the charge limit crosses the outline. The shared
`design.Meter` only drew an outline with a fill, so the myskoda state-of-charge
bar looked thinner and had no limit marker.

## Decision

1. `design.Meter` gets an optional `Target` fraction from 0 to 1. A value
   between zero and one draws the tick across both edges of the outline. A
   missing value leaves the former drawing unchanged.
2. The tick is one pixel thicker than the wall and extends wall + 2 pixels
   beyond the outline on each side. `DrawMeter` keeps the wall and fill rules
   of ADR 0151.
3. `evcc/loadpoint` uses `design.DrawMeter` with its frame wall, limit tick
   and solid or shaded fill. Its local outline and tick drawing is removed.
4. The `myskoda` state-of-charge bars in `battery` and `car` use the shared
   meter with the target fraction, the frame wall and a solid fill while
   charging. The fill is shaded in other states. The bar height takes 22 % of
   the cell height, at least 0.3 × `Body` and 4 px, like the evcc loadpoint
   bar.
5. The design gallery shows the plain, targeted and missing meters. The plugin
   example screenshots show the new bars. The design document lists the tick
   token. Every plugin that imports `sdk/design` raises its version.

## Consequences

- Both plugins draw the same state-of-charge bar and the target tick.
- A meter without a target keeps the former look; countdown and hero meters do
  not change.
- The thicker frame needs a taller bar to keep an inner fill. The shared bar
  height follows the cell, so a large panel gets a bold gauge and a small cell
  keeps its minimum.
- A plugin that imports `sdk/design` receives the optional field at compile
  time. The protocol does not change.
