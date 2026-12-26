# 0271: A hero badge before the value

- Status: Accepted, implemented
- Date: 2026-12-26
- Builds on: [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md) (the design language), [ADR 0204](0204-the-hero-and-the-chart-yield-optional-chrome.md) (the hero), [ADR 0270](0270-the-hero-keeps-a-caption-without-a-note.md) (the kept caption)
- Answers: issue #978

## Context

The e1001 Familie page gives `departures/next` a short cell. The hero drew the
line number as a label above the destination. That label row took about 30 px.
With `KeepCaption` the departure time stayed, but the whole hero shrank to
about 64 % of its roles.

The line number fits on the destination row. It needs its own group, because a
bare `R50` before `Paderborn Hbf` reads as part of the destination. A filled
rounded box keeps the number apart and gives it strong contrast on the four
gray levels.

## Decision

1. **`Hero` takes an optional `Badge`.** The badge sits on the value row before
   the value. It is bold white text at the `Body` role in a filled black
   rounded box.
2. **The badge shares the value row and the shrink.** Its width and the normal
   gap join the row width. Its height is the body line height, and the value
   row uses the larger of the value and badge heights. The hero scale shrinks
   the badge with the other roles.
3. **The badge follows the hero alignment.** Left, center and right align the
   whole row of badge and value.
4. **`departures/next` sets `Badge` to the line number.** It no longer sets the
   label `Linie <n>`. The destination stays the value and the departure time
   stays the caption. `KeepCaption` keeps the caption in a still shorter cell.

## Alternatives

- **Keep the line as a label above the value.** Rejected: the extra row forces
  the time and the destination below 65 % on the e1001 cell.
- **Put the line number as plain text before the value.** Rejected: it reads as
  a prefix of the destination without its own box.
- **Use an outlined box.** Rejected: the filled box has stronger contrast on
  the four gray levels and keeps the white line number crisp.
- **Draw the badge in the departures plugin.** Rejected: the hero owns the row
  layout, the shrink and the alignment.

## Consequences

- The e1001 next cell keeps the departure time near the normal type size. The
  destination stays large and the line number is a distinct badge.
- The badge is part of the shared hero, so another widget can use it.
- `KeepCaption` still guards the departure time in a still shorter cell.
- `sdk/design` changed, so every plugin that imports it raises its version
  ([ADR 0107](0107-plugin-builds-reach-installations.md)).

## References

- Issue #978
- [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md), [ADR 0204](0204-the-hero-and-the-chart-yield-optional-chrome.md), [ADR 0270](0270-the-hero-keeps-a-caption-without-a-note.md)
