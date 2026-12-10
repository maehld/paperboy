# 0196: The status bar carries the messages

- Status: Accepted, implemented
- Amended by: [ADR 0219](0219-the-battery-icon-is-a-shopicons-pictogram.md)
- Date: 2026-12-03
- Supersedes: the banner part of [ADR 0020](0020-akkuwarnung-trmnl.md), [ADR 0162](0162-widget-actions-and-the-plugins-choices.md), [ADR 0184](0184-the-battery-warning-names-the-remaining-runtime.md) and [ADR 0195](0195-a-status-bar-above-or-below-the-grid.md)
- Answers: issue #556

## Context

Paperboy showed stale widgets, low battery and a failed action as banners at the
bottom of the page. A banner covered a footer status bar. It repeated chrome
that the page already had, and it mixed two visual languages.

The status bar already holds the page title, readings, clock and battery. It is
the natural place for a message about the page or the device. A warning is not
permanent, so it may replace the chrome for one render.

## Decision

1. **The status bar is the only message place on an image page.** Stale
   widgets, a low battery and a failed action replace its content. No banner
   exists, and `WithBanner` is gone.
2. **A message shows the bar.** A page may write `status_bar: false`. A message
   activates the bar for that render anyway. The bar keeps the device position.
3. **The grid shrinks for a forced bar.** The cells get the smaller area. A
   stale page renders twice: once for the widget result and once with the
   message. A hidden bar appears in the second pass.
4. **The inline form comes first.** With room, the message is a rounded inverted
   chip after the title, and the right group stays. The message keeps its full text.
   It never shrinks or truncates to make room for the title or the right group.
   Otherwise the whole bar becomes the message.
5. **The message has a priority.** A failed action wins over a low battery
   message, and both win over a stale widget. The bar shows one message.
6. **The details stay outside the bar.** The bar shows the short mark
   *Outdated* for a stale page. The full stale list stays in the log and on the
   device card. The action reason stays in the log.
7. **A low battery highlights the gauge.** The inline form draws the battery
   gauge as a warning. Below 10 % the full-screen battery warning stays.
8. **A text display keeps its mark.** It has no pixel status bar, so it keeps
   the `!` marker and the notice lines.
9. **The bar gets the message as arguments.** `message`, `message_kind` and
   `battery_warn` reach the built-in `paperboy/status-bar` widget.

## Consequences

- A warning no longer covers the page or a footer bar.
- A stale page renders twice: once for the widget result and once with the
  message. This is rare and keeps the bar layout correct.
- An action failure re-renders the page as a notice. The page cache stays
  untouched.
- The page cache key includes a low battery message, so a warning page does not
  replace the plain page.
- A message that is too long for the whole bar shrinks or truncates. The full
  stale list stays in the log and on the device card; the action reason stays
  in the log.
- The inline form loses room for the title and the right group. The bar grows
  to the full form instead of drawing unreadable text.
- The plugin protocol and the firmware do not change.
