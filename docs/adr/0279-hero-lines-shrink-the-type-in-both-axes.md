# 0279: Hero lines shrink the type in both axes

- Status: Accepted, implemented
- Date: 2026-12-26
- Builds on: [ADR 0204](0204-the-hero-and-the-chart-yield-optional-chrome.md) (optional hero chrome), [ADR 0270](0270-the-hero-keeps-a-caption-without-a-note.md) (caption kept on short cells), [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) (shared design language), [ADR 0107](0107-plugin-builds-reach-installations.md) (shared SDK changes raise plugin versions)
- Answers: issue #989

## Context

`DrawHero` can drop a detail when a cell grows taller at the same width. A
shorter cell shrinks the type enough for the detail line to fit the width. A
taller cell keeps a larger type, so the detail becomes wider than the cell and
drops.

`planHeroFloor` derived the shrink factor from the height and from `heroWidth`.
`heroWidth` covered the label, value, caption and note. The detail widths were
checked after the fit and rejected the candidate. The result was not monotonic
in height: more height could remove content that fits at a shorter height.

## Decision

1. **The width fit includes the lines the candidate draws.** `planHeroFloor`
   measures the label, value, caption, note and the first `details` detail
   lines. The shrink factor covers both the height and this width.
2. **The floor rule stays.** When the fit would fall below `heroFitFloor` while
   optional content remains, the candidate fails and `DrawHero` drops details
   from the bottom. It never gets an ellipsis. The `KeepCaption` path below the
   floor is unchanged.
3. **More height never drops a line that fits at a shorter height.** The width
   of the drawn lines does not depend on the cell height. A taller cell can
   only increase the height fit and keep or add content.
4. **Every plugin that imports `sdk/design` raises its version.** The shared
   drawing package changes ([ADR 0107](0107-plugin-builds-reach-installations.md)).

## Alternatives

- **Keep `heroWidth` without details and only check them afterwards.**
  Rejected: this keeps the non-monotonic behavior.
- **Let details drop before the type shrinks at all.** Rejected: a detail that
  fits at a shorter height must not disappear when the cell gets taller.
- **Always ellipsize a wide detail.** Rejected: hero details are ranks. A
  lower-ranked line drops before it loses its text.

## Consequences

- A `departures/next` cell with a fixed width shows the same detail lines at
  80 and 100 base pixels of height.
- Narrow cells can draw details at a smaller type size down to the existing
  65 % floor. Below that floor the lower detail still drops.
- The plugins that use `sdk/design` raise their versions.
