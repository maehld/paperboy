# 0238: A pairing resets a reused session

- Status: Accepted, implemented
- Date: 2026-12-20
- Amends: [ADR 0211](0211-a-device-session-identifies-a-restarted-event-counter.md) point 4
- Answers: issue #798

## Context

The firmware keeps the session counter in NVS (ADR 0211). A full flash erase
also erases this counter, so the next firmware starts it at 1. The old run can
have session 1 as well. This is common after the first own firmware image and
after a second flash.

The pairing register reset the stored event counter only when the session was
missing or lower than the stored one. With an equal session, the server kept
the old high-water mark. The reflashed display restarted its event IDs at 1,
and the server dropped every button event as a repeat. The display kept its
page and repainted it on each press.

On 2026-12-20 a Sticky with the own ESP-IDF firmware showed this after a flash
and a new pairing. Every sync had reason `button` without `buttons=`. The
stored `last_event_id` was 37 from the old run. The new run had session 1, and
the old run also had session 1.

## Decision

1. **An authorized pairing always starts the event run over.** Paperboy resets
   `last_event_id`, clears `session_lost` and increments the state generation.
2. **A missing or lower session keeps the old session as the floor.** A lower
   session starts the new run. A request at or above the floor stays stale, as
   ADR 0211 defines.
3. **An equal or higher session takes the new run in place.** The state stores
   the session of the pairing register and drops any floor. A display that
   restarts its event IDs at the same session value recovers with its first
   event.
4. **No firmware change.** The session, the event IDs and the sync body stay as
   ADR 0211 defines.

## Alternatives

- **Start the NVS counter above its old value after a flash.** Rejected: a full
  flash erase removes the old value. No persistent store survives it.
- **Reset only on a `powercycle` sync.** Rejected as the only rule: the first
  sync after a pairing can carry another reason. ADR 0211 also rejects a reset
  on every `powercycle` because a late retry could apply twice.
- **Use the state generation alone.** Rejected as the only rule: a queued
  request can read the new generation after the pairing.

## Consequences

- A reflashed display recovers button and touch input after the pairing, also
  when its new session equals the old one.
- A late request from an old run with the same session is indistinguishable
  from the new run. This is the cost of an equal session. The device lock and
  the generation still reject requests that started before the pairing.
- The old session floor remains for a lower or missing session.
