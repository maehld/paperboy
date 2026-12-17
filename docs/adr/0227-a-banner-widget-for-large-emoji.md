# 0227: A banner widget for a large emoji

- Status: Accepted, implemented
- Date: 2026-12-17
- Builds on: [ADR 0223](0223-a-runtime-emoji-fallback.md) (the emoji fallback), [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (the display scale)
- Answers: issue #741

## Context

A notice page such as a birthday banner needs a large emoji above a short
message. The `paperboy/text` widget sizes every line by a fraction of the line
height. Its baseline can clip a full-cell emoji, and it shrinks text only on
width. A page cannot set its own typography (ADR 0208).

The renderer draws emoji from Noto Emoji and cleans unsupported sequences
(ADR 0223). An emoji is not a list row or a value. It needs an ink-based fit
and centering, so a generic type role does not describe it.

## Decision

1. **Add `paperboy/banner` to the built-in plugin.** The widget draws an
   optional `emoji`, a required `title` and an optional `subtitle`, centered in
   its cell. The boolean `invert` draws white ink on a black cell.
2. **Text lines are cleaned and split.** A title, subtitle or emoji line uses
   `render.Clean` like every other text. An empty line adds no height. An
   unsupported emoji disappears without leaving a hole.
3. **The type follows the page scale.** The title uses the `Hero` role, the
   subtitle the `Title` role of the display scale. Both sizes shrink when the
   cell is too narrow or too short. At `render.MinSize` a wide line ends with
   an ellipsis.
4. **The emoji fits by its ink.** `paperboy/banner` measures the glyph bounds
   of the cleaned emoji and picks the largest size whose ink fits the room
   left by the text. It centers the ink bounds, not the advance box. Unsupported
   emoji follow the fallback of ADR 0223; flags, ZWJ sequences and keycaps stay
   out.
5. **A cell without room answers `ErrTooSmall`.** The widget also reports the
   error when no visible content remains. It draws only inside its cell and
   fills the entire cell for `invert`.
6. **The widget declares four spans.** `3x4`, `6x2`, `6x4` and `6x8` cover a
   side banner, a strip and a full-page banner. The widget adapts to any cell.

## Alternatives

- **Use `paperboy/text`.** Rejected. It cannot hold a large emoji without
  clipping and has no centered ink fit.
- **Let the page set a font size.** Rejected. The display type owns the
  typography (ADR 0208).
- **A separate plugin.** Rejected. The banner needs no data source, and the
  built-in plugin already owns free text and the logo.
- **Draw a fixed PNG.** Rejected. Every display type has another size and
  gray-level count, and a page would need an image per panel.

## Consequences

- A page can place a full-cell banner with `status_bar: false` and a large
  emoji.
- The emoji stays monochrome and follows the limits of ADR 0223.
- The widget appears in the page editor, the Playground and the widget
  preview. The example page `geburtstag` shows it in the tour plan.
- The protocol does not change. No plugin version rises because the widget
  lives in the built-in plugin.
