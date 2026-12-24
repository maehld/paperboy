# 0262: N-ary layouts, hide and no variants

- Status: Accepted, implemented
- Date: 2026-12-24
- Builds on: [ADR 0261](0261-a-split-layout-for-image-pages.md) (split layout and format 6)
- Supersedes: [ADR 0110](0110-pages-serve-their-kind-and-name-variants.md) (page variants), [ADR 0112](0112-a-missing-page-file.md) and [ADR 0113](0113-a-page-rename-moves-its-variants.md) (variant file handling); amends [ADR 0185](0185-copying-a-page.md) (a copy writes one page file)
- Answers: issue #938

## Context

Operators think in rows and columns of elements. A binary split tree makes a row
of three widgets two nested layouts. Changing the first split then changes only
its pair, which is surprising. Operators also want one page for several image
display types without copying the layout for each type. A widget that is not
needed on one display type should simply disappear there.

## Decision

1. **A split has any number of children.** `split` is `row` or `column`, and
   `children` is a list of at least two nodes. A leaf carries `widget` and
   optional `args`. The old binary keys `ratio`, `first` and `second` are
   rejected with a hint.
2. **Each child carries an optional positive `weight`.** The default is `1`.
   Weights are decimals with at most two places; the model stores hundredths.
   Children divide the parent axis in proportion to their weights. Every
   boundary is rounded from the parent rectangle.
3. **A split line moves only its adjacent pair.** The pair keeps its total
   weight while the pointer moves the line. Other children keep their size.
   The layout card shows one weight field per child and its share.
4. **A widget leaf may carry `hide`.** The list names display types where the
   widget is not shown. Paperboy drops hidden leaves before dividing the
   layout. A split with one surviving child collapses to it; a split with none
   drops out. A whole group hides when all its leaves are hidden for the type.
5. **Pages have no variants.** One page name is one file, one kind and one
   layout. Text and image pages are separate pages with separate names.
   Devices and plans stay display-type agnostic; a text plan and an image plan
   can use separate page lists. The `variants` key is rejected with a hint.
6. **The page editor edits the n-ary tree and hide switches.** A matching split
   receives a new child at the chosen edge. The widget card shows one *Show on*
   switch per image display type. Text pages keep their character grid.
7. **Format 6 migration is simple.** Every old image page puts its widgets in
   reading order into one row; empty grid cells disappear. Each old variant
   file becomes a standalone page named `<page>-<label>` with the title of its
   parent. The migration report names the converted pages and tells the
   operator to update plans that need them. No layout is blocked.

## Alternatives

- **Keep the binary tree and add weights to leaves.** Pruning can work, but
  the grouping remains surprising and editor operations stay nested.
- **A priority field with automatic dropping.** Explicit `hide` per display
  type is predictable and needs no fit search or plugin minimums at render time.
- **Keep variants for text and image pages.** Variants duplicate pages and
  keep a second resolution path. Separate pages and plans are simpler.

## Consequences

- The editor, parser, composition and migration share one list model.
- A layout with three equal columns is one `row` with three children.
- Hiding a widget redistributes the space of its split without editing ratios.
- Old variant files become standalone pages during migration. Operators update
  plans that need those pages. A different arrangement needs its own page.
- Variants and their editor UI, API routes, list chips and copy/rename handling
  are removed.
