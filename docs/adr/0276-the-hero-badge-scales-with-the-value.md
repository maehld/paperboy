# 0276: The hero badge scales with the value

- Status: Accepted, implemented
- Date: 2026-12-26
- Amends: decision 1 and decision 2 of [ADR 0271](0271-a-hero-badge-before-the-value.md)
- Answers: issue #985

## Context

ADR 0271 draws the hero badge at the `Body` role. The hero value uses the
`Hero` role, which is about 2.6 times `Body`. On a large cell the line number
in the badge looks small beside the destination. A badge must follow the text
size, like the row badge follows the row role
([ADR 0275](0275-departure-labels-use-ab-and-an-and-list-lines-draw-as-badges.md)).

## Decision

1. **The hero badge follows the value size.** Its role is `max(Body, 0.55 ×
   Hero)`. A large hero value gets a larger badge. A short cell that shrinks the
   hero scale shrinks the badge with it.
2. **The body role is the floor.** When the cell caps `Hero` near `Body`, the
   badge stays at the body role. A badge never becomes smaller than body text.
3. **The badge stays on the value row.** Its width and height still join the
   value row and the hero scale.

## Alternatives

- **Keep the `Body` role.** Rejected: a large hero value leaves the line number
  too small beside it.
- **Use the `Hero` role for the badge.** Rejected: the badge would take more
  height than the value and crowd the destination row.
- **Use a fixed pixel size.** Rejected: the badge would not follow the page
  text scale.

## Consequences

- The hero badge grows with the destination value and stays above body text.
- The list badge still follows the row role; both badges scale with their text.
- `sdk/design` changes, so every plugin that imports it raises its version.

## References

- Issue #985
- [ADR 0271](0271-a-hero-badge-before-the-value.md), [ADR 0275](0275-departure-labels-use-ab-and-an-and-list-lines-draw-as-badges.md)
