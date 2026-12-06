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
   into a rect with
   `K = min(rect width / canvas width, rect height / canvas height)`. `Px`
   maps a design length to the rect. `Border` returns a border or stroke
   width, rounded with `K` and never below one pixel.
2. `evcc/flow` uses `Canvas{800, 240}`, a full-width, half-height cell of the
   reference grid. The diagram scales from the cell and clamps the side cards
   to the padded content rect. The padding never pushes them into the hub.
   Cards, the hub, gaps, padding, the arrow stroke and head, and the card
   border scale with `K`. The topology stays. A width-limited tall cell keeps
   extra vertical room between the cards and the hub. The content still limits
   the card height and the hub, so the boxes do not overlap.
3. Text stays on the type scale. The card label uses the `Body` role, the
   value the `Title` role. The graphic scale alone does not shrink the type.
   A label may shrink by up to a quarter before the short form drops its
   content, such as the battery's state of charge. After that the short form
   replaces the label when it fits. Both roles shrink when a card cannot hold
   its two lines. `text_scale` caps the text.
4. The card border comes from `Graphic.Border`, not from `style.rule`, which
   is deprecated ([ADR 0202](0202-set-the-page-typography-from-the-display-text-scale.md)).
   The border is 2 px on the full-screen E1001 at 1.5 m and 4 px on the
   full-screen E1003 at 1.7 m. A half-high E1001 page cell (K ≈ 0.91) draws
   1 px.
5. A charger row starts under the home card. It passes a battery card on its
   right side, so the two never overlap.

## Consequences

- A full-screen E1001 at 1.5 m draws 300 × 110 px cards, a 78 px hub and a
  2 px border. The E1003 at 1.7 m draws 702 × 257 px cards, a 183 px hub and
  a 4 px border. The card text keeps the `Body` and `Title` roles of its page.
- A half-height cell shrinks the card height and the rows. Its text shrinks
  only there, and it stays above the old fixed-size labels.
- A tall cell with a width limit keeps extra vertical room instead of
  stretching the cards.
- A 3 m profile raises `text_scale` only. The diagram geometry does not
  change; the text shrinks when the cards can no longer hold it.
- Other diagrams and art widgets keep their own drawing. A later audit can
  move them to the helper.
- `sdk/design` changed, so every plugin that imports it raises its version
  ([ADR 0107](0107-plugin-builds-reach-installations.md)). The protocol does
  not change.
