# 0208: The layout uses logical pixels and a display scale

- Status: Accepted, implemented; the calculator and the example scales are amended by [ADR 0209](0209-the-display-scale-calculator-uses-ppi.md)
- Date: 2026-12-07
- Builds on: [ADR 0050](0050-physical-scaling-by-display-ppi.md) (ppi), [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) (the design language), [ADR 0206](0206-scale-a-diagram-with-a-graphic-scale.md) (the graphic scale)
- Answers: issue #608
- Supersedes: [ADR 0202](0202-set-the-page-typography-from-the-display-text-scale.md)

## Context

ADR 0202 added `text_scale` to an image display type. The layout still
converts points with `ppi`:

```text
text_px = 16 pt × text_scale × ppi / 72
```

`ppi` therefore decides how much content fits. The Sticky and the e1001 both
have 800 × 480 pixels. The Sticky shows about 7 rows and the e1001 about 11.
The operator expects the same content at the same scale. Only the physical
size should differ.

The widget request also carries `ppi` and `style.text_px`. Every plugin
repeats the density conversion. A plugin cannot share one layout between two
panels of the same size and different density.

## Decision

1. The layout uses logical pixels. One logical pixel is one panel pixel. The
   base text is 16 logical pixels, so `text_px = 16 × text_scale`.
2. An image display type stores `text_scale` and shows it as a percentage. The
   default is 1.0, or 100 %. The examples use 1.25 (125 %) for the Sticky, 2.5
   (250 %) for the e1001 and 5.0 (500 %) for the e1003.
3. `ppi` is hardware only. It converts pixels to millimetres and suggests the
   scale from the viewing distance. It is not part of the widget rendering
   path.
4. A device file may override the scale in a later step. A page does not
   override it now. The effective scale is the display type, else 1.0. A later
   device override precedes the display type.
5. A `render` request replaces `style` with a `layout` block:
   - `cell` with the native width and height in panel pixels;
   - `body_px`, the base text height (16 × the scale);
   - `padding_px`, the inner margin;
   - `rule_px`, the separator line width;
   - `units`, the text budget in base-text cells.
   The request carries no `ppi`, no `scale` and no `text_px`.
6. Line widths come from the layout: `hairline = 1`, `rule = rule_px` and
   `frame = max(1, 2 × rule_px)`. The server sends `rule_px`, and `design.Pen`
   provides the three tokens. A graphic widget uses its own design-canvas
   scale, not `ppi` ([ADR 0206](0206-scale-a-diagram-with-a-graphic-scale.md)).
7. The status bar height, padding and rules follow the scale. Its text uses
   the base text role.
8. Configuration format 5 migrates an instance once. An existing display type
   keeps its text pixels: `text_scale_new = (text_scale_old or 1) × ppi / 72`.
   The migration removes the point-based page style fields (`style.text_size`,
   `style.padding` and `style.rule`) with a note. It turns a numeric
   `style.divider` into `divider: true`. A new display type gets the suggested
   scale.
9. The protocol version rises to 11.

## Alternatives

- Keep points and `ppi`. Rejected: density decides the content, so two equal
  panels differ.
- Store the point size only. Rejected: the layout needs the view distance, and
  points hide it.
- Store the angle or the distance. Rejected: the operator reads a percentage,
  and a hardware change must not rewrite the layout.
- Add `ppi` and a scale to the widget request. Rejected: every plugin repeats
  the conversion, and two spellings disagree.
- Keep `style` and add `layout`. Rejected: two vocabularies for one layout.
- Keep the page-level point fields. Rejected: one value cannot serve several
  display types in a density-free model.
- A page-level scale. Rejected: one page serves several display types.

## Consequences

- Two panels of the same size and scale show the same grid and text. The
  physical size differs.
- Existing pages keep their text pixels after the migration. A new display
  type may start smaller than an old one.
- The status bar grows on the e1001 and the e1003 and shrinks on the Sticky. A
  tight page can lose a row or return `ErrTooSmall`.
- `design.RowSize` counts logical pixels, not `ppi`.
- The protocol change touches `sdk/plugin`, so every plugin version rises
  ([ADR 0107](0107-plugin-builds-reach-installations.md)). The `sdk/design`
  change raises the plugins that import it.
- The design documents describe the old model until the implementation lands.
  The spike documents the target.

## References

- [The display-scale spike](../spikes/display-scale.md)
- [ADR 0202](0202-set-the-page-typography-from-the-display-text-scale.md), [ADR 0206](0206-scale-a-diagram-with-a-graphic-scale.md), [ADR 0107](0107-plugin-builds-reach-installations.md)
- Issue #608
