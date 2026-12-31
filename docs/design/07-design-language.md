[← Design documents](README.md) · [Paperboy](../../README.md)

# Design language

The design language is the shared look of plugin widgets. It lives in
[`sdk/design`](../../sdk/design) on top of `sdk/render`
([ADR 0151](../adr/0151-a-shared-design-language-for-plugin-widgets.md)). A
plugin still owns its layout and can paint anything itself. The components
remove repeated work and keep the sizes on one scale.

![The components in four gray levels](../images/design/components.png)

`scripts/design-preview.sh` renders this gallery. It also writes the variant
for the two-level panels:

![The components in one bit](../images/design/components-1bit.png)

## The type scale

`design.NewScale(base, cellHeight)` builds the roles from the layout's
`body_px` ([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).
`NewScale` caps only `Hero` by the cell height.

| Role | Factor | Use |
|---|---|---|
| `Tiny` | 0.55 | dense list metadata, "2 h ago", a very short tile label |
| `Micro` | 0.70 | axis ticks, footnotes, "since 14:20", a short tile label |
| `Detail` | 0.85 | details, a tall tile label |
| `Body` | 1.00 | list rows, normal text |
| `Title` | 1.25 | widget title, tile value |
| `Hero` | 2.40–2.80 | the one large value |

The roles mostly follow the page, not the cell height. One helper follows the
cell: a tile label shrinks from `Detail` to `Micro` or `Tiny`. The display type
sets the list row role. A tile value never exceeds its role in the display's
text scale. It stays above 1.1 times its label; the label shrinks before it
drops. The hero rule is the starting size of a prominent value. The value may
grow while every other element stays complete. The delta, the age and the band
keep their role size; the smiley and the arrow follow the value. The value
never exceeds the hero's share of the cell
([ADR 0210](../adr/0210-a-prominent-value-grows-with-its-cell.md)). A page does
not set a widget font size. A plugin that ignores the scale can still use
`render.Text` directly. A chart is another exception: `DrawTrend` caps its
title row at 0.16 of the cell height and its axis at 0.7 of that title. A short
cell keeps room for the plot, a tall cell keeps the scale
([ADR 0160](../adr/0160-a-trend-chart-reads-in-a-short-cell.md)).

The plot reserves the ascent of the top value label above its top edge. The
title and the axis therefore never overlap. A chart drops the legend, then the
time ticks, then the value labels, then the title. Each drop gives the plot
more room; below 20 × 20 px the chart gives up
([ADR 0204](../adr/0204-the-hero-and-the-chart-yield-optional-chrome.md)).

`Tiny` is the second line of a dense list, such as an age, an author or a feed
name ([ADR 0152](../adr/0152-a-tiny-role-for-dense-lists.md)). It also carries
a tile label on a very short tile, such as the Sticky site tiles. It is not for
a chart annotation.

The display type sets the row role of its lists
([ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)).
`row_density` counts list rows per 100 base pixels, 4 by default and 2 to 12.
`column_density` counts characters per 100 base pixels, 6 by default and 2 to
20. Base pixels are `text_scale × 16`, capped at 0.12 of the height. The server
resolves one row role per display type:

```text
targetPitch = 100 × effective text scale / row_density
targetWidth = 100 × effective text scale / column_density
```

It takes the largest of `Body`, `Micro` and `Tiny` whose width and row pitch
stay within both, and falls back to `Tiny`. The layout carries the role in
pixels as `row_px`. Every list on one display type uses that role. The cell
only fits rows: a narrow cell truncates a title, and a short cell shows fewer
rows. A cell too short for one row answers `ErrTooSmall`. A page and a widget
cannot set the density; a page style still carries only `divider`. `FitRows`
fits rows into a height at that role. The shipped lists ask for the rows that
fit, not for a count. `PlaceRows` distributes the rows. Many rows share the
cell height. A block with fewer rows keeps its natural pitch and centers. The
agenda, the birthdays and the departures use these helpers
([ADR 0205](../adr/0205-fill-agenda-and-departures-from-the-cell.md),
[ADR 0207](../adr/0207-compact-list-rows-and-value-first-tiles.md)). A list
row uses the role of its display type, not the height of its cell.

`Rows` draws a whole list from `Row` values. It owns the header, the row
fitting, the columns, the dividers and the truncation. The hierarchy is fixed.
A group heading uses `Detail`, capped at the row role, and is bold. The primary
line uses the row role. The meta, summary, note and right detail use `Tiny`.
The lead and the right column use the row role. With `LeadBadge`, the lead
draws as the shared filled rounded badge at the row role. A title ends with an
ellipsis at the row role. A list that does not set `Fixed` shrinks the title to
`Micro`
first; the detail and the note drop before the title is shortened. `RowOptions`
carries the header, the rule, the row role, a row limit and the rule mode.
The plugin passes `layout.row_px` as the role, so a cell cannot choose its own.
The limit caps the entries. The list lays out the entries it shows. A hidden
row does not force a size. The limit adds no row count and no text size.
`Rows` returns the
number of rows drawn; the plugin reports the rest as `+N more`. A plugin that
owns its layout, such as the day groups of the agenda, draws one row with
`DrawRow` and one measured `RowStyle` ([ADR 0214](../adr/0214-one-shared-list-row.md)).
A list that drops optional content before it shortens the text sets `Fixed`;
then the role stays and a long title ends with an ellipsis. The lead and the
right columns keep their measured width while the primary line keeps three row
heights.
A header uses `Detail` bold. A muted row uses the secondary ink; on a one-bit
panel it strikes the title, also on a group heading. A rule of zero draws one
pixel; `RuleNone` removes the dividers. The natural row pitch is 1.5 × the row
role plus the rule, so the next divider clears the descenders
([ADR 0268](../adr/0268-a-list-rule-clears-the-descenders.md)). The meta line
stays with its title. A row with meta lines keeps air of 0.2 × the row role
below the last one, also without a divider
([ADR 0220](../adr/0220-a-list-row-keeps-its-meta-line-with-its-title.md)).

## Text and emoji

The proportional faces are Go Regular and Go Bold. A rune without a glyph in
the Go face is drawn with the embedded Noto Emoji face
([ADR 0223](../adr/0223-a-runtime-emoji-fallback.md)). The emoji face is
monochrome. It has no shaping.

`render.Clean` removes emoji that no face can draw. One base rune stays. A
variation selector and a skin-tone modifier are dropped. A ZWJ sequence, a
keycap, a tag flag and a flag of two regional indicators are removed. Other
text stays, even without a glyph.

`Text`, `TextAt`, `Measure` and `Ellipsize` clean before they measure or draw.
A width therefore always matches the pixels. A widget decides what an empty
string shows. The renderer draws nothing.

## Tokens and thresholds

The layout is logical (ADR 0208). A threshold that scales with the type follows
`Scale.Body`, so the same logical cell chooses the same branch at 100 % and
200 %. A panel-relative value follows the cell size, and a count limit stays a
count. A measured value comes from the drawing's own rows, columns or plot. A
value that only keeps ink visible stays a deliberate token. The table names the
absolute values of the audit and their class.

| Value | Class | Why |
|---|---|---|
| `render.MinSize` (6 px) | readability floor | The smallest text that the renderer draws. It can end a layout when no role fits; it is not a scale-relative threshold. |
| Raster pixel floor (armory 160 × 120 and 80 × 80 px of inner area) | deliberate pixel floor | A raster image needs a fixed size where it still reads. The text scale does not change it; the floor applies after the padding. |
| `evcc/flow` floor (cards, hub, links, card line, charger rows) | panel-relative | The graphic scale sizes the diagram, so the floor is a pixel measure of its own geometry, not a body share. A cell below it cannot hold the cards, the hub, a card line or a charger row. |
| `evcc/balance` floor (header, total, row boxes, widest label) | measured | The table is text. Its height holds the header, the total and one row box per row at `render.MinSize` plus the rules. Its width holds the icon, the widest label, its value and the gaps at that floor. |
| `row_density` and `column_density` | display property | They state the list density of a display type in rows or characters per 100 base pixels. They are not a cell threshold ([ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)). |
| `rowMetaAirShare` (0.2 × the row role, at least 1 px) | scale-relative | The air below the last meta line keeps the gray group with its title and off the next entry ([ADR 0220](../adr/0220-a-list-row-keeps-its-meta-line-with-its-title.md)). |
| `RowLead` (1.5 × the row role, plus the rule) | scale-relative | The natural row pitch keeps the descenders of the title and the meta lines clear of the next divider ([ADR 0268](../adr/0268-a-list-rule-clears-the-descenders.md)). |
| `Pen.Hairline` (1 px), `Pen.Frame` (2 × `Rule`) | deliberate token | The line tokens of ADR 0208. The page rule sets the width, not the cell. |
| Ring minimum (3.5 × `Body`) | scale-relative | 56 px at a body of 16 px and 112 px at 32 px. `MinRingDiameter` rounds the same share up for space reservations. |
| Ring wall and thickness minimums (2 and 4 px) | deliberate token | The wall inset and the thickness stay visible. Below an opening of four pixels the ring returns false. |
| `prusalink` progress cell minimum (130 × 90 px) | deliberate token | The ring is a graphic, so the cell minimum stays fixed pixels; a larger text scale does not raise it. |
| `flight` radar minimum (4 × `Body`) | scale-relative | 64 px at a body of 16 px and 128 px at 32 px. The radar needs this inner side for its rings and labels. |
| Values tile minimum width (4.5 × `Body`) | scale-relative | 72 px at a body of 16 px and 144 px at 32 px. The `Detail × 3.2` part follows the type scale too. |
| Values tile insets (2 and 1 px) | deliberate token | The inset otherwise follows the text. The floor keeps the label off the divider. |
| Tile floor (80 × 32 px stacked, 80 × 24 px row) | deliberate token | The `unifi` status and wan widgets hold a label and a value at `render.MinSize` inside these page pixels. A larger `text_scale` does not raise the floor. |
| `unifi` value column (`max(2 × render.MinSize, 0.75 × Body)`) | scale-relative | 12 px at a body of 16 px. Two glyphs at `render.MinSize` are the readability floor of the large value. |
| `valuesTileLimit` (8) | count limit | A number of facts, not a pixel value. |
| `heroFitFloor` (0.65) | relative factor | A share of the hero roles, so it follows the type scale. |
| `heroShare` (0.42) | panel-relative | The cap of a grown prominent value by the cell height. |
| Badge (0.28 × role horizontal padding, role line height, radius = height / 3 at least 2 px) | scale-relative | The badge text uses its role (`max(Body, 0.55 × Hero)` in a hero, the row role in a list); its padding, height and radius follow that role. The radius floor keeps the corner round at a tiny size. |
| Hero meter minimum (4 px), detail gap (0.12 × `Detail`, at least 1 px) | deliberate token | A shorter meter would disappear under the hero text. The detail gap floor keeps one pixel. |
| `trendTitleShare`, `trendAxisShare`, `trendAxisOverhang` | relative factors | Shares of the cell height and the role size. |
| Trend title minimum (2.5 × `Body`, 40 px) | scale-relative | 40 px at a body of 16 px and 80 px at 32 px. The label keeps a readable column beside a value or a legend. |
| Trend axis gutter (0.375 × `Body`, 6 px) | scale-relative | 6 px at a body of 16 px and 12 px at 32 px. It keeps the value labels off the plot. |
| Trend tick gap (0.27 × axis, at least 3 px) | scale-relative | 3 px at a body of 16 px and 6 px at 32 px. The floor keeps the tick marks visible. |
| Trend title-plot gap (2 px) | deliberate token | A fixed separation below the title row keeps the plot off the title. |
| Trend minimum plot (20 × 20 px) | deliberate token | Below it the chart has no readable plot and returns false. |
| Sun chart minimum (2 × `Body` wide, 0.75 × `Body` high) | scale-relative | 32 × 12 px at a body of 16 px and 64 × 24 px at 32 px. The sun gates on the curve below its header, not on the outer plot. |
| Sun horizon share (0.55) and header share (0.18) | panel-relative | The horizon sits at 55 % of the curve span. The header takes at most 18 % of the cell height and never falls below `render.MinSize`. |
| Sun marker reserve (`sunH` + gap at each end, gap 1 px to h/8, glyph floor 8 px) | scale-relative | The available height chooses the largest marker from the desired height down to 8 px. The sun sits above the day curve and the moon below the night curve, outside the fill. |
| Sun row steps on one bit (4 and 2 px) | deliberate token | The day fill draws one black row every four pixels and the night fill every two. |
| Gap minimum (2 px) | deliberate token | The gap follows 0.18 × the text size. The floor keeps two parts apart at a tiny size. |
| Trend search steps (4 and 3 px), label padding minimum (1 px), mark dot minimum (2 px) | deliberate token | The steps and the dot follow the text size and the plot height. The floors keep them visible. |
| Trend minimum line and bar (1 and 2 px) | deliberate token | A thinner line or bar would vanish. The bar keeps two pixels so a rise still reads. |
| `plot.Dy()/80` mark dot | panel-relative | The dot grows with the plot height. |
| Meter minimum (4 × 3 px), missing slash minimum (2 px) | deliberate token | A meter below 4 × 3 px has no wall. The slash keeps two pixels so it reads. |
| Meter target tick (wall + 1 px thick, 1 px white gap on each side inside the bar) | deliberate token | The tick stays inside the bar. The gap keeps it visible over the fill. |
| Charge bar height in evcc and myskoda (0.22 × cell height, at least 0.3 × `Body` and 4 px) | panel-relative | The bar takes a visible share of a large cell and keeps a minimum for tiny cells. |
| Arrow stroke minimum (2 px) | deliberate token | A thinner stroke would vanish at a small arrow size. |
| One-pixel cell and row floor (1 px) | deliberate token | A zero-width cell or row has no drawing. `FitRows` returns zero rows; the drawing components return false. |
| `Graphic.Border` minimum (1 px) | deliberate token | The graphic scale sets the stroke width. A stroke never vanishes. |
| Dexcom graph minimum (60 × 40 px) and plot (20 × 20 px) | deliberate token | The chart is a graphic and keeps the former absolute minimum at every text scale ([ADR 0206](../adr/0206-scale-a-diagram-with-a-graphic-scale.md)). |
| Dexcom AGP minimum (200 × 110 px) and plot (60 × 40 px) | deliberate token | The profile is a graphic; the title and the labels shrink to `render.MinSize` before the plot loses its room ([ADR 0206](../adr/0206-scale-a-diagram-with-a-graphic-scale.md)). |
| Dexcom ranges minimum (160 × 36 px) and bar room (12 px) | deliberate token | The bar is a graphic; the legend shrinks and then drops before the bar ([ADR 0206](../adr/0206-scale-a-diagram-with-a-graphic-scale.md)). |
| QR module minimum (2 px) and quiet zone (4 modules) | deliberate token | The code keeps readable modules; the caption drops before the module falls below two pixels ([ADR 0290](../adr/0290-a-qr-code-plugin.md)). |

## The graphic scale

A diagram needs a geometric scale next to the type scale.
`design.NewGraphic(cell, design.Canvas{Width: 800, Height: 240})` returns a
factor `K = min(cell width / canvas width, cell height / canvas height)`.
`Px` maps a length of the canvas into the cell. `Border` returns a border or
stroke width in pixels: at least one, and it grows with the drawing. A large
cell therefore gets thicker lines.

Text and geometry stay separate. `text_scale` caps the type. The graphic
scale sizes cards, gaps, padding, strokes and borders, and it chooses its own
design canvas. `evcc/flow` uses a full-width, half-height cell (800 × 240) as
its canvas. Its card label uses the `Body` role and the value the `Title`
role. A label may shrink by up to a quarter before the short form drops its
content. Both roles shrink when a card cannot hold the two lines
([ADR 0206](../adr/0206-scale-a-diagram-with-a-graphic-scale.md)).

## Numbers

`format.Number(value, decimals, language)` writes `12,4` in German and `12.4`
in English. A value that rounds to zero loses its minus sign. Paperboy text
pages and plugins use it instead of a local formatter, so the same value never
gets two spellings. The package lives in
[`sdk/format`](../../sdk/format) and has no drawing code.

### When a component does not fit

Components drop optional content before they shrink type. A label and its
value keep a gap; the label ellipsizes rather than collide with the value. A
tile drops its detail line, then shrinks its label from `Detail` to `Micro`
or `Tiny`. It drops the label only when no value above 1.1 times the label
fits. A value without a label takes the free height up to `Title`
([ADR 0207](../adr/0207-compact-list-rows-and-value-first-tiles.md)). A hero drops its
details from the bottom. A hero treats the details as ranks: the first line
has the highest priority. It shrinks the type to fit the value, the label, the
caption, the note and every detail it keeps. A detail that still does not fit
the width drops with the lower ranks instead of getting an ellipsis. While an
optional detail remains, a hero never shrinks its body, detail or caption
roles below 65 %. When the hero value row alone is wider than the cell, only
the Hero role shrinks until the row fits. The same lines bound the width and
height fit, so more height never drops a line that fits at a shorter height. A hero with `KeepCaption` holds
its caption and its note. When only they and the value remain, it may shrink
further to keep the present lines. It returns false instead of drawing the
value without them
([ADR 0204](../adr/0204-the-hero-and-the-chart-yield-optional-chrome.md),
amended by [ADR 0270](../adr/0270-the-hero-keeps-a-caption-without-a-note.md),
[ADR 0279](../adr/0279-hero-lines-shrink-the-type-in-both-axes.md),
[ADR 0281](../adr/0281-the-hero-row-yields-width-before-details-drop.md)).
An optional `Badge` sits on the value row before the value. It is bold white
text in a filled rounded box at `max(Body, 0.55 × Hero)`. It follows the value
size and shrinks with the hero scale
([ADR 0271](../adr/0271-a-hero-badge-before-the-value.md), amended by
[ADR 0276](../adr/0276-the-hero-badge-scales-with-the-value.md)).
A component that cannot draw a value returns false, and the plugin answers
`plugin.ErrTooSmall`.

Spacing follows the type size: `design` uses a gap of 0.18 × the text size,
at least two pixels. A widget takes its padding and rule from the layout block:
`padding_px` and `rule_px` ([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).
`design.NewPen(rule_px)` carries the three line tokens: hairline 1, rule
`rule_px`, frame `max(1, 2 × rule_px)`.

## Components

| Component | Shape |
|---|---|
| `Tiles` | A grid of label, value, unit, detail and optional trend arrow, with thin dividers; a short tile shrinks the label to Micro or Tiny, and to nothing only when no readable value fits below it |
| `Values` | An ordered list or tile grid of label and formatted value, with an optional heading |
| `Rows` | A list of rows with an optional header, a fixed hierarchy, a lead (plain or as a badge) and two right columns, and dividers between rows, above group headings or nowhere |
| `DrawHero` | Label, optional badge before the large value with a smaller unit, caption, details, an emphasized note, an optional icon and an optional meter |
| `DrawTrend` | Line, area, step and bar series over time; axis, ticks, "now" mark, labelled extrema, title, current value and legend |
| `Sparkline` | A trend without axes, for a tile or a hero; one value draws a dot for line and area, a bar for bars |
| `DrawMeter` | An outlined fraction bar with an optional target tick; a missing reading gets a slash |
| `DrawProgressRing` | A circular fraction gauge with the value and its unit inside; a light track behind the progress, a thin outline on one bit |
| `Arrow` | A trend arrow for up, flat or down, with `1` up and `-1` down; strength 2 draws a pair |
| `Muted` | Secondary ink: dark gray on four or more levels, black on one bit |
| `Notice` | A centered empty state |

A component draws into an `image.Rectangle` and returns whether it drew. It
does not import `sdk/plugin`, so it knows no widget request, no language and
no unit. The plugin formats the strings and passes them in.

`Meter` carries a fraction, an optional fill, the missing flag and an optional
target fraction. `DrawMeter` draws the outline at the given rule width and
fills the fraction. A target between zero and one draws a tick inside the bar
between the top and bottom edges ([ADR 0260](../adr/0260-keep-the-meter-target-inside-the-bar.md)).
The tick is thicker than the wall and has a white gap on each side inside the
fill.

`Values` takes an ordered list of values, each with a label, a formatted value
and a text flag. A number uses the `Title` role and a text value the `Detail`
role. The component takes the largest role that fits every selected value. A
wide cell draws tiles; four values take 2 × 2, six take 3 × 2 and eight take
4 × 2. A tile grid needs 4.5 times `Body` per tile; otherwise it falls back to
a list.
A narrow or tall cell and more than eight values draw a list. When even the
smallest role does not fit, the last values drop first. An empty `title` draws
no header; a set title draws one. `ValuesOptions` carries `Title` and `Rule`,
the divider width. The shared component has no `density`, `columns` or
font-size argument. Old plugin arguments such as `columns` remain valid and
are ignored for compatibility ([ADR 0203](../adr/0203-a-shared-values-widget.md)).

The design language has no battery icon. The built-in plugin and evcc draw
the five Shopicons levels with `sdk/shopicons`
([ADR 0219](../adr/0219-the-battery-icon-is-a-shopicons-pictogram.md)).

`DrawProgressRing` takes a fraction from 0 to 1, a value and a unit. The ring
starts at the top and fills clockwise. The value and the unit share one
baseline, and the unit stays smaller, so `42%` and `100%` read as one value. A
gap of at least two pixels, a tenth of the value size, separates them. A
four-level panel shows a light track behind the progress; a one-bit panel draws
a thin outline instead. The component uses the largest circle in its rectangle.
It returns false when the circle is below 3.5 times `Body` or the value no
longer fits.

`DrawTrend` supports series with their own `Range`. One chart can therefore
show temperature on the value axis and precipitation probability as bars from
zero to one hundred. A line with `Halo` keeps a white edge above the bars.
`Ticks` and `TickFormat` set the time axis; `Now` adds the dashed marker.

`Marks` label single points, such as the lowest and the highest value of a
series. `Extrema` finds both points and `ExtremaMarks` turns the `mark`
argument of a widget into marks. A mark is a dot with a white edge and the
formatted value beside it. The label goes to the nearest free place in the
plot, above a maximum and below a minimum when the series leave such a place.
A leader line joins the label to the dot, so the line grows when the curve
needs the room. The label drops when the plot has no room for it at all, but
the dot stays. Without a free place the label keeps a white box, so the series
below does not hide it. A plugin with its own chart, such as `dexcom`, draws
the same dot with `DrawMark`.

## Which plugins use it

[`evcc`](../plugins/evcc.md) uses `Tiles` for its site widget, `Values` for
its value lists, `DrawMeter` for its loadpoint bar and the graphic scale for
its flow diagram.
[`fuel`](../plugins/fuel.md) uses `DrawHero` and `DrawTrend`.
[`flight`](../plugins/flight.md) uses `Rows`, `Notice`, the graphic scale and
the secondary ink.
[`weather`](../plugins/weather.md) uses `DrawHero`, `DrawTrend` and `Values`.
[`countdown`](../plugins/countdown.md) uses `DrawMeter` and, for its ring
style, `DrawProgressRing`.
The built-in [`paperboy`](../plugins/paperboy.md) uses `DrawHero` for its
`reading` widget, so a room value reads like any other large value.
[`github`](../plugins/github.md), [`rss`](../plugins/rss.md) and
[`departures`](../plugins/departures.md) use the type scale for their dense
lists; `departures` uses `DrawHero` for its `next` widget.
[`myskoda`](../plugins/myskoda.md) uses the scale, `Values`, the meter and the
secondary ink. [`prusalink`](../plugins/prusalink.md) uses the scale, the
progress ring, the meter and the secondary ink.
[`vicare`](../plugins/vicare.md) uses the scale and `Values`.
[`calendar`](../plugins/calendar.md) uses the scale in the agenda and the week
view; the month grid stays custom. [`timetable`](../plugins/timetable.md) uses
the scale for its week grid. [`dexcom`](../plugins/dexcom.md) uses the scale,
`Values` and its graph. Its trend arrows, target band and
child-friendly smileys stay custom
([ADR 0176](../adr/0176-child-friendly-signs.md)).
[`unifi`](../plugins/unifi.md) uses `Tiles` for its network status and
`DrawHero` for the wide 6 × 1 shape.
[`qr`](../plugins/qr.md) uses the type scale for its caption.

The Pokédex card and xkcd keep their own drawing where the components do not
fit.

## The expose view

An image display with a plan shows the visible pages as tiles after a short
`home` ([ADR 0226](../adr/0226-an-expose-view.md)). Paperboy draws the view, so
every device looks the same:

- the grid holds as many columns and rows as fit tiles of at least six
  caption widths or about 0.8 inch; pages that fit share a balanced grid;
- a tile is a framed preview with its title below in the `Tiny` role, without
  a frame around the tile; Paperboy caches each scaled preview per render and
  tile size;
- the selected title strip is inverted;
- a tile uses the saved preview when no render exists; a page without any
  preview shows a shaded frame and its title;
- more pages than fit use windows of the same grid. A row of squares at the
  bottom marks the windows, with the current one filled;
- the view is full-screen and draws no status bar.

The image is a notice image (`last_page_kind: expose`). A tap chooses a tile
directly. `next` and `previous` move the selection and the window; a short
`home` confirms the selected page.

## What the design language does not change

- The design language stays a Go SDK package. The protocol passes the layout to it.
- A widget still draws exactly its cell and still reports `ErrTooSmall`.
- Plugins in other languages keep their own drawing.
- The palette, the fonts and the gray levels stay those of `sdk/render`.
- The display type's text scale supplies `body_px`, `padding_px` and `rule_px`, and its density supplies `row_px`. Neither a page nor a cell overrides them ([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md), [0218](../adr/0218-the-display-type-sets-the-list-density.md)).

## Decisions

[ADR 0151](../adr/0151-a-shared-design-language-for-plugin-widgets.md) (the
design language, extended by [ADR 0152](../adr/0152-a-tiny-role-for-dense-lists.md)
with `Tiny`) · [0260](../adr/0260-keep-the-meter-target-inside-the-bar.md) (the meter target inside the bar) · [0203](../adr/0203-a-shared-values-widget.md) (the shared
values widget) · [0049](../adr/0049-plugin-widgets.md) (plugin widgets) ·
[0050](../adr/0050-physical-scaling-by-display-ppi.md) (ppi as the hardware density) ·
[0107](../adr/0107-plugin-builds-reach-installations.md) (plugin versions) ·
[0204](../adr/0204-the-hero-and-the-chart-yield-optional-chrome.md) (optional hero and chart chrome) ·
[0205](../adr/0205-fill-agenda-and-departures-from-the-cell.md) (agenda and departures fill their cell) ·
[0206](../adr/0206-scale-a-diagram-with-a-graphic-scale.md) (the graphic scale) ·
[0216](../adr/0216-list-rows-use-space-for-more-rows.md) (rows use space for more rows) ·
[0218](../adr/0218-the-display-type-sets-the-list-density.md) (the display type sets the list density) ·
[0210](../adr/0210-a-prominent-value-grows-with-its-cell.md) (a prominent value grows with its cell) ·
[0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (the logical layout, `body_px` and `design.Pen`) · [0226](../adr/0226-an-expose-view.md) (the expose view).
