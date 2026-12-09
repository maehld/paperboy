# 0212: The display scale defaults to 100 percent

- Status: Accepted, implemented
- Date: 2026-12-09
- Builds on: [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (logical pixels and the display scale), [ADR 0209](0209-the-display-scale-calculator-uses-ppi.md) (the calculator uses ppi)
- Amends: [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md), decisions 7 and 8
- Answers: issue #639

## Context

ADR 0208 introduced logical pixels and the display scale. Decision 8 ends with
`A new display type gets the suggested scale`. ADR 0209 later decided the
opposite. `text_scale` defaults to 1.0 (100 %), and the editor offers
`ppi / 72` through the calculator. The file stores only `text_scale`.

The consequence of ADR 0208 says the status bar grows on the e1001 and the
e1003 and shrinks on the Sticky. That sentence describes the 125 %, 250 % and
500 % example overrides. A format 5 migration keeps the text pixels of an old
display type, so the bar height stays the same.

The design documents and the example display types state a 24 px base bar at
100 %. The status bar text is smaller than the page's base text. The documents
need one model for the default, the editor suggestion and the migration.

## Decision

1. `text_scale` defaults to 1.0 (100 %). An image display type without the key
   uses 100 %. A new display type stores no suggested scale. The file stores
   only `text_scale`.
2. The display type editor offers `ppi / 72` through its calculator. That
   factor keeps 16 pt physical text. *Apply* writes the suggestion, and the
   operator may keep 100 %.
3. The format 5 migration keeps the text pixels of an existing display type:
   `text_scale_new = clamp(round((text_scale_old or 1) × ppi / 72, 2), 0.5, 10)`.
   The bar height stays the same within the accepted range (0.5 to 10). A clamp
   at `ppi` below 36 or above 720 can change it.
4. The status bar text has its own role, `BarText`. `BarText` is half the
   rendered bar height. The default bar height is 1.5 × `Body`, or 24 base
   pixels at 100 %. `BarText` is therefore 0.75 × `Body`: 12 px at 100 % and
   24 px at 200 %.
5. The bar height, its padding, its rules and `BarText` follow `text_scale`
   together. This amends decision 7 of ADR 0208: the bar text is not the `Body`
   role.
6. The 125 %, 250 % and 500 % values remain examples of an override. This
   amends decision 8 of ADR 0208: a new display type does not get the suggested
   scale. All other decisions of ADR 0208 stand.

## Alternatives

- **Store the suggestion in a new display type.** Rejected: the default is
  100 %, and a stored suggestion hides the operator's choice
  ([ADR 0209](0209-the-display-scale-calculator-uses-ppi.md)).
- **Keep the bar text on the `Body` role.** Rejected: 16 px text crowds a 24 px
  bar, and the bar needs its own line and padding.
- **Derive the new bar height from the old point size.** Rejected: the
  migration keeps the text pixels, and a changed bar costs rows on a tight
  page.
- **Reset the scale to the suggestion during the migration.** Rejected: the
  operator's text pixels win over a new suggestion.
- **Ask for the viewing distance.** Rejected: ADR 0209 dropped that field, and
  the file would not keep the value.

## Consequences

- A new image display type starts at 100 %. The operator accepts `ppi / 72` or
  keeps the default.
- A migrated display type keeps its text pixels and its bar height within the
  accepted `text_scale` range. A clamp at `ppi` below 36 or above 720 can change
  both.
- The bar is 24 px tall with 12 px text at 100 %, and 48 px tall with 24 px
  text at 200 %.
- The documents state one model. ADR 0208 and ADR 0209 keep their text as
  history.

## References

- [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md), [ADR 0209](0209-the-display-scale-calculator-uses-ppi.md)
- Issue #639
