# 0211: A restarted event counter is recovered

- Status: Accepted, implemented
- Date: 2026-12-09
- Builds on: [ADR 0042](0042-device-protocol.md), [ADR 0064](0064-device-protocol-v4.md)
- Amends: point 1 of [ADR 0064](0064-device-protocol-v4.md) (the reset only on `powercycle`)
- Answers: issue #666

## Context

The firmware keeps its event counter in RTC memory ([ADR 0064](0064-device-protocol-v4.md)). A power loss clears the memory, so the IDs start at 1 again. Paperboy stores the highest applied ID and drops every lower ID. It resets the stored ID only when a sync carries `reason: powercycle`.

That powercycle sync can be lost. The device may boot without Wi-Fi and sleep before it syncs. The server may be down during a release. A touch can also name the wake: the E1003 and the Sticky replaced a `powercycle` reason with `touch`.

Then the server keeps the old high-water mark. It drops every later button event and logs nothing about it. The device cannot change pages until an operator power-cycles it again.

On 2026-12-09 an E1003 showed exactly this. It booted cold at 06:54:23, and a touch arrived before the first sync. From 06:54:36 the journal showed `display button held`, but the sync lines had no `buttons=`. At 07:17:35 the operator restarted the device. The first sync carried `powercycle`, and the next `previous` was accepted again.

## Decision

1. **A lower highest ID means a restarted counter.** A request whose highest positive event ID is below `last_event_id` is no retry. Paperboy resets the stored ID, logs a warning and applies the events.
2. **A retry stays identifiable.** A retry of the applied request carries the stored ID as its highest ID. The firmware never sends an older request after a newer one. A lower highest ID cannot be a retry.
3. **The powercycle reset stays idempotent.** A `powercycle` request resets the stored ID only when it carries no event ID or a lower one. A retry carries the stored ID and stays deduplicated, so a long-lived `powercycle` reason cannot repeat an event.
4. **A button press and a tap keep a powercycle reason.** The firmware sets `button` or `touch` only when no power cycle named the wake. A tap after a button press keeps `button`.
5. **A dropped repeat is visible.** Paperboy logs every ignored event at debug level. A lockout leaves a trace in the journal.
6. **The protocol does not change.** The server infers the restart from the request. The firmware change is a bug fix in the input reasons.

## Alternatives

- **Reset after a long gap since the last contact.** Rejected. A device can sleep for hours and lose power in between.
- **Store the set of applied IDs.** Rejected. The high-water mark covers this case with less state.
- **Accept every ID below the stored one.** Rejected. It applies repeats and can move the cursor twice.
- **Add a boot or session counter to the sync.** Rejected for now. It needs a protocol and firmware release. The inference covers the shipped firmware, so it can wait for the next protocol change.

## Consequences

- A device recovers with its next input after a missed powercycle sync. No second power cycle is needed.
- A restarted counter can lose one event whose ID equals the stored one. The server cannot tell it from a retry. The next event recovers.
- A powercycle reason can live through the awake window. The conditional reset keeps a repeated request harmless.
- A repeat stays harmless. A client with decreasing IDs can move the cursor, but only with its own device key.
- The firmware images `e1003` and `sticky` rise to 1.9.1 and 2.16.1.
- The device state keeps its format. The docs change in `docs/design/03-devices.md`.
