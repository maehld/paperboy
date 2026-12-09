# 0215: A list row keeps its role

- Status: Accepted, implemented
- Date: 2026-12-09
- Builds on: [ADR 0214](0214-one-shared-list-row.md) (the shared row), [ADR 0205](0205-fill-agenda-and-departures-from-the-cell.md) and [ADR 0207](0207-compact-list-rows-and-value-first-tiles.md) (the list rows)
- Amends: decision 6 of [ADR 0214](0214-one-shared-list-row.md) (the row role shrinks for a long title)
- Answers: issue #675

## Context

The shared row shrinks the whole list when one title does not fit
([ADR 0214](0214-one-shared-list-row.md)). That suits `rss` and `github`, which
show one title per entry. The departures drop the delay, then the town, before
they shorten a destination. The agenda fits its titles itself. A shared shrink
would defeat that order and leave the time column too small.

The old departures also shrank a destination down to 0.8 of the row and
reserved the empty slots of `count`. Both rules came from the point layout and
do not fit one row role.

## Decision

1. `RowOptions.Fixed` keeps the row role. The row shortens a long title with an
   ellipsis. The role still drops to fit the cell height.
2. The departures and the agenda set `Fixed`. The departures drop the delay
   first, then the town, then shorten the destination at the row role. The old
   0.8 shrink is gone.
3. `count` forces the row size for up to N rows and caps the list. It reserves
   no empty slots.
4. The lead and the right columns keep their measured width while the primary
   line keeps three row heights. A narrower cell shrinks the columns.

## Consequences

- The departures and the agenda share the row hierarchy of `rss` and `github`
  without a special font size.
- A destination has no size of its own. The shared row role wins, and a long
  name ends with an ellipsis.
- The plugin documents and the screenshots change. The change to `sdk/design`
  raises the version of every plugin that imports it
  ([ADR 0107](0107-plugin-builds-reach-installations.md)).
