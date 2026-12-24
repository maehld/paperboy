# armory plugin

A World of Warcraft character from [Blizzard's profile API](https://develop.battle.net/documentation/world-of-warcraft/profile-apis)
and [Raider.IO](https://raider.io/api). Blizzard answers the profile, the
render picture and the equipment; Raider.IO answers the Mythic+ score and the
raid progress ([ADR 0181](../adr/0181-a-characters-picture-from-two-apis.md)).

## Screenshots

The example page `wow` with the character, the score and the raid progress:

![The character page](../images/plugins/armory/page-wow.png)

![The character card in a landscape cell](../images/plugins/armory/character.png)

![The character card stacked in a tall cell](../images/plugins/armory/character-3x8.png)

![The character render](../images/plugins/armory/portrait.png)

![The character stats](../images/plugins/armory/stats.png)

![The Mythic+ widget](../images/plugins/armory/mythic.png)

![The raid widget](../images/plugins/armory/raid.png)

The example page `wow-ausruestung` with the equipped items:

![The equipment page](../images/plugins/armory/page-wow-ausruestung.png)

![The equipment list](../images/plugins/armory/gear.png)

The render in the pictures is a placeholder that the screenshot generator
draws. The repository ships no artwork of Blizzard Entertainment.

## Configuration

| Key | Description |
|---|---|
| `region` | The game region: `us`, `eu`, `kr` or `tw`, default `eu` |
| `characters` | The characters, as `Name@realm`; a bare name for a ruleset without realms |
| `client_id`, `client_secret` | Blizzard credentials; without them only Raider.IO answers |
| `namespace` | The profile namespace, default `profile-<region>` |
| `base` | Another Raider.IO address |
| `api_base` | Another Blizzard API address; default the region's host |
| `oauth_base` | Another Battle.net OAuth address |
| `refresh` | How long a character's data stays fresh, default `30m`, at least `1m` |

The first configured character is the default of every widget. A widget names
another one with its `character` argument, which also accepts a full
`Name@realm`. One page can therefore show several characters:

```yaml
# config/plugins/armory.yaml
version: v1.1.30
config:
  region: eu
  characters: [Thrall@frostwolf, Jaina@proudmoore]
  client_id: "…"
  client_secret: "…"
```

```yaml
# config/pages/wow.yaml
title: Wow
kind: image
layout:
  split: row
  ratio: 0.5
  first: { widget: armory/character, args: { character: Thrall@frostwolf } }
  second:
    split: column
    ratio: 0.5
    first: { widget: armory/mythic, args: { character: Jaina@proudmoore } }
    second: { widget: paperboy/blank }
```

The realm is the realm's slug: lowercase, with hyphens instead of spaces. A
realm only appears in the address of a retail character; leave it empty for a
ruleset that has no realms.

**Credentials:** create a client at [develop.battle.net](https://develop.battle.net/access/clients)
and put its id and secret into the plugin's config. Paperboy passes the
configuration to the program, so the secret lives in `paperboy.yaml` in clear
text. The file is excluded from git.

**Demand:** a character is fetched when a display needs the page, and again
after `refresh`. The plugin caches per character, so several widgets of one
page cost two requests.

## Widget `character`

The card shows the render and the profile: name, level, class,
specialization, guild, and the item level as the large value. The achievement
points and the last login follow when the cell has room.

In a landscape cell the render sits on the left and the text beside it. In a
tall cell the render sits above the text, and the text uses the full width
below it. The render takes up to 55 % of a tall cell's height. In a landscape
cell it takes up to 55 % of the width and 80 % of the height.

The plugin takes the full-body render and cuts its transparent border. The text
starts after the drawn picture. The render keeps its proportions and is reduced
to the gray levels of the display with error diffusion. Without Blizzard
credentials the card shows the text without a picture.

The card needs an inner drawing area of at least 160 × 120 px after the
padding. Below that the render is no longer a picture, whatever the text scale:
a cell at 3.28 needs about 190 × 150 px. A smaller inner area answers
`ErrTooSmall`. The text keeps a body-relative column of its own: a narrow inner
area shows the render alone and drops the text without shrinking it. Without a
render the card draws the text block, so the inner area must still hold it.

## Widget `portrait`

The character render alone, scaled into the cell and keeping its proportions.
The plugin uses the same trimmed full-body picture as the `character` card.
Without a render the widget shows "Kein Bild" or "No render" instead of an
empty cell.

The portrait needs an inner drawing area of at least 80 × 80 px after the
padding. Below that the render is no longer a picture, whatever the text scale.
A smaller inner area answers `ErrTooSmall`.

## Widget `stats`

The text block of the `character` card in its own cell. It shows the name,
level, class, specialization, guild, and the item level as the large value. The
achievement points and the last login follow when the cell has room. The cell
needs room below the name and meta lines for the item level. Use it below a
`portrait` widget to give the picture and the text a cell each.

The text shrinks to the smallest drawn text instead of rejecting a cell because
the text scale is large. A cell that cannot show even the name answers
`ErrTooSmall`.

## Widget `mythic`

The season score as the large value, with the best run below it. Without a
score the widget shows a dash and "no score".

## Widget `raid`

One row per running raid of the current expansion. The main tier comes first.
A row shows the raid's name and the highest difficulty with at least one kill,
e.g. `8/8 H`. Without a kill the row shows the normal difficulty. A tier that
ended or has not started yet stays out. Raider.IO's static data names the
raids. A short cell shows the raids that fit.

## Widget `gear`

The equipped items, in the order of the slots: the slot, the rarity and the
origin above, the item's name and item level below. A wide cell uses two
columns; a narrow cell one.

The origin comes from the item's `context`: raid normal, heroic or mythic,
dungeon, Mythic+ or a crafted item. The rarity is the API's own name, so it
follows the language of the display.

The upgrade step ("Myth 4/6") is not part of the answer; the plugin shows it
not ([ADR 0181](../adr/0181-a-characters-picture-from-two-apis.md)).

Args: `count` limits the number of slots, default 10.

## Values

A text page reads these values ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md),
[0120](../adr/0120-arguments-for-values.md)). Every value takes the argument
`character`.

| Value | Type | Precision | Meaning |
|---|---|---|---|
| `name` | text | | the character's name |
| `level` | number | 0 | level |
| `class` | text | | class |
| `spec` | text | | active specialization |
| `guild` | text | | guild, empty without one |
| `item-level` | number | 0 | equipped item level |
| `achievements` | number | 0 | achievement points |
| `mythic-score` | number | 0 | Mythic+ score of the season |
| `raid-progress` | text | | summed over the running raids, e.g. `9/10 H` |
| `last-login` | timestamp | | last logout |

## Attribution

World of Warcraft and the character renders belong to Blizzard Entertainment.
The plugin fetches them at runtime for a private display and ships nothing.
Raider.IO provides its API for non-commercial use and asks for a link back.
