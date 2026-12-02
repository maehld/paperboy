# 0194: The armory card splits into portrait and stats

- Status: Accepted, implemented
- Date: 2026-12-02
- Builds on: ADR 0181 (a World of Warcraft character from two APIs), ADR 0193
  (the armory card shows the full-body render)
- Answers: issue #548

## Context

In a tall cell the `character` card keeps the render on the left and the text
beside it. The narrow text column ellipsizes the guild and the details, and the
render cannot use the height of the cell. An operator wants a portrait layout
with the full-body picture above the profile.

## Decision

The plugin keeps the combined `character` card and adds two widgets. `portrait`
draws only the character render, and `stats` draws only the text block of the
card. Both widgets take the same `character` argument as the other widgets.

A `character` card in a tall cell stacks the render above the text. The render
takes up to 55 % of the cell height, and the text uses the full width below it.
A landscape cell keeps the side-by-side layout. The text block moves into a
reusable function that takes the target rectangle and an explicit design scale.
The combined card and the `stats` widget share that function.

`portrait` scales the same trimmed `main-raw` render into its cell and keeps
the aspect ratio. Without a render it shows a notice ("Kein Bild" or "No
render") instead of an empty cell. `stats` shows the name, level, class,
specialization, guild and the item level hero. The achievement points and the
last login follow when the cell has room.

## Consequences

An operator can place `portrait` above `stats` and give the picture and the
text a cell each. The combined `character` card stays for landscape pages, and
its layout in a landscape cell does not change. The picture and the text come
from the same character data, so a page with both widgets still costs one
fetch.

The plugin has two more widgets and two more size declarations. The `stats`
widget declares 200 × 160 as its smallest cell, so the item level hero fits
below the name and meta lines. It has no very short size. The card's text
function now receives a scale from its caller. The stacked card and the `stats`
widget can therefore size the hero for the space the text gets. The
documentation and the screenshots show the split. The plugin version rises to
1.1.0.
