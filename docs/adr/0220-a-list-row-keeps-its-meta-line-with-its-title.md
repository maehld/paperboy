# 0220: A list row keeps its meta line with its title

- Status: Accepted, implemented
- Date: 2026-12-10
- Builds on: [ADR 0214](0214-one-shared-list-row.md) (the shared row), [ADR 0218](0218-the-display-type-sets-the-list-density.md) (the display row role)
- Part of: issue #693

## Context

`design.Row` draws a bold title and up to two `Tiny` meta lines. The row pitch
ends at the last meta baseline. The pitch adds one pixel for a divider, which
`RuleNone` does not draw. The next title therefore starts one pixel below the
meta ink.

The `rss` and `github` lists draw no divider since issue #691. Their age, source
and summary lines read closer to the next title than to their own. The eye read
the gray line as the first line of the next entry. A screenshot of the news page
showed one pixel above the next title and two pixels below the title itself.

## Decision

1. A row with meta lines keeps air below its last meta line: 0.2 of the row
   role, at least one pixel.
2. The air applies with every rule mode, also `RuleNone`. The meta group belongs
   to its title; a divider is not the separator.
3. `rowPitch`, `RowStyle.pitch` and `DrawRow` use the same air. The row count and
   the drawing agree.
4. The one-line pitch and the row role stay unchanged. The clearance for a drawn
   divider is a separate decision in issue #693.

## Consequences

- The `rss` and `github` lists show one entry fewer in a tight cell. A row with
  one meta line loses about three pixels at a body of 16 pixels.
- A list without meta lines keeps its density.
- Every plugin that imports `sdk/design` raises its version
  ([ADR 0107](0107-plugin-builds-reach-installations.md)).
- The `rss` and `github` screenshots change.

## References

- Issue #693
- [ADR 0214](0214-one-shared-list-row.md), [ADR 0218](0218-the-display-type-sets-the-list-density.md)
