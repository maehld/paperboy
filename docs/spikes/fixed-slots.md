# Design: fixed layout slots and a widget layout context

- Status: design proposal, not implemented
- Date: 2026-12-04
- Issue: [#594](https://github.com/maehld/paperboy/issues/594)
- Related: [ADR 0034](../adr/0034-layout-primitives-and-typography.md) (no layout engine),
  [ADR 0049](../adr/0049-plugin-widgets.md) (plugin widgets),
  [ADR 0050](../adr/0050-physical-scaling-by-display-ppi.md) (points and ppi),
  [ADR 0128](../adr/0128-a-default-grid-per-display-type.md) (grid),
  [ADR 0168](../adr/0168-a-header-band-per-display-type.md) and
  [ADR 0195](../adr/0195-a-status-bar-above-or-below-the-grid.md) (status bar),
  [ADR 0196](../adr/0196-the-status-bar-carries-the-messages.md) (messages)

## Summary

Paperboy keeps fixed image layouts. A new **layout template** owns the geometry
and the named slots. The **page** places widgets in slots and carries the
intent: role and policy. The **server** computes the text budget of each slot
and sends it with the intent. The **widget** chooses a content level and
reports whether the slot was too small.

No auto-packing. No browser. No CSS parser. The geometry stays fixed, and the
widget only changes its content inside the slot.

![Overview: template, page, context and fit](../images/spikes/fixed-slots/overview.png)

## Problem

A page carries `at`, `span`, `text_size` and display variants today. The
author edits numbers. A second display type needs a second page file. The
widget sees a rectangle in pixels, but not the meaning of the cell.

The same reference span has very different capacity per display:

| Display | 3 × 4 cell | base text | text cells |
|---|---:|---:|---:|
| Sticky | 400 × 210 | 52 px | 7 × 3.5 = 25 |
| e1001 | 400 × 219 | 28 px | 14 × 7 = 101 |
| e1003 | 936 × 664 | 50 px | 18 × 12.6 = 227 |

A page that fits on an e1001 truncates on a Sticky. A page that is full on
an e1003 at 16 pt still leaves empty space. The current language answers this
with variants and a `text_size` per display. That works, but it repeats the
page and adds knobs.

The two earlier attempts do not solve the content question. Page `scale`,
`scale_hero` and `hero_share` ([#498](https://github.com/maehld/paperboy/issues/498))
change the type size. A display `scale`
([#581](https://github.com/maehld/paperboy/pull/581)) enlarges the same page
for a wall display. Neither decides which content to show.

![Today and proposed](../images/spikes/fixed-slots/problem.png)

## Goals

- Keep fixed geometry. The engine never reflows a page.
- Remove coordinates from the page. The page names a slot.
- Give the widget the budget and the intent of its slot.
- Let the widget choose full, compact or minimal content.
- Keep one page for every image display type.
- Let the editor warn before a device shows a truncated page.
- Keep existing grid pages working.

## Non-goals

- No browser, DOM, HTML, CSS or JavaScript.
- No automatic page packing. The auto spike is a reference, not the plan.
- No change to text pages.
- No change to plans, triggers, the device API or firmware.
- No immediate implementation. This document prepares an ADR.

## Why fixed, not auto

Auto packing fills the panel, but the positions follow the content and the
packer. E-ink needs a stable image. The operator wants to say "weather
top-left, departures bottom-right". Fixed slots keep that intent.

The auto spike shows the real problem: the content budget and the widget
contract, not the packing. This design keeps the geometry and adds the budget.

## Terminology

| Term | Meaning |
|---|---|
| Layout template | A file with named slots and their geometry. |
| Slot | A named rectangle in the template. |
| Role | The semantic intent of a cell: hero, list, tiles, chart, detail, art or auto. |
| Policy | The trade-off: content, size or balanced. |
| Content level | A widget's internal variant: full, compact or minimal. |
| Units | The text area of a slot after padding, in base-text cells. |

## The model

### Five layers

Each layer owns one fact. A layer never repeats a fact of another layer.

![Five layers](../images/spikes/fixed-slots/layers.png)

### Layout template

A layout template lives under `config/layouts/<name>.yaml`. It owns the grid,
the style of the box model and the named slots.

```yaml
# config/layouts/familie.yaml
grid: [6, 8]
style: { padding: 4.5, rule: 0.6 }
slots:
  calendar:   { at: [0, 0], span: [3, 8] }
  weather:    { at: [3, 0], span: [3, 4] }
  departures: { at: [3, 4], span: [3, 4] }
variants:
  sticky: sticky
  sticky-portrait: portrait
```

- The template owns `grid`, `style` and `slots`.
- The grid is the content area. The status bar stays outside it.
- A variant file is `config/layouts/<name>.<label>.yaml`. It defines the slots
  for one display type. The page stays the same. The key is the display type;
  the value is the label, like the page variants of ADR 0110.
- A slot has a name, a rectangle and an optional description for the editor.
- Two slots must not overlap. A slot must lie inside the grid.
- The template validates at load time. A page that names a missing slot is an error.

The template is the only place with `at` and `span`. The operator edits it once.
A template can serve several pages that share the same geometry.

On a Sticky, the variant can use shorter spans for the same slot names. The
page still names `calendar`, `weather` and `departures`.

### Page

A page with a layout template carries `layout` and `cells` with `slot`:

```yaml
title: Familie
layout: familie
cells:
  - { slot: calendar,   widget: calendar/agenda,       role: list, policy: content }
  - { slot: weather,    widget: weather/current,       role: hero, policy: size }
  - { slot: departures, widget: departures/departures, role: list, policy: content }
```

- `slot`, `widget`, `role` and `policy` are the page's facts.
- `role` and `policy` are optional. The widget supplies a default.
- `policy` guides the widget, not the server. A list with `content` keeps
  rows; a hero with `size` keeps the value large.
- `level` is optional. `auto` lets the server choose.
- `at`, `span`, `grid` and `style` are rejected on such a page.
- A page may use a subset of the template's slots. An unused slot stays empty.
- `optional: true` skips the cell when the template variant has no such slot.
  A required cell with a missing slot is an error.
- A page keeps its `variants` map for **content** differences only. Layout
  differences live in the template's variants.

The page reads like the sentence "weather top-left, departures bottom-right".
The editor shows the slot position next to the name, for example
"weather — top-right".

A page with full-width bands is simple:

```yaml
title: Wetter
layout: wetter
cells:
  - { slot: current, widget: weather/current, role: hero, policy: size }
  - { slot: days,    widget: weather/days,    role: tiles, policy: content }
  - { slot: hours,   widget: weather/hours,   role: chart, policy: content }
```

### Widget

A widget is a component with a contract. It declares roles, a default role, a
default policy and content levels:

```json
{
  "widget": "current",
  "roles": ["hero", "detail"],
  "default_role": "hero",
  "default_policy": "size",
  "levels": [
    { "name": "full",    "min_units": [10, 6] },
    { "name": "compact", "min_units": [6, 4] },
    { "name": "minimal", "min_units": [4, 2] }
  ]
}
```

The widget owns its inside. It chooses the composition for the requested
level. It does not know the display type, the page grid or the slot geometry.

### Server

The server is the layout engine, not a painter:

1. It resolves the layout template and its display variant.
2. It resolves the slot rectangle.
3. It applies the box model and computes the text units.
4. It merges role and policy with the widget's defaults.
5. It chooses the highest content level that fits.
6. It sends the layout context to the plugin.
7. It receives the PNG and the fit feedback.
8. It caches the result under the full context.

The server never draws a widget. The plugin never draws a page.

## Layout context

The plugin receives a `layout` block per widget:

```json
{
  "layout": {
    "slot": "weather",
    "anchor": "top-right",
    "edges": ["top", "right"],
    "role": "hero",
    "policy": "size",
    "level": "full",
    "units": { "width": 14, "height": 7 }
  }
}
```

![The layout context](../images/spikes/fixed-slots/context.png)

| Field | Meaning | Who uses it |
|---|---|---|
| `slot` | Name of the template slot. | Editor, log, debugging. |
| `anchor` | Position of the slot: `top-left`, `top-right`, `bottom-right` and so on. | Alignment and compact layouts. |
| `edges` | Page edges that the slot touches. | Alignment and margins. |
| `role` | Semantic intent: `hero`, `list`, `tiles`, `chart`, `detail`, `art`, `auto`. | The widget chooses a component. |
| `policy` | `content`, `size` or `balanced`. | The widget chooses more rows or a larger value. |
| `level` | The content level that fits. | The widget draws that level. |
| `units` | Text area after padding. | The widget decides lines and columns. |

`units` is the central addition. The widget no longer converts points, ppi and
padding. It receives the budget in the same unit that its content uses.

A text cell is one base-text height square. The widget still applies its own
line height and character widths. `units` is a budget, not a character count.

| The server decides | The widget decides |
|---|---|
| slot, units, role, policy, level | rows, columns, labels, details, emphasis |
| box, padding, rule, status bar | the exact composition inside the level |

The server does **not** send a row count, a column count, a font size or a
level of detail. It sends the budget and the intent.

## Content levels

A widget declares ordered levels. Each level has a minimum in text units. The
server picks the highest level that fits.

| Level | Minimum | Weather example |
|---|---|---|
| `full` | 10 × 6 | value, condition, rain, feels-like, wind |
| `compact` | 6 × 4 | value, condition, rain, feels-like |
| `minimal` | 4 × 3 | value, condition, rain |

![Same slot, three displays](../images/spikes/fixed-slots/levels.png)

The slot stays fixed. The level changes with the container:

- On a Sticky the weather slot offers 7 × 3. The widget draws `minimal`.
- On an e1001 the slot offers 14 × 7. The widget draws `compact`.
- On an e1003 the slot offers 18 × 13. The widget draws `full`.

The page does not change. The display type does not change the template. Only
the content level follows the container.

### Level selection

- The page may force a level with `level: full`.
- If the forced level does not fit, the server falls back to the highest level
  that fits and marks a warning.
- If no level fits, the server sends the smallest level. The widget may answer
  `ErrTooSmall`.
- The widget returns the level it drew and whether it truncated content:

```json
"fit": { "level": "compact", "truncated": true, "needed": [10, 6] }
```

The fit feedback does not change the device image. It feeds the editor, the
log and a later review. The device gets the image of the chosen level.

## Resolution

The pipeline is deterministic:

![The resolution pipeline](../images/spikes/fixed-slots/pipeline.png)

1. **Template.** Resolve the template and its variant for the display type.
2. **Slot.** Read the slot rectangle and validate it.
3. **Box.** Apply padding and the rule.
4. **Units.** Divide the inner size by the base text size.
5. **Intent.** Merge the page's role and policy with the widget's defaults.
6. **Level.** Choose the highest level whose minimum fits.
7. **Request.** Send the layout context to the plugin.
8. **Fit.** Store the PNG, the chosen level and the fit feedback.

The layout is computed once per page, display type and template. It is stable
across refreshes. A data change alters the content, not the geometry.

The cache key contains the full layout context: slot, role, policy, level,
units, anchor and edges. A change to any of them is a different render.

## The flow today and with slots

The two flows have the same fixed geometry. They differ in what each step
knows and what it can report.

![The exact flow: today and proposed](../images/spikes/fixed-slots/flow-today-proposed.png)

| Stage | Today | Proposed | Why it is better |
|---|---|---|---|
| Authoring | `at`, `span`, `text_size` and a page variant | slot, role, policy | No numbers in the page; one page for all displays |
| Display | one page file per display type | one page, template variant | The geometry changes in one template, not in every page |
| Budget | width, height, padding, text_px | units, role, policy, level | The widget does not guess from pixels |
| Content | the widget decides blindly | the widget picks a level | Full, compact and minimal are explicit |
| Feedback | the operator sees the result on the device | fit goes to the editor | The loop closes before the device |
| Stability | fixed cells, but variants drift | fixed slots, one source | The image stays stable, the layout stays consistent |
| Runtime | one render per cell | one render per cell | The cost is similar; the server adds a small level choice |

The new path is not faster. It is more predictable. The page keeps the fixed
geometry, and the widget only changes its content inside the slot.

What stays the same: the plan, the status bar, the plugin processes, the
cache, the device API and the fixed positions.

## Worked example: Familie

Today the family page has three files: `familie.yaml`, `familie.e1001.yaml`
and `familie.e1003.yaml`. Each file repeats the weather cell with another
geometry.

![Familie on three displays](../images/spikes/fixed-slots/familie-worked-example.png)

| Display | Today | Template variant | Weather slot | Units | Level |
|---|---|---|---|---|---|
| Sticky | `familie.yaml` | `familie` (base) | 3 × 4 | 7 × 3.5 | minimal |
| e1001 | `familie.e1001.yaml` | `familie.e1001` | 3 × 2 | 14 × 4 | compact |
| e1003 | `familie.e1003.yaml` | `familie.e1003` | 2 × 4 | 12 × 6.5 | full |

The template owns the geometry. The base template serves the Sticky. Two
variants serve the e1001 and the e1003.

```yaml
# config/layouts/familie.yaml
grid: [6, 8]
slots:
  calendar:   { at: [0, 0], span: [3, 8] }
  weather:    { at: [3, 0], span: [3, 4] }
  departures: { at: [3, 4], span: [3, 4] }
variants:
  e1001: e1001
  e1003: e1003
```

`config/layouts/familie.e1001.yaml` adds the news slot and changes the
weather slot to 3 × 2. `config/layouts/familie.e1003.yaml` uses the 6 × 15
grid of the panel and adds the days, news, evcc, fuel and loadpoint slots.

The page is one file. Optional cells cover the content that a display does
not have:

```yaml
title: Familie
layout: familie
cells:
  - { slot: calendar,   widget: calendar/agenda,       role: list, policy: content }
  - { slot: weather,    widget: weather/current,       role: hero, policy: size }
  - { slot: departures, widget: departures/departures, role: list, policy: content, optional: true }
  - { slot: news,       widget: rss/feed,              role: list, policy: content, optional: true }
  - { slot: days,       widget: weather/days,          role: tiles, policy: content, optional: true }
  - { slot: evcc,       widget: evcc/site,             role: tiles, policy: content, optional: true }
  - { slot: fuel,       widget: fuel/cheapest,         role: hero, policy: size, optional: true }
  - { slot: loadpoint,  widget: evcc/loadpoint,        role: detail, policy: balanced, optional: true }
```

The weather widget receives `units`, `hero` and `size` on every display. It
draws minimal, compact or full. The page does not change.

`minimal` keeps the value, the condition and the rain note. `compact` adds
feels-like. `full` adds wind. The least actionable details drop first.

On the Sticky the base page truncates the weather today. The new level is
minimal and fits. On the e1001 and the e1003 the image stays close to the
hand-tuned page. The page is one file, the geometry has one source, and the
editor knows the level.

No family device uses a Sticky today. The Sticky column shows the adaptation.

## Editor

The editor has two separate surfaces:

- The **layout editor** shows the grid and the slots. This is the only place
  with numbers.
- The **page editor** shows the slots, the widget, the role and the policy.
  It shows no `at`, `span` or `text_size`.
- The **preview** shows the real render for the selected display.
- A **fit warning** appears when a widget truncates or falls back a level.

![The editor](../images/spikes/fixed-slots/editor.png)

The operator places content. The template owns geometry. The editor warns
before the device shows a truncated page.

## What HTML/CSS teaches us

HTML works because the author describes relationships, not coordinates. The
engine resolves the boxes. Paperboy can use the same ideas without a browser.

| HTML/CSS | Paperboy |
|---|---|
| `grid-template-areas` | named slots in a layout template |
| container queries | `units` + content levels |
| `min-content` / `max-content` | `min_units` / `preferred_units` |
| `srcset` / `picture` | `full`, `compact`, `minimal` |
| box model | cell, padding, units |
| web component slots | named slots |
| semantic elements | roles |
| progressive enhancement | compact fallback and notices |

![HTML lessons](../images/spikes/fixed-slots/html-lessons.png)

The browser is an implementation of the model. Paperboy borrows the model,
not the engine.

### What we do not copy

- No DOM, CSS parser, selectors or JavaScript.
- No arbitrary nesting. The template has one level of slots. The widget owns
  its inside.
- No fluid reflow on every data change. The layout stays stable.
- No browser error tolerance for configuration. The parser stays strict.
- No CSS cascade with specificity. The cascade stays four levels deep.
- No viewport units. Paperboy stays with points, ppi and text units.

## Cascade and defaults

The cascade has four levels:

1. **Display type** – size, ppi, base text, status bar.
2. **Layout template** – grid, padding, rule, slots, variants.
3. **Page** – slot, widget, role, policy, optional level.
4. **Widget** – default role, default policy and content levels.

A level overrides only what it must. The page normally sets role and policy.
The widget supplies defaults. The display type supplies the physical facts.

The base text size belongs to the display type, not the page. The template
owns padding and rule. Existing grid pages keep their style override. New
layout pages take the style from the template.

## Protocol

The change is additive. The protocol version becomes 11.

### Request

```go
type WidgetRequest struct {
    Widget string         `json:"widget"`
    Width  int            `json:"width"`
    Height int            `json:"height"`
    Args   map[string]any `json:"args,omitempty"`
    Style  Style          `json:"style"`
    Layout LayoutInfo     `json:"layout,omitempty"`
}

type LayoutInfo struct {
    Slot   string   `json:"slot,omitempty"`
    Anchor string   `json:"anchor,omitempty"`
    Edges  []string `json:"edges,omitempty"`
    Role   string   `json:"role,omitempty"`
    Policy string   `json:"policy,omitempty"`
    Level  string   `json:"level,omitempty"`
    Units  SizeF    `json:"units"`
}

type SizeF struct {
    Width  float64 `json:"width"`
    Height float64 `json:"height"`
}
```

### Description

```go
type WidgetInfo struct {
    Widget        string         `json:"widget"`
    Title         string         `json:"title"`
    Kinds         []string       `json:"kinds"`
    Sizes         []Span         `json:"sizes,omitempty"`
    Roles         []string       `json:"roles,omitempty"`
    DefaultRole   string         `json:"default_role,omitempty"`
    DefaultPolicy string         `json:"default_policy,omitempty"`
    Levels        []ContentLevel `json:"levels,omitempty"`
}

type ContentLevel struct {
    Name           string     `json:"name"`
    MinUnits       [2]float64 `json:"min_units"`
    PreferredUnits [2]float64 `json:"preferred_units,omitempty"`
}
```

### Result

```go
type Result struct {
    PNG   []byte `json:"png,omitempty"`
    Error string `json:"error,omitempty"`
    Fit   *Fit   `json:"fit,omitempty"`
}

type Fit struct {
    Level     string     `json:"level,omitempty"`
    Truncated bool       `json:"truncated,omitempty"`
    Needed    [2]float64 `json:"needed,omitempty"`
}
```

An old plugin ignores the new fields. The server sends level `full` and no
fit. The plugin draws as it does today. A new plugin uses the context and the
levels.

`preferred_units` is optional. The editor uses it to suggest a larger slot.
The server chooses by `min_units`.

A change to `sdk/plugin` raises every plugin version
([ADR 0107](../adr/0107-plugin-builds-reach-installations.md)). The level
work is a protocol change, so it arrives with a plugin release.

The cache key includes the layout context. A level, role or policy change
renders again.

## Compatibility and migration

- Existing pages with `grid` and `cells` keep working.
- A new page opts in with `layout: <name>`.
- The server can send a layout context for an old page too. `slot` is empty,
  `role` is `auto`, `policy` is `balanced` and `level` is `auto`. New plugins
  benefit without a page change.
- The instance gains `config/layouts/`. An instance without the directory
  keeps working.
- There is no automatic conversion. The operator moves a page when it needs
  the new model.
- The plan, the device API and the firmware do not change.
- Text pages do not change.
- The editor supports both page kinds during the migration.

## Risks

- **Stable slots.** A template change can break a page. Validate slot names at
  load and show the impact in the editor.
- **Level fallback.** A silent fallback can hide a layout bug. Warn in the
  editor and log once. The device still gets a readable page.
- **Too many templates.** A template per page is the same duplication as a
  page per display. Share templates where the geometry is the same.
- **Widget work.** Every widget that offers levels needs a content contract.
  Start with `weather`, `departures`, `calendar` and `evcc`.
- **Units definition.** The line height differs per component. `units` is a
  budget, not a guarantee. The widget still chooses the exact line count.
- **Cache size.** The context adds fields to the key. Hash the context, not
  every field name.
- **Role vocabulary.** A fixed set keeps the editor simple. A widget that
  cannot use a role ignores it.
- **Actions.** A slot with an action stays. If it is too small for the action
  view, the existing action view says `Cell too small`.

## Open questions

1. Are slot names semantic (`weather`) or positional (`top-right`)? The
   document recommends semantic names, with the position in the editor.
2. Should a forced level fail or fall back? The document recommends fallback
   with a warning.
3. Do we need a `measure` request, or are declared levels enough? Start with
   declared levels; add `measure` if the widgets need dynamic content.
4. Do we need sibling context? Defer it. `anchor` and `edges` cover the first
   alignment needs.
5. Is `role` a page fact or a widget fact? The page may override; the widget
   supplies the default.
6. Does the template own `text_size`, or the display type? The display type
   owns the base text; the template owns padding and rule.

## Recommendation

Adopt the fixed-slot model. Do not adopt automatic packing.

Implement it in three steps:

1. **Template and context.** Add the layout template, slots and `units` in the
   layout context. Existing pages keep working.
2. **Levels and fit.** Add content levels to `weather` and `departures`, then
   to the other list and hero widgets. Add the fit feedback to the editor.
3. **Editor.** Add the layout editor and the slot picker to the page editor.

Write an ADR for the model before the first code change. The ADR names the
protocol version, the template directory and the migration rule.

The auto-layout spike [#593](https://github.com/maehld/paperboy/pull/593)
remains a reference. It shows that the packer is not the hard part. The
content budget and the widget contract are.
