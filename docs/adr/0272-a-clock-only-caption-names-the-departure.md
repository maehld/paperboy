# 0272: A clock-only caption names the departure

- Status: Accepted, implemented
- Date: 2026-12-26
- Builds on: [ADR 0270](0270-the-hero-keeps-a-caption-without-a-note.md), [ADR 0271](0271-a-hero-badge-before-the-value.md)
- Answers: issue #978

## Context

On the e1001 Familie page `departures/next` shows `Paderborn Hbf` with a clock
time below it. From one hour on the caption changed from `in 45 min · 11:17` to
`11:17`. Without a word before it, the bare time can read as an arrival.

The widget also left out the arrival at the route end. The list and the values
show the route detail `über ... · an 14:52` or `direkt · an 14:52`. The next
widget named only the via stops without the arrival. On the short Familie cell
the hero drops its details, so neither via nor arrival appears there.

## Decision

1. **A clock-only caption names the departure.** `departures/next` writes `Abfahrt
   11:17` (`Departs 11:17` in English) when the caption shows only a clock time.
   This covers `time: auto` from one hour on, `time: clock` and a cancelled
   departure. A relative caption stays `in 45 min · 11:17`, and `time: minutes`
   stays relative.
2. **The next details use the same route detail as the list and values.** The
   detail line shows the passed via stops with their arrival times and the
   arrival at the route end. Without passed via stops it reads `direkt · an
   14:52`. The departure delay and the platform or direction detail follow it.
3. **The hero still owns the fit.** The next details stay optional, and the hero
   drops them when the cell is too short or a line is too wide. The departure
   caption stays through `KeepCaption`.

## Alternatives

- **Write `ab 11:17`.** Rejected: `Abfahrt` matches the widget title and names
  the value directly.
- **Add the label only when it fits.** Rejected: the caption function has no
  cell width. The hero already shrinks the caption to fit, and `Abfahrt 11:17`
  is shorter than the relative caption.
- **Force the route detail into the short cell.** Rejected: the hero would
  shrink the value and caption below their readable size. Details remain
  optional.
- **Keep the via-only detail.** Rejected: an arrival is the missing half of the
  route detail in the list and the values.

## Consequences

- A clock-only caption on `next` never appears as a bare time.
- Taller cells show the route detail with the arrival; the 476 × 88 px Familie
  cell still shows only badge, destination and caption.
- `departures` raises its plugin version; the shared design package is
  unchanged.

## References

- Issue #978
- [ADR 0230](0230-departures-select-direction-and-locality-format.md),
  [ADR 0270](0270-the-hero-keeps-a-caption-without-a-note.md),
  [ADR 0271](0271-a-hero-badge-before-the-value.md)
