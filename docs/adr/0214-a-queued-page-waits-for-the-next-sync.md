# 0214: A queued page waits for the next sync

- Status: Accepted, implemented
- Date: 2026-12-09
- Builds on: ADR 0042 (device API), 0080 (state per MAC), 0133 (the cursor holds the page), 0142 (a manual alert waits for the next sync), 0158 (plans), 0191 (the device card)
- Answers: issue #668

## Context

An operator can preview a page and signal one device, but cannot show one page once. A plan edit would persist, and it would change the rotation for every device of the plan. A temporary plan has the same weight.

The device drives every request. Paperboy has no channel to a sleeping device, so a request waits for the next sync. The manual alert already has this shape: a one-shot request in the device state with an expiry ([ADR 0142](0142-a-manual-alert-waits-for-the-next-sync.md)).

The page cursor must keep the rotation. A queued page is a one-sync overlay, not a cursor move; otherwise `on_refresh: current` would keep it.

## Decision

1. A queued page is a request in the device state: `pending_page` with `name`, `at` and `until`. The state holds one request per device.
2. The next sync consumes it after the trigger and button handling and after the timed rotation step. The sync serves the page in place of the cursor page, and the cursor keeps the rotation. The next sync therefore returns to the plan.
3. A trigger that decides the page for that sync wins. The request is discarded with a log line.
4. A page-changing button (`next`, `previous`, first or last) cancels the request. A home sync keeps the cursor and consumes the request.
5. The plan wins at consume time. The page must be in the effective rotation and fit the display type. A page that left the rotation resolves by `on_refresh` for that one sync, like any page that left the list.
6. The request lasts one hour, like the manual alert. An expired request is dropped with a log line.
7. The device card keeps two commands: `Signal` and `Next page…`. The plan preview and the virtual display move into a quiet link row. A queued page shows a `Next page` row with the name and `next sync`; the row has no cancel action.
8. `Next page…` opens a native dialog. It lists only the pages of the effective rotation that fit the display type. An image page shows its preview, a text page its name. The dialog marks the showing page and preselects the queued page or the first other page. The footer carries `Clear queued page` while a request exists, then `Cancel` and `Queue page`.
9. Text displays consume the request at their next sync. The text poll reads a copy and never consumes it, like the manual alert.
10. `POST /api/devices/{id}/queue` and `POST /api/devices/{id}/queue/clear` sit in the UI routes. Every write takes the state lock, snapshots and writes the file outside the lock.
11. No protocol change and no instance format bump. The state file gains one additive field.

## Consequences

- The operator shows one page once without a plan edit. The page arrives at the next sync, up to one refresh interval away.
- The rotation continues as if the queued page were not there. The page after the overlay comes from the cursor, not from the queued page.
- A queued page does not wake a sleeping device and does not override a trigger that decides the page.
- The picker lists the rotation of the moment the editor loaded. The handler refuses a page that is no longer eligible.
- A second request replaces the first. A clear in the dialog removes it.
- The card gains one command and moves two views into a link row. The overview card still has no actions ([ADR 0191](0191-the-device-card-lives-in-the-device-editor.md)).
- A plan slower than an hour can lose the request before the next sync. The card names the expiry through its absence: the row is gone.
- The dialog offers the rotation at the moment the page opens. A trigger page is not in that list.

## Alternatives

- **A select in the plan view.** It ties a device action to the plan of every device and hides the state on another page (direction 1 of the issue).
- **A link in the device card.** The card already carries the commands; a link next to the current page keeps the result away from the state (direction 2).
- **The zoom dialog.** The preview is a view, and the queue state would live in a window that closes (direction 3).
- **Move the card actions into the title bar.** The title bar belongs to the device file. Signal and Next page are device commands, and on a phone the bar moves them next to Delete (ADR 0156).
- **A menu for the actions.** Two commands do not need one. Hiding Signal costs a click on the one action with immediate feedback.
- **The page cursor.** It would persist the page and change the rotation. `on_refresh: current` would keep it forever.
- **A push request.** Paperboy has no channel to a sleeping device, and the device drives every request.
