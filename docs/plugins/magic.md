# magic plugin

Magic: The Gathering cards from [Scryfall](https://scryfall.com/docs/api), no
API key needed.

## Screenshots

The example page `magic` with the printed scan and the drawn panel:

![The Magic page](../images/plugins/magic/page-magic.png)

![The printed card](../images/plugins/magic/card.png)

![The drawn panel](../images/plugins/magic/panel.png)

The pictures above are drawn by the screenshot generator. The repository ships
no card and no card art.

## Configuration

| Key | Description |
|---|---|
| `mode` | `cards` picks from the list, `random` asks Scryfall; default `cards` with a list, else `random` |
| `cards` | English card names or Scryfall ids, one is picked at random |
| `rotate` | How often the card changes, default `24h`, at least `1h`; aligned to local midnight |
| `formats` | Random mode: only cards legal in these formats, e.g. `[modern, commander]` |
| `rarities` | Random mode: only cards of these rarities: `common`, `uncommon`, `rare`, `mythic` |
| `types` | Random mode: only cards of these types, e.g. `[creature, instant]` |
| `sets` | Random mode: only cards from these set codes, e.g. `[rix, fdn]` |
| `base` | Another Scryfall address |

The random mode leaves out Un-sets. It asks Scryfall with `game:paper -is:funny`
and the selected filters.

**Demand:** The plugin sends no request in the background. It fetches only when
a display needs a page with the widget. A page that no display shows costs no
request.

## Pick and rotation

Every `seed` and every language gets its own card. Without a seed all uses share
one pick.

- `cards` picks an entry with a stable hash of the list, the rotation interval
  and the seed. A restart keeps the pick, and German and English pages pick the
  same entry.
- `random` stores the picked card id in the plugin state. A restart keeps the
  card until the rotation interval ends.
- In German the query asks for German prints. A card without a German print
  falls back to English, and so does an unknown language.

The card changes at local midnight when `rotate` is `24h`. The plugin asks
Scryfall at most ten times per second.

The plugin keeps one small copy of each card and picture in memory. The copy
is at most as large as the box that the cells of the current request span
together. It never exceeds the download. A later request with a larger cell
fetches the picture again. One rotation keeps its own cards and pictures; the
next rotation drops them. A restart fetches them again. Paperboy draws a magic
cell once per rotation and reuses the image until the next rotation. A rest of
less than one minute becomes one minute, so the old card can stay up to a
minute into the next rotation. The plugin reports the exact rotation slot end
as `next_change` ([ADR 0265](../adr/0265-plugin-change-hints-bound-the-device-sleep.md)),
so a device wakes when the card can first differ.

## Widget `card`

The complete printed scan for image displays. It keeps the card's 63:88 shape,
fits it into the cell and dithers it. A two-level panel loses the rules text, so
use the `panel` widget there.

Arguments:

| Key | Description |
|---|---|
| `seed` | Any label, e.g. the name of a device; every seed picks its own card |

## Widget `panel`

A drawn card for image displays: name, mana cost, type line, rules text and
power/toughness. The art goes left in a wide cell and above the text in a
square or tall cell. A cell too small for a readable card reports `ErrTooSmall`.

Arguments:

| Key | Description |
|---|---|
| `seed` | Any label, e.g. the name of a device; every seed picks its own card |
| `art` | Draw the card art when the cell has room, default `true` |
| `flavor` | Draw the flavor text when the cell has room, default `true` |

## Licence

Magic: The Gathering and its card images belong to Wizards of the Coast. The
plugin downloads a card only at runtime and never stores it on disk. Paperboy
ships no card and no art. Scryfall offers the data for fan and community use;
respect both policies when you publish screenshots or pages.

## Decisions

[ADR 0222](../adr/0222-a-magic-card-plugin-from-scryfall.md) (source, widgets
and licence handling), [ADR 0221](../adr/0221-one-shared-dither-for-photographs.md)
(the dither of the photograph).
