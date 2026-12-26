# 0281: The hero row yields width before details drop

- Status: Accepted, implemented
- Date: 2026-12-26
- Builds on: [ADR 0279](0279-hero-lines-shrink-the-type-in-both-axes.md) (hero width fit), [ADR 0280](0280-measure-widget-fit-sizes-in-the-editor.md) (fit probe)
- Amends: the floor rule of [ADR 0204](0204-the-hero-and-the-chart-yield-optional-chrome.md) for width-limited hero rows
- Answers: issue #993

## Context

More height could still drop hero details after ADR 0279. With a 476 px wide
cell at `text_scale` 1.85, `departures/next` showed all details at 80 base px
height and lost them at 100 base px.

`NewScale` caps the `Hero` role by cell height. A taller cell raises that cap
and makes the value row wider. The uniform width fit then fell below the 65 %
floor and dropped optional lines, even though the shorter cell fit them by
shrinking the hero row.

## Decision

1. **Try a hero-row-only shrink at the floor.** When the uniform width fit
   would drop details below `heroFitFloor`, keep the label, caption, note,
   body and detail roles at the floor. Shrink only `Scale.Hero` until the
   value row with its badge and unit fits the width.
2. **Keep the floor checks for the other lines.** When the label, caption,
   note or a detail line does not fit at the floor, the candidate still fails
   and `DrawHero` drops details from the bottom. The `KeepCaption` below-floor
   path stays unchanged.
3. **Apply the rescue only while details remain.** A hero with only a caption
   or note keeps the existing below-floor path of [ADR 0270](0270-the-hero-keeps-a-caption-without-a-note.md).
4. **Plugins importing `sdk/design` raise their versions.**

## Alternatives

- **Lower the 65 % floor.** Rejected: it would shrink captions and details
  too, and long details still need their own limit.
- **Never grow the hero role with cell height.** Rejected: ADR 0210 wants a
  prominent value that grows with its cell.
- **Drop the width constraint from detail checks.** Rejected: details that
  do not fit the width need to drop instead of getting an ellipsis.

## Consequences

- A `departures/next` cell keeps its details at 80, 100 and larger heights.
- The fit probe reports a preferred height again for the `familie` page with
  long via and direction details.
- The hero value can be smaller than the body-relative floor when the cell
  width limits it. Body and detail roles keep their floor.
