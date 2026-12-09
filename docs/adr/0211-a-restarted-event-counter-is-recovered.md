# 0211: A restarted event counter is recovered

- Status: Accepted, implemented
- Date: 2026-12-09
- Builds on: [ADR 0042](0042-device-protocol.md), [ADR 0064](0064-device-protocol-v4.md)
- Amends: point 1 of [ADR 0064](0064-device-protocol-v4.md) (the reset only on `powercycle`)
- Answers: issue #666

## Context

The firmware keeps its event counter in RTC memory ([ADR 0064](0064-device-protocol-v4.md)). A power loss clears the memory, so the IDs start at 1 again. Paperboy stores the highest applied ID and drops every lower ID. It resets the stored ID only when a sync carries `reason: powercycle`.

That powercycle sync can be lost. The device may boot without Wi-Fi and sleep before it syncs. The server may be down during a release. A touch or a button can also name the wake, because the input overwrites the reason the hardware decoded.

Then the server keeps the old high-water mark. It drops every later button event and logs nothing about it. The device cannot change pages until an operator power-cycles it again.

On 2026-12-09 an E1003 showed exactly this. It booted cold at 06:54:23, and a touch arrived before the first sync. From 06:54:36 the journal showed `display button held`, but the sync lines had no `buttons=`. At 07:17:35 the operator restarted the device. The first sync carried `powercycle`, and the next `previous` was accepted again.

## Decision

1. **A lower highest ID means a restarted counter.** A request whose highest positive event ID is below `last_event_id` is no retry. Paperboy resets the stored ID, logs a warning and applies the events.
2. **A retry stays identifiable.** A retry of the applied request carries the stored ID as its highest ID. The firmware never sends an older request after a newer one. A lower highest ID cannot be a retry.
3. **The powercycle reset stays idempotent.** A `powercycle` request resets the stored ID only when it carries no event ID or a lower one. A retry carries the stored ID and stays deduplicated.
4. **A dropped repeat is visible.** Paperboy logs every ignored event at debug level. A lockout leaves a trace in the journal.
5. **The protocol does not change.** The server infers the restart from the request. No firmware image rises.

## Alternatives

- **Reset after a long gap since the last contact.** Rejected. A device can sleep for hours and lose power in between.
- **Store the set of applied IDs.** Rejected. The high-water mark covers this case with less state.
- **Accept every ID below the stored one.** Rejected. It applies repeats and can move the cursor twice.
- **Use the device uptime as the event ID.** Rejected. `millis()` starts at 0 after every deep-sleep wake, so it is not monotonic across wakes. The high-water mark can drop an unsent event or repeat an applied one.
- **Keep the powercycle reason through every input.** Rejected. The reason is informational. The server cannot rely on it when the whole sync is lost, and buttons and touches would behave differently. The inference works without the reason.
- **Add a boot or session counter to the sync.** The precise fix. Rejected for now: it needs a protocol and firmware release. The inference covers the shipped firmware, and the server change can ship first. A later ADR can add the session and keep this inference as the fallback.

## Consequences

- A device recovers with its next input after a missed powercycle sync. No second power cycle is needed.
- A restarted counter can lose one event whose ID equals the stored one. The server cannot tell it from a retry. The next event recovers.
- A repeat stays harmless. A client with decreasing IDs can move the cursor, but only with its own device key.
- No firmware changes. A server release is enough.
- The device state keeps its format. The docs change in `docs/design/03-devices.md`.
