# 0246: Give motion wakes the input listen window

- Status: Accepted, implemented
- Date: 2026-12-21
- Amends: [ADR 0242](0242-wake-on-motion-on-the-sticky.md)
- Related: issue #815

## Context

A motion wake runs a normal sync with `reason: "motion"` (ADR 0242). The
server treated only button, touch, menu and result wakes as input. It
answered a motion wake with `listen_s: 0`, so the Sticky went back to deep
sleep at once. An operator who picks up the display then has no time to press
a button or tap it.

## Decision

The server counts a motion wake as input for the listen window. It answers
`listen_s: 20` on an image display. The window serves the next key press, tap,
swipe or expose view like after a button or touch. A motion wake still does
not page or trigger a button event.

## Alternatives

- **Keep `listen_s: 0`.** Rejected. The display sleeps before the operator can
  interact with it.
- **Keep awake until the next timer wake.** Rejected. This costs battery after
  every pickup.

## Consequences

- The Sticky stays reachable for 20 seconds after a motion wake.
- A motion wake costs 20 seconds of awake time when no input follows.
- Motion wake stays one-shot for the following sleep (ADR 0242).
