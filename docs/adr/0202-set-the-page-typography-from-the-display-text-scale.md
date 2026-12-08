# 0202: Set the page typography from the display's text scale

- Status: Superseded by ADR 0208
- Date: 2026-12-06
- Builds on: ADR 0050 (physical scaling by `ppi`), ADR 0151 (the design language)
- Answers: issue #598

## Context

A display type has a true pixel density (`ppi`), but no view distance. 16 pt
is 5.6 mm on every panel. Its angle is therefore 0.81° on the Sticky at 0.4 m,
and 0.11° on the E1003 at 3 m. A page with 16 pt text is readable on the desk
and tiny across the room. The layout spikes of issues #592, #594/#596 and #580
showed that a different grid or font factor alone does not fill a page. The
missing input is the view distance between the operator and the panel.

## Decision

### `text_scale` on an image display type

- Every image display type may carry `text_scale`, a positive factor of the
  base text. The default is 1.0 and keeps 16 pt. The accepted range is 0.1 to
  10. A text display type rejects the key.
- `ppi` stays the true hardware density. It is not a typography input and does
  not change.
- The file keeps `text_scale`; the view distance is not stored. The editor
  asks for `view_distance` in metres and computes
  `text_scale = max(1, 15 × distance / 16)`. It shows the view distance with
  two decimals and stores the computed factor without rounding, so a saved
  view distance reads back the same. A hand-written factor shows its view
  distance.
- The editor names the derived base text in points and pixels. It also names
  the 12 % cap and the longest view distance without the cap, and warns when
  the cap applies.

### Page style defaults

When a page or cell does not set `style.text_size`, `style.padding` or
`style.rule`, Paperboy derives the field from the effective text size:

```text
base_pt    = style.text_size, or 16 × text_scale when unset
text_px    = base_pt × ppi / 72
padding_px = round(0.28 × text_px), at least 2
rule_px    = max(1, round(0.04 × text_px))
```

The base text is capped at `0.12 × display height` in pixels. The cap applies
to the text, and the derived padding and rule follow the capped text.

Each field resolves on its own. An explicit `text_size` replaces the display
base text, so an unset `padding` or `rule` derives from that text size, not
from the display text scale. A cell overrides each field on its own. The
explicit `text_size`, `padding` and `rule` fields stay for compatibility and
are deprecated; a later configuration format removes them.

### Dividers

`divider: true` draws the lines between cells with the derived rule width.
A number stays the old width in points. Both forms keep the minimum of one
pixel.

### Status bar

The status bar is fixed chrome with a height in points. It keeps its
point-based padding and its line width, so `text_scale` does not shrink its
text. A page may still override its padding and rule explicitly.

### Examples

`sticky` carries `text_scale: 1.0`, `e1001` 1.41 (about 1.5 m) and `e1003` 1.59
(about 1.7 m).

## Consequences

- The Sticky at 1.0 renders as before: 16 pt, 52 px text, 15 px padding and a
  2 px rule are exactly the old point defaults at 236 ppi.
- The E1001 at 1.5 m gets 22.5 pt and 39 px, the E1003 at 1.7 m 25.5 pt and
  80 px. Their pages get more white space and fewer details per cell.
- The plugin protocol does not change. `plugin.Style` already carries
  `text_px`, `padding` and `rule` in pixels, so no plugin version rises.
- The page editor still writes the deprecated fields. A page that sets
  `text_size`, `padding` and `rule` keeps its old look. An unset `text_size`
  follows the display text scale. An unset `padding` or `rule` derives from
  the effective text size, so a page's own `text_size` also moves it.
- `divider: true` follows the text scale; the saved file stays short and does
  not repeat the derived width.
- Rejected: a page-level view distance or scale (the page serves several display
  types), a changed `ppi` (it would lie about the panel), auto layout at
  runtime, and a second unit next to points.
