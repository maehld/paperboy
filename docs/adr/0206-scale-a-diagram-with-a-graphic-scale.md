# 0206: Scale a diagram with a graphic scale

- Status: Accepted, implemented
- Date: 2026-12-06
- Builds on: [ADR 0050](0050-physical-scaling-by-display-ppi.md) (physical scaling), [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) (the design language), [ADR 0202](0202-set-the-page-typography-from-the-display-text-scale.md) (the display text scale)
- Answers: issue #601

## Context

`evcc/flow` is a diagram. Its cards were capped at 300, 110 and 100 px, and
its gaps and borders followed the ppi. On a full-screen E1003 at 1.7 m the
cards were small islands in a 1872 × 1404 cell. The display text scale raised
the page text, but the diagram's geometry did not follow. Card text that
follows the page needs cards that grow with the cell, not a fixed card that
squeezes the text.

## Decision

1. `sdk/design` gets `Graphic` and `Canvas`. `NewGraphic` fits a design canvas
   into a cell with
   `K = min(cell width / canvas width, cell height / canvas height)`. `Px`
   maps a design length to the cell. `Border` returns a border or stroke
   width, rounded with `K` and never below one pixel.
2. `evcc/flow` uses `Canvas{800, 240}`, a full-width, half-height cell of the
   reference grid. Cards, the hub, gaps, padding, the arrow stroke and head,
   and the card border scale with `K`. The topology and the whitespace
   fractions stay. The cell still limits the card height and the hub, so the
   boxes keep their distance and do not overlap.
3. Text stays on the type scale. The card label uses the `Body` role, the
   value the `Title` role. The graphic scale alone does not shrink the type;
   both roles shrink only when a card cannot hold its two lines. `text_scale`
   caps the text.
4. A charger row starts under the home card. It passes a battery card on its
   right side, so the two never overlap.

## Consequences

- A full-screen E1001 at 1.5 m draws 300 × 110 px cards, an 80 px hub and a
  2 px border. The E1003 at 1.7 m draws 702 × 257 px cards, a 187 px hub and
  a 4 px border. The card text keeps the `Body` and `Title` roles of its page.
- A half-height cell keeps the card width and shrinks the card height. Its
  text shrinks only there, and it stays above the old fixed-size labels.
- A 3 m profile raises `text_scale` only. The diagram geometry does not
  change; the text shrinks when the cards can no longer hold it.
- Other diagrams and art widgets keep their own drawing. A later audit can
  move them to the helper.
- `sdk/design` changed, so every plugin that imports it raises its version
  ([ADR 0107](0107-plugin-builds-reach-installations.md)). The protocol does
  not change.
