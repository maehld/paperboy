# 0205: Fill the agenda and the departures from the cell

- Status: Accepted, implemented
- Date: 2026-12-06
- Builds on: [ADR 0050](0050-physical-scaling-by-display-ppi.md) (physical scaling), [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) (the design language), [ADR 0202](0202-set-the-page-typography-from-the-display-text-scale.md) (the display text scale)
- Answers: issue #600

## Context

The agenda and the departures used fixed layout knobs. The agenda counted
its rows from the old point text. At the new display text scale a cell left
whitespace. It also cut a title while a location or an age kept its room.
The departures drew rows at 0.7 of the base text and stopped at the end of
the data. A tall cell stayed half empty. A narrow one shortened a
destination before it dropped the delay or the town.

## Decision

1. Both widgets fill the cell with rows by default. A row uses the `Body`
   role of the display text scale, not a fixed share. The widget shows as
   many rows as fit. The configured maximum of the departures still caps
   their rows.
2. Shared helpers in `sdk/design` own the geometry. `FitRows` fits a wanted
   number of rows into a height. It shrinks one row when only that row
   fits. `PlaceRows` distributes the rows. Many rows share the cell height.
   A row never grows beyond twice its natural pitch. A block with fewer rows
   is centered. The natural pitch is 1.4 times the text size plus the rule.
3. The `lines` argument of the agenda and the birthdays stays as an advanced
   override. The `count` argument of the departures stays as an advanced
   override. A positive value forces that many rows. The text shrinks until
   the rows fit, never below the smallest drawn size. Rows drop after that.
   A count of zero fills the cell like an absent argument.
4. A narrow agenda row keeps the time and the title. It drops the location
   first, then the age. Only then it shortens the title with an ellipsis.
5. A narrow departures row keeps the line, the destination and the time. It
   drops the delay first, then the town of the destination. Only then it
   shrinks the destination down to 0.8 of the base text and shortens it.
   With `locality: never` the town stays; the destination shrinks and ends
   with an ellipsis. Cancellations keep the strike-through on the shortened
   name.
6. The example pages drop their `lines` and `count` arguments. The plugin
   documents and the screenshots show the default fill.

## Consequences

- A cell with four entries centers its block. A cell with twenty shows as
  many rows as fit and reports the rest with „+N weitere“.
- An e1001 at 1.5 m and an e1003 at 1.7 m show fewer, larger rows. The
  Sticky at `text_scale: 1.0` keeps 16 pt text. At 236 ppi that is 52 px, so
  its cells hold few rows.
- A long location or town no longer hides the important part of a row.
- The protocol does not change. The calendar and the departures raise their
  plugin versions because `sdk/design` changed
  ([ADR 0107](0107-plugin-builds-reach-installations.md)). Only plugins that
  import `sdk/design` must raise their version; `sdk/plugin` and `sdk/render`
  stay unchanged.
