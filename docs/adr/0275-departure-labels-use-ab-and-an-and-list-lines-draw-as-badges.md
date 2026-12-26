# 0275: Departure labels use ab and an and list lines draw as badges

- Status: Accepted, implemented
- Date: 2026-12-26
- Builds on: [ADR 0271](0271-a-hero-badge-before-the-value.md), [ADR 0273](0273-the-next-caption-always-names-the-departure.md)
- Supersedes: decision 1 of [ADR 0272](0272-a-clock-only-caption-names-the-departure.md), decision 1 of [ADR 0273](0273-the-next-caption-always-names-the-departure.md)
- Answers: issue #985

## Context

The route detail labels an arrival `an 14:52` in the list, values and next
widget. The next caption labels a departure `Abfahrt 11:17`. The two widgets use
different forms for the same pair of times. The operator accepts the short pair
`ab`/`an` instead of the long nouns `Abfahrt`/`Ankunft`. Both widgets must use
one form.

The next widget draws the line number as a filled badge before the destination
([ADR 0271](0271-a-hero-badge-before-the-value.md)). The list draws the line
number as plain bold text. The same line number looks different on one page.

## Decision

1. **Departure clock times use `ab` (`from` in English).** The list, values and
   next caption write `ab 14:35`. Arrival times keep `an` (`at` in English). The
   two widgets share the short `ab`/`an` pair.
2. **A relative time stays relative.** An auto caption below one hour reads `in
   5 min · ab 14:35`. `time: minutes` reads `in 5 min` or `jetzt`. A cancelled
   departure reads `ab 12:40`.
3. **The `ab` label drops first.** When the next caption with `ab` is wider than
   the cell, the label drops and the time stays. For a relative caption, `ab`
   drops from the clock time.
4. **The list draws the line number as a badge.** `design.Row` takes
   `LeadBadge` for its lead column. The lead uses the shared filled rounded
   badge at the row role. The badge follows the text and truncation rules of the
   row.
5. **`departures/next` keeps the hero badge.** The next widget still sets
   `Hero.Badge` to the line number.

## Alternatives

- **Use `Abfahrt` and `Ankunft` in both widgets.** Rejected: the longer nouns
  take room in the narrow list route detail and the next caption.
- **Keep the plain line column in the list.** Rejected: the line number has a
  different look in two widgets on one page.
- **Shrink badge text to fit the lead column.** Rejected: the line number must
  stay legible. A box too narrow shortens the label with an ellipsis.

## Consequences

- Both widgets use `ab` for a departure clock time and `an` for an arrival clock
  time.
- `time: clock` values now read `ab 14:35`. A text page line needs three more
  characters.
- The list line number is a badge. `sdk/design` changes, so every plugin that
  imports it raises its version.
- Decision 1 of [ADR 0273](0273-the-next-caption-always-names-the-departure.md)
  no longer applies. The caption keeps the `ab` label when it fits.

## References

- Issue #985
- [ADR 0271](0271-a-hero-badge-before-the-value.md), [ADR 0272](0272-a-clock-only-caption-names-the-departure.md), [ADR 0273](0273-the-next-caption-always-names-the-departure.md)
