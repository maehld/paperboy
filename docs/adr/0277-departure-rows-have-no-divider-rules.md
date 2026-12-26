# 0277: Departure rows have no divider rules

- Status: Accepted, implemented
- Date: 2026-12-26
- Builds on: [ADR 0275](0275-departure-labels-use-ab-and-an-and-list-lines-draw-as-badges.md)
- Answers: issue #985

## Context

The departures list draws a rule between its rows. The line badge is a filled
black box and marks the start of each row. The extra rules add visual noise
between the rows and crowd the compact list on small displays.

## Decision

1. **The departures list uses `RuleNone`.** It draws no divider rules between
   departure rows or above group headings.
2. **The stop header keeps its rule.** `header: true` still draws the header
   rule below the stop name.

## Alternatives

- **Keep the rules.** Rejected: the filled line badges already separate the
  rows and the rules crowd them.
- **Remove only the rule between departure rows.** Rejected: group headings
  need the same clean list without extra rules.
- **Remove the header rule too.** Rejected: the header is a separate block and
  still needs its rule below the stop name.

## Consequences

- The departures list has no row dividers. The rows still keep their natural
  pitch and spacing.
- Other lists keep their dividers unless they already use `RuleNone`.
- `departures` raises its plugin version.

## References

- Issue #985
- [ADR 0214](0214-one-shared-list-row.md), [ADR 0268](0268-a-list-rule-clears-the-descenders.md), [ADR 0275](0275-departure-labels-use-ab-and-an-and-list-lines-draw-as-badges.md)
