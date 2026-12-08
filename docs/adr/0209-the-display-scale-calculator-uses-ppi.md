# 0209: The display scale calculator uses ppi

- Status: Accepted, implemented
- Date: 2026-12-07
- Builds on: [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (logical pixels and the display scale)
- Amends: [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md), decisions 2 to 4
- Answers: issue #608

## Context

ADR 0208 introduced logical pixels and `text_scale`. It suggested the scale
from the viewing distance and used 125 %, 250 % and 500 % as examples. The
implementation needs one simple rule. The operator must not enter a distance
for every display type. The file stores no suggested value.

## Decision

1. `text_scale` has the default 1.0 (100 %). An image display type without the
   key uses 100 %. The examples store no key.
2. The display type editor suggests `text_scale = ppi / 72`. This factor keeps
   16 pt physical text. A *use* action writes the suggestion.
3. The editor has no `view_distance` field and stores no distance. The file
   stores only `text_scale`.
4. 125 %, 250 % and 500 % remain examples of an override. They are not stored
   defaults.
5. All other decisions of ADR 0208 stay.

## Alternatives

- Ask for the viewing distance. Rejected: the operator needs one more value
  per display type, and the file would not keep it.
- Use a fixed table per panel. Rejected: the table goes stale when a panel or
  its density changes.
- Store the suggestion as a default. Rejected: the default is 1.0, and a
  stored suggestion hides the operator's choice.

## Consequences

- A new display type starts at 100 %. The operator may accept the suggestion
  or keep the default.
- The suggestion keeps the old physical text size at 16 pt. Two panels of the
  same pixel size can still choose different scales.
- The examples show the default 100 %, so the same panel size shows the same
  content at the same scale.
- The format 5 migration still keeps the text pixels of an old display type.
  It does not use the calculator.

## References

- [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md)
- [The display-scale spike](../spikes/display-scale.md)
- Issue #608
