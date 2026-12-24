# 0262: N-ary layouts with weights

- Status: Accepted, implemented
- Date: 2026-12-24
- Builds on: [ADR 0261](0261-a-split-layout-for-image-pages.md) (split layout and format 6)
- Answers: issue #938

## Context

Operators think in rows and columns of elements. A binary split tree makes a row
of three widgets two nested layouts. Changing the first split then changes only
its pair, which is surprising. A simple migration from the old grid also
becomes much smaller when a page can hold any number of children in one row.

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
4. **The editor edits the n-ary tree.** A matching split receives a new child at
   the chosen edge. Removing a child collapses a split with one child left.
   Text pages keep their character grid.
5. **Format 6 migration is simple.** Every old image page and its variants put
   their widgets in reading order into one row. Empty grid cells disappear.
   Variants and their map stay unchanged. A text page stays byte for byte.
   No layout is blocked.

## Alternatives

- **Keep the binary tree.** It can express the same layouts, but the grouping
  remains surprising and editor operations stay nested.
- **Only change the editor.** The data model stays a binary tree, so files from
  the editor cannot hold a row of three directly.

## Consequences

- The editor, parser, composition and migration share one list model.
- A layout with three equal columns is one `row` with three children.
- Old variants keep working and their image layouts convert in place.
- Editors store and compare weights instead of a single ratio.
