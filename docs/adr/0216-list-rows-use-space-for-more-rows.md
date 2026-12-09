# 0216: List rows use space for more rows

- Status: Accepted, implemented
- Date: 2026-12-09
- Builds on: [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) (the design language), [ADR 0205](0205-fill-agenda-and-departures-from-the-cell.md) and [ADR 0207](0207-compact-list-rows-and-value-first-tiles.md) (the list rows), [ADR 0214](0214-one-shared-list-row.md) (the shared row), [ADR 0215](0215-a-list-row-keeps-its-role.md) (the fixed row)
- Supersedes: decisions 2 and 3 of [ADR 0205](0205-fill-agenda-and-departures-from-the-cell.md), decisions 1 and 5 of [ADR 0207](0207-compact-list-rows-and-value-first-tiles.md) and decision 3 of [ADR 0215](0215-a-list-row-keeps-its-role.md)
- Answers: issue #686

## Context

`lines` in the calendar and `count` in the departures forced a row count. They
changed the text size to fit that count. They were layout instructions inside
a widget. `rss` used `items` and `github` used `count` for a maximum.

`RowSize` also turned the cell height into a font role. A cell at or above
7.5 times `Body` used `Body`; a shorter cell used `Micro`. On a Sticky with
`text_scale: 3.28` (`Body` 52 px), a 3x7 agenda cell used `Body` 52 and a 6x4
departures cell used `Micro` 36. The same list got a different font only
because its cell was taller. The agenda day heading used `Detail`, which is
larger than a `Micro` row. `PlaceRows` stretched a short list up to twice its
natural pitch.

Height must not enlarge the text. A list uses extra height for more rows.

## Decision

1. `limit` is a maximum number of entries. `rss` and `github` rename their
   `items` and `count` to `limit`. The departures drop `count` and add `limit`
   as a display maximum; the configured `max` stays the data maximum. `limit`
   caps the entries. The list lays out the entries it shows; a hidden row does
   not force a size. `limit` adds no row count and no text size.
2. The calendar agenda and the birthdays drop `lines`. Old pages keep working,
   because an unknown widget argument is ignored.
3. `RowSize` takes the largest role that fits `RowMinRows = 4` rows with their
   meta lines: `Body`, then `Micro`, then `Tiny`. It never grows the role
   beyond `Body`. Extra height adds rows. A short cell drops one role before it
   shows fewer than four rows. A cell too short for four rows at Tiny shows
   fewer.
4. A list keeps the natural pitch of its rows. A short block centers; more
   height adds rows. `more` is the only policy. A later `larger` policy may use
   `RowStretch`, but no shipped widget needs it now.
5. A group heading is at most the row role, bold. A day heading never outgrows
   its rows.
6. The plugins pass no wanted row count. `FitRows` keeps its wanted count for
   callers that need it; the shipped lists ask for the rows that fit.

## Consequences

- A 3x4 Sticky cell at `Body` 52 drops to `Micro` 36 and keeps four rows. A
  6x8 cell uses `Body` 52 and shows six rows. The two cells no longer differ
  only because one is taller.
- The Sticky overview page drops its `lines: 7` pin. The row role gives the
  agenda its rows.
- `limit` cuts entries without moving the text size. A limited list centers
  its block like any short list.
- An old `items` or `count` argument is ignored, so such a page shows all
  entries that fit instead of the old maximum. The operator renames it to
  `limit`. An old `lines` argument is ignored too.
- The protocol does not change. The change to `sdk/design` raises the version
  of every plugin that imports it ([ADR 0107](0107-plugin-builds-reach-installations.md)).
- The plugin documents, the examples and the screenshots change.
