# 0184: The battery warning names the remaining runtime

- Status: Accepted, implemented
- Date: 2026-11-30
- Related: ADR 0020 (the battery warning), ADR 0170 (the runtime estimate), ADR 0121 (the segmented gauge), ADR 0166 (the shared battery gauge), issue #521
- Amends: ADR 0020 (the wording of its points 2 and 3)

## Context

ADR 0020 gave both warning texts the measured voltage: `Akku schwach – bitte
laden (ca. 3,4 V)` on a plan page and `Bitte jetzt laden (ca. 3,0 V)` on the
full-screen warning. The divider of the hardware is not calibrated, and the
value moves with the Wi-Fi load. An operator cannot act on the number.

The runtime estimate from the battery history ([ADR 0170](0170-a-battery-runtime-follows-the-measurable-series.md),
issue #207 and #236) answers the question a warning raises: how long does the
device still last?

The full-screen warning drew its own battery outline. The widgets and the
header already use the shared segmented gauge ([ADR 0121](0121-segmented-battery-gauge.md),
[ADR 0166](0166-a-shared-battery-gauge.md)), so one battery had two drawings.

## Decision

1. **Both texts drop the voltage.** The warning keeps `Akku schwach – bitte
   laden` and `Bitte jetzt laden`; the English texts stay `Battery low –
   please charge` and `Please charge now`.
2. **The bar names the runtime when the history has one.** The bar appends the
   estimate as `– noch ~12 Tage` or `– ~12 d left`. Without an estimate the bar
   stays short, because a guess would be worse than none.
3. **The full-screen warning draws the shared gauge.** It passes the level
   `critical` and the last percentage. A device without a percentage keeps the
   slash of the component. The warning text says why the page appears.
4. **The language stays the instance language.** The texts follow `language`
   as before ([ADR 0033](0033-global-language-and-timezone.md)).

## Alternatives

- **Keep the voltage:** the number is not actionable, and a wrong divider
  makes it misleading.
- **Name the percentage instead:** the warning already starts at a percentage
  threshold, so the number repeats the trigger. The runtime says what the
  operator wants to know.
- **Show the runtime on the critical page too:** the device stops paging
  there, and the estimate is less useful than `Bitte jetzt laden`.
- **Keep the separate battery drawing:** [ADR 0166](0166-a-shared-battery-gauge.md)
  exists so that one charge has one look.

## Consequences

- The warning bar is longer. The composer shrinks the text to the page width,
  and a text display shows no bar.
- A device without a percentage shows the gauge's slash. The warning still
  names the reason for the page.
- The estimate needs a few hourly samples. Until then the bar names the
  warning alone.
- The texts of the battery warning and the screenshots change.
