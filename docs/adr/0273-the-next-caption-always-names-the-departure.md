# 0273: The next caption always names the departure

- Status: Accepted, implemented
- Date: 2026-12-26
- Supersedes: decision 1 of [ADR 0272](0272-a-clock-only-caption-names-the-departure.md)
- Answers: issue #978

## Context

ADR 0272 prefixed `Abfahrt` only on a clock-only caption. The relative
caption `in 45 min · 11:17` stayed without the word. The operator wants
`Abfahrt` before every departure time when the caption line has room for it.

On the e1001 Familie cell the caption line has 460 px. `Abfahrt in 5 min ·
14:35` needs 262 px at the `Detail` role and fits there. A narrow cell cannot
hold the longer caption beside its time.

## Decision

1. **`departures/next` starts every caption with its departure label.** The
   localized `Abfahrt` or `Departs` precedes each mode: `Abfahrt in 45 min ·
   11:17`, `Abfahrt in 45 min`, `Abfahrt jetzt`, `Abfahrt 11:17` and `Abfahrt
   12:40` for a cancelled departure.
2. **The label drops before the time.** `renderNext` measures the caption with
   the label against the cell width at the `Detail` role. When it is wider, the
   label drops and the caption keeps its time. The label never shrinks the hero
   or removes the departure time.
3. Decision 2 and decision 3 of ADR 0272 stay unchanged.

## Alternatives

- **Keep the label only on a clock-only caption.** Rejected: the operator asks
  for the label on every departure time.
- **Keep the label and let the hero shrink.** Rejected: the label must not cost
  type size when the row is narrow.
- **Put the label on its own line.** Rejected: the short cell has no line for
  it, and the departure time stays the caption.

## Consequences

- Every next caption names its departure when the cell is wide enough.
- A narrow cell drops `Abfahrt` first and keeps the time unchanged.
- `departures` raises its plugin version; the shared design package is
  unchanged.

## References

- Issue #978
- [ADR 0272](0272-a-clock-only-caption-names-the-departure.md)
