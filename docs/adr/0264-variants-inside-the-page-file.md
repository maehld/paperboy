# 0264: Variants inside the page file

- Status: Accepted, implemented
- Date: 2026-12-25
- Builds on: [ADR 0261](0261-a-split-layout-for-image-pages.md) (split layout), [ADR 0262](0262-n-ary-layouts-and-no-variants.md) (n-ary layouts and fixed sizes)
- Supersedes: the no-variants decision of [ADR 0262](0262-n-ary-layouts-and-no-variants.md) and the variant file model of [ADR 0110](0110-pages-serve-their-kind-and-name-variants.md), [ADR 0112](0112-a-missing-page-file.md) and [ADR 0113](0113-a-page-rename-moves-its-variants.md)
- Answers: issue #949

## Context

Format 6 removed page variants. One page file serves every display type of its
kind. The split layout with weights, fixed sizes and aspects covers many size
differences, and the page editor switches the preview display type in place.

Some pages still need a different arrangement for a panel: a portrait Sticky
needs a column where a landscape E1001 uses a row, and a small panel needs fewer
panes or another text grid. Display-specific pages in a plan or plans per
display type would move the display type into scheduling and duplicate plans.

## Decision

1. **A page file carries optional variants.** The top-level page is the base
   layout. The `variants` map is keyed by display type and holds that type's
   alternative layout, cells, style, status bar switch and text overflow.

   ```yaml
   title: Übersicht
   kind: image
   layout: { widget: weather/current }
   variants:
     sticky:
       layout:
         split: column
         children:
           - { widget: calendar/agenda }
           - { widget: weather/current }
   ```

2. **A variant belongs to one display type.** There are no labels and no shared
   variant across several display types. A page still has one file, one hash,
   one history and one copy, rename and delete.

3. **A variant inherits title and kind.** It cannot carry `title`, `kind` or
   `variants`; the parser rejects those keys with a hint. An image page has
   image variants with `layout`; a text page has text variants with `cells`.
   Text and image variants never mix on one page.

4. **The base stays the fallback and remains reachable.** A configured display
   type without a variant is served by the base layout. The editor does not
   create a variant for the last display type of the page's kind that still
   uses the base. The page API refuses such a save, so the base is always
   reachable through one display type in the editor. A file written by hand
   with variants for every configured type still loads; the editor can remove
   a variant.

5. **Resolution happens by display type.** The runtime selects the variant
   named by the device's display type, or the base layout. The preview resolves
   the draft the same way. Plans and devices stay display-type agnostic: a plan
   still names page names only.

6. **The display type switch marks variants.** A small icon behind a display
   type name means that the type has its own variant. A click edits that
   variant, or the base when the type has none. A toggle button next to the
   display type switch is active when the current type has a variant. Turning
   it on creates a variant from the active layout and page settings. Turning
   it off removes the variant and returns the type to the base layout. It asks
   for confirmation only when the variant differs from the base. The operator
   edits the draft and saves the page once.

7. **The parser and encoder stay strict.** Variants validate like their page
   kind. The encoder writes the map in display type order and leaves the
   defaults out. `AllCells` includes base and every variant, so plugin
   references, status queries and demand see the whole page.

## Alternatives

- **Display-specific pages in a plan.** The plan would name pages per display
  type, and cursor, triggers, queue, warm pass and fit checks would learn about
  display types. Rejected.
- **Plans per display type.** Every plan would duplicate windows, refresh
  intervals and triggers, and drift over time. Rejected.
- **Separate variant files.** Labels, orphan files, `?file=` addressing and
  multi-file copy and rename return. Rejected; one page stays one file.

## Consequences

- Plans stay small and independent of display types.
- The editor edits variants in place through the existing display type switch.
- A variant is a full layout with its own style, status bar switch and
  overflow. Creating it copies the base settings; later changes to the base do
  not rewrite it.
- A page with a variant is still one file, so one save writes all variants and
  one history version keeps them.
- Format 6 stays current: `variants` is optional and existing pages are valid.
