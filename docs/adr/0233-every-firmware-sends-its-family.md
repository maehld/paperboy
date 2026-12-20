# 0233: Every firmware sends its family marker

- Status: Accepted, implemented
- Date: 2026-12-20
- Amends: [ADR 0232](0232-own-idf-firmware-family.md) (the ESPHome omission in decision 2)
- Related: [ADR 0042](0042-device-protocol.md), [ADR 0043](0043-firmware-distribution.md)

## Context

ADR 0232 added one family marker to register and sync. Own firmware sends
`family: idf`. ESPHome firmware omitted the field, so the server inferred the
ESPHome family from its absence. The inference works, but an absent field is
ambiguous for later family values, diagnostics and stricter validation.

## Decision

Every firmware sends its family marker in register and sync:

- ESPHome firmware sends `family: esphome`.
- Own ESP-IDF firmware sends `family: idf`.

Paperboy accepts `esphome` and `idf`. An absent field still maps to `esphome`
for ESPHome firmware already installed in the field. Image names, offers and
the offer family of [ADR 0232](0232-own-idf-firmware-family.md) stay the same.
Older servers ignore the additive field. Older ESPHome firmware sends no field
and remains compatible.

## Consequences

New ESPHome images carry an explicit family marker. Paperboy keeps accepting
the omitted marker until old ESPHome images leave the field. The ESPHome image
versions rise so Paperboy can offer the new images. All other device API rules
stay unchanged.
