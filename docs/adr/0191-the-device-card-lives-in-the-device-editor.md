# 0191: The device card lives in the device editor

- Status: Accepted
- Date: 2026-12-01
- Supersedes: the device-card part of [ADR 0040](0040-operator-dashboard.md) and [ADR 0153](0153-an-overview-page-and-a-grouped-rail.md)
- Amends: the redirect of the alert form in [ADR 0142](0142-a-manual-alert-waits-for-the-next-sync.md)
- Related: [ADR 0106](0106-self-updating-pages-with-htmx.md) (the poll), [ADR 0109](0109-pair-a-display.md) (the editor), [ADR 0171](0171-a-ring-buffer-of-device-log-lines.md) (the recent log), [ADR 0183](0183-a-role-based-instance-layout-and-the-v3-migration.md) (battery thresholds in code), issue #531

## Context

The overview carried one rich card per device: preview and zoom, power, details, readings, plan, refresh, address, firmware and the *Signal* action ([ADR 0040](0040-operator-dashboard.md)). The device list stayed a plain table with ID, display type, MAC, address and plan ([ADR 0070](0070-devices-in-their-own-files.md)).

The operator reads the device state on the overview but edits the device in a table that shows almost none of it. The device editor repeated some links in a *Links* panel, so the same facts lived in two places. Moving the cards to the devices list would hide the state behind a table again.

The battery block and the raw file in the editor are dead weight. Battery thresholds are code profiles ([ADR 0183](0183-a-role-based-instance-layout-and-the-v3-migration.md)), so the editor must not write a `battery` block, and the file text is available through the API and the history.

## Decision

1. `/ui/devices` keeps its table. The operator edits a device from its row, as before.
2. The device editor shows the full device card in its side column. The card carries the preview with the zoom dialog, the status, the plan and the shown page, the last contact, power, the details block with type, battery, last charge, runtime, readings, refresh and firmware, and the *Plan preview*, *Virtual display* and *Signal* actions. The card polls itself every 30 seconds with htmx, like the overview did ([ADR 0106](0106-self-updating-pages-with-htmx.md)).
3. The *Links* panel goes. The card names the plan, the shown page and the display type, and it carries the actions.
4. The overview keeps a simple card per device: header and status badge, preview with zoom, plan with the active trigger, the shown page, the last contact and the power row. It carries no details block and no action. The overview still polls itself, shows the release hint and the *Everything else* cards.
5. One template renders the card in both places (`ui/device-card.html`). The view sets `Full`, so the editor adds the details and the actions and the overview cannot drift from them.
6. The alert form redirects to the device editor (`/ui/devices/<id>?alert=<id>`), because that page carries the button. A refusal travels as `&refused=<code>` there ([ADR 0142](0142-a-manual-alert-waits-for-the-next-sync.md)).
7. The device editor drops the *Battery warning* panel and the *File* panel. The *Recent log* stays ([ADR 0171](0171-a-ring-buffer-of-device-log-lines.md)).

## Consequences

- The operator sees the device state next to the fields that change it, and the overview stays a compact status board.
- The card facts have one implementation. A status or a text added to the card shows on both pages.
- The editor page fetches itself every 30 seconds while it is open. Only the card region morphs, so the form keeps its values, its focus and an opened details block. A hidden tab does not poll.
- A device file that the running configuration does not carry yet still gets a card from the file alone: the editor opens files that a reload has not picked up.
- The overview loses the *Signal* button. An operator who wants to signal a device opens it first.
- The overview no longer names the refresh, the address, the firmware and the readings of a device. The count of cards still shows how many devices the instance has.
- The device editor writes no `battery` block any more, so a stale form cannot produce a file the loader rejects.
