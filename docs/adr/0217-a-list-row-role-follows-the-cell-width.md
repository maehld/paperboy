# 0217: A list row role follows the cell width

- Status: Accepted, implemented
- Date: 2026-12-10
- Builds on: [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (the logical layout), [ADR 0216](0216-list-rows-use-space-for-more-rows.md) (rows use space for more rows)
- Supersedes: decision 3 of [ADR 0216](0216-list-rows-use-space-for-more-rows.md)
- Answers: issue #688

## Context

ADR 0216 picked the row role from the cell height. A tall narrow cell still
used `Body` because four `Body` rows fit in its height. The `familie` page on
the Sticky shows the result:

- the agenda cell is 3x8, `text_scale: 3.0` (`Body` 48), and uses `Body` 48;
- the departures cell is 3x4 and uses `Micro` 33.6.

The agenda looks as large as before next to the departures. A 3-column cell is
400 px wide. At `Body` 48 that is 8.3 body widths, too narrow for a row. At
`Micro` 33.6 it is 11.9.

Height must not enlarge the text. The cell width sets the row role. The height
adds rows.

## Decision

1. `RowSize(width, height, scale, rule, metaLines)` takes the largest role that
   satisfies both:
   - the cell width is at least `RowMinUnits = 10` times the role;
   - the cell height fits `RowMinRows = 4` rows at that role.
2. The width caps the role. The height can only reduce it. A taller cell shows
   more rows, never a larger role.
3. The Sticky 3-column cell at `Body` 48 drops to `Micro` 33.6. The 6-column
   cell keeps `Body` 48. The e1001 3-column cell at `Body` 27.8 keeps `Body`
   because 400 px is 14.4 body widths. The e1003 3-column cell keeps `Body`
   too.
4. `RowMinUnits = 10` is a design token. A row needs at least ten body widths
   of cell width.
5. The four-row rule and the meta lines of ADR 0216 still hold.

## Consequences

- The `familie` agenda and departures on the Sticky use one role and one text
  size. The agenda shows more events.
- A narrow cell drops the role before it shortens every title. A wide cell
  keeps the larger role.
- The e1001 and e1003 example pages keep their row roles. The screenshots do
  not change.
- The protocol does not change. The change to `sdk/design` raises the version
  of every plugin that imports it
  ([ADR 0107](0107-plugin-builds-reach-installations.md)).
