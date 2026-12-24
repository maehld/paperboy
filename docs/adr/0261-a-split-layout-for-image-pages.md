# 0261: A split layout for image pages

- Status: Accepted, implemented
- Date: 2026-12-24
- Builds on: [ADR 0049](0049-plugin-widgets.md) (plugin widgets), [ADR 0110](0110-pages-serve-their-kind-and-name-variants.md) (page kinds and variants), [ADR 0183](0183-a-role-based-instance-layout-and-the-v3-migration.md) (instance migration and snapshots), [ADR 0208](0208-the-layout-uses-logical-pixels-and-a-display-scale.md) (logical pixels)
- Answers: issue #938
- Supersedes: [ADR 0128](0128-a-default-grid-per-display-type.md) (a default grid per display type); the box move and resize interaction of [ADR 0085](0085-moving-and-resizing-widgets.md)
- Amends: [ADR 0049](0049-plugin-widgets.md) (image page model and widget size hints), [ADR 0110](0110-pages-serve-their-kind-and-name-variants.md) (layout keys of pages and variants)

## Context

An image page is a grid of cells. Each cell has `at` and `span`, and the page
carries a `grid` size ([ADR 0049](0049-plugin-widgets.md),
[ADR 0128](0128-a-default-grid-per-display-type.md)). Widgets declare their
preferred sizes as spans of a 6 × 8 reference grid. The editor maps those spans
onto the page grid and uses them as palette hints. Widgets already report
`min_width` and `min_height` in pixels and draw from the actual cell size.

The grid forces one density on every layout. Few widgets want coarse cells.
Many widgets want fine cells for ratios such as 60/40. The operator changes the
grid when widgets come or go. Empty cells hold gaps. Placement needs cell
arithmetic and avoids overlaps.

Operators think in splits. The first widget takes the page. The next widget
splits a pane into two parts. Each later widget splits one pane again. The
geometric relation is a ratio, and a divider line shows it directly.

Text pages use a character grid of boxes ([ADR 0118](0118-text-boxes-and-overflow.md)).
A ratio split does not fit a character grid, so text pages keep their model.

## Decision

1. **An image page carries a split tree.** The key `layout` replaces `grid` and
   `cells`. A node is a widget leaf or a split:

   ```yaml
   title: Morning
   kind: image
   style:
     divider: true
   layout:
     split: row
     ratio: 0.4
     first:
       widget: weather/current
     second:
       split: column
       ratio: 0.5
       first:
         widget: paperboy/clock
       second:
         widget: paperboy/battery
   ```

   A widget leaf carries `widget` and its optional `args`, as a cell does today.
   A split carries `split`, an optional `ratio`, and the children `first` and
   `second`. `split: row` places the children side by side. `split: column`
   places the first child above the second. The parser rejects unknown keys and
   missing children with a hint.

2. **A ratio has two decimals.** `ratio` is the share of the first child,
   from 0.01 to 0.99. It defaults to 0.5. The second child takes the rest. The
   model stores the ratio as an integer from 1 to 99 hundredths. The parser
   rejects a value outside the range or with more than two decimals and gives
   a hint. The editor writes normalized values such as `0.4`.

3. **The server flattens the tree into pixel rectangles.** The page area is
   the display size without the status bar. Along the split axis, the first
   child takes `round(size × ratio / 100)`, rounded from the parent rectangle.
   The second child takes the rest. Recursion therefore accumulates no rounding
   error. A widget receives a cell in panel pixels as today. The render
   request to a plugin does not change.

4. **`style.divider: true` draws a rule at each split boundary.** Splits farther
   down the tree draw their own line inside their parent pane.

5. **Widgets declare pixel minimums only.** A widget description carries
   `min_width` and `min_height` in pixels. It carries no grid spans. The
   plugin protocol rises to 15 and removes the `sizes` field and the `Span`
   type. The 6 × 8 reference grid leaves the current model. The editor
   compares a pane's pixel size with the minimums to mark a non-fitting
   widget in the palette. The actual cell size decides whether the widget
   fits, and a widget reports `ErrTooSmall` as today.

6. **`paperboy/blank` provides empty space.** It is a built-in widget without
   arguments. It draws nothing and never returns `ErrTooSmall`. It is a normal
   leaf, so a divider line can border it. An empty pane replaces the gaps of
   the grid.

7. **The editor works with pointer and with fields.** The first placed widget
   fills the page. A palette widget drags onto a pane with pointer events, so
   mouse and touch from the thumbnail share one path. A drop on an edge splits
   the pane along that edge, drops the widget into the new half and starts at
   `ratio: 0.5`. A drop on the center replaces the widget of the pane. The
   board highlights the target: the whole pane for a replace or the half for a
   split. A placed widget drags onto another pane to swap the two widgets.
   Removing a widget collapses the parent split, and the sibling takes the
   pane's area. Adding to the selected pane offers row and column splits.

   The split line is a drag handle. A drag snaps to 1 % steps and shows the
   shares in a tooltip. Arrow keys move the line by 1 %. A double click returns
   the split to 50/50.

   A layout card edits the split around the selected node. It offers row and
   column splits as icon buttons for a pane, and shows the selected split or
   the parent split of the selected pane. Two icon buttons pick `row` or
   `column`; a `Ratio` field takes 0.01 to 0.99 with at most two decimals. It
   names both direct children, so a nested split is visible. An invalid value
   shows a hint and leaves the model unchanged. A separate widget card keeps
   the widget arguments of the leaf and an icon button to delete or clear it.
   Icon actions sit at the top right of their card with their label as tooltip.
   The fields give exact values and a path without a pointer. Undo and redo
   icon buttons in the board card cover pointer edits, field edits, split,
   collapse and ratio changes.

8. **Text pages keep their character grid.** A text page still carries boxes
   with `at`, `span`, a text or value and an overflow policy. It has no
   `layout`.

9. **Format 6 replaces the grid on image pages.** The manifest format rises to
   6. A new image page starts with a single pane, independent of the display
   shape. The migration converts image page files and their variants:

   - An image display type loses its `grid` key.
   - A grid tiling converts to a split tree when a full horizontal or vertical
     line separates its cells recursively. Empty grid area becomes
     `paperboy/blank` leaves. The conversion snaps split ratios to hundredths.
   - A tiling without such a separating line cannot become a split tree. The
     migration lists each such page and stops before it changes the instance.
     The operator converts those pages by hand and repeats the migration.

10. **The operator migrates from the operator UI.** Paperboy starts a supported
    older instance in migration mode instead of refusing to start. Migration
    mode serves only the migration page and its assets. Device routes answer
    `503`. Plugins and background loops do not start. The migration page uses
    the UI password and host checks of the old manifest.

    The page shows the dry-run report before it writes anything. The report
    names changed display types and pages, notes, and pages that need manual
    conversion. A confirm button then runs the same migration as
    `paperboy migrate`. It snapshots `config/` under `state/migrations/v5-<stamp>/`,
    converts a staged tree, validates it and swaps it in. A failed run leaves
    the instance unchanged and shows the error and snapshot path.

    On success the server loads the new configuration and returns to normal
    operation without a restart. The migration page then leads to the
    dashboard. A half-finished swap keeps the migration marker and refuses a
    normal start, as today. The CLI command stays for recovery and automation.

## Alternatives

- **Keep the grid and make it finer.** Rejected: a fine grid increases the
  arithmetic for every placement, and a coarse grid cannot express ratios.
- **Store columns and rows with weights.** Rejected: mixed nested layouts need
  a tree of tracks, and spanning cells still need coordinates.
- **Store free rectangles with position and size.** Rejected: overlaps and
  holes need checks, and a divider between two neighbours is not local.
- **Use an empty leaf for gaps.** Rejected: it adds a second node type to the
  parser, renderer and editor. A built-in blank widget keeps one leaf type and
  stays visible in the editor.
- **Keep the grid model beside the split tree.** Rejected: two models double
  the parser, renderer, editor and test surface. The migration converts once.
- **Use arbitrary ratios.** Rejected: long decimal numbers make page files
  noisy. Hundredths give about 3 to 8 pixels per step on shipped panels.
- **Use the split tree on text pages.** Rejected: text maps to character
  columns and rows. Pixel ratios cannot align with a character grid.
- **Keep the widget `sizes` as palette hints.** Rejected: it keeps the retired
  6 × 8 reference grid in the plugin protocol. Pixel minimums and `ErrTooSmall`
  give accurate fit checks for arbitrary pane sizes.
- **Keep the CLI migration as the only path.** Rejected: the operator wants the
  migration in the operator UI. The CLI remains for recovery and automation.
- **Give each page its own version and migrate on open.** Rejected: devices
  render pages without opening them. Both layout models would stay alive, and
  migration on read would write files during a device sync.

## Consequences

- An operator edits proportions by dragging a line. The grid size disappears
  from pages and display types.
- The render request to a plugin stays unchanged. The widget description
  protocol rises to 15, every shipped plugin drops its `sizes` declarations
  and raises its version.
- The 6 × 8 reference grid disappears from current pages, display types and
  widget descriptions. It remains only in the old ADRs.
- A palette fit check uses a pane's pixels and `min_width`/`min_height`. A
  widget without minimums gets no fit warning.
- A page cannot form a non-slicing tiling such as a pinwheel. Such layouts are
  rare on dashboards and need a different page shape.
- A `paperboy/blank` leaf adds an entry to the tree and a render request to
  the built-in plugin. It costs no external plugin process.
- A third becomes `0.33` or `0.67`. The border moves by less than 0.34 % of the
  pane compared with an exact third.
- Format 6 is a breaking instance change. The migration UI handles slicing
  layouts with gaps. An operator must convert non-slicing layouts such as a
  pinwheel to another page layout by hand.
- During migration the device API answers 503. Devices keep their current
  screen until the migration finishes and their next sync succeeds.
- The migration needs a writeable `config/`. A read-only instance shows the
  report but cannot confirm the migration.
- The editor replaces box move and resize handles with split handles and a
  divider drag. The page preview and virtual display draw from the same tree.
