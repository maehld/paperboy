# 0280: Measure widget fit sizes in the editor

- Status: Accepted, implemented
- Date: 2026-12-26
- Builds on: [ADR 0261](0261-a-split-layout-for-image-pages.md) (split layout), [ADR 0279](0279-hero-lines-shrink-the-type-in-both-axes.md) (hero width fit)
- Supersedes: [ADR 0263](0263-scale-the-palette-minimums-with-the-text-scale.md) (scaled palette minimums), [ADR 0274](0274-preferred-widget-sizes-are-editor-hints.md) (preferred widget sizes)
- Amends: decision 5 of [ADR 0261](0261-a-split-layout-for-image-pages.md) (pixel minimums) and the palette fit/rank part of [ADR 0152](0152-a-design-system-and-a-rail-for-the-operator-ui.md)
- Answers: issue #991

## Context

The editor showed static `min_width`/`min_height` and
`preferred_width`/`preferred_height` hints. Operators use them to find a base
pixel value for a row or column child. The static values depend on the
declared defaults, not on the current cross axis, text scale, arguments or
data. A widget can draw at 40 base px even when it declares a minimum of 80.

## Decision

1. **A sizing probe measures the current cell.** The endpoint
   `GET /api/widget/{plugin}/{widget}/fit` takes the display type, current
   cell width and height, arguments and `axis=width|height`. It keeps the
   cross axis fixed and varies the requested axis. It returns the minimum and
   preferred size in base pixels at text scale 100 %. The probe renders
   without reading or writing the widget cache.
2. **Minimum is the smallest successful render.** Binary search finds the
   smallest base-pixel value where the widget renders without an error.
   `ErrTooSmall` answers count as no room; the minimum is not a declared
   claim.
3. **Preferred is the smallest complete render.** A widget result gains the
   optional `complete` flag. `FitRenderer.RenderFit` draws like `Render` and
   reports whether all content was drawn. Binary search finds the smallest
   value along the axis that reports complete for the current cross axis. A
   widget that does not report completeness has no preferred value.
4. **The inspector shows the two clickable values for a split child.** In a
   row it shows `min width … base px` and `preferred width … base px`; in a
   column it shows the height values. A click sets the leaf fixed `size` and
   clears a fixed `aspect`. The root leaf has no split axis and shows only the
   cell size.
5. **The static hints leave the widget description.** Protocol 20 removes
   `min_width`, `min_height`, `preferred_width` and `preferred_height` from
   `WidgetInfo`. It adds the optional `complete` flag to a widget result and
   the `FitRenderer` interface. Every plugin version rises. The palette loses
   its minimum note, its fade below the minimum and its fit rank.
6. **The hero pilots report completeness.** `design.DrawHeroFit` reports
   whether every detail, caption, note, meter and icon was drawn.
   `weather/current` and `departures/next` implement `RenderFit` with it.

## Alternatives

- **Enforce the declared minimum as the `ErrTooSmall` threshold.** Rejected:
  the threshold depends on the cross axis, text scale and content. A static
  pair still gives wrong answers for a specific cell.
- **Keep the static hints for the palette fade.** Rejected: the hints were
  not true thresholds and the palette fade implied a fit guarantee. The
  inspector now measures for the selected cell.
- **Cache the probe results in the widget cache.** Rejected: trial sizes
  would evict real page results. The probe bypasses the cache.
- **Infer completeness from the PNG.** Rejected: dropped details, optional
  chrome and rows cannot be told reliably from pixels. The widget reports it.

## Consequences

- The operator gets the actual minimum and preferred base-pixel size for the
  selected row or column child, based on the current width or height, text
  scale, arguments and data.
- A probe may run several render requests on selection. Plugins do not cache
  those trial sizes.
- Widget descriptions carry no size hints. The palette no longer fades
  entries; the inspector shows the measured sizes.
- `weather/current` and `departures/next` report completeness. Other widgets
  show a minimum but no preferred value until they implement `RenderFit`.
