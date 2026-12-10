# 0218: The display type sets the list density

- Status: Accepted, implemented
- Date: 2026-12-10
- Builds on: [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (the logical layout), [ADR 0214](0214-one-shared-list-row.md) (the shared row), [ADR 0215](0215-a-list-row-keeps-its-role.md) (the fixed row)
- Supersedes: decision 3 of [ADR 0214](0214-one-shared-list-row.md) (the row role comes from the cell), the fixed row minimums of [ADR 0216](0216-list-rows-use-space-for-more-rows.md) (decision 3, `RowMinRows`) and [ADR 0217](0217-a-list-row-role-follows-the-cell-width.md) (decision 1, `RowMinUnits` and the width cap)
- Answers: issue #690

## Context

ADR 0216 and ADR 0217 choose the row role from the cell. ADR 0216 keeps
four rows. ADR 0217 adds ten widths of the role. Both thresholds guess the
display from one cell.

The `familie` page on the Sticky shows the flaw:

- the agenda cell is 3x8 and uses `Micro` 33.6;
- the departures cell is 3x4 and drops to `Tiny` 26.4, because its 187 px row
  area is below four `Micro` rows of 196 px.

Two lists side by side get two text sizes. A per-cell minimum cannot equalize
them. The 3x4 cell is too short for four `Micro` rows at any threshold.
Lowering the count would shrink every other cell.

The density of a panel belongs to the display type, like the text scale. It
must not come from a cell.

## Decision

1. An image display type stores `row_density` and `column_density`. Both are
   optional floats. `row_density` is the number of list rows per 100 base
   pixels, default 4, range 2 to 12. `column_density` is the number of
   characters per 100 base pixels, default 6, range 2 to 20. A text display
   rejects both keys, like `text_scale`.
2. Base pixels are `text_scale × 16`, capped at 0.12 of the display height.
   The effective text scale is the capped base text divided by 16.
3. The server resolves one row size per display type:

   ```text
   targetPitch = 100 × effective text scale / row_density
   targetWidth = 100 × effective text scale / column_density
   ```

   It takes the largest role of `Body`, `Micro` and `Tiny` whose width stays
   within `targetWidth` and whose row pitch stays within `targetPitch`. It
   falls back to `Tiny`.
4. The server resolves the role once per display type and sends it in pixels
   as `row_px` in the `layout` block. The protocol version rises to 12, and
   Paperboy requires version 12.
5. Every list widget uses this row size: `calendar/agenda`, `calendar/birthdays`,
   `departures`, `rss/feed` and the `github` lists. The cell only fits rows. A
   narrow cell truncates a title. A cell too short for one row answers
   `ErrTooSmall`.
6. A page and a widget cannot set the density. A page style still carries only
   `divider`. The display type owns the density, like the text scale
   ([ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).

## Alternatives

- Keep the four-row minimum. Rejected: a short cell cannot keep four rows
  without a smaller role, and the neighbour list gets another size.
- Set the density per page or per cell. Rejected: one page serves several
  display types, and one list cannot change the density per cell.
- Store a fixed `row_px` per display type. Rejected: the operator would
  repeat the type scale, and the two values can disagree.
- Use one density for rows and columns. Rejected: the width and the height of
  a panel differ, so one number cannot serve both.

## Consequences

- All lists on one display type share one text size. The `familie` agenda and
  the departures match again.
- A 3x4 cell may show three rows. A page that needs four gives the cell more
  height or sets a higher `row_density` on its display type.
- A display type with a high `column_density` caps the role by its width, also
  in a tall cell.
- The protocol change touches `sdk/plugin`, so every plugin version rises
  ([ADR 0107](0107-plugin-builds-reach-installations.md)).
- The design documents and the plugin documents describe the new model.

## References

- [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md), [ADR 0214](0214-one-shared-list-row.md), [ADR 0215](0215-a-list-row-keeps-its-role.md)
- Issue #690
