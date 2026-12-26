# 0270: The hero keeps a caption without a note

- Status: Accepted, implemented
- Date: 2026-12-26
- Amends: decision 2 of [ADR 0204](0204-the-hero-and-the-chart-yield-optional-chrome.md)
- Answers: issue #978

## Context

On the e1001 the Familie page gives `departures/next` a 476 × 88 px cell at
`text_scale: 1.85`. With a 29.6 px body text, the hero fits label, destination
and time only below 65 % of its roles. ADR 0204 dropped the caption instead.
The widget then showed only line and destination at a large size without the
departure time. The departure time is essential for the next widget.

ADR 0204 held a caption and a note only when both were present. A cancellation
is the only case with a note. A normal departure has a caption alone, so
`KeepCaption` did not keep its departure time.

## Decision

1. A hero with `KeepCaption` holds each present line of its caption and note.
   It shrinks the roles below 65 % until the value, label, badge, caption and
   note fit. If even the smallest type cannot keep those lines, it returns
   false instead of drawing the value without them.
2. It drops details before it shrinks below the floor. It still drops a line
   wider than the cell instead of adding an ellipsis.
3. `departures/next` sets `KeepCaption`. The departure time stays on a short
   cell even when the widget gives the time less room.

## Alternatives

- **Lower the floor for every hero.** Rejected: other widgets drop optional
  chrome before they use tiny text.
- **Add a second flag for a caption without a note.** Rejected:
  `KeepCaption` already names the intent. Requiring a note was an accident of
  its first user.
- **Draw the time on its own line.** Rejected: the widget would own a second
  hero layout and leave the shared scale.

## Consequences

- The next widget keeps the departure time on an e1001 cell of 476 × 88 px.
- A cell too small to keep the caption or note draws no hero and makes the
  widget answer `ErrTooSmall`.
- `weather/current` keeps the condition and the next rain event as before.
- A kept caption or note shrinks below the floor when it is the only optional
  line.
- `sdk/design` changed, so every plugin that imports it raises its version
  ([ADR 0107](0107-plugin-builds-reach-installations.md)).

## References

- Issue #978
- [ADR 0204](0204-the-hero-and-the-chart-yield-optional-chrome.md)
