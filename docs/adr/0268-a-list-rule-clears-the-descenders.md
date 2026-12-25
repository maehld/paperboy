# 0268: A list rule clears the descenders

- Status: Accepted, implemented
- Date: 2026-12-26
- Builds on: [ADR 0214](0214-one-shared-list-row.md) (the shared row), [ADR 0218](0218-the-display-type-sets-the-list-density.md) (the display row role), [ADR 0220](0220-a-list-row-keeps-its-meta-line-with-its-title.md) (the meta line air)
- Answers: issue #693

## Context

The natural row pitch was 1.4 times the row role plus the rule. `DrawRow`
centres the content in the row box, so a one-line title left only a few pixels
below its baseline. At 174 % on the e1001, the descender of "Flughafen"
nearly touched the divider in the departures screenshot.

ADR 0220 added air below the last meta line. The one-line row clearance stayed
open in issue #693. A raised pitch must keep the row count, the placement and
the display row role on the same pitch.

## Decision

1. Raise `design.RowLead` from 1.4 to 1.5. The natural pitch is
   `int(RowLead × role) + rule`.
2. `RowPitch`, `RowPx`, `FitRows`, `RowStyle.pitch` and `PlaceRows` use the
   same lead, so the row count and the drawing agree.
3. `RuleNone` keeps the natural pitch of decision 1. The meta air of ADR 0220
   stays unchanged in every rule mode.
4. A cell keeps the display type's row role. A tight cell shows fewer rows
   instead of shrinking the role to recover one.

## Alternatives

- **Special-case the Sticky's six-row density to keep `Micro`:** rejected.
  `row_density` belongs to the display type, and `RowPx` must use the same
  pitch as the drawing. The operator can lower `row_density` on the display
  type to keep `Micro`.
- **Use more height on the Sticky:** rejected. Its base text is below the
  height cap, so extra height changes neither `targetPitch` nor the role.

## Consequences

- A one-line row and a row with meta lines keep at least one pixel between
  their ink and a drawn rule at the base text.
- A tight list shows one row fewer. At a 3× Sticky with six rows, `RowPx`
  drops from `Micro` to `Tiny`, because `Micro` needs 52 px of pitch. Lower
  `row_density` on the display type to keep the larger role. No shipped
  documentation screenshot shows that density.
- The list screenshots change where a one-line row no longer fits.
- Every plugin that imports `sdk/design` raises its version
  ([ADR 0107](0107-plugin-builds-reach-installations.md)).

## References

- Issue #693
- [ADR 0214](0214-one-shared-list-row.md), [ADR 0218](0218-the-display-type-sets-the-list-density.md), [ADR 0220](0220-a-list-row-keeps-its-meta-line-with-its-title.md)
