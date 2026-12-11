# 0221: One shared dither for photographs

- Status: Accepted
- Date: 2026-12-11
- Amends: the dither alternative of [ADR 0105](0105-sixteen-gray-levels.md)
- Related: [ADR 0107](0107-plugin-builds-reach-installations.md), [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md), issue #706

## Context

ADR 0105 keeps dithering out of `Quantize`, so text and lines stay crisp.
Plugins that show photographs dither themselves. `pokedex`, `myskoda` and
`armory` each carry a copy of the same Floyd–Steinberg loop. The copies differ
in small details, and a new plugin must copy the loop again. `xkcd` shows line
art and calls `Quantize`.

## Decision

1. **`sdk/render` gets `Dither`.** `Dither(src, levels)` returns a paletted
   image like `Quantize`. It spreads the error of every pixel onto the
   palette's tones with Floyd–Steinberg. Transparent pixels count as white.
2. **The plugin chooses.** Photographs call `Dither`. Text and line art call
   `Quantize`. The shared page composition does not dither (ADR 0105).
3. **The algorithm stays.** The helper keeps the loop of the copies, so the
   pictures of `pokedex`, `myskoda` and `armory` do not change.
4. **Three plugins drop their copy.** `pokedex`, `myskoda` and `armory` call
   `render.Dither`. `xkcd` keeps `Quantize`.
5. **Every plugin version rises.** `sdk/render` is linked into every plugin
   (ADR 0107), although only three drawings change.

## Alternatives

- **Dither inside `Quantize`:** rejected. Text and line art lose their crisp
  edges (ADR 0105).
- **Keep the three copies:** rejected. They drift, and a fourth photograph
  plugin copies them again.
- **A serpentine scan:** rejected for this change. It spreads the error more
  evenly, but it changes three plugins' pictures without a request.
- **A separate internal package of the plugin module:** rejected. Plugins
  import `sdk/render`, not the plugin module.

## Consequences

- One dither serves every plugin. A new photograph plugin calls
  `render.Dither` and does not copy the loop.
- The pictures of `pokedex`, `myskoda` and `armory` stay as they are.
- A two-level panel still loses the text of a dithered photograph. The plugin
  decides whether it shows a photograph there.
- Every plugin needs a new version and a release, although most programs are
  identical.

## References

- Issue #706
- [ADR 0105](0105-sixteen-gray-levels.md), [ADR 0107](0107-plugin-builds-reach-installations.md), [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md)
