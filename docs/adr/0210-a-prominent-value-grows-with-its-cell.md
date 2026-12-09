# 0210: A prominent value grows with its cell

- Status: Accepted, implemented
- Date: 2026-12-09
- Builds on: [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (the logical layout), [ADR 0204](0204-the-hero-and-the-chart-yield-optional-chrome.md) (the hero), [ADR 0177](0177-the-smiley-is-as-high-as-the-number.md) (the smiley)
- Supersedes: [ADR 0204](0204-the-hero-and-the-chart-yield-optional-chrome.md) decision 3 and [ADR 0177](0177-the-smiley-is-as-high-as-the-number.md) decision 4, by reference
- Answers: issue #650

## Context

The type scale gives a prominent value the hero role. The role starts at 2.6
times the body text. The cell caps it at 0.42 times its height. Format 5
removed page typography ([ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).
A page or a cell sets no font size.

On a panel with a high text scale, a large cell leaves most of the cell empty.
The e1003 glucose cell is 674 px high inside and its body text is 50.56 px.
The hero is 131 px, only 19 % of the inner height. The old point-based cell
with `text_size: 30` drew 246 px. The reading looked like text that follows the
scale, not like the image of a value.

[ADR 0204](0204-the-hero-and-the-chart-yield-optional-chrome.md) decision 3
keeps hero values inside their role. [ADR 0177](0177-the-smiley-is-as-high-as-the-number.md)
decision 4 keeps the value's Hero cap. Both sentences block a larger reading.

## Decision

1. A prominent value may follow its cell. The hero rule is its starting size,
   not its cap.
2. The value grows while every other element stays complete and at its role
   size. Growth stops before an element would shrink, be dropped or be clipped.
3. The panel caps the value at 0.42 times the widget cell height.
4. The value may exceed the display text scale. The delta, the age, the band
   and the other chrome stay on the scale. The smiley and the trend arrow
   follow the value ([ADR 0177](0177-the-smiley-is-as-high-as-the-number.md)).
5. `dexcom/glucose` is the first user. Its reading grows with the cell. A narrow
   cell stops at the width. A short cell keeps the hero and the
   optional-chrome rules.
6. `Hero and tile values stay within their role in the display's text scale`
   ([ADR 0204](0204-the-hero-and-the-chart-yield-optional-chrome.md) decision 3)
   no longer holds for the hero. `the value's Hero cap stays`
   ([ADR 0177](0177-the-smiley-is-as-high-as-the-number.md) decision 4) no
   longer holds. The tile rule and the smiley height stay.

## Alternatives

- **Keep the hero cap.** Rejected: a large cell leaves most of the reading's
  room empty, and the old layout filled it.
- **Restore page or cell typography.** Rejected: one page serves several
  display types and the display scale owns the type
  ([ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).
- **Grow every value.** Rejected: labels, rows and details need a stable scale.
  Only a prominent value follows the cell.
- **Scale by the cell without a cap.** Rejected: a tall cell would push the
  value past the reading's place and make the layout unstable.
- **Use a plugin argument.** Rejected: the page and the cell carry no
  typography, and the rule belongs to the design language.

## Consequences

- The e1003 glucose cell draws the reading at 294 px in a 674 px inner cell,
  not 131 px. The cell keeps its age, change and band.
- The Sticky cell grows to 100 px, not 88 px, when its smiley is not requested.
  With a requested smiley that does not fit the hero, the reading stays at
  88 px and the smiley drops.
- A narrow cell stops at the width and keeps every element complete. A grown
  urgent value keeps its ring inside the cell.
- The value can exceed the display text scale. Tests pin the size and each
  element per cell.
- `sdk/design` does not change. The rule is implemented in `dexcom/glucose`
  first. A shared component can take it later.
- The plugin version rises
  ([ADR 0107](0107-plugin-builds-reach-installations.md)).

## References

- Issue #650
- [ADR 0204](0204-the-hero-and-the-chart-yield-optional-chrome.md), [ADR 0177](0177-the-smiley-is-as-high-as-the-number.md), [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md)
