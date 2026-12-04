# 0202: A scale for displays watched from far away

- Status: Accepted, implemented
- Date: 2026-12-04
- Amends: [ADR 0050](0050-physical-scaling-by-display-ppi.md) (points are physical on every panel)
- Related: [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) (the type scale), [ADR 0168](0168-a-header-band-per-display-type.md) (the status bar, renamed by [ADR 0195](0195-a-status-bar-above-or-below-the-grid.md)), issue #580

## Context

`ppi` converts points to pixels, so 16 pt is 5.6 mm on every panel
([ADR 0050](0050-physical-scaling-by-display-ppi.md)). That makes a page look
the same in the hand, but not on a wall. A 10.3″ E1003 watched from 3 m shows
5.6 mm text at about 6.5 arc minutes. The progress bar of
`prusalink/printer` is 0.22 of the text size, so it is about 1.2 mm high and
1.4 arc minutes thick. A full-page widget leaves most of its cell empty.

The physical point is right. The missing input is the distance between the
panel and the viewer. A panel that is farther away needs larger physical text,
padding and rules, not a different `ppi`.

## Decision

1. **An image display type may carry `scale`.** It is a factor from 0.5 to 8.
   The default is 1, which keeps every point physical. A text type rejects the
   key. The display type editor writes it, and the API carries it.

2. **`scale` multiplies every point length.** Text, padding, rule, divider,
   status bar height and the fixed widths in the status bar grow with it. `ppi`
   stays the true pixel density of the panel. The page grid keeps its cells;
   only what is inside them grows.

3. **The display type owns the factor.** The distance belongs to the mounting,
   and a panel type usually names one mounting. A per-device override is not
   part of this decision; it would make the render cache per device.

4. **The type scale of `sdk/design` is unchanged.** A label stays the same size
   in every widget of a page ([ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md)).
   A larger `scale` raises the page's base text, and the roles follow it.

5. **A bar keeps a floor relative to its cell.** `prusalink` draws the progress
   bar and the temperature gauges at least 2 % of the height they span. A tall
   cell therefore gets a visible bar, also at `scale: 1`.

6. **The 0.12 cap stays.** `text_size` is still capped at 0.12 of the display
   height. A factor above about 3.3 reaches the cap on an E1003. A page that
   needs more uses a larger cell or a smaller grid.

## Alternatives

- **Raise `ppi` to fake a different physical size.** `ppi` would no longer
  describe the panel. The status bar parts and the page editor would scale too, and
  the configuration would lie about the hardware. Rejected.
- **A `distance` key with an angular target.** It hides a reference distance
  and a readability angle in the code. The operator cannot see which text size
  results. `scale` is one number with a visible effect. Rejected for now.
- **Only `text_size` per page or cell.** It works today, but every page and
  variant repeats the value. The status bar and the padding do not follow.
  Rejected as the default solution.
- **Let the type scale follow the cell height.** That breaks the shared label
  size of [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) and
  makes neighbouring widgets disagree. Rejected.

## Consequences

- An E1003 example carries `scale: 2.5` for a wall display at about 3 m. At
  reading distance the operator uses 1.
- A page with many rows becomes denser than before when `scale` is large. Such
  a page needs a variant with fewer rows.
- `plugin.PageInfo.PPI` stays unchanged. A plugin that converts points itself
  with `Request.PtPx` ignores the scale, because the protocol carries no scale.
  The style's `text_px` remains the supported base.
- The status bar, the padding and the rules grow with the text, so the page
  keeps its proportions.
