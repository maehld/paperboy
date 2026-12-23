# 0260: Keep the meter target inside the bar

- Status: Accepted, implemented
- Date: 2026-12-23
- Builds on: [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) (shared design language), [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (pen tokens), [ADR 0259](0259-the-shared-meter-marks-a-target.md) (the target tick)
- Answers: issue #936

## Context

[ADR 0259](0259-the-shared-meter-marks-a-target.md) made the target tick cross
both edges of the meter and extend wall + 2 pixels beyond them. The tick grows
with a thick bar and sticks out above and below it. On a short cell the tick
reads like a drawing error instead of a target mark.

## Decision

1. The target tick stays inside the bar between the top and bottom edges. It
   spans the full bar height and keeps its thickness of wall + 1 pixel.
2. `DrawMeter` clears one pixel on each side of the tick inside the fill. The
   tick stays visible when the fill has passed the target.
3. The tick covers the top and bottom outline where it crosses. It does not
   erase the outline beside it.
4. `evcc/loadpoint` and `myskoda/car` use this shared tick. A missing meter
   draws no tick, as before.
5. The design gallery, the component tests and the plugin screenshots show the
   inner tick. This decision replaces decision 2 of
   [ADR 0259](0259-the-shared-meter-marks-a-target.md).

## Consequences

- The target reads as part of the bar in evcc and MyŠkoda.
- The tick no longer needs room outside the meter rectangle.
- A plugin that imports `sdk/design` receives the new drawing and raises its
  version.
- The protocol does not change.
