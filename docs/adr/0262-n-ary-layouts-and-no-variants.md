# 0262: N-ary layouts with weights and fixed sizes, no variants

- Status: Accepted, implemented
- Date: 2026-12-24
- Builds on: [ADR 0261](0261-a-split-layout-for-image-pages.md) (split layout and format 6)
- Supersedes: [ADR 0110](0110-pages-serve-their-kind-and-name-variants.md) (page variants), [ADR 0112](0112-a-missing-page-file.md) and [ADR 0113](0113-a-page-rename-moves-its-variants.md) (variant file handling); amends [ADR 0185](0185-copying-a-page.md) (a copy writes one page file)
- Answers: issue #938

## Context

Operators think in rows and columns of elements. A binary split tree makes a row
of three widgets two nested layouts. Changing the first split then changes only
its pair, which is surprising. One page must also serve every display type of
its kind without a copy per type. A few rows or banners need a fixed length or
aspect while the remaining widgets fill the rest.

## Decision

1. **A split has any number of children.** `split` is `row` or `column`, and
   `children` is a list of at least two nodes. A leaf carries `widget` and
   optional `args`. The old binary keys `ratio`, `first` and `second` are
   rejected with a hint.
2. **Each child is filling or fixed.** A filling child carries an optional
   positive `weight`, default `1`. Weights are decimals with at most two places;
   the model stores hundredths. A fixed child carries either `size` in base
   pixels (scaled by the display's `text_scale`) or `aspect` as width / height.
   A row computes a fixed width from the height; a column computes a fixed
   height from the width. Fixed children shrink proportionally when they exceed
   the area. Filling children share the remaining space by weight. Fixed
   children that leave room with no filling child leave the rest empty. A child
   cannot combine `weight` with `size` or `aspect`, nor `size` with `aspect`.
   The root carries none of the three.
3. **A split line moves only its adjacent pair.** A flexible pair keeps its
   total weight while the pointer moves the line. A fixed child changes its
   size or aspect, and the filling siblings absorb the difference. Other
   children keep their size.
4. **The page editor edits the n-ary tree directly.** A matching split receives
   a new child at the chosen edge. Removing a child collapses a split with one
   child left. The Layout card starts with a tree of splits and panes; a click
   selects a node on the board and in the fields below. Selecting a split
   shows its direction and one sizing row per child: fill weight, base pixels
   or aspect, and its share. Selecting a pane edits its own sizing row. Text
   pages keep their character grid.
5. **One page serves every display type of its kind.** A page name is one file,
   one kind and one layout. The `variants` key is rejected with a hint. Plans
   and devices stay display-type agnostic; text and image pages are separate
   pages with separate names. The page editor board title line has a display type
   switch that previews the same draft on any type of the page's kind without saving
   or reloading. `?display=` follows the preview for a reload or a shared link.
   The Playground uses the same switch and previews the widget on the full
   display canvas; width and height fields shrink the preview.
6. **Format 6 migration is simple.** Every old image page and its variants put
   their widgets in reading order into one row. Empty grid cells disappear.
   Each old variant file becomes a standalone page named `<page>-<label>` with
   the title of its parent. Text pages stay byte for byte. The migration report
   names the converted pages and tells the operator to update plans that need
   them. No layout is blocked.

## Alternatives

- **Keep the binary tree.** It can express the same layouts, but the grouping
  remains surprising and editor operations stay nested.
- **Keep variants for text and image pages.** Variants duplicate pages and keep
  a second resolution path. Separate pages and plans are simpler.
- **Only change the editor.** The data model stays a binary tree, so files from
  the editor cannot hold a row of three directly.

## Consequences

- The editor, parser, composition and migration share one list model.
- A layout with three equal columns is one `row` with three children.
- A fixed banner keeps its height or shape while the filling pane grows.
- Old variant files become standalone pages during migration. Operators update
  plans that need those pages. A different arrangement needs its own page.
- Variants and their editor UI, API routes, list chips and copy/rename handling
  are removed.
