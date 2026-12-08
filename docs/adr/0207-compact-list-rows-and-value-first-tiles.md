# 0207: Keep list rows and tile values compact on a short cell

- Status: Accepted, implemented
- Date: 2026-12-06
- Builds on: [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) (the design language), [ADR 0202](0202-set-the-page-typography-from-the-display-text-scale.md) (the display text scale), [ADR 0205](0205-fill-agenda-and-departures-from-the-cell.md) (fill the lists from the cell)
- Answers: issue #607
- Supersedes: decision 1 of [ADR 0205](0205-fill-agenda-and-departures-from-the-cell.md) and the tile drop order of [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md)

## Context

[ADR 0205](0205-fill-agenda-and-departures-from-the-cell.md) filled the
agenda, the birthdays and the departures at the `Body` role. On the Sticky
the cell holds less than four body rows, so the agenda showed two rows where
the old page showed seven. The type looked oversized for the small panel.
The larger e1001 and e1003 cells improved with the fill and must keep it.

`design.Tiles` kept the label at `Detail` while the value shrank to fit a
short tile. A Sticky site tile therefore showed a huge label over a value of
six pixels. The value is the important part of a tile.

## Decision

1. `design.RowSize(height, ppi, scale)` picks the default row role from the
   cell. A cell shorter than 120 pt uses `Micro`; a taller cell uses `Body`.
   The agenda, the birthdays and the departures use it. A compact cell
   therefore keeps the row count of the old point layout. The `lines` and
   `count` arguments stay as overrides and shrink from that role.
2. `design.Tiles` puts the value first. A tall tile shows a `Detail` label
   above the `Title` value. A shorter tile shrinks the label to `Micro` or
   `Tiny`. It drops the label only when no value above 1.1 times the label
   fits.
3. A tile value never shrinks below 1.1 times its label while the label
   stays. The tile drops its detail first, then shrinks the label role, then
   drops the label, and only then uses the free height for a larger value.
   The value stays at most `Title`. A tile without a value drops its detail
   before it gives up.
4. `evcc/site` uses a third of the page padding as the internal tile gap. A
   2 × 2 Sticky tile therefore holds a `Tiny` label above a readable value.
5. The Sticky example page pins seven agenda rows in a variant
   (`uebersicht.sticky.yaml`). The shared page keeps the default fill for the
   larger panels.
6. e1001 and e1003 keep the `Body` rows and the `Title` values. Their cells
   are taller than 120 pt, so the compact role does not apply.

## Consequences

- The Sticky Übersicht and Abfahrten show as many rows as before, at a
  compact type. The evcc site tiles on the Sticky keep PV, Haus, Netz and
  Akku as small labels above readable values.
- A short tile without a label uses its full height for the value. A label
  therefore never sits over a tiny value.
- The protocol does not change. Every plugin that imports `sdk/design` raises
  its version, because the shared drawing changed
  ([ADR 0107](0107-plugin-builds-reach-installations.md)).
