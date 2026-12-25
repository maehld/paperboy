# 0263: Scale the palette minimums with the text scale

- Status: Accepted, implemented
- Date: 2026-12-25
- Builds on: [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (logical pixels and the display scale), [ADR 0261](0261-a-split-layout-for-image-pages.md) (split layout and palette minimums)
- Amends: decision 5 of [ADR 0261](0261-a-split-layout-for-image-pages.md) (pixel minimums in the palette)
- Answers: issue #943

## Context

A widget draws in logical pixels from the page's `body_px`. Its internal
minimums therefore follow the display's `text_scale`. The palette compared a
cell's pixels with the widget's declared `min_width` and `min_height` directly.
On a Sticky at `text_scale` 3, the palette marked `myskoda/car` in a 200 × 85 px
cell as fitting, while the widget rejected it.

## Decision

1. `min_width` and `min_height` in a widget description are base pixels at
   text scale 100 %. They keep their protocol field names and types.
2. The page editor multiplies both minimums by the preview display type's
   `text_scale` for the palette fit check and for the minimum note it shows.
3. A plugin that changes its body-relative minimum updates its declared hints
   in base pixels. The protocol version does not change.
4. Fixed-pixel graphic minimums keep their base value. The palette hint stays
   conservative at a larger text scale.

## Alternatives

- **Compare panel pixels directly.** Rejected: the hint cannot follow the
  display scale, so the palette can mark a cell as fitting while the widget
  answers `ErrTooSmall`.
- **Add a scaled hint field to the protocol.** Rejected: the display scale
  already travels with the preview and the editor, and two hint fields would
  duplicate the same value.
- **Send the display type to `describe`.** Rejected: a plugin description is
  shared by every display type of the instance.

## Consequences

- A palette fit check on a display type at `text_scale` 3 compares three times
  the base minimums with the cell pixels.
- `myskoda/car` declares its compact minimum in base pixels and draws in the
  200 × 85 px cell on the Sticky.
- Protocol 15 keeps the same fields and the plugin version still rises for the
  changed `myskoda` widget.
