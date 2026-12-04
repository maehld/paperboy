# Spike: a content-first layout engine for image pages

- Branch: `592-layout-spike`
- Date: 2026-12-04
- Issue: [#592](https://github.com/maehld/paperboy/issues/592)
- Status: spike, not for `main` as it is
- Related: [ADR 0049](../adr/0049-plugin-widgets.md) (plugin widgets),
  [ADR 0034](../adr/0034-layout-primitives-and-typography.md) (no layout engine),
  [ADR 0128](../adr/0128-a-default-grid-per-display-type.md) (grid),
  [ADR 0168](../adr/0168-a-header-band-per-display-type.md) (status bar),
  [ADR 0195](../adr/0195-a-status-bar-above-or-below-the-grid.md)

## Question

Can an engine pack a page from its content and the widgets' declared sizes
better than hand-written `at`/`span` cells? The spike compares two packers,
shelf and treemap, on real pages. It also renders a hand-tuned fixed page as
the baseline of what the current language can do.

The longer goal is a page that describes **what** it shows, not **where**.
The engine decides how much room each widget gets on each display type.

## What the spike builds

- `server/internal/layout` – two pure packers with tests. Shelf builds rows.
  Treemap splits the page recursively. Both fill the grid without gaps.
- `server/cmd/layout-spike` – reads a page spec, asks a mock instance for the
  declared widget sizes, writes temporary pages and renders four views:
  today, fixed, shelf and treemap.
- `server/cmd/layout-spike/pages.yaml` – five real pages: `uebersicht`,
  `familie`, `auto`, `internet` and `wetter`.
- This document and the selected renders.

The command changes no shipped behavior. It writes only into the mock
instance.

## How the spike decides

A block names a widget, a shape, an optional minimum and an optional policy. The minimum is in
**text units**: characters across and lines down at the display's base text
size. The spike uses this budget:

| Display | ppi | 3 × 4 cell | base text | text units |
|---|---:|---|---:|---|
| Sticky | 236 | 400 × 210 | 52 px | 7 × 3.5 = 25 |
| e1001 | 125 | 400 × 219 | 28 px | 14 × 7 = 101 |
| e1003 | 227 | 936 × 664 | 50 px | 18 × 12.6 = 227 |

The same reference span is a quarter of the content on a Sticky and twice the
content on an e1003. A page cannot use one fixed set of spans for all three.

The engine keeps the blocks in page order. Required blocks always stay. It
drops optional blocks when their cell falls below the block's minimum. A
required block below its minimum drops the last optional block, so it can
grow.

The spike also tests a **policy**: `prioritize: content` asks for more data
(more rows), `prioritize: size` asks for a larger value (wider, fewer rows).
The spike uses it to choose a declared widget size. In a real system the
widget must receive the policy and choose its composition.

## Findings

### Shelf and treemap fit different page shapes

Shelf works for pages that are full-width rows: `wetter` and `auto`. It fails
on `uebersicht` and `familie`, because a tall widget next to two small ones
becomes one tall full-width row. The page then loses optional blocks.

On `uebersicht` with an e1001, shelf keeps two blocks and treemap keeps four.
Treemap reproduces the current 2 × 2 shape. Shelf stacks the weather and the
calendar across the full width.

| today | fixed | shelf | treemap |
|---|---|---|---|
| ![](../images/spikes/layout-engine/uebersicht-e1001-today.png) | ![](../images/spikes/layout-engine/uebersicht-e1001-fixed.png) | ![](../images/spikes/layout-engine/uebersicht-e1001-shelf.png) | ![](../images/spikes/layout-engine/uebersicht-e1001-treemap.png) |

`familie` shows the same. Shelf keeps two blocks and loses the departures.
Treemap keeps the calendar, the weather and the departures. That is close to
the base `familie` page.

| fixed | shelf | treemap |
|---|---|---|
| ![](../images/spikes/layout-engine/familie-e1001-fixed.png) | ![](../images/spikes/layout-engine/familie-e1001-shelf.png) | ![](../images/spikes/layout-engine/familie-e1001-treemap.png) |

On the e1003, shelf keeps four blocks as full-width rows. Treemap fills the
panel with a calendar on the left and the other blocks on the right. The
hand-tuned e1003 variant is still better, because it uses the width of the
panel.

| fixed | treemap |
|---|---|
| ![](../images/spikes/layout-engine/familie-e1003-fixed.png) | ![](../images/spikes/layout-engine/familie-e1003-treemap.png) |

**Treemap is the better default for mixed pages. Shelf is useful for a page
that is a stack of full-width bands.** A hybrid split tree could choose the
direction per group.

### A content budget decides better than a span

The same page on a Sticky and an e1001 cannot show the same blocks at the same
physical type. The spike drops optional blocks on the Sticky and keeps them on
the e1003. The engine uses a minimum in text units, not a pixel minimum.

The first run without a budget kept all seven `familie` blocks on the e1001
and cramped the calendar. With the budget, treemap keeps three blocks and
shelf two. The result is readable. The budget is the important part, not the
packer.

### The current language can fill a page, but with per-display work

The fixed baseline uses the current grid and a per-display `text_size`. On the
e1003, `uebersicht` with `text_size: 28` and `wetter` with `text_size: 24`
fill the panel. The `familie` e1003 variant fills it with seven cells.

| `wetter` e1003, fixed | `wetter` e1003, treemap |
|---|---|
| ![](../images/spikes/layout-engine/wetter-e1003-fixed.png) | ![](../images/spikes/layout-engine/wetter-e1003-treemap.png) |

The treemap uses the same composition at 16 pt. The page looks empty next to
the fixed version. A layout engine that keeps 16 pt does not fill a large
panel. The engine must choose one of three things: more content, a larger
type, or a larger minimum.

That is the limit of composition alone. The current language can do it, but
only with a variant and a `text_size` per display. That is the knob the spike
wants to remove.

### Some widgets do not use a large cell

`internet` stays empty on the e1003 in every view. The layout gives the two
status widgets and the WAN widget large cells. The widgets draw their content
in a small block at the top or center.

| today | fixed | treemap |
|---|---|---|
| ![](../images/spikes/layout-engine/internet-e1003-today.png) | ![](../images/spikes/layout-engine/internet-e1003-fixed.png) | ![](../images/spikes/layout-engine/internet-e1003-treemap.png) |

The engine can give this widget less room and another widget the rest. It
cannot make the widget draw more. This needs a density variant inside the
widget or a server-owned widget.

### The missing contract

The spike writes the minimum in the page spec. A real engine needs the widget
to declare it. The plugin already declares a minimum in pixels. That minimum
is not enough: a calendar needs lines and characters, not a fixed pixel size.

The likely contract is a set of **content levels** per widget. Each level
carries a minimum in text units and a policy. The engine picks a level that
fits. The widget draws that level, for example five agenda lines or a large
reading. This makes the `prioritize: content/size` idea real.

## Options

### A. A content-first engine with a widget contract

The page lists blocks in priority order with an optional minimum. The engine
packs them per display with a treemap or a split tree. The widget declares
content levels and receives one. The current grid stays as `layout: fixed`
for exact pages.

This keeps the plugin model and the drawing. It removes the per-display
variants for layout. It needs a protocol addition and changes in the widgets
that offer more than one density.

### B. Paperboy owns the widgets, plugins deliver data

The plugin sends structured content: values, lists, series and images.
Paperboy draws the widget with the design language. The layout engine then
knows the content and can choose more rows or a larger value exactly.

This is a large change. It reverses [ADR 0049](../adr/0049-plugin-widgets.md)
for the standard widgets. It loses the custom drawing of xkcd, the Pokédex
and the armory render unless those keep an image path. The old v1 model
([ADR 0024](../adr/0024-layouts-im-display-service.md)) failed for other reasons, but
the duplication of layout and data knowledge is real.

A hybrid is possible: standard content from the plugin, an optional custom
image for art. This is the only option that makes the content/size policy
fully effective inside a widget.

### C. The current grid plus a display scale

This is the open pull request [#581](https://github.com/maehld/paperboy/pull/581).
It makes every point longer for one display type. It fills the e1003 with a
larger copy of the same page. It does not decide which content to show, and
it does not fix the Sticky.

It is a useful zoom for a wall display. It is not a layout engine.

## Recommendation

Prototype option A before changing the parser or the editor. The spike shows
that the packer is the easy part. The content budget and the widget contract
decide the result.

The next step is a second spike or an ADR with three questions:

1. Which packer: treemap, split tree, or shelf with groups?
2. What does a widget declare: minimum text units, content levels, or both?
3. Where does the policy live: page, cell, or the widget's default?

Keep the fixed grid. It is the escape hatch for a page that needs an exact
look, and it keeps every existing page working.

## Open questions

- A treemap can produce an unexpected reading order. The spike keeps page
  order in the split, but a real engine needs a rule for every display.
- The status bar consumes a different share per display. The budget uses the
  content area, not the panel.
- Actions must survive a drop. A block with an action is required, or the
  engine hides the action with the block.
- A page with only wide blocks does not need a treemap. A hybrid should keep
  shelf rows for those pages.
- The mock answers no departures for the `familie` page stop. The empty
  departures cell is a data gap, not a layout result.
- The empty WAN panel on `internet` is a widget result, not a mock gap.

## Reproduce

Start the mock instance and copy the pages under test into it:

```sh
./scripts/screenshots.sh -serve -keep
cp -r /path/to/instance/config/pages /tmp/paperboy-screenshots-XXXX/instance/config/
cp -r /path/to/instance/config/displays /tmp/paperboy-screenshots-XXXX/instance/config/
```

Then run the command with the printed address and instance:

```sh
GOTOOLCHAIN=go1.27.0 go run ./server/cmd/layout-spike \
  -base http://127.0.0.1:PORT \
  -instance /tmp/paperboy-screenshots-XXXX/instance \
  -spec server/cmd/layout-spike/pages.yaml \
  -out /tmp/layout-spike
```

The command writes `report.html`, `report.md` and the PNGs. Open
`report.html` for the four views per display.
