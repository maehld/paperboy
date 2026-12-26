# 0269: The prusalink keeps an offline printer from blocking a request

- Status: Accepted, implemented
- Date: 2026-12-26
- Builds on: [ADR 0149](0149-a-prusalink-plugin-for-printer-status.md) (the PrusaLink plugin), [ADR 0159](0159-show-an-offline-printer-in-the-prusalink-widgets.md) (the offline notice), [ADR 0126](0126-a-schedule-event-for-plugin-demand.md) (plugin demand)
- Amends: the last consequence of [ADR 0159](0159-show-an-offline-printer-in-the-prusalink-widgets.md)
- Answers: issue #973

## Context

A printer that does not answer can let the HTTP status request hang until its
15-second timeout. The plugin `Prepare` waited for that first fetch. The
firmware sync timeout is 15 seconds and the text poll timeout is 10 seconds.

An unreachable printer therefore let a page request cross the caller timeout.
The caller canceled, the host reported `context canceled`, and the page got no
offline notice. The first successful fetch also suppressed its `changed`
event, so an offline page cached before that answer would not redraw.

## Decision

1. `Prepare` waits at most two seconds for the first answer. It then serves
   the current snapshot. A printer that has not answered is offline at once.
2. The background fetch keeps the 15-second request timeout. It sends a
   `changed` event after the first successful answer when `Prepare` already
   served the offline notice, so that cached notice redraws.
3. The other decisions of [ADR 0159](0159-show-an-offline-printer-in-the-prusalink-widgets.md)
   stay unchanged.

## Alternatives

- **Wait for the full request timeout:** keeps the behavior of ADR 0159.
  Rejected, because the firmware and text poll timeouts cancel the request
  before the offline notice answers.
- **Return immediately without waiting:** a healthy printer on the local
  network would often show an offline notice first and redraw once. Two
  seconds keeps the normal case in one draw.

## Consequences

- An unreachable printer delays the first page by at most two seconds instead
  of up to 15 seconds.
- A slow first answer after two seconds shows the offline notice once and
  redraws when the first answer arrives.

## References

- Issue #973
- [ADR 0126](0126-a-schedule-event-for-plugin-demand.md), [ADR 0149](0149-a-prusalink-plugin-for-printer-status.md), [ADR 0159](0159-show-an-offline-printer-in-the-prusalink-widgets.md)
