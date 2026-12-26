# 0269: Page cards use the file name as heading

- Status: Accepted, implemented
- Date: 2026-12-26
- Amends: [ADR 0266](0266-pre-rendered-page-previews-across-the-operator-ui.md)
- Answers: issue #972

## Context

ADR 0266 made each page card show four table values below a small preview.
The card repeated the kind, although the preview shows whether a page is an
image page or a text page. The file name sat below the preview and competed
with the page title.

The overview device card heads its card with the object name above the preview.
The pages list marks the file name as the row title.

## Decision

1. **The page card heading is the file name.** It sits above the preview at
   the heading size of the overview device card.
2. **The card omits the kind.** The preview shows whether a page is an image
   page or a text page.
3. **Below the preview sit the page title and the layout or row count.** The
   card shows no other table value.
4. **The Cards and List switch sits in the title bar as icon buttons.** Both
   buttons carry their label as tooltip and `aria-label`. The switch stays in
   the title bar below 40 rem, and the browser remembers the chosen view as
   in ADR 0266.

## Alternatives

- **Keep the kind as text on the card.** Rejected. The preview already shows
  the page kind.
- **Use the page title as the card heading.** Rejected. The file name is the
  page identity and the row title of the list.

## Consequences

- A page card reads like a device card on the overview.
- The card no longer repeats the kind of the preview.
- The list table keeps its Kind column.

## References

- Issue #972
- [ADR 0266](0266-pre-rendered-page-previews-across-the-operator-ui.md)
