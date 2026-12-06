# 0204: The hero and the chart yield optional chrome

- Status: Accepted, implemented
- Date: 2026-12-06
- Builds on: [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) (the design language)
- Extends: [ADR 0160](0160-a-trend-chart-reads-in-a-short-cell.md) (the chart in a short cell)
- Answers: issue #603

## Context

The display text scale of [ADR 0202](0202-set-the-page-typography-from-the-display-text-scale.md)
exposed two layout gaps of the shared components. On an E1003 at
`text_scale: 1.59`, the title of `weather/hours` overlapped the top value
label of its axis. The layout reserved a line height for the title, but the
top label reaches above the plot. On the same page, `weather/current` passed
all details as one line. The hero ellipsized that line before it dropped any
part, and the emphasized note lost its end too.

## Decision

1. `DrawTrend` reserves the ascent of the top value label above the plot. The
   title and the axis never overlap. The title and axis caps of ADR 0160
   stay. When the cell runs out of room, the chart drops the legend first,
   then the time ticks, then the value labels, then the title. Each drop
   gives the plot more room. Below 20 × 20 px the chart gives up.
2. `DrawHero` shrinks the type to fit the value, the label, the caption and
   the note. `Details` are ranks: the first line has the highest priority. A
   detail that still exceeds the cell width drops with the lower ranks
   instead of getting an ellipsis. The details drop first. A hero with
   `KeepCaption` keeps its condition and note: when only they and the value
   remain, it shrinks below 65 % of its roles to keep both. It does not drop
   the condition to keep the note. `weather/current` sets the flag. A caption
   or a note without the other still drops when the cell is too small.
3. Hero and tile values stay within their role in the display's text scale,
   even when the cell grows. A page still sets no widget font size.
4. `weather/current` passes the apparent temperature and the wind as the
   first detail and the day's range as the second. The next precipitation
   stays the note, and `KeepCaption` keeps the condition on a short cell.

## Consequences

- A larger text scale loses its legend and its time ticks first. The title
  and the value axis stay readable.
- A narrow hero shrinks its type to keep the condition and the note. Wide
  optional details drop as whole lines and never end in an ellipsis.
- The weather hero shows the range only while the cell has room for it. The
  `days` widget still names the range.
- The tests pin the chrome order of the chart and the rank order of the hero.
  The e1001 at 1.5 m and the e1003 at 1.7 m keep the same pages readable.
- `sdk/design` changed, so every plugin that imports it raises its version
  ([ADR 0107](0107-plugin-builds-reach-installations.md)).
