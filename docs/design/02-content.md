[← Design documents](README.md) · [Paperboy](../../README.md)

# Content

A page is a split layout of cells on an image display and a character grid of boxes on a text display. An image page carries the status bar of its display type above or below its page (ADR 0168, 0195). Every cell shows one widget from one plugin, and every text cell shows one value a plugin declares. A plan decides which page a device gets and when (ADR 0261).

## Pages

A page is one file under `config/pages/` ([ADR 0262](../adr/0262-n-ary-layouts-and-no-variants.md), [0264](../adr/0264-variants-inside-the-page-file.md)). The file `config/pages/<page>.yaml` carries the base layout for its kind and serves every configured display type of that kind without a variant. Its optional `variants` map names one layout per display type. Text and image pages are separate pages with separate names.

```yaml
title: Morning
kind: image
style:
  divider: true
layout:
  split: row
  children:
    - weight: 0.4
      widget: weather/current
    - weight: 0.6
      split: column
      children:
        - { widget: calendar/agenda }
        - { widget: paperboy/battery }
variants:
  sticky:
    layout:
      split: column
      children:
        - { widget: calendar/agenda }
        - { widget: weather/current }
```

A `row` places its children side by side. A `column` places them top to bottom. A filling child has an optional positive `weight` with at most two decimals; the default is 1. A fixed child carries `size` in base pixels or `aspect` as width / height. A child cannot combine `weight` with `size` or `aspect`, nor `size` with `aspect`. The root carries none of the three.

A variant is keyed by one display type and inherits the `title` and `kind` of the page. It carries its own `layout` on an image page or `cells` on a text page, and may carry `style`, `status_bar` and `overflow`. It cannot carry `title`, `kind` or `variants`; the parser rejects those keys with a hint. A page cannot mix kinds through variants: an image page has image variants and a text page has text variants only. The runtime and the preview resolve the variant for the display type, otherwise the base. The base remains the fallback. At least one configured display type of the page's kind stays without a variant. The editor and the page API enforce that rule.

| Key | Meaning |
|---|---|
| `title` | Name on the dashboard, in the plan preview and for `paperboy/title` |
| `kind` | `image` or `text`: required, the kind of the display types the file serves |
| `status_bar` | `false` hides the display type's status bar; an absent key shows it. The old `header` and `status_line` keys read as `status_bar` ([ADR 0195](../adr/0195-a-status-bar-above-or-below-the-grid.md)) |
| `style.divider` | `true` draws a rule at each split boundary at the rule width; format 5 removed the numeric width |
| `layout` | Image pages: a split tree of `row` or `column` nodes with `children`, sizing (`weight`, `size` or `aspect`) and leaf `widget` and `args` ([ADR 0261](../adr/0261-a-split-layout-for-image-pages.md), [0262](../adr/0262-n-ary-layouts-and-no-variants.md)) |
| `cells` | Text pages only: boxes with `at`, `span`, `text` or `value`, `label`, `unit`, `scale`, `flow`, `align` and `overflow` |
| `overflow` | Text pages: default `strip`, `wrap` or `scroll` ([text pages](#text-pages)) |
| `variants` | Display type to its variant layout, cells and page settings. The page file only ([ADR 0264](../adr/0264-variants-inside-the-page-file.md)) |

Parsing is strict: an unknown key or a second YAML document is an error. A split node has at least two children; a widget leaf carries no children. A text page has no overlapping boxes. A page has no size in points and a cell has no style block. The display type sets the layout ([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md), [0261](../adr/0261-a-split-layout-for-image-pages.md), [0262](../adr/0262-n-ary-layouts-and-no-variants.md)).

### Typography

The display type's `text_scale` sets the page typography
([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).
It is the factor of a 16 logical-pixel base text:

```text
text_px    = 16 × text_scale
padding_px = max(2, round(0.28 × text_px))
rule_px    = max(1, round(0.04 × text_px))
```

One logical pixel is one panel pixel. The default factor is 1.0 (100 %), the
range is 0.5 to 10.0. The base text is capped at `0.12 × display height` and
floored at 8 px. The padding and the rule follow the capped text.

A page and a cell carry no text size, padding or rule. They cannot override the
layout, because one page serves several display types. The format 5 migration
removes the old point fields, keeps the text pixels and clamps the converted
`text_scale` to 0.5 to 10.0
([ADR 0212](../adr/0212-the-display-scale-defaults-to-100-percent.md)).
`style.divider: true` draws a rule at each split boundary at `rule_px`; a
numeric divider becomes `true` only when it is positive.

A page and a cell cannot set the list density either. The display type's
`row_density` and `column_density` choose one row role for its lists
([ADR 0218](../adr/0218-the-display-type-sets-the-list-density.md)). A page
style still carries only `divider`.

A widget declares `min_width` and `min_height` and optional `preferred_width` and `preferred_height` in base pixels at text scale 100 %, hints for the editor. The editor scales the minimums by the display's `text_scale` for the palette fit check. The Widget inspector shows the declared base pixels; a click applies one axis as a fixed size ([ADR 0263](../adr/0263-scale-the-palette-minimums-with-the-text-scale.md), [ADR 0274](../adr/0274-preferred-widget-sizes-are-editor-hints.md)). A preferred size guides the operator; it never limits a cell. A widget draws from its actual cell size and answers `ErrTooSmall` when it cannot. The 6 × 8 reference grid and the widget `sizes` spans are gone since protocol 15 ([ADR 0261](../adr/0261-a-split-layout-for-image-pages.md)).

An image page divides the pixels outside the status bar with its layout. A `row` places its children side by side; a `column` places them top to bottom. A child is either filling or fixed. A filling child has an optional positive `weight` with at most two decimals, default `1`; the model stores hundredths. Fixed children carry either the size in base pixels (scaled by the display's `text_scale`) or an aspect ratio width / height. Filling children divide the remaining space by their weights. When fixed children exceed the area, they shrink proportionally. Fixed children that leave room with no filling child leave the rest empty. Every boundary is rounded from the parent rectangle, so nested splits do not drift. `paperboy/blank` draws nothing and never returns `ErrTooSmall`, so it holds intentional empty space.

```yaml
layout:
  split: column
  children:
    - aspect: 1.78        # fixed shape; the height follows the width
      widget: weather/current
    - widget: calendar/agenda   # fills the remaining height
```

## Status bar

Every image display type carries a status bar
([ADR 0167](../adr/0167-a-header-band-outside-the-page-grid.md),
[0168](../adr/0168-a-header-band-per-display-type.md),
[0195](../adr/0195-a-status-bar-above-or-below-the-grid.md),
[0196](../adr/0196-the-status-bar-carries-the-messages.md)). The bar lives
in `config/displays/<name>.yaml` and is fixed chrome, not a widget row.
`status_bar.height` is in base pixels at 100 %, 24 by default. The rendered
height is `round(height × text_scale)`. Its padding and rule follow the same scale
([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).
The device places the bar above the page by default. A device file writes
`status_bar: footer` to put it below the page. The split layout divides only the
remaining area.

The title and its `page_indicator` sit on the left. The right group is
right-aligned and holds the room `temperature`, the `humidity`, the `clock`
and the `battery`, in that order from left to right. A pipe separates the
temperature, the humidity and the clock. The page indicator follows the title
after one space. Each is a switch:
`page_indicator`, `temperature`, `humidity` and `battery` are booleans;
`clock` is `time`, `date`, `datetime` or `none` (default `time`). A reading
appears when the device measures it. The title, the readings and the clock use
the bar text role `BarText`; only the title is bold
([ADR 0212](../adr/0212-the-display-scale-defaults-to-100-percent.md)).
`BarText` is half the rendered bar height. At the default bar of 1.5 × `Body`
it is 0.75 × `Body`: 12 px at 100 % and 24 px at 200 %. The battery icon takes
the text size and shows no percentage. The bar follows `text_scale`, so a
larger scale gives a taller bar, more padding and larger text
([ADR 0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)).

The bar is one internal widget of the built-in plugin. It draws the text at
one size, the title bold, and the battery icon at the text size. The old
`parts`, `left`, `center`, `right` and `weight` keys answer a hint for the
switches. The old `paperboy/header` and `paperboy/title` widgets are gone.

A page writes `status_bar: false` to hide the bar; without the key it shows
the bar of its display type. A page carries no position and no bar settings.
The page title stays page-specific because the bar reads it. A text display
type has no status bar.

### Messages

The status bar is the only place for messages on an image page. A stale
widget and a low battery replace its content. No separate banner exists. A stale page shows the short mark *Outdated*; the full widget
list stays in the log and on the device card. A message shows the bar even when
the page hides it. The bar keeps its device position.

With room, the message is a rounded inverted chip after the title; the right
group stays visible. The message keeps its full text and never shrinks or truncates
to make room for the title, the clock or the battery. When the full message and
the chrome do not fit, the whole bar turns into the message. The message itself
highlights a low battery; the icon keeps its level.

A low battery message wins over a stale widget. A text display keeps its `!`
marker and notice lines.

## Image pages

A page has a pixel size from its display type. `RenderImage` reserves the status
bar, flattens the split tree into cell rectangles, and calls the widget host
once for the whole page ([ADR 0261](../adr/0261-a-split-layout-for-image-pages.md)).

For each cell, in this order:

1. The widget's PNG arrives at exactly the cell size, or the cell carries a notice.
2. Paperboy quantizes the PNG to the gray levels of the display type (2, 4 or 16) with the nearest level, without dithering. A plugin that needs dithering does it itself.
3. The image is pasted one to one. There is no scaling at this point: a widget that returns the wrong size gets a hatched notice with the reason.
4. A result that is older than its `max_age` turns the status bar into `Veraltet` (*Outdated*). A text display keeps its `!`.

The status bar is one widget result and follows the same steps in its rectangle. The internal bar itself never goes stale. A split boundary draws a rule when the page sets `style.divider: true`. A leaf widget gets its cell rectangle in pixels.

The built-in plugin draws text, lines and fills, so a page that is only text needs no image file. A page that shows its own device is cached per device; a page that only names other devices stays shared (ADR 0115).

## Text pages

A text page has no pixels. Its file says `kind: text` and carries `cells`: boxes at a character column and row, with a span in columns and rows ([ADR 0118](../adr/0118-text-boxes-and-overflow.md)). The display type supplies the character grid; the parser rejects `grid` on a text page.

```yaml
title: Werte
kind: text
overflow: strip
cells:
  - { at: [0, 0], span: [20, 1], text: "Familie" }
  - { at: [0, 1], span: [12, 2], value: weather/forecast, overflow: wrap }
  - { at: [14, 1], span: [6, 2], value: paperboy/now, align: right }
  - { at: [0, 3], span: [12, 1], value: paperboy/long, overflow: scroll }
```

A box carries exactly one of `text` and `value`. `text` is literal text and may span lines; a literal text cell has no label, labels, unit, scale, flow or args. A value cell names `<plugin>/<key>`, the key a plugin declares in `describe.values`. Paperboy asks every plugin once for all keys of the page and argument set. The value reads the box's `args`, the arguments the plugin declares for it ([ADR 0120](../adr/0120-arguments-for-values.md)). Two boxes with the same value and different arguments are two requests. Paperboy caches the answer like a widget and drops it on a `changed` event. The plugin answers data, never text. A text value may carry several lines, one per record. The box shows them like literal text; the label opens the first line and the unit closes the last.

| Cell key | Meaning |
|---|---|
| `at` | `[column, row]` of the top-left corner |
| `span` | `[columns, rows]` the box takes; default `[1, 1]` |
| `text` | literal text; multi-line strings keep their line breaks |
| `value` | `<plugin>/<key>` of the declared value |
| `args` | value cells only: the arguments of the declared value |
| `label` | value cells only: text in front of the value |
| `labels` | enum value cells only: display text per enum key |
| `unit` | value cells only: text behind the value; `none` hides it; default the declared unit |
| `scale` | value cells only: `auto` (default) or a declared unit step, e.g. `W` |
| `flow` | number value cells only: `arrow`, or `out` and `in` with the words of the page (issue #399) |
| `align` | `left` (default), `right` or `decimal` |
| `overflow` | `strip`, `wrap` or `scroll`; default the page's `overflow` |

`overflow` on the page sets the default for every box; a cell overrides it.
- `strip` cuts after the box's width and height.
- `wrap` reflows text into the box width at word boundaries, then cuts at its height.
- `scroll` keeps the full content and moves it. A line wider than the box moves horizontally; more lines than the box move vertically. Both together move vertically by lines.

Boxes must stay inside the character grid and must not overlap; `at + span` is checked against the display in `Fits`. A box that is not filled stays blank, so a page can leave rows and columns free. A literal text cell is at most 12 KiB. Paperboy rejects a longer cell with a validation error.

A rendered text answer, including the full text of scrolling boxes, is at most 12 KiB. A page above the limit becomes a notice page ([ADR 0044](../adr/0044-text-displays-on-the-device-api.md)).

An `enum` value answers one key of its declaration ([ADR 0127](../adr/0127-plan-conditions-are-values.md)). A value cell may label its keys in `labels`, one text per key. Paperboy shows the label when it is not empty and the key otherwise. Only an enum value cell may carry labels. A plugin and a plan condition carry none, because the text belongs to the page and its language. The weather plugin declares `condition-key` with stable keys such as `clear`, `overcast` and `rain` ([ADR 0203](../adr/0203-a-shared-values-widget.md)).

Paperboy formats every value itself: numbers follow the global `language` and the declared `precision`, durations and timestamps their compact forms, and trends their arrows. A number with a declared progression takes the largest step whose rounded absolute value is at least 1. Zero and small values stay in the base unit ([ADR 0122](../adr/0122-hide-and-progress-a-unit.md)). The cell's `scale` forces a step, and its `unit` overrides or hides the unit text. A number cell may mark its direction with `flow`. `arrow` draws `←` for a positive value and `→` for a negative one. The words `out` and `in` replace the arrows. Positive leaves the entity, negative enters it. A value that rounds to zero gets no marker (issue #399). On an HD44780 display the arrows `←`, `→`, `↑`, `↓` and a `✓` come from CGRAM. `ascii` falls back to `<`, `>`, `^`, `v` and `OK` ([ADR 0155](../adr/0155-cgram-glyphs-on-hd44780-text-displays.md)). `RenderText` converts label, value and text to the charset before it measures, wraps or cuts. Lines of a multi-line value follow the cell's `align` and `overflow` like literal text. A value wider than its box keeps its leading characters. The label and then the unit yield first, and an ellipsis marks the cut when the charset has room. A stale value marks `!` in the last column of line 1. A missing value becomes a `? …` cell.

A scrolling box adds its full lines, its first window and its direction to the render result. The device answer carries them with the display type's `scroll.step` (default 300 ms) and a flag whether the scroll text changed. A firmware or the virtual display keeps its offset while the flag is false and restarts at the first window when it is true. ePaper pages reject `scroll` and `overflow` with a hint (ADR 0118).

The page editor places the same boxes on the board. Drag moves a box and its edges resize it. The inspector edits value or text, label, labels, unit, scale, flow, align and overflow. It shows one label input per declared enum key. Text pages have no page style.

## Which page a device gets

A plan is `config/plans/<name>.yaml` ([ADR 0158](../adr/0158-plans-are-pages-refresh-windows-and-triggers.md), [0192](../adr/0192-visible-windows-give-a-plan-its-rotation.md), [0193](../adr/0193-a-refresh-window-names-its-own-mode.md)). It has named windows, an ordered page list, a refresh schedule and ordered triggers.

```yaml
windows:
  day:   { from: "07:00", to: "22:00" }
  night: { from: "22:00", to: "07:00" }
  work:  { from: "08:00", to: "17:00", weekdays: [mon, tue, wed, thu, fri] }

pages:
  - { page: wetter, visible: day }
  - { page: nacht,  visible: night }
  - { page: buero,  visible: work }
  - energie
  - { page: zucker, visible: never }

on_refresh: current
refresh:
  default: 1h
  windows:
    - { window: day, interval: 10m, on_refresh: cycle }

triggers:
  - when: [{ value: github/state, is: [failing] }]
    page: zucker
    alert: refresh
  - when:
      - { value: weekday, is: [mon, tue, wed, thu, fri] }
      - { value: time, from: "06:00", to: "09:00" }
    page: prusa
```

`windows` declares named parts of the day. A window has `from` and `to`; `from` is inclusive and `to` exclusive. A later `to` than `from` crosses midnight. `weekdays` limits the window to the named keys; the weekday of the moment counts, so `[fri, sat]` is a Friday night. Without `weekdays` the window applies every day. A window name is lowercase, digits and `-`, and `always` and `never` are reserved.

`pages` is the rotation, in order. An entry is a page name or `{page: <name>, visible: …}`. `visible` is `always` (the default), `never`, one window or a list of windows. A page outside its windows is not in the rotation; a `never` page never is. A trigger still shows both. The parser requires a visible page at every moment of the week, so a plan with a gap is rejected.

`on_refresh` decides what a timed refresh shows: `cycle` (the next page), `first` (the first page) or `current` (the same page), default `current`. A button press and a sync without a timer do not page on their own. A page that leaves the list is resolved by the mode at that moment. `cycle` and `current` take the next page at its declared position, `first` the first page. `current` also takes the page a trigger displaced. A page the plan no longer names falls back to the first page. An edit keeps the device on its page by name ([ADR 0133](../adr/0133-the-page-cursor-holds-the-page.md)).

A refresh entry may carry its own `on_refresh`. Inside its window that mode replaces the plan value; outside every window the plan value applies. An entry without the key inherits the plan value. The mode and the interval follow the same window edges ([ADR 0193](../adr/0193-a-refresh-window-names-its-own-mode.md)).

`refresh` is the interval outside its windows. `default` falls back to the interval of the device. An entry names a window, its `interval` and optionally its `on_refresh`. Two refresh entries must not overlap; two visibility windows may. The next edge that changes the interval or the mode caps the sleep, so the device changes its cadence and its paging on time. A trigger also caps the sleep: a time window at its `from` and `to`, and a date at its start and end midnight. `weekday` caps it at the next local midnight. The plan's interval is the ceiling. A plugin `next_change` on the shown page's widgets or on a trigger condition value only shortens the sleep ([ADR 0265](../adr/0265-plugin-change-hints-bound-the-device-sleep.md), [03-devices.md](03-devices.md)).

A visibility edge wakes the device only when it removes the page the device shows. A page that joins the rotation waits for the next sync. Under `first` the edge also wakes when it changes the first page.

`triggers` are tried in order and the first match wins. A trigger has `when` conditions, a `page` that must be in `pages`, an optional `show` of `always` or `once`, and an optional `alert`. The page of the first matching trigger that fits the display type is delivered on every sync without button input with `show: always` (the default). While the expose view is closed, `next` and `previous` page the extended list: the visible pages plus the page of the active trigger. A short `home` opens the expose view on an image device with a plan. A confirming `home` keeps the selected page and the trigger decision ([ADR 0226](../adr/0226-an-expose-view.md)). A trigger whose page does not fit is skipped, and the next matching trigger may apply.

A `show: once` trigger brings its page to the front only on the sync that starts it. The next sync without a button role leaves the page. A page button or a confirming input ends the one-shot ([ADR 0226](../adr/0226-an-expose-view.md)). The page stays in the extended list while the trigger holds, so the buttons reach it. The cursor resolves as if the page left the rotation. `current` returns to the page before the trigger. `cycle` continues after its declared place. `first` shows the first page that remains. A page that is the only visible page stays. A `once` page is visible for one sync interval, not for a fixed duration. `show` and `alert` are independent ([ADR 0200](../adr/0200-a-trigger-shows-its-page-once-or-always.md)).

A condition tests a value:

- An enum value of a plugin answers one of the keys in `is`. A missing value, a failing plugin and an unknown key do not match.
- `weekday` is an enum of the plan with the keys `mon … sun`.
- `time` takes a window of the day in `from` and `to`.
- `date` takes a range of local days in `from` and `to`. Without `to` it is the single day of `from`.

Every condition of a trigger must match (AND). The keys within `is` are alternatives (OR). `weekday`, `time` and `date` are built into the plan and evaluated from the local moment, so they need no plugin. The plan's names are bare; `paperboy/time` and `paperboy/date` stay values of a text page. A trigger needs at least one condition.

A trigger lifts its page into the extended list while it holds. The page keeps the declared place, also outside its window and with `visible: never`. When the trigger ends, the page leaves the list again and the cursor is resolved by `on_refresh`. A visible trigger page stays where it is. A `show: once` trigger stops forcing its page on the next sync without a button role. The page stays in the extended list ([ADR 0200](../adr/0200-a-trigger-shows-its-page-once-or-always.md)).

`alert` asks the device to signal ([ADR 0131](../adr/0131-a-plan-rule-alerts-the-device.md)). `once` alerts in the sync that starts the trigger. `refresh` alerts at the start and on every timed sync while it holds, so a low glucose value reminds each time. A trigger without the key stays quiet. The device decides what an alert is: a beep, a blink or both. `show` and `alert` are independent.

A queued page shows one page once ([ADR 0214](../adr/0214-a-queued-page-waits-for-the-next-sync.md)). The operator picks it on the device card. The next sync serves it in place of the cursor page; the cursor keeps the rotation. A trigger that decides the page, or a page-changing button, discards the request. A timed `cycle` sync advances the rotation first and applies the queued page after that. The page must still be in the effective rotation and fit the display type. A page that left the rotation resolves by `on_refresh` for that one sync. The request expires after one hour.

A page that does not fit the device's display type is skipped. That is the other kind, or a text page whose boxes do not fit the character grid. The file the page names decides: a type with a `variants` entry uses that variant, otherwise the base layout. The skip is logged once per display type, page and reason. No fitting page at all gives a notice page. A broken page is shown as a notice, not skipped. The whole page file parses as one unit, so an error in a variant makes the page broken ([ADR 0264](../adr/0264-variants-inside-the-page-file.md)). A render that panics is logged with its stack and answered with a notice page.

A warm pass seeds the pages the next timed sync can select shortly before the contact ([ADR 0225](../adr/0225-per-page-demand-and-warm-pages.md)). The warm set contains the cursor page under `on_refresh` and the successor for `cycle`. It contains the first page for `first`, a matching trigger page and a valid queued page. A trigger page is predicted with the contact time and the last known plugin values. A page that only a button can reach can be cold. Paperboy caches a parsed page by its modification time, so an edit applies with the next sync.

## Built-in widgets

The built-in plugin `paperboy` needs no data and is never cached ([ADR 0049](../adr/0049-plugin-widgets.md), [0095](../adr/0095-the-logo-on-pages-and-devices.md)). The status bar is internal chrome, not a widget a page places (ADR 0168, 0195):

| Widget | Draws |
|---|---|
| `battery` | The battery of one device as a Shopicons icon with percentage or voltage; without `device` it shows the device that renders the page; a tall 2 × 2 cell puts the value below the icon, a wide cell beside it ([ADR 0121](../adr/0121-segmented-battery-gauge.md)). The icon turns 90 degrees, shows one of five levels and takes its size from the cell height. While the device charges below 100 %, the charge icon replaces the level; at 100 % the full icon returns. A missing reading draws no icon ([ADR 0219](../adr/0219-the-battery-icon-is-a-shopicons-pictogram.md)) |
| `device-status` | One row per device with battery, estimated runtime and the time since the last contact; `devices` selects ids, otherwise it shows the device that renders the page; the stalest row comes first |
| `reading` | One measured value of a device, `temperature` or `humidity`, with its unit and an optional label; without `device` it shows the device that renders the page; the caption names the age once the value is older than an hour ([ADR 0134](../adr/0134-readings-from-the-device.md), [0163](../adr/0163-the-readings-in-the-device-status-and-a-reading-widget.md)) |
| `text` | Free text, on text displays an overlong line untrimmed when the cell scrolls |
| `banner` | An optional large emoji above a required title and an optional subtitle, centered and fitted to the cell; `invert` draws white ink on a black cell ([ADR 0227](../adr/0227-a-banner-widget-for-large-emoji.md)) |
| `clock` | Time, date or both; `format: auto` takes the longest date form that fits and adds the time |
| `logo` | The Paperboy mark from its geometry; `wordmark` adds the lockup in Go Mono Bold, image displays only |
| `blank` | Nothing; never returns `ErrTooSmall` ([ADR 0261](../adr/0261-a-split-layout-for-image-pages.md)) |

On a text page the built-in plugin provides six values. `title` is the page title. `time` and `now` are the current moment. `date` is midnight, so Paperboy writes the date. `temperature` and `humidity` are the room the device measures.

## Decisions

[ADR 0158](../adr/0158-plans-are-pages-refresh-windows-and-triggers.md) (plans, refresh windows, triggers), [0200](../adr/0200-a-trigger-shows-its-page-once-or-always.md) (a trigger shows its page once or always) · [0192](../adr/0192-visible-windows-give-a-plan-its-rotation.md) (visible windows), [0193](../adr/0193-a-refresh-window-names-its-own-mode.md) (a mode per refresh window) · [0167](../adr/0167-a-header-band-outside-the-page-grid.md) (the band outside the grid), [0168](../adr/0168-a-header-band-per-display-type.md) (the band in the display type), [0195](../adr/0195-a-status-bar-above-or-below-the-grid.md) (the status bar and its position), [0196](../adr/0196-the-status-bar-carries-the-messages.md) (messages in the bar) · [0033](../adr/0033-global-language-and-timezone.md) (timezone) · [0044](../adr/0044-text-displays-on-the-device-api.md), [0045](../adr/0045-text-poll-interval-from-the-plan.md) (text displays) · [0049](../adr/0049-plugin-widgets.md) (plugin widgets), [0261](../adr/0261-a-split-layout-for-image-pages.md) (the split layout and blank), [0262](../adr/0262-n-ary-layouts-and-no-variants.md) (n-ary layouts with weights and fixed sizes), [0264](../adr/0264-variants-inside-the-page-file.md) (variants inside the page file) · [0050](../adr/0050-physical-scaling-by-display-ppi.md) (ppi as the hardware density) · [0208](../adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (logical pixels, the text scale and the page typography) · [0055](../adr/0055-allowed-arg-values-and-gallery-form.md) (argument values) · [0161](../adr/0161-home-syncs-and-the-menu-goes.md) (home and the menu), [0224](../adr/0224-remove-widget-actions.md) (widget actions removed) · [0092](../adr/0092-scrolling-text-lines.md) (scrolling lines) · [0095](../adr/0095-the-logo-on-pages-and-devices.md) (logo) · [0127](../adr/0127-plan-conditions-are-values.md) (conditions are values) · [0111](../adr/0111-text-pages-from-plugin-values.md) (text pages from values) · [0120](../adr/0120-arguments-for-values.md) (arguments for values) · [0121](../adr/0121-segmented-battery-gauge.md) (the battery widget spans), [0219](../adr/0219-the-battery-icon-is-a-shopicons-pictogram.md) (the battery icon) · [0130](../adr/0130-what-a-plan-refresh-does.md) (what a refresh does), [0133](../adr/0133-the-page-cursor-holds-the-page.md) (the page cursor) · [0131](../adr/0131-a-plan-rule-alerts-the-device.md) (a trigger alerts) · [0214](../adr/0214-a-queued-page-waits-for-the-next-sync.md) (a queued page) · [0227](../adr/0227-a-banner-widget-for-large-emoji.md) (the banner widget)
