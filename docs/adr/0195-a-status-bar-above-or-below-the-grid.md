# 0195: A status bar above or below the grid

- Status: Accepted, implemented
- Date: 2026-12-02
- Supersedes: the position of the band in [ADR 0167](0167-a-header-band-outside-the-page-grid.md), the page key of [ADR 0168](0168-a-header-band-per-display-type.md), the page `notices` switch of [ADR 0049](0049-plugin-widgets.md), the notices in a variant of [ADR 0110](0110-pages-serve-their-kind-and-name-variants.md), and the Playground snippet of [ADR 0055](0055-allowed-arg-values-and-gallery-form.md) and [ADR 0077](0077-the-widgets-page-has-no-gallery.md)
- Answers: issue #552

## Context

The header band always sits above the page grid. On some panels the bottom
edge looks better: the page starts at the top, and the chrome rests below it.
ADR 0168 put the band into the display type, because its content and height
depend on the panel. The position depends on the mounting and the layout, not
on the panel.

The page also carried a `notices` switch. Stale widgets are a failure signal,
so an operator should not hide it. The Playground still offered a snippet,
but no editor pastes that text any more.

## Decision

1. **The band is the status bar.** The display type key is `status_bar`, not
   `header`. Its fields stay: `height`, `page_indicator`, `temperature`,
   `humidity`, `clock` and `battery`. The old `header` and `status_line` keys
   stay readable and become the status bar.
2. **The device places the bar.** A device file may write
   `status_bar: footer` to put the bar below the grid. An absent key and
   `status_bar: header` keep it above. A text display has no status bar.
3. **The page only hides it.** A page writes `status_bar: false`. It carries
   no position and no content. The old `header: false` and `status_line: false`
   stay readable.
4. **The grid keeps the remaining area.** A header bar moves the cells down;
   a footer bar keeps them at the top. The rule separates the bar from the
   grid in both cases.
5. **The bar is always a status.** The page key `notices` is gone. Stale
   widgets always add their banner or their `!` mark. A banner may cover a
   footer status bar, because the warning comes first.
6. **The Playground has no snippet.** The palette, the preview and the
   inspector stay. The copy panel and its button are gone.

## Consequences

- One display type serves both mountings. Two devices of the same type may
  place the bar differently.
- A page editor has no device, so it previews the bar above the grid. The
  plan view, the virtual display and a preview with `device=` show the real
  position.
- The display type editor previews the status bar as a top strip. That is
  the content, not a device setting.
- Existing pages and display types keep working. Their old `header` and
  `status_line` keys read as `status_bar`.
- A page that wrote `notices: none` fails to load with a hint. Remove the key:
  the mark is not optional any more.
- The action rectangles and the page cache follow the bar, because both read
  the same display.
- The plugin protocol and the firmware do not change.
