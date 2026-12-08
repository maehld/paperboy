# 0203: A charge without a gauge shows as a rise

- Status: Accepted
- Date: 2026-12-08
- Related: issue #630, [ADR 0042](0042-device-protocol.md) (the `charging` field), [ADR 0170](0170-a-battery-runtime-follows-the-measurable-series.md) (the series and the estimate), [ADR 0191](0191-the-device-card-lives-in-the-device-editor.md) (the card in the editor), [ADR 0198](0198-the-device-editor-shows-a-month-of-battery-history.md) (the hourly series)

## Context

The *Last charge* line of issue #205 comes from the fuel gauge current. The runtime estimate drops the samples before that charge. Both need a charge event.

The E1001 and the E1003 have no fuel gauge. The E1001 also has no charger state. The E1003 reports the SY6974B's charge state in `battery.charging`, but the server ignored it. So neither device showed a last charge, and their runtime estimate could not drop the samples before a charge.

A charge lifts the percentage and the voltage. The E1001 derives its percentage from the ADC voltage, so the series rises during a charge. The rise is fast: a charge adds several points per hour, a discharge loses a fraction of a point.

Issue #205 decided that only a gauge reports a charge. That left the two Seeed displays without a line.

## Decision

1. **The charger state wins over the gauge current.** A reading with `battery.charging` opens and closes an episode by that flag. A reading without the flag keeps the current threshold of issue #205. The charger's own state is authoritative; the current cross-checks it (ADR 0042).
2. **Without either, a rise is the charge.** The newest rise of the hourly series stands in for the episode. The percentage leads, the voltage stands in when the percentage is missing. A rise of 8 points or 0.08 V within 24 h counts; smaller moves stay noise.
3. **The end is the top of the rise.** The sample that first reaches the top ends the charge. A plateau keeps that time, so the age grows while the cell holds its level. A rise that reaches the newest sample may still run and counts after the next sample.
4. **The card marks the estimated line.** The inferred row shows only the age. Its tooltip says that the series estimated it and that no charger or gauge reported it. The ends stay out because the series has no reliable trough.
5. **The runtime estimate follows the same charge.** It drops the samples before the exact or estimated end, as ADR 0170 and ADR 0198 already claim.
6. **No protocol or firmware change.** The E1003's `charging` field already exists. The E1001 keeps its firmware.

## Alternatives

- **Keep the line gauge-only.** Two of the four hardware types stay without a last charge and a clean runtime estimate.
- **Use `power: mains` as the charge.** The E1003 reports mains while the cable is attached, but the E1001 does not see USB power. The operator would have to toggle the file by hand.
- **Model a charge from the battery voltage.** Issue #207 rejected a cell model. The rise is the measured signal, not a model.
- **Show the inferred ends.** The series has no reliable trough; a single noisy sample would name a false start.
- **Use the daily averages beyond the month.** They lose the hour of the rise. A charge older than the hourly month stays invisible until the next one.

## Consequences

- The E1001 and the E1003 show a last charge after their next charge.
- A top-up below 8 points or 0.08 V stays invisible. The line then keeps the previous charge.
- The inferred end has the hour of the samples. The age is therefore within about an hour.
- A charge that is still running can show its own top as the last charge on the E1001. The tooltip marks the value as estimated.
- A false rise would move the last charge and trim the estimate. The thresholds sit above the discharge noise of the ADC, so this stays unlikely.
- The inferred charge disappears when the hourly series drops it after 30 days. The next charge brings it back.
