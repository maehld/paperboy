# 0211: A device session identifies a restarted event counter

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

A server-only rule cannot fix this reliably. If the highest ID of a request is below the stored one, the server cannot tell a restarted counter from a late retry of an older request. Two requests of one device can reach the server out of order, because a client timeout leaves the first request running while the device sends the next. A reset would reapply an event; no reset would keep the lockout.

An uptime-based ID is no answer either. `millis()` starts at 0 after every deep-sleep wake, so it is not monotonic across wakes. A random session cannot order an old run that the server never saw.

## Decision

1. **The firmware sends a monotonic session.** A counter lives in NVS. When `pb_init_rtc` initializes the RTC block, it increments the counter and stores the value as `pb_session` next to the event counter. A power loss, a brownout and an RTC layout change reinitialize the block and advance the counter. A deep sleep or an ordinary software reset keeps both. An NVS error sends no session; the fallback handles it.
2. **The server resets on a higher session.** A request whose `session` is higher than the stored one starts a new run: Paperboy resets `last_event_id` and applies the events. The same session deduplicates as before. A lower session is stale.
3. **A stale request changes nothing.** The handler answers it with the last page before it resolves plan values or pages, and `apply` checks again for a race. It renders no plugins, moves no cursor, opens or closes no action mode, consumes no manual alert, settles no firmware offer and writes no telemetry. The state belongs to the current run.
4. **A paired register starts the runs over.** The register carries the session. A reflash can lose the NVS counter and the device key. When the register's session is lower than the stored one, or missing, the pairing keeps the old session as the floor and resets `event_session`, `last_event_id` and the state generation. A late request from the old run stays at the floor and is stale; the reflashed display starts below it. The key stays the same, so a reflashed display keeps its state.
5. **An older firmware or a firmware without NVS falls back to the ID order.** Without a `session`, a `powercycle` request resets the stored ID when it carries no ID or a lower one. A request whose highest ID is below the stored one also resets it. The server serializes the sync, text poll, register and pairing of one MAC. A waiting request is not ordered FIFO; the session removes the need for order. The lock entry drops with its last request, so a forgotten MAC leaves nothing.
6. **The server logs the run changes.** A new session, a stale request and a lost session log at info. A lost session warns once per fallback. A dropped repeat logs at debug; the journal shows it only with a debug level.
7. **The protocol grows by an optional field.** The device API accepts a sync without `session`. The plugin protocol does not change.

## Alternatives

- **A random session.** Rejected. A random value cannot order an old run that the server never saw; that run could arrive late and take over.
- **Server-only heuristic.** Rejected as the only fix. It depends on the processing order and can reapply a late retry.
- **Serialize the sync per device only.** Kept as a safety net for the fallback, but it does not tell a restart from a retry, and it cannot order a request delayed in the network.
- **Use the device uptime as the event ID.** Rejected. `millis()` restarts at every deep-sleep wake, so the high-water mark can drop an unsent event or repeat an applied one.
- **Keep the powercycle reason through every input.** Rejected. The reason is informational. It can be lost with the whole sync, and buttons and touches would behave differently.

## Consequences

- A device recovers with its next input after a power loss, whether or not its powercycle sync arrives. No second power cycle is needed.
- A late request from an old run cannot reapply an event, move the cursor back or change the action mode. It gets the last page, so the firmware does not repaint.
- The counter is written to NVS only when the RTC block reinitializes, not on every wake. A full flash erase starts it at 1; the pairing resets the server's session. A brownout loop writes NVS on every boot, which costs flash endurance.
- If NVS is unavailable, the firmware sends no session. The server keeps the stored session as the floor and falls back to the ID rule. A recovered counter that is not below the floor stays stale; forget the state or pair again.
- The fallback for older firmware can still lose or repeat an event at the old high-water mark. The session removes that limit for the new firmware.
- The RTC marker stays at its old offset, and the init writes it last. A rollback to the PB04 image and forward again reinitializes the block instead of reusing the old marker as a session.
- The firmware images rise because they share `paperboy.h`: sticky 2.16.1, e1001 2.17.1, e1003 1.9.1, lcd2004 2.10.1.
- Deploy the server first. It accepts the old firmware through the fallback. A server rollback after the firmware update ignores the session and falls back to the old behavior; a locked display recovers with a restart.
- The device state gains `event_session`. The state format does not change. The docs change in `docs/design/03-devices.md`.
