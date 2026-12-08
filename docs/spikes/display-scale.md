# Spike: a display scale in logical pixels

- Branch: `598-display-typography`
- Date: 2026-12-07
- Answers: issue #608
- Builds on: [ADR 0202](../adr/0202-set-the-page-typography-from-the-display-text-scale.md) (the display text scale, superseded by [ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)), [ADR 0050](../adr/0050-physical-scaling-by-display-ppi.md) (points and ppi)
- Decision: [ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md), amended by [ADR 0209](../adr/0209-the-display-scale-calculator-uses-ppi.md)
- Status: implemented in format 5 and protocol 11.

## Question

The Sticky and the e1001 both have 800 × 480 pixels. Under the old point
model the Sticky showed about 7 rows and the e1001 about 11. The operator
expects both panels to show the same content at the same scale. Only the
physical size should differ.

## The old point model (historical)

Format 4 put the page style in points. The display type's `ppi` converted it
to pixels:

```text
text_px = 16 pt × text_scale × ppi / 72
```

The scale changed the text size only together with `ppi`. The Sticky at 100 %
got 52 px base text. The e1001 at 141 % got 39 px. The e1003 at 159 % got
80 px. The e1001 and the Sticky share the panel size. The Sticky showed less
content because its ppi is higher. Format 5 removed this model.

| Display | Pixels | ppi | Old `text_scale` | Base text | Rows |
|---|---|---|---|---|---|
| Sticky | 800 × 480 | 236 | 100 % | 52 px | 7 |
| e1001 | 800 × 480 | 125 | 141 % | 39 px | 11 |
| e1003 | 1872 × 1404 | 227 | 159 % | 80 px | 16 |

Rows count full text lines below the status bar at one line per text height:

```text
rows = floor((height − status_bar_px) / text_px)
```

The old point-based bar gave 79 px on the Sticky, 42 px on the e1001 and
76 px on the e1003. The formula gives 7.6, 11.2 and 16.6 rows, so the table
shows 7, 11 and 16.

## The implemented model

The layout uses logical pixels. One logical pixel is one panel pixel. The base
text is 16 logical pixels.

```text
text_px    = 16 × text_scale
padding_px = max(2, round(0.28 × text_px))
rule_px    = max(1, round(0.04 × text_px))
bar_px     = round(24 × text_scale)
```

The base text is capped at 0.12 × the display height and floored at 8 px
([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).

`text_scale` is stored on the image display type and shown as a percentage.
The default is 1.0, or 100 %. A file without the key uses 100 %. The examples
store no key. The 125 %, 250 % and 500 % values in this spike are illustrative
suggestions, not file content.

`ppi` stays the hardware density. It has two jobs only:

- convert pixels to millimetres for the editor and the preview;
- suggest the scale that keeps 16 pt physical.

`ppi` is not part of the widget rendering path. At the same scale, two
800 × 480 panels show the same grid and the same text. The Sticky is read
closer, so the operator can choose a smaller scale and show more rows.

`design.RowSize` counts logical pixels, not `ppi`, so two identical panels at
the same scale behave alike ([ADR 0207](../adr/0207-compact-list-rows-and-value-first-tiles.md)).

## Suggested scale

The display type editor suggests `text_scale = ppi / 72`. That factor keeps
16 pt physical at any density. It shows the suggestion as a percentage with a
*use* action. The file stores only the scale, and the operator may override
the suggestion.

| Display | ppi | Suggested | Base text |
|---|---|---|---|
| Sticky | 236 | 328 % | 52 px |
| e1001 | 125 | 174 % | 28 px |
| e1003 | 227 | 315 % | 50 px |

Earlier drafts derived the scale from a view distance and an angle of about
0.30°. That derivation produced 125 %, 250 % and 500 % for the three example
panels. Format 5 dropped the view distance, because the stored factor is the
only input.

The rows use the default status bar height of `24 × text_scale` pixels.

## Widget layout

Protocol 11 replaces `style` with a `layout` block. The widget request carries
no `ppi`, no `scale` and no `text_px`.

| `layout` field | Meaning |
|---|---|
| `cell` | Native width and height in panel pixels |
| `body_px` | Base text height, 16 × the display scale |
| `padding_px` | Inner margin in panel pixels |
| `rule_px` | Separator line width in panel pixels |
| `units` | Text budget in base-text cells |

```json
{"id":"3","version":11,"action":"render","levels":4,"page":{"title":"Overview","number":1,"count":3,"width":800,"height":480},"widgets":[{"widget":"site","layout":{"cell":{"width":400,"height":240},"body_px":20,"padding_px":6,"rule_px":1,"units":{"columns":19,"rows":11}},"args":{"short":true}}]}
```

Line widths come from the layout:

```text
hairline = 1
rule     = rule_px
frame    = max(1, 2 × rule_px)
```

The server sends `rule_px`, and `design.Pen` provides the three tokens. A
graphic widget uses its own design-canvas scale, not `ppi`
([ADR 0206](../adr/0206-scale-a-diagram-with-a-graphic-scale.md)).

## Images

![The three display types at 0.30°](../images/spikes/display-scale/contact-sheet.png)

The contact sheet is historical. It shows `uebersicht`, `wetter` and
`abfahrten` for the old 0.30° derivation. It uses 19.5 px, 38.6 px and 79.5 px
and the old point-based status bar. Format 5 does not use the view distance.

![Sticky today and at 0.30°](../images/spikes/display-scale/sticky-today-vs-030.png)

The second sheet compares the old Sticky with the 0.30° derivation. The
individual files are in `docs/images/spikes/display-scale/`.

The images come from the old branch state. Temporary display types use the old
formula to reach the image pixels:

| Display | Image text | Temporary old `text_scale` | Illustrative scale |
|---|---|---|---|
| Sticky | 19.5 px | 0.372 | 1.25 (125 %) |
| e1001 | 38.6 px | 1.389 | 2.5 (250 %) |
| e1003 | 79.5 px | 1.576 | 5.0 (500 %) |

The old code derives the page padding and the status bar from points. The
images therefore show the text density only. The bar stays 79, 42 and 76 px,
not 30, 60 and 120 px. The page padding also stays at 4.5 pt. New images must
come from format 5.

The images also show a limit of the samples. The mock has only a few
departures and calendar events. The row count in the tables is a capacity, not
the number of items in the picture.

## Ownership

- **Display type:** stores `text_scale` and shows it as a percentage. A new
  image type gets the suggested value. A hand-written file without the key
  uses 100 %.
- **Device:** a later override. This helps when one panel moves to a farther
  wall. The first step reads the display type only.
- **Page:** no override in this step. One page serves several display types,
  so a page value would need a rule per type. Revisit later.

The effective scale is the display type, else 100 %. A later device override
wins over the display type.

## Compatibility

The new `text_scale` has a different meaning. Under the old formula, 1.41 on
the e1001 gives 39 px. Under the new formula, it gives 23 px. A format change
was necessary.

**Format 5.** `paperboy migrate` converts an instance once:

- `text_scale_new = round((text_scale_old or 1) × ppi / 72, 2)` keeps the text
  pixels;
- a page's `style.text_size`, `style.padding` and `style.rule` are removed
  with a note;
- a numeric `style.divider` becomes `divider: true`;
- every cell `style` block is removed.

The migration writes the value for every image type, also when the old file
had no key. The old example factors 1.41 and 1.59 become 2.45 (245 %) and
5.01 (501 %). A file without a factor uses ppi / 72, for example 1.74
(174 %) on the e1001. The migration keeps the text pixels. The operator can
reset a display to the suggestion in the editor.

The page conversion changes the look. The old point fields cannot survive
several ppi values in a density-free model. The derived padding and rule
follow the display scale after the migration.

**Status bar.** The bar follows the scale, so its height, padding and rules
change. Its text uses the base text role. The bar grows on the e1001 and the
e1003 and shrinks on the Sticky. A tight page can lose a row or return
`ErrTooSmall`.

A format 4 instance no longer starts. The loader sends the operator to
`paperboy migrate`, which writes `format: 5`. The server does not guess the
meaning of an old value.

**Protocol.** Version 11 replaces `style` with `layout` and removes
`page.ppi`. `MinVersion` is 11, so Paperboy rejects every older plugin at the
version check. Rebuild every plugin against the current SDK.

## Risks

Resolved by the implementation:

- the format bump and the migration keep the old text pixels;
- the editor suggestion depends on `ppi` only and never rewrites the stored
  scale;
- `design.RowSize` counts logical pixels;
- format 5 removed the point-based page styles and every cell style;
- protocol 11 rejects an old plugin instead of drawing it wrongly.

Remaining:

1. **Hinting at small sizes.** The default 100 % gives 16 px. The hinted Go
   font can look uneven there. Test the small sizes on a real Sticky.
2. **A dense Sticky.** A small scale can look crowded. The operator chooses
   the percentage.
3. **Text that is too small.** A small panel at a short distance can suggest
   less than 8 px. The floor keeps the base text at 8 px.
4. **The status bar and the grid.** A larger bar removes grid height. Check
   the golden pages and the `ErrTooSmall` path after the change.
5. **The screenshots.** The existing sheets show the old point model. Render
   new images from format 5 before a release.

## Recommendation (implemented)

1. Store `text_scale` on the image display type. The default is 1.0 (100 %).
   The examples store no key.
2. Let a device file override the scale in a later step. Keep the page
   override out of scope.
3. Suggest `ppi / 72` in the editor and show a percentage. Store the scale,
   not a distance.
4. Accept a range of 0.5 to 10.0. Keep the 0.12 × height cap. The minimum is
   8 px, the smallest base that still draws with useful roles.
5. Bump the format to 5 and keep the text pixels in the migration. Remove the
   deprecated page fields with a note.
6. Make the status bar height, padding and rule follow the scale. Its text
   uses the base text role.
7. Replace `style` with the `layout` block in protocol 11. Add the line tokens
   to `design.Pen`. Remove `ppi` from the widget path.
8. ADR 0208 records this decision. The implementation follows it.

## Out of scope

- A device-level scale override. The spike reserves it for a later step.
- A page-level scale override.
- New images at 125 %, 250 % and 500 %.
