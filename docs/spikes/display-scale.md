# Spike: a display scale in logical pixels

- Branch: `598-display-typography`
- Date: 2026-12-07
- Answers: issue #608
- Builds on: [ADR 0202](../adr/0202-set-the-page-typography-from-the-display-text-scale.md) (the display text scale, superseded by [ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)), [ADR 0050](../adr/0050-physical-scaling-by-display-ppi.md) (points and ppi)
- Decision: [ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)
- Status: proposal. The decision is in ADR 0208. No production code changes.

## Question

The Sticky and the e1001 both have 800 × 480 pixels. Today the Sticky shows
about 7 rows and the e1001 about 11. The operator expects both panels to show
the same content at the same scale. Only the physical size should differ.

## Today's model

The page style is in points. The display type's `ppi` converts it to pixels:

```text
text_px = 16 pt × text_scale × ppi / 72
```

The scale changes the text size only together with `ppi`. The Sticky at 100 %
gets 52 px base text. The e1001 at 141 % gets 39 px. The e1003 at 159 % gets
80 px. The e1001 and the Sticky share the panel size. The Sticky shows less
content because its ppi is higher.

| Display | Pixels | ppi | Old `text_scale` | Base text | Rows |
|---|---|---|---|---|---|
| Sticky | 800 × 480 | 236 | 100 % | 52 px | 7 |
| e1001 | 800 × 480 | 125 | 141 % | 39 px | 11 |
| e1003 | 1872 × 1404 | 227 | 159 % | 80 px | 16 |

Rows count full text lines below the status bar at one line per text height:

```text
rows = floor((height − status_bar_px) / text_px)
```

The current point-based bar gives 79 px on the Sticky, 42 px on the e1001 and
76 px on the e1003. The formula gives 7.6, 11.2 and 16.6 rows, so the table
shows 7, 11 and 16.

## Proposed model

The layout uses logical pixels. One logical pixel is one panel pixel. The base
text is 16 logical pixels.

```text
text_px    = 16 × text_scale
padding_px = max(2, round(0.28 × text_px))
rule_px    = max(1, round(0.04 × text_px))
bar_px     = 24 × text_scale
```

`text_scale` is stored on the image display type and shown as a percentage.
The default is 1.0, or 100 %. The examples use 1.25 (125 %) for the Sticky,
2.5 (250 %) for the e1001 and 5.0 (500 %) for the e1003.

`ppi` stays the hardware density. It has two jobs only:

- convert pixels to millimetres for the editor and the preview;
- suggest the scale from the viewing distance.

`ppi` is not part of the widget rendering path. At the same scale, two
800 × 480 panels show the same grid and the same text. The Sticky is read
closer, so its scale is smaller and it can show more rows.

`design.RowSize` uses `ppi` today to pick the `Micro` or `Body` row role. It
must count logical pixels instead, or two identical panels at the same scale
differ.

## Suggested scale

A text height that spans the angle `α` at the distance `d` is:

```text
text_px    = tan(α) × d_mm × ppi / 25.4
text_scale = text_px / 16
```

The angle is the derivation. The operator sees a percentage. The editor asks
for the view distance and shows the suggested percentage and the base text.
The file stores only the scale. The operator may override it.

The rows use the default status bar height of 24 × `text_scale` pixels.

| Display | Distance | Angle | Suggested | Base text | Rows |
|---|---|---|---|---|---|
| Sticky | 0.4 m | 0.30° | 122 % | 19.5 px | 23 |
| Sticky | 0.4 m | 0.35° | 142 % | 22.7 px | 19 |
| Sticky | 0.4 m | 0.40° | 162 % | 26.0 px | 16 |
| e1001 | 1.5 m | 0.30° | 242 % | 38.6 px | 10 |
| e1001 | 1.5 m | 0.35° | 282 % | 45.1 px | 9 |
| e1001 | 1.5 m | 0.40° | 322 % | 51.5 px | 7 |
| e1003 | 1.7 m | 0.30° | 497 % | 79.5 px | 16 |
| e1003 | 1.7 m | 0.35° | 580 % | 92.8 px | 13 |
| e1003 | 1.7 m | 0.40° | 663 % | 106.1 px | 11 |

The selected examples round the 0.30° suggestion to 1.25, 2.5 and 5.0:

| Display | Distance | Angle | Stored `text_scale` | Base text | Rows |
|---|---|---|---|---|---|
| Sticky | 0.4 m | 0.30° | 1.25 (125 %) | 20 px | 22 |
| e1001 | 1.5 m | 0.30° | 2.5 (250 %) | 40 px | 10 |
| e1003 | 1.7 m | 0.30° | 5.0 (500 %) | 80 px | 16 |

The current editor formula `max(1, 15 × distance / 16)` targets about 0.30°.
It relies on the point conversion, so the angle is the same on every panel.
The new model keeps the target and drops the conversion.

The current e1001 and e1003 text is close to the 0.30° suggestion. Their row
counts are close to today: 10 against 11 and 16 against 16. The bar grows from
42 to 60 px on the e1001 and from 76 to 120 px on the e1003. The Sticky bar
shrinks from 79 to 30 px. The grid gains height on the Sticky.

The Sticky changes most. 16 pt at 236 ppi is 52 px, which is 0.81° at 0.4 m.
The old editor also capped the factor at 1.0, so the Sticky never got its
0.375 suggestion. The 0.30° suggestion is 19.5 px and 23 rows. The operator
may prefer a larger percentage.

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

The contact sheet shows `uebersicht`, `wetter` and `abfahrten` for the 0.30°
derivation. It uses 19.5 px, 38.6 px and 79.5 px, close to 125 %, 250 % and
500 %. The Sticky Übersicht uses a copy of the pinned seven-row variant. The
other pages are the shared examples.

![Sticky today and at 0.30°](../images/spikes/display-scale/sticky-today-vs-030.png)

The second sheet compares the Sticky today with the 0.30° derivation. The
Sticky shows 23 rows at 19.5 px. The stored 125 % gives 20 px and 22 rows. The
individual files are in `docs/images/spikes/display-scale/`.

The images come from the current branch. Temporary display types use the old
formula to reach the image pixels:

| Display | Image text | Temporary old `text_scale` | Stored scale |
|---|---|---|---|
| Sticky | 19.5 px | 0.372 | 1.25 (125 %) |
| e1001 | 38.6 px | 1.389 | 2.5 (250 %) |
| e1003 | 79.5 px | 1.576 | 5.0 (500 %) |

The current code still derives the page padding and the status bar from
points. The images therefore show the text density only. The bar stays 79, 42
and 76 px, not 30, 60 and 120 px. The page padding also stays at 4.5 pt.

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
is necessary.

**Format 5.** `paperboy migrate` converts an instance once:

- `text_scale_new = (text_scale_old or 1) × ppi / 72` keeps the text pixels;
- a page's `style.text_size`, `style.padding` and `style.rule` are removed
  with a note;
- a numeric `style.divider` becomes `divider: true`.

The migration writes the value for every image type, also when the old file
had no key. The current example values become 3.28 (328 %), 2.45 (245 %) and
5.01 (501 %). The migration keeps the text pixels. The operator can reset a
display to the suggestion in the editor. The examples in this spike use the
suggestions 1.25, 2.5 and 5.0.

The page conversion changes the look. The point fields are deprecated, and
one value cannot survive several ppi values in a density-free model. The
derived padding and rule follow the display scale after the migration.

**Status bar.** The bar follows the scale, so its height, padding and rules
change. Its text uses the base text role. The bar grows on the e1001 and the
e1003 and shrinks on the Sticky. A tight page can lose a row or return
`ErrTooSmall`.

`format: 4` keeps the old parser until the operator runs the migration. The
server does not guess the meaning of an old value.

## Risks

1. **Hinting at 19–20 px.** The smallest suggestion is 19.5 px on the Sticky.
   The hinted Go font can look uneven there. 0.35° and 0.40° give 22.7 and
   26 px. Test the small sizes on a real Sticky.
2. **A dense Sticky.** 23 rows at 0.30° against 7 today can look crowded. The
   operator can choose a larger percentage. The pinned seven agenda rows keep
   the Übersicht calm.
3. **Text that is too small.** A small panel at a short distance can suggest
   less than 8 px. Clamp the suggestion and warn. The 0.12 × height cap keeps
   the other end safe.
4. **Existing configurations.** A silent change of `text_scale` would shrink
   every page. The format bump and the migration must materialize the old
   factor for every image type.
5. **The editor suggestion.** The suggestion depends on `ppi` and distance. A
   later `ppi` edit must not rewrite the stored scale. Show the suggestion and
   the stored value side by side.
6. **The status bar and the grid.** The larger bar removes grid height. Check
   the golden pages and the `ErrTooSmall` path after the change.
7. **Other `ppi` uses.** `design.RowSize` still reads `ppi`. Two 800 × 480
   panels at the same scale differ until that check uses logical pixels. Every
   plugin that imports `sdk/design` raises its version
   ([ADR 0107](../adr/0107-plugin-builds-reach-installations.md)).
8. **Point-based page styles.** Removing them changes the padding and the
   dividers of existing pages. The migration should list the affected pages.
9. **The protocol change.** Every plugin that draws a widget needs the new
   `layout` block. The version rises to 11, and every plugin version rises
   with `sdk/plugin` ([ADR 0107](../adr/0107-plugin-builds-reach-installations.md)).

## Recommendation

1. Store `text_scale` on the image display type. The default is 1.0 (100 %).
   The examples use 1.25 (125 %), 2.5 (250 %) and 5.0 (500 %).
2. Let a device file override the scale in a later step. Keep the page
   override out of scope.
3. Ask for the view distance in the editor. Suggest the 0.30° derivation and
   offer 0.35° and 0.40°. Show a percentage, not the angle. Store the scale,
   not the distance.
4. Accept a range of 0.5 to 10.0. Keep the 0.12 × height cap. The minimum is
   8 px, the smallest base that still draws with useful roles.
5. Bump the format to 5 and keep the text pixels in the migration. Remove the
   deprecated page fields with a note.
6. Make the status bar height, padding and rule follow the scale. Its text
   uses the base text role. Update the golden previews and the editor.
7. Replace `style` with the `layout` block in protocol 11. Add the line tokens
   to `design.Pen`. Remove `ppi` from the widget path.
8. ADR 0208 records this decision. Change the code in this order:
   - the display and device model with the format 5 parser;
   - the composer and `design.RowSize`;
   - the layout request and `design.Pen`;
   - the display editor suggestion;
   - the migration and the examples;
   - the design documents `02-content.md`, `03-devices.md` and the protocol;
   - the plugin versions that import `sdk/design` or `sdk/plugin`.

## Out of scope

- A device-level scale override. The spike reserves it for a later step.
- A page-level scale override.
- New images at 125 %, 250 % and 500 %.
- The design documents. They follow the code.
