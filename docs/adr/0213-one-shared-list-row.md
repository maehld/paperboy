# 0213: One shared list row

- Status: Accepted, implemented
- Date: 2026-12-09
- Builds on: [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) (the design language), [ADR 0152](0152-a-tiny-role-for-dense-lists.md) (the Tiny role), [ADR 0205](0205-fill-agenda-and-departures-from-the-cell.md) and [ADR 0207](0207-compact-list-rows-and-value-first-tiles.md) (the list rows)
- Answers: issue #674

## Context

The design language has components for tiles, values, the hero and charts, but
not for a list row. `rss`, `github`, the departures and the agenda build their
rows by hand. Their hierarchy therefore diverged:

- `rss` and `github` draw a bold `Body` title with a `Tiny` meta line.
- the departures draw a bold line and time, with a small delay.
- the agenda draws the day heading, the time, the title and the `+N` count at
  the same size. Only the heading is bold.

After the fill change ([ADR 0205](0205-fill-agenda-and-departures-from-the-cell.md))
and the compact role ([ADR 0207](0207-compact-list-rows-and-value-first-tiles.md)),
the agenda rows grew to `Body` on a tall cell. They look oversized next to `rss`.

`Body` is the page's normal text and the anchor of the type scale. It is not a
separate list style. The missing layer is the row, not a new type role. A
seventh role would repeat `Detail` at 0.85 and contradict the closed scale of
[ADR 0152](0152-a-tiny-role-for-dense-lists.md).

## Decision

1. Add `design.Rows` and `design.Row`. The list owns the header, the row
   fitting, the lead and right columns, the dividers, the truncation order and
   the hierarchy. It returns the number of rows drawn, so the plugin reports
   the rest as `+N more`. `design.DrawRow` draws one row for a plugin that owns
   its list layout, such as the day groups of the agenda.
2. The hierarchy is fixed: a group heading uses `Detail` and bold; the primary
   line uses the row role; the meta, summary, note and right detail use `Tiny`;
   the lead and right columns use the row role.
3. The row role comes from the cell, not from the widget. `RowSize` picks
   `Micro` or `Body`. The agenda takes the shared role and gets no special size.
   A dense page uses a smaller cell or the `lines` override, not a new factor.
4. The plugin passes only the fields that its row uses. It drops an optional
   column when its own policy asks for it. The component drops the detail
   suffix and the note, then shortens the title.
5. The divider sits between rows, above group headings or nowhere, as an
   option. `RuleBetween`, `RuleHeadings` and `RuleNone` select the mode. A
   header uses `Detail` bold. A muted row uses the secondary ink; on a one-bit
   panel it strikes its title, also on a group heading. A rule of zero draws
   one pixel.
6. The row role shrinks to `Micro` when a title does not fit. The meta lines
   drop before the role drops. A block with few rows stretches to twice its
   natural pitch at most and is centered.

## Consequences

- `rss/feed`, `github/list`, the departures and the agenda use the component.
  The departures and the agenda moved onto it in issue #675.
- All lists share one hierarchy and one rule rhythm. The agenda loses its
  special `Body` row and matches `rss`.
- The component carries fields for the lead, the right columns and a heading
  that `rss` and `github` do not use yet. The departures and the agenda need
  them; no plugin invents its own row.
- The change to `sdk/design` raises the version of every plugin that imports
  it ([ADR 0107](0107-plugin-builds-reach-installations.md)).
- The screenshots of the affected plugins change. The design gallery shows a
  list sample.
