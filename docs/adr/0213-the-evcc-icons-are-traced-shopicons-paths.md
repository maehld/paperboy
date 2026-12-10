# 0213: The evcc icons are traced Shopicons paths

- Status: Accepted, implemented
- Amended by: [ADR 0219](0219-the-battery-icon-is-a-shopicons-pictogram.md)
- Date: 2026-12-09
- Builds on: [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) (the design language), [ADR 0166](0166-a-shared-battery-gauge.md) (the battery gauge), [ADR 0105](0105-sixteen-gray-levels.md) (gray levels), [ADR 0107](0107-plugin-builds-reach-installations.md) (plugin versions)
- Amends: point 4 of [ADR 0145](0145-a-period-and-a-balance-in-the-evcc-plugin.md) (the flow's line icons)
- Answers: issue #669

## Context

The flow and balance widgets share one icon set. The hand-drawn pictograms were
unclear at 20 to 40 pixels. The car read as a blob, and the pylon turned into a
grid of lines.

evcc's own UI uses the **Shopicons** set from H2D2 (Apache-2.0). The package
ships 48 × 48 filled SVG paths and 96-pixel PNGs. The paths give the wanted
look, but a plugin cannot parse SVG at 20 pixels:

- A runtime SVG rasterizer needs a new dependency and an ADR. Its antialiased
  output also needs a threshold for the 1-bit palette.
- A 96-pixel PNG scaled down by a majority filter loses thin strokes. The
  20-pixel icons break into dots.
- A font is not available for the set. Material Icons has no pylon and differs
  from the evcc look.

The e-paper palette has 2, 4 or 16 gray levels. Partial coverage can become a
gray tone on a gray panel, so the icon edges can be smooth.

## Decision

1. The flow and balance draw the Shopicons glyphs `Sun`, `PowerSupply`, `Home`,
   `Car1`, `BatteryHalf` and the filled `Lightning` for the hub.
2. `scripts/shopicons` downloads the pinned package, checks its SHA-256 and
   parses the six SVGs at build time. It resolves paths, arcs, rectangles and
   matrix transforms into absolute `M`/`L`/`Q`/`C`/`Z` commands and writes
   `plugins/cmd/evcc/icons_gen.go`. The generated file is committed. The script
   copies the Apache-2.0 license and a README.
3. At runtime `drawFlowIcon` scales a path into the icon box and fills it with
   `golang.org/x/image/vector`. That package is part of the existing `x/image`
   dependency, so no new module arrives.
4. The fill coverage maps to the palette. A pixel with partial coverage becomes
   a gray tone on a 4- or 16-level panel. On a 1-bit panel it is black above
   50 % coverage. The darkest tone is the card's ink, so an idle card dims its
   whole icon.
5. The shared battery gauge stays ([ADR 0166](0166-a-shared-battery-gauge.md)).
   A static battery glyph, in the balance and in a period flow, comes from
   Shopicons.
6. The icon box grows: the flow uses 0.72 of the inner card height and the
   balance 0.66 of its row height, capped at 2.1 times the label size.

## Alternatives

- **Keep the hand-drawn vectors.** Rejected: the shapes are less clear than the
  source set, and the car did not read at 20 pixels.
- **Embed the 96-pixel PNGs and use `render.Mask`.** Rejected: the majority
  downscale breaks thin lines. The 20-pixel preview was pixelated.
- **Parse and rasterize SVG at runtime.** Rejected: a new dependency and a
  threshold step, for six icons.
- **Use a Material Icons font.** Rejected: the set has no pylon and is not the
  set evcc uses. A font subset is another asset and build step.
- **Pre-render masks at a few fixed sizes.** Rejected: the widgets scale
  continuously. A vector fill is sharp at every size.

## Consequences

- The icons match the evcc look and stay sharp from 20 to 60 pixels.
- The edges use the panel's gray levels. A 1-bit panel keeps black and white.
- The plugin embeds about 23 KB of generated path data. The build tool runs
  only when the icons change and needs network access to the pinned package.
  CI builds the tool and checks its formatting, so it cannot rot.
- The Apache-2.0 license lives in `plugins/cmd/evcc/icons/LICENSE`. The
  generated file and the README name the source, version and mapping.
- The evcc plugin version rises. `sdk/` does not change.
- A larger Shopicons source or another icon needs a new mapping entry and a
  regeneration.

## References

- Issue #669
- [ADR 0166](0166-a-shared-battery-gauge.md), [ADR 0105](0105-sixteen-gray-levels.md), [ADR 0107](0107-plugin-builds-reach-installations.md)
