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

An uptime-based ID is no answer either. `millis()` starts at 0 after every deep-sleep wake, so it is not monotonic across wakes.

## Decision

1. **The firmware sends a session.** A random 32-bit value lives in the RTC block next to the event counter. `pb_init_rtc` generates it when it initializes the block, together with the counter. A power loss replaces both; a deep sleep or a software reset keeps both.
2. **The server resets on a new session.** A request whose `session` differs from the stored one starts a new run: Paperboy resets `last_event_id` and applies the events. The same session deduplicates as before.
3. **A late request from an old run is stale.** The server keeps the last 8 sessions. A request from one of them that is not the current session changes no cursor and resets no counter. The order of the requests no longer matters.
4. **An older firmware falls back to the ID order.** Without a `session`, a `powercycle` request resets the stored ID. A request whose highest ID is below the stored one also resets it. That path assumes in-order requests; it exists only until the firmware update.
5. **A reset is visible.** The fallback reset logs a warning. A dropped repeat logs at debug level.
6. **The protocol grows by an optional field.** The device API accepts a sync without `session`. The plugin protocol does not change.

## Alternatives

- **Server-only heuristic.** Rejected as the only fix. It depends on the processing order and can reapply a late retry.
- **Serialize the sync per device.** This makes the fallback order-correct, but it does not tell a restart from a retry and needs a new lock per device. The session makes the order irrelevant.
- **Use the device uptime as the event ID.** Rejected. `millis()` restarts at every deep-sleep wake, so the high-water mark can drop an unsent event or repeat an applied one.
- **A flash-backed boot counter.** Rejected. It writes flash on every reboot and is not needed: the RTC block already resets with the counter.
- **Keep the powercycle reason through every input.** Rejected. The reason is informational. It can be lost with the whole sync, and buttons and touches would behave differently.

## Consequences

- A device recovers with its next input after a power loss, whether or not its powercycle sync arrives. No second power cycle is needed.
- A late request from an old run cannot reapply an event or move the cursor back.
- A random session collision has a chance of 1 in 2^32; a display restart generates a new one.
- The fallback for older firmware still assumes in-order requests and can lose an event at the old high-water mark. The session removes both limits.
- The firmware images rise because they share `paperboy.h`: sticky 2.16.1, e1001 2.17.1, e1003 1.9.1, lcd2004 2.10.1.
- Deploy the server first. It accepts the old firmware through the fallback. A server rollback after the firmware update ignores the session and falls back to the old behavior; a locked display recovers with a restart.
- The device state gains `event_session` and `event_sessions`. The state format does not change. The docs change in `docs/design/03-devices.md`.
