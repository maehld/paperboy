# 0247: Configure the Sticky motion wake high-pass filter

- Status: Accepted, implemented; hardware verification open
- Date: 2026-12-21
- Amends: [ADR 0245](0245-tune-sticky-motion-wake-for-pickup-detection.md)
- Related: issue #815

## Context

The first hardware check of ADR 0245 showed an immediate motion wake. The
Sticky woke on motion within a second after Sleep now and after every sleep.
The tuning set `SLOPE_FDS = 1` in TAP_CFG but left CTRL8_XL at its reset value.
CTRL8_XL selects the slope or high-pass path and sets the high-pass cutoff.
Its reset value therefore left the wake-up path without a configured high-pass
filter. `WAKE_DUR = 0` also accepted a single filtered sample above the
threshold.

## Decision

1. **Configure the high-pass filter in CTRL8_XL.** Set `HP_SLOPE_XL_EN = 1`
   and `HPCF_XL = 10` (ODR_XL / 9) with ODR_XL = 26 Hz. The high-pass cutoff is
   about 2.9 Hz.
2. **Require two consecutive samples.** Set `WAKE_DUR = 1` in WAKE_UP_DUR.
   One filtered sample above 154 mg does not wake the Sticky.
3. **Wait for the full settling time.** The datasheet gives 15 samples at 99 %
   for the ODR / 9 high-pass filter, about 577 ms at 26 Hz. The firmware waits
   700 ms before it routes the interrupt to INT1.
4. **Keep the remaining tuning.** The threshold stays at WK_THS = 2 (154 mg),
   with low-power 26 Hz operation, latched active-low INT1, the one-shot
   suppression and the input listen window.

## Alternatives

- **Use the ODR / 100 high-pass filter.** Rejected. Its 80-sample settling time
  is about 3.1 s at 26 Hz and delays every sleep.
- **Keep the slope filter.** Rejected. ADR 0245 already rejected it because a
  smooth pickup stays below its threshold.
- **Raise the threshold.** Rejected. A normal pickup should still wake the
  Sticky.
- **Wait less than the settling time.** Rejected. The filter transient can
  cross the threshold after the routing check.

## Consequences

- The startup transient cannot wake the Sticky on a still device.
- Arming motion wake delays sleep by about 700 ms instead of 200 ms.
- A normal pickup still wakes the Sticky after two consecutive samples.
- Hardware verification of the high-pass cutoff, the pickup sensitivity and
  the sleep current stays open.
