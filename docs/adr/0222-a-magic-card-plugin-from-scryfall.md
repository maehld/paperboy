# 0222: A Magic card plugin from Scryfall

- Status: Accepted
- Date: 2026-12-11
- Related: [ADR 0221](0221-one-shared-dither-for-photographs.md), [ADR 0126](0126-a-schedule-event-for-plugin-demand.md), [ADR 0158](0158-plans-are-pages-refresh-windows-and-triggers.md), issue #708

## Context

Paperboy shows many data sources, but no collectible card. Magic has a large
card database and a stable public API. Scryfall offers every card as JSON with
its printed scan, no API key and no registration. The operator wants a random
card on a display, either the printed scan or a readable drawn card.

## Decision

1. **Scryfall is the source.** The plugin reads `/cards/random`,
   `/cards/search` and `/cards/:id`. The picture comes from the card's
   `image_uris`. A `base` key points the plugin at another address for tests.
2. **Cards or a curated search.** `mode: cards` picks one entry of a list of
   names or ids. `mode: random` asks Scryfall with `game:paper -is:funny` and
   the filters `formats`, `rarities`, `types` and `sets`. There is no free
   Scryfall query in the config.
3. **Two widgets with one config.** `card` draws the complete printed scan.
   `panel` draws a responsive card with name, mana cost, type line, rules text
   and power/toughness. The operator picks the widget; no automatic fallback.
4. **One pick per seed and language.** The rotation interval starts at local
   midnight. A list pick comes from a stable hash of the list, the interval and
   the seed. A random pick lives in the plugin state, so a restart keeps it.
   The language selects the print and joins the pick.
5. **Photographs are dithered.** The scan and the art use `render.Dither`
   ([ADR 0221](0221-one-shared-dither-for-photographs.md)), so the frame and the
   art keep their tones on four-level panels.
6. **No card in the repository.** The plugin downloads a card only at runtime
   and keeps it in memory. The repository ships no card and no art.

## Alternatives

- **MTGJSON or Gatherer:** rejected. They have no random endpoint and no
  stable JSON API for one card.
- **A free Scryfall query in the config:** rejected. A typo in the syntax fails
  at runtime, and the curated keys cover the usual choices.
- **One widget with a `layout` argument:** rejected. The two widgets have
  different minimum sizes and arguments, and the editor should show both.
- **Automatic choice by cell shape:** rejected. The operator names the widget,
  and a small cell should not silently change the look.
- **Cards stored as plugin blobs:** rejected. The licence allows a download,
  and Paperboy would duplicate a picture that Scryfall already serves.

## Consequences

- A card needs a reachable Scryfall API. A failed fetch marks the cell and
  never stops the other widgets of the page.
- A two-level panel loses the rules text of the scan. The `panel` widget is
  the right choice there.
- A random mode costs one request per seed and language and rotation, plus the
  pictures. The plugin sends at most ten requests per second.
- Entries in `cards` are English card names or Scryfall ids. A German print
  shows the printed name, but the search uses the English name.
- The scan and the art are copyrighted by Wizards of the Coast. Paperboy only
  downloads them; screenshots show placeholders.

## References

- Issue #708
- [ADR 0126](0126-a-schedule-event-for-plugin-demand.md), [ADR 0221](0221-one-shared-dither-for-photographs.md)
- Scryfall API: https://scryfall.com/docs/api
