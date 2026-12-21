# 0242: Wake on motion on the Sticky

- Status: Accepted, implemented; hardware verification on Sticky open
- Date: 2026-12-21
- Amends: [ADR 0241](0241-serve-panel-and-touch-settings-from-the-device-file.md)
- Builds on: [ADR 0232](0232-own-idf-firmware-family.md)
- Related: [ADR 0042](0042-device-protocol.md), [ADR 0051](0051-power-source-refresh-policy.md), [ADR 0240](0240-wake-on-touch-on-the-sticky-and-e1003.md), issue #815

## Context

The Sticky carries a LSM6DS3TR-C 6-axis IMU on the sensor I²C bus
(GPIO0/1, address 0x6A). INT1 is active low on GPIO7, an RTC GPIO. It can
join the buttons in the EXT1 ANY_LOW wake mask.

The IMU was unused by the firmware. Deep sleep woke on buttons, the timer
and optional touch wake. The GT911 draws mA-class current while scanning in
touch wake. The LSM6DS3TR-C accelerometer draws about 14 µA at 26 Hz in
low-power mode and about 3 µA in power-down.

Every wake runs the normal cycle and syncs. The firmware downloads and
repaints only when the page hash changed. Touch wake keeps that behavior.

## Decision

1. **The setting lives on the device.** `motion_wake` is a per-device NVS
   setting in namespace `paperboy`. It defaults to off. The device web UI
   shows a **Wake on motion** checkbox and a diagnostics row on the Sticky
   only. The setting takes effect at the next deep sleep.
2. **The device file and editor set the same value.** The optional
   `motion_wake` key extends the settings of ADR 0241. The sync answer carries
   it in the `settings` object. A configured value wins on every sync.
3. **Wake uses EXT1 through INT1.** Before sleep the firmware stops the gyro.
   It configures the accelerometer-only low-power mode at 26 Hz and ±2 g with
   a wake-up interrupt. The threshold is 250 mg and the duration two samples.
   The interrupt is active low and latched on INT1.
4. **Unsafe sleeps skip motion wake.** The firmware clears the latched status
   before routing and checks that INT is high. If INT stays low for 100 ms,
   motion wake is skipped for that sleep. GPIO7 joins EXT1 ANY_LOW as an RTC
   input with a pull-up. A wake reports `motion` when no button or touch bit
   fired.
5. **Motion wake runs a normal sync.** The sync carries `reason: "motion"`.
   Paperboy accepts and records it. The page is hash-gated: an unchanged page
   is not downloaded or repainted. Panel settings still apply.
6. **Motion wake is one-shot.** After a motion wake it stays disarmed for the
   next sleep until local input or a non-motion wake. A button, touch or timer
   wake re-arms it on the following sleep. Carrying the device cannot create a
   wake loop.
7. **Other boards ignore the setting.** Only the Sticky has the IMU and GPIO7.

## Alternatives

- **Local wake without sync.** Rejected. A motion wake should refresh the page
  and report `motion` to Paperboy.
- **Re-arm on every sleep.** Carrying the device would wake and sync
  repeatedly.
- **High-performance accelerometer mode.** This costs about 150 µA instead of
  14 µA and adds no value for motion detection.
- **Wake on orientation or tap events.** These can be added later. The wake-up
  threshold covers handling and picking up the device.

## Consequences

- Motion wake is opt-in. Devices with the default keep their current sleep
  current and wake behavior.
- Enabled devices add about 11 µA while armed and do not power the touch
  controller during sleep. The exact current needs a measurement.
- A motion wake costs one normal sync with Wi-Fi, HTTP and server work. It
  repaints only when the page hash changed.
- After a motion wake, another motion does not wake until the next non-motion
  wake or local input.
- Hardware verification is open for the INT1 route, active-low polarity, the
  threshold and duration, and the measured sleep current.
