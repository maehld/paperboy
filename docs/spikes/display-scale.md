# Spike: a display scale from PPI and viewing distance

- Branch: `598-display-typography`
- Date: 2026-12-07
- Answers: issue #608
- Builds on: [ADR 0202](../adr/0202-set-the-page-typography-from-the-display-text-scale.md) (the display text scale), [ADR 0050](../adr/0050-physical-scaling-by-display-ppi.md) (points and ppi)
- Status: proposal. No production code changes.

## Question

The Sticky and the e1001 both have 800 × 480 pixels. Today the Sticky shows
about 7 rows and the e1001 about 11. The operator expects both panels to show
the same content at the same scale. Only the physical size should differ.

## Today's model

The page style is in points. The display type's `ppi` converts it to pixels:

```text
text_px = 16 pt × text_scale × ppi / 72
```

`text_scale` therefore changes the text size only together with `ppi`. The
Sticky at 1.0 gets 52 px base text. The e1001 at 1.41 gets 39 px. The e1003 at
1.59 gets 80 px. The e1001 and the Sticky share the panel size, but the
Sticky shows less content because its ppi is higher.

| Display | Pixels | ppi | `text_scale` | Base text | Rows |
|---|---|---|---|---|---|
| Sticky | 800 × 480 | 236 | 1.0 | 52 px | 7 |
| e1001 | 800 × 480 | 125 | 1.41 | 39 px | 11 |
| e1003 | 1872 × 1404 | 227 | 1.59 | 80 px | 16 |

Rows count full text lines below the status bar at one line per text height:

```text
rows = floor((height − status_bar_px) / text_px)
```

The current point-based bar gives 79 px on the Sticky, 42 px on the e1001 and
76 px on the e1003. The formula gives 7.6, 11.2 and 16.6 rows, so the table
shows 7, 11 and 16.

## Proposed model

The layout uses logical pixels. One logical pixel is one panel pixel. The base
text is 16 px.

```text
text_px    = 16 × text_scale
padding_px = round(0.28 × text_px), at least 2
rule_px    = max(1, round(0.04 × text_px))
bar_px     = status_bar.height × text_scale     # 24 at scale 1
```

`ppi` stays the hardware density. Only two jobs remain:

- convert pixels to millimetres for the editor and the preview;
- suggest `text_scale` from a viewing distance.

At the same `text_scale`, two 800 × 480 panels show the same grid and the same
text. The Sticky is read closer, so its suggested scale is smaller and it can
show more rows. A page no longer depends on the panel density.

The model still needs one cleanup. `design.RowSize` uses `ppi` today to pick
the `Micro` or `Body` row role. That check must count logical pixels, or two
identical panels at the same scale still differ.

## Suggested scale

A text height that spans the angle `α` at the distance `d` is:

```text
text_px    = tan(α) × d_mm × ppi / 25.4
text_scale = text_px / 16
```

The editor asks for the view distance and shows the suggested scale and base
text. The file stores only the scale. The operator may override it.

The rows use the default status bar height of 24 × `text_scale` pixels.

| Display | Distance | Angle | `text_scale` | Base text | Rows |
|---|---|---|---|---|---|
| Sticky | 0.4 m | 0.30° | 1.22 | 19.5 px | 23 |
| Sticky | 0.4 m | 0.35° | 1.42 | 22.7 px | 19 |
| Sticky | 0.4 m | 0.40° | 1.62 | 26.0 px | 16 |
| e1001 | 1.5 m | 0.30° | 2.42 | 38.6 px | 10 |
| e1001 | 1.5 m | 0.35° | 2.82 | 45.1 px | 9 |
| e1001 | 1.5 m | 0.40° | 3.22 | 51.5 px | 7 |
| e1003 | 1.7 m | 0.30° | 4.97 | 79.5 px | 16 |
| e1003 | 1.7 m | 0.35° | 5.80 | 92.8 px | 13 |
| e1003 | 1.7 m | 0.40° | 6.63 | 106.1 px | 11 |

The current editor formula `max(1, 15 × distance / 16)` already targets about
0.30°. It relies on the point conversion, so the angle is the same on every
panel. The new model keeps the target and drops the conversion.

The current e1001 and e1003 text is therefore already close to the 0.30°
suggestion. Their row counts are close to today: 10 against 11 and 16 against
16. The bar grows from 42 to 58 px on the e1001 and from 76 to 119 px on the
e1003. The grid loses a little height.

The Sticky changes most. 16 pt at 236 ppi is 52 px, which is 0.81° at 0.4 m.
The old editor also capped the factor at 1.0, so the Sticky never got its 0.375
suggestion. The 0.30° suggestion is 19.5 px and 23 lines. The operator may
prefer 0.35° or 0.40°.

## Images

![The three display types at 0.30°](../images/spikes/display-scale/contact-sheet.png)

The contact sheet shows `uebersicht`, `wetter` and `abfahrten` for the three
suggested scales at 0.30°. The Sticky Übersicht uses a copy of the pinned
seven-row variant. The other pages are the shared examples.

![Sticky today and at 0.30°](../images/spikes/display-scale/sticky-today-vs-030.png)

The second sheet compares the Sticky today with the 0.30° suggestion. The
individual files are in `docs/images/spikes/display-scale/`.

The images come from the current branch. Temporary display types use the old
formula to reach the proposed pixels:

| Display | Proposed text | Temporary `text_scale` | Proposed `text_scale` |
|---|---|---|---|
| Sticky | 19.5 px | 0.372 | 1.22 |
| e1001 | 38.6 px | 1.389 | 2.42 |
| e1003 | 79.5 px | 1.576 | 4.97 |

The current code still derives the page padding and the status bar from
points. The images therefore show the text density only. The bar stays 79, 42
and 76 px, not 29, 58 and 119 px. The page padding also stays at 4.5 pt.

The images also show a limit of the samples. The mock has only a few
departures and calendar events. The row count in the tables is a capacity, not
the number of items in the picture.

## Ownership

- **Display type:** stores `text_scale`. A new image type gets the suggested
  value in the editor. A hand-written file without the key uses 1.0.
- **Device:** may override `text_scale`. This helps when one panel moves to a
  farther wall. The device file wins over the display type.
- **Page:** no override in this step. One page serves several display types,
  so a page value would need a rule per type. Revisit later.

The effective scale is: device, else display type, else 1.0.

## Compatibility

The new `text_scale` has a different meaning. Under the old formula, 1.41 on
the e1001 gives 39 px. Under the new formula, it gives 23 px. A format change
is necessary.

**Format 5.** `paperboy migrate` converts an instance once:

- `text_scale_new = (text_scale_old or 1) × ppi / 72`
- a page's `style.text_size`, `style.padding` and `style.rule` are removed
  with a note;
- a numeric `style.divider` becomes `divider: true`.

The display conversion keeps the text pixels. The example display files
become 3.28 for the Sticky, 2.45 for the e1001 and 5.01 for the e1003. The
migration must write the value for every image type, also when the old file
had no key.

The page conversion changes the look. The point fields are deprecated, and
one value cannot survive several ppi values in a density-free model. The
derived padding and rule follow the display scale after the migration.

**Status bar.** The bar follows the scale, so it grows on the e1001 and the
e1003. Its text becomes readable at the viewing distance. The bar takes more
of the panel, and a tight page can lose a row or return `ErrTooSmall`.

`format: 4` keeps the old parser until the operator runs the migration. The
server does not guess the meaning of an old value.

## Risks

1. **Hinting at 19–20 px.** The smallest suggestion is 19.5 px on the Sticky.
   The hinted Go font can look uneven there. 0.35° and 0.40° give 22.7 and
   26 px. Test the small sizes on a real Sticky.
2. **A dense Sticky.** 23 lines at 0.30° against 7 today can look crowded. The
   operator can choose 0.35°, 0.40° or a larger override. The pinned seven
   agenda rows keep the Übersicht calm.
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
   plugin that imports `sdk/design` raises its version ([ADR 0107](../adr/0107-plugin-builds-reach-installations.md)).
8. **Point-based page styles.** Removing them changes the padding and the
   dividers of existing pages. The migration should list the affected pages.

## Recommendation

1. Store `text_scale` on the image display type. Default 1.0, which is 16 px.
2. Let a device file override the scale. Keep the page override out of scope.
3. Ask for the view distance in the editor. Suggest 0.30° and offer 0.35° and
   0.40°. Store the factor, not the distance.
4. Accept a range of 0.5 to 10.0. Keep the 0.12 × height cap. The minimum is
   8 px, the smallest base that still draws with useful roles.
5. Bump the format to 5 and convert the display values by `ppi / 72`. Remove
   the deprecated page fields with a note.
6. Make the status bar and the page padding follow the scale. Update the
   golden previews and the editor.
7. Write ADR 0208 for the logical-pixel model, then change the code in this
   order:
   - the display and device model with the format 5 parser;
   - the composer and `design.RowSize`;
   - the display editor suggestion;
   - the migration and the examples;
   - the design documents `02-content.md` and `03-devices.md`;
   - the plugin versions that import `sdk/design`.

## Open questions

- Is 0.30° the default, or is 0.35° the better default for the Sticky?
- Does the first step need the device override, or is the display type enough?
- Should the migration keep the text pixels or adopt the suggestion? This
  spike recommends keeping the pixels.
- Is the removal of the point-based page styles acceptable, or do we need a
  `format: 4` compatibility branch for one release?
- Should the status bar text use the base text, or a smaller role above it?
