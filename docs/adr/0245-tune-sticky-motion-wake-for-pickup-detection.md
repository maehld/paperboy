# 0245: Tune Sticky motion wake for pickup detection

- Status: Accepted, implemented
- Date: 2026-12-21
- Amends: [ADR 0242](0242-wake-on-motion-on-the-sticky.md)
- Related: issue #815

## Context

The first hardware check of ADR 0242 showed that moving the Sticky did not
wake it. The wake-up threshold used the wrong scale: 1 LSB of WK_THS is
FS_XL / 26, not FS_XL / 64. WK_THS = 8 was about 615 mg, not 250 mg. The
slope filter also measures the change between two samples. A smooth pickup
stays below that threshold. A two-sample duration made the event harder to
detect.

## Decision

1. **Use the high-pass filter.** TAP_CFG sets SLOPE_FDS = 1 for wake-up. The
   filter compares the acceleration with its slow baseline, so tilting and
   lifting trigger it.
2. **Use about 154 mg without a duration.** WK_THS = 2 gives 2 * 2 g / 26 =
   154 mg at ±2 g. WAKE_DUR = 0 triggers on each filtered sample above the
   threshold.
3. **Keep low power and latching.** The accelerometer stays at 26 Hz in
   low-power mode. LIR stays 1 so a short event holds INT1 low for EXT1.
4. **Route after settling.** The firmware clears startup events for 200 ms
   before it routes the wake-up interrupt to INT1. It then requires three high
   checks 20 ms apart before it arms motion wake.
5. **Log the result.** The firmware writes motion wake armed and skip reasons
   to the device log ring.

## Alternatives

- **Keep the slope filter.** Rejected. A smooth pickup does not exceed its
  threshold.
- **Use high-performance mode.** Rejected. It costs about 150 µA instead of
  14 µA.
- **Raise the threshold back to 250 mg.** Rejected. 154 mg detects a normal
  pickup and the one-shot suppression limits wake loops.

## Consequences

- A normal pickup wakes the Sticky.
- The arming delay increases by about 200 ms per sleep.
- The device editor shows whether motion wake was armed or skipped.
- Hardware verification of the INT1 route, the polarity and the sleep current
  stays open.
