[← Paperboy](../../README.md)

# Operator UI

The operator UI is a server-rendered Go interface for one instance ([ADR 0152](../adr/0152-a-design-system-and-a-rail-for-the-operator-ui.md)). Every page links `tokens.css` first and `ui.css` second. A page keeps its own title and its own styles for what is unique. No page names a colour of its own.

This document describes the look. [`04-operator-ui.md`](04-operator-ui.md) describes the pages and their behavior.

## Identity

- The interface is ink on paper: warm light surfaces, dark ink and one interactive accent.
- Machine data uses the monospace stack with tabular numbers: IDs, MAC addresses, hashes and versions.
- The look stays calm. There are no gradients and no decorative colour.
- The only shadows belong to a dialog and to a floating overlay.
- Light and dark follow the system. The toggle at the foot of the rail stores the choice in the browser.
- The device-local web UI in `firmware/idf/` keeps the same identity. It embeds a compact stylesheet with these tokens and loads no external assets. Its portal, setup and diagnostics pages reuse the ink-on-paper palette, type scale, fields, cards and danger action.

## Colour roles

| Role | Token | Meaning |
|---|---|---|
| Page | `--pb-bg` | The page behind the cards |
| Card | `--pb-surface` | A card, a field or a panel |
| Recessed | `--pb-surface-sunken` | Code, the text preview, an inset area |
| Hover | `--pb-surface-hover` | A hovered row or button |
| Ink | `--pb-ink` | Text |
| Muted ink | `--pb-ink-muted` | Labels, hints, table heads |
| Faint ink | `--pb-ink-faint` | Disabled and empty |
| Hairline | `--pb-hairline` | A border |
| Strong hairline | `--pb-hairline-strong` | An emphasised border |
| Accent | `--pb-accent` | A link, the focus ring, the primary action |
| Accent hover | `--pb-accent-hover` | A pressed primary action |
| Accent background | `--pb-accent-bg` | The active rail entry |
| Ok | `--pb-ok`, `--pb-ok-bg` | A device or a save succeeded |
| Warn | `--pb-warn`, `--pb-warn-bg` | A device is late or its battery is low |
| Error | `--pb-error`, `--pb-error-bg` | A device or a file failed, or its battery is critical |
| Chart series | `--pb-series-awake`, `--pb-series-sleep` | Awake and sleep bars of the wake timeline |
| Text preview | `--pb-lcd-panel`, `--pb-lcd-pixel` | The LCD preview keeps its own palette ([ADR 0116](../adr/0116-a-pixel-font-for-text-previews.md)) |

Colour means state or data series and nothing else. A green border means ok, never decoration. `tokens.css` holds every value. A new page uses the roles, not a hex value.

## Type

- `--pb-text-xs` (0.8125 rem): labels and hints.
- `--pb-text-sm` (0.875 rem): table text and buttons.
- `--pb-text-md` (0.9375 rem): body text on a 1.5 line height.
- `--pb-text-lg` (1.5 rem): the page heading in the title line.
- The body uses the system stack. Machine data uses `--pb-font-mono` and tabular numbers.

## Space and shape

- Spacing follows a 4 px step: `--pb-space-1` to `--pb-space-5` (0.25 to 1.5 rem).
- Radii are 4, 6 and 8 px (`--pb-radius-sm`, `-md`, `-lg`).
- A panel carries one radius and no shadow. A dialog carries the only shadow.
- Motion is 120 ms (`--pb-motion`). A transition never delays an answer.

## Components

### Buttons

- One primary action per surface. It is the save or the confirm.
- A danger button names what it deletes.
- An editor card keeps its icon actions at the top right of its header.
- An icon button carries its label as tooltip and `aria-label`.
- A disabled button says why in a hint, not in a tooltip alone.

### Fields

- Every field carries a label. A value note names only the value the control needs.
- A plugin argument description is a tooltip on the label text.
- The field carries the description in `aria-describedby`.
- A field mirrors one key of the file. A form save changes only the keys it shows.
- A rejected value names the key. It never moves the operator to another page.
- The timezone field suggests common zones and keeps every valid zone.

### Tables

- A table lists objects. The name is the row title: bold and a link (`td.name`).
- Numbers are tabular and right-aligned (`td.num`).
- Machine data uses the monospace stack (`td.file`, `td.key`).
- Below 64 rem a list turns into cards. Each cell carries its column name as `data-label`.

### Page cards

- The pages list shows compact cards by default; the Cards and List icon buttons in the title bar switch between both views ([ADR 0266](../adr/0266-pre-rendered-page-previews-across-the-operator-ui.md), [0269](../adr/0269-page-cards-use-the-file-name-as-heading.md)).
- The cards sit on the page background and use the overview gap of 1 rem.
- The file name is the card heading above the preview, at the overview heading size. The preview shows the kind, so the card names no kind.
- A card carries one large saved preview, then the page title and the layout or rows.
- A text page shows its saved lines in the LCD box; a missing preview shows a placeholder.

### States

- A badge says `ok`, `late`, `never`, `battery low` or `battery critical`, and colour follows the state.
- A status line under the title reports the last action.
- A value note names a value the control needs. It is not an error.
- An empty state says what to do next, for example which file to create.

### Server log

- The log page shows lines in the monospace stack on a recessed surface inside one card.
- Long lines wrap inside the card, and the log area scrolls on its own.
- The page does not poll, and an empty log shows an empty state.

### Dialogs

- Every prompt and confirmation is one native `<dialog>` from `ui/dialog.js`.
- A rename asks for the name with its pattern.
- A delete names the references and marks its button as danger.
- Enter confirms a non-destructive dialog and cancels a danger one.
- The dialog carries the only backdrop and the only shadow of the interface.

### Device card

- One template renders the card on the overview and in the device editor ([ADR 0191](../adr/0191-the-device-card-lives-in-the-device-editor.md)).
- The overview shows the simple form: header, preview, plan, last contact and power.
- The editor adds the details block and the two commands *Signal* and *Next page…*. *Plan preview* and *Virtual display* form a link row below them ([ADR 0214](../adr/0214-a-queued-page-waits-for-the-next-sync.md)).
- A queued page shows as a *Next page* row with the page name and `next sync`. The page picker is a native dialog: one saved preview per image page, the name of a text page and one row per eligible page. It follows [ADR 0266](../adr/0266-pre-rendered-page-previews-across-the-operator-ui.md).
- A weak battery carries a badge in the header ([ADR 0202](../adr/0202-the-weak-battery-carries-a-badge.md)). `battery critical` also gives the card an error-coloured left border.
- A click on the preview opens the zoom dialog. The dialog sits outside the polled region.

### Wake timeline

- One lane per display shares one time axis. A filter row ticks the displays; a change applies at once, and *All* and *None* set the selection.
- The range row offers 5 minutes, 30 minutes, 1 hour, 6 hours and 24 hours. The default is the last hour. Earlier, later and *Now* move the window.
- Drag on the chart zooms to a range; Shift-drag pans through time and draws a translucent shifted window with a time-shift label. Each lane shades the named windows of its device plan.
- Two tabs right above the chart switch between Wake and Battery. Both share the display filter; the Battery view uses 24 h, 7 d, 30 d and 1 y ranges.
- Awake and sleep durations draw as bars: awake in `--pb-series-awake`. Unknown awake time is hatched. Sleep bars show their reason: ceiling in `--pb-series-sleep`, floor in `--pb-series-floor`, other in `--pb-series-other`.
- A sleep bar names the battery use of its phase when two wake rows carry readings. The Battery view draws one SoC curve per display with charge bands, start and end labels and a phase table.
- A button, motion, touch, expose deadline or power cycle is a mark with an icon. A resync is a small tick inside its awake phase. A filled key means button, a dot trail motion, a tap touch, an eye the expose deadline and the power symbol a power cycle. A diamond marks an active trigger, with its page and conditions in the tooltip.
- A lane draws a *no data before* band when the window starts earlier than its oldest stored day.
- Tooltips and wide sleep bars name the timer value and its source. The table repeats the icons and adds the *Next timer* column. The legend names sleep · ceiling, sleep · floor, sleep · other, plan window and trigger.
- Below 64 rem the chart scrolls sideways instead of shrinking its type.

### Rail and title bar

- The rail groups the sections ([ADR 0153](../adr/0153-an-overview-page-and-a-grouped-rail.md)). Overview, Pages, Plans and Playground stand above *Configuration* (Server, Plugins, Devices, Display types) and *Stats* (Server, Cache, Plugins, Devices, Logs). *System* holds Plugin binaries, Firmware, Maintenance and About. About sits at the bottom. The Stats entries carry their own icons: rack, database, gauge and pulse. They do not reuse the plug and display icons of Configuration, so the operator tells them apart at a glance.
- Every rail entry carries a 16 px type icon. The group heads carry none, because they link nowhere. An entry marks its page by key, so the two Plugins entries and the two Devices entries never light up together.
- The Everything else cards on the overview carry the same type icons ([ADR 0266](../adr/0266-pre-rendered-page-previews-across-the-operator-ui.md)).
- The icon takes `--pb-ink-muted`, a hover `--pb-ink` and the active entry `--pb-accent`.
- The title line carries the breadcrumb, the object and the page actions ([ADR 0156](../adr/0156-a-title-line-for-the-operator-shell.md)).
- The title bar actions share one size. A page styles its content, not the bar.
- The primary action sits in the title bar. The secondary actions move into a `⋯` menu below 40 rem. The icon view switch stays in the title bar.
- The command palette opens with `⌘K` or `Ctrl+K` and searches the sections and the objects.

## Light and dark

The palette uses `light-dark()`. `color-scheme` selects the branch, so a dark system switches every colour. The toggle sets `data-theme` on `<html>`.

![The overview in light mode](../images/ui/overview-light.png)

![The overview in dark mode](../images/ui/overview-dark.png)

## A new page

1. Parse the layout with `head`, `chrome` and `chrome-end`.
2. Link `tokens.css` and `ui.css`. Add page styles only for what is unique.
3. Name a role token, never a colour.
4. Use the shared fields, tables, states and the dialog helper.
5. Add the page to `scripts/ui-shots.mjs`, so a change has a before and an after.

## Decisions

[ADR 0152](../adr/0152-a-design-system-and-a-rail-for-the-operator-ui.md) (the design system and the rail) · [0153](../adr/0153-an-overview-page-and-a-grouped-rail.md) (the grouped rail) · [0156](../adr/0156-a-title-line-for-the-operator-shell.md) (the title line) · [0157](../adr/0157-drop-the-recent-widgets.md) (no recent widgets) · [0106](../adr/0106-self-updating-pages-with-htmx.md) (self-updating pages) · [0189](../adr/0189-the-ui-style-lives-in-the-design-documents.md) (the style guide is a document) · [0191](../adr/0191-the-device-card-lives-in-the-device-editor.md) (the device card) · [0214](../adr/0214-a-queued-page-waits-for-the-next-sync.md) (a queued page)
