# 0223: A runtime emoji fallback for the embedded fonts

- Status: Accepted
- Date: 2026-12-13
- Amends: the font choice of [ADR 0013](0013-truetype-schrift.md)
- Related: [ADR 0107](0107-plugin-builds-reach-installations.md), [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md), [ADR 0179](0179-pictograms-from-weather-icons.md), issue #713

## Context

The image pages draw with the embedded Go Regular and Go Bold fonts (ADR
0013). Those fonts have no emoji. An emoji in a calendar title becomes the
`.notdef` box and costs 0.75 em. The calendar passes iCal titles through
unchanged.

Noto Emoji is a monochrome outline font under the SIL OFL 1.1. The Go
rasterizer cannot draw colour emoji, and `font.Drawer` has no shaping. A ZWJ
sequence, a flag and a keycap need shaping or ligatures.

## Decision

1. **Noto Emoji as fallback.** `sdk/render` embeds Noto Emoji 3.002, Regular
   at weight 400. A rune is drawn with the Go face first and with the Noto face
   when the Go face lacks it.
2. **Clean before drawing.** `render.Clean` returns the text and whether it
   changed. `Text`, `TextAt`, `Measure` and `Ellipsize` call it before they
   measure or draw, so widths and pixels agree.
3. **Only emoji clusters change.** A cluster is emoji when it contains an
   Extended_Pictographic rune, a regional indicator, a modifier, a keycap or a
   tag. Other text stays, even without a glyph, so CJK and `✓` keep their box.
4. **One base stays.** A variation selector and a skin-tone modifier are
   dropped (`👍🏽` becomes `👍`). A ZWJ sequence, a keycap, a tag flag and a
   flag of two regional indicators are removed.
5. **Unsupported emoji go.** An emoji that neither face can draw is removed.
   The text is trimmed and spaces are collapsed, so no holes remain. Two words
   that the emoji separated get one space.
6. **The widget owns the empty text.** `Clean` can return an empty string. A
   widget decides what it shows then; the renderer draws nothing.
7. **The font is full, not a subset.** The full font costs about 0.9 MB per
   binary, about 0.6 MB per plugin program and about 10 MB across the 18
   programs in one zip. A subset saves about 0.1 MB and loses emoji without a
   new rule.
8. **Every plugin version rises.** `sdk/render` is linked into every plugin
   (ADR 0107).
9. **The download cap rises to 128 MiB.** The plugin zip grew past the old
   64 MiB cap, so a plugin download would fail the checksum after a truncated
   read. One file inside an archive stays capped at 32 MiB.

## Alternatives

- **Replace the house font.** Inter, Noto Sans and IBM Plex Sans have no emoji.
  The change would move every text width.
- **Keep the box.** Rejected: it hides the emoji and costs 0.75 em.
- **A whitelist.** Rejected: the calendar data is dynamic.
- **Shape with HarfBuzz.** Rejected: a new dependency and a C library for one
  font feature.
- **Clean text pages too.** Rejected for this change: text pages use the
  display charset, and a removal would shift the character grid.

## Consequences

- A calendar title with `☕` or `🎂` shows the emoji. A title with a family, a
  flag or a keycap loses that cluster. A skin-tone emoji loses its tone.
- 23 emoji from Unicode 16, 17 and 18 are missing from Noto Emoji 3.002. They
  disappear until the font is updated.
- A text with only unsupported emoji becomes empty. The widget decides the
  fallback.
- The font adds about 0.9 MB to the server and every plugin binary.
- `sdk/render/notoemoji-OFL.txt` carries the licence. The plugin zip and the
  container image ship it.
- The emoji ranges come from Unicode 18.0.0 `emoji-data.txt`
  (Extended_Pictographic). Update the table with the Unicode data.
- Protocol 12 does not change. Text pages do not change.

## References

- Issue #713
- [ADR 0013](0013-truetype-schrift.md), [ADR 0107](0107-plugin-builds-reach-installations.md), [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md)
