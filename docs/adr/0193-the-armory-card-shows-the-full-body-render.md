# 0193: The armory card shows the full-body render

- Status: Accepted, implemented
- Date: 2026-12-02
- Builds on: ADR 0181 (a World of Warcraft character from two APIs)
- Answers: issue #545

## Context

Blizzard's character media lists an avatar, an inset, a main render and a
main-raw render. For the configured characters the `main` asset fails and the
media document may omit it, so the plugin fell back to the 84 × 84 avatar or
the 230 × 116 inset. The card drew that small picture into a column of 45 % of
its width and centered it in the tall cell. The full-body `main-raw` render
exists for both characters and stayed unused.

## Decision

The `character` widget prefers `main-raw`, then `main`, `inset` and `avatar`.
It cuts the transparent border of the picture before it scales the picture. The
picture takes up to 55 % of the card width and 80 % of its height. The text
starts after the drawn picture, not after the reserved column.

## Consequences

The card shows the character instead of a headshot or a banner. The cut removes
empty pixels and gives the character the width the cell offers. The trim reads
every pixel of the render once per refresh, and the narrow text column
ellipsizes long guild names on small cells. The plugin needs the PNG decoder
for `main-raw`.
