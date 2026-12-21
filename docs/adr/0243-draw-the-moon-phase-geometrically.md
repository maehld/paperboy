# 0243: Draw the moon phase geometrically

- Status: Accepted, implemented
- Date: 2026-12-21
- Supersedes: decision 2 of [ADR 0180](0180-the-moon-phase-is-computed-locally.md)
- Builds on: [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md)
- Answers: issue #826

## Context

ADR 0180 draws the moon phase with one of the 28 phase glyphs of Weather
Icons. The glyph shows only the lit part as a solid shape. The dark side is
invisible, so a crescent floats without a disc. The glyph is also trimmed to
its ink and centred in its box, which does not align the lit part to a disc.

The phase computation already gives a continuous phase. A geometric disc can
follow that phase exactly and show the dark side on the same disc.

## Decision

1. **The disc is computed.** A circle forms the disc. The terminator is the
   projected ellipse of the phase circle, with its signed terminator position
   from `cos(2π·phase)`. Waxing phases light the right side, waning phases the
   left side.
2. **Gray carries the dark side.** On panels with at least four gray levels the
   whole disc fills with `render.LightGray` and the lit part draws black. On a
   one-bit panel the dark side stays white.
3. **A one-bit panel gets an outline.** Panels with gray levels show the dark
   side as a gray area without an outline. A one-bit panel draws a black
   outline of at least one pixel around the whole disc. The width grows with
   the disc diameter.
4. **The group is centred.** Disc and text column form one group centred in
   the cell. The text column takes its natural width up to the remaining space.
   A narrow cell shrinks the name, and a narrow or short cell drops the event
   line as before.
5. **The phase names and the event line stay.** The eight names, the
   illuminated share, the next main phase and the synodic month calculation do
   not change. The moon still shows no moonrise or moonset.
6. **The 28 moon glyphs leave the icon cache.** The weather plugin keeps
   Weather Icons for its weather pictograms only.

## Alternatives

- **Keep the 28 glyphs and place the full disc behind them.** Rejected. The
  trimmed glyphs do not share one frame, and 28 steps look visibly coarser than
  the continuous phase.
- **Outline on every panel.** Rejected. The gray dark side already closes the
  disc on the four-level and sixteen-level panels.
- **Dither or hatch the dark side on one bit.** Rejected. A solid outline is
  cleaner and matches the sun chart's preference for simple fills.

## Consequences

- The moon shows an exact phase shape on 1-bit, 4-level and 16-level panels.
- The widget no longer depends on the moon glyphs of Weather Icons.
- The layout centers the whole group, so a wide cell loses the lopsided empty
  space to the right of the text.
- The plugin draws the disc itself. The shared render package gains no new API,
  so other plugins keep their versions.
