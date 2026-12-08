# 0203: A shared values widget

- Status: Accepted, implemented
- Date: 2026-12-06
- Builds on: [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md), [ADR 0202](0202-set-the-page-typography-from-the-display-text-scale.md)
- Answers: issue #599

## Context

Most plugins expose scalar values. Every image widget draws its own table.
The style and the order of the rows therefore differ from plugin to plugin. A
server-owned `paperboy/facts` widget is rejected: it moves data knowledge into
the server and breaks the plugin boundary ([ADR 0049](0049-plugin-widgets.md)).

## Decision

- Add `design.Values` to `sdk/design`. Each value has a label, a formatted
  value and a `Text` flag. A plugin owns the data, the formatting, the unit and
  the language; Paperboy only places the cell.
- The component takes an optional `title` and an ordered list of values. An
  empty title draws no header. The order is the priority. `ValuesOptions`
  carries the title and the divider width in `Rule`.
- A number uses the `Title` role. A text value uses the `Detail` role. The
  component takes the largest role that fits every value.
- A wide cell uses tiles. Four values take 2 × 2, six take 3 × 2 and eight take
  4 × 2. A tile grid needs a minimum width per tile; otherwise the values use a
  list. A narrow or tall cell and more than eight values use a list.
- When even the smallest role does not fit, the last values drop first.
- The shared component has no `density`, `columns` or font-size argument. The
  cell decides the layout, not the page. Old plugin arguments such as
  `columns` remain valid and are ignored for compatibility.
- `weather` gets a `values` widget with `title` and `values`. Its
  `condition-key` value is an enum with stable keys for plan conditions. The
  `condition` value keeps the localized text of a text page.
- The `values` widgets of `evcc`, `vicare` and `dexcom` move to the component.
  Their keys, labels and old arguments stay valid.

## Consequences

- A page composes several values cells. There is no cross-plugin values widget.
- Plugins keep control of their data and can leave a value out.
- The plugin protocol does not change. This is a Go SDK package.
- Precision, icons, trends, a tile/list switch and the other plugins follow
  later.
