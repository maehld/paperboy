# 0240: Wake on touch on the Sticky and E1003

- Status: Accepted, implemented; hardware verification on Sticky and E1003 open
- Date: 2026-12-21
- Builds on: [ADR 0232](0232-own-idf-firmware-family.md)
- Related: [ADR 0042](0042-device-protocol.md), [ADR 0226](0226-an-expose-view.md), [ADR 0227](0227-swipe-gestures-on-the-expose-view.md), issue #769

## Context

The Sticky and E1003 have a Goodix GT911 touch controller with an active-low
INT line. INT idles high and goes low while the controller has a report. Both
INT pins are RTC capable: GPIO21 on the Sticky and GPIO2 on the E1003. They
can join the buttons in the EXT1 ANY_LOW wake mask.

The GT911 keeps scanning in normal coordinate mode while it is powered. This
draws mA-class current during deep sleep. The controller can also enter a
low-power gesture mode, but that mode reports double-tap or swipe gestures
and no coordinates.

A quick tap ends before the firmware boots. A hardware reset during touch
initialisation destroys the pending coordinate. The controller can hold a
report until read, but its status may already show the release by then. The
firmware needs a small early capture in RTC memory.

The E1001 has no touch controller. Panel settings live per device in NVS and
the device web UI ([ADR 0087](0087-panel-settings-live-on-the-device.md)).
The GT911 bus runs at 400 kHz in the vendored component, while the ESPHome
configuration uses 100 kHz.

## Decision

1. **The setting lives on the device.** `touch_wake` is a per-device NVS
   setting in namespace `paperboy`. It defaults to off. The device web UI
   shows a **Wake on touch** checkbox on the Sticky and E1003 only. The
   setting takes effect at the next deep sleep.
2. **Wake uses normal scan mode through EXT1.** INT joins the button mask in
   `ESP_EXT1_WAKEUP_ANY_LOW`. The INT pin is an RTC input with a pull-up
   during sleep. A touch wake reports `reason: "touch"` when INT triggered
   without a button bit.
3. **Each board keeps the controller powered in its own way.** The Sticky
   holds the touch power enable GPIO42 and reset GPIO41 high through deep
   sleep. The E1003 leaves reset GPIO48 to its external pull-up and does not
   hold it. A held GPIO48 breaks the EXT1 touch wake on that board.
4. **Unsafe sleeps skip touch wake.** Before sleep the firmware clears the
   GT911 status register. If INT stays low for 100 ms, touch wake is disabled
   for that sleep. Buttons and timer still wake the device.
5. **An RTC wake stub captures quick taps.** The stub in
   `esp_wake_deep_sleep()` runs from RTC IRAM before the bootloader. It
   bit-bangs I2C to the saved GT911 address and reads status and point 1 into
   RTC memory. The boot path consumes the capture. On a touch wake it waits up
   to 120 ms for a live point. If no point appears, it feeds the captured point
   through the shared touch engine as a tap. A live point continues as a
   normal contact.
6. **The page rotation survives deep sleep.** The RTC block stores the last
   server rotation. Touch coordinates from the wake path therefore use the
   rotation of the page on the panel. The RTC layout magic rises to `IDF5`.
7. **The GT911 runs at 100 kHz.** The shared component uses 100 kHz on both
   boards, like the ESPHome configuration.
8. **Gesture mode is not part of this decision.** It needs another wake path
   and reports no coordinates.

## Alternatives

- **Gesture-mode wake only.** It costs less current, but supports only double
  tap and swipes. Single-tap wake and coordinate selection would be lost.
  A later setting can add it beside normal scan mode.
- **No RTC wake stub.** Long presses work, but quick taps are lost while the
  bootloader, panel and network initialise.
- **EXT0 on INT.** EXT0 did not fire reliably on the E1003 INT line. EXT1
  already works for the buttons and supports any-low across all inputs.
- **Server-side setting in the device file.** This fits other device settings,
  but needs a new sync field and an ADR change. The device-local setting matches
  ADR 0087 and works without the server. A later server field can set the same
  NVS value.

## Consequences

- Wake on touch is opt-in. Devices with the default keep the old sleep current
  and wake from buttons and timer only.
- Enabled devices keep the GT911 scanning during sleep. The sleep current rises
  by a few milliamps and battery runtime drops. The exact cost needs a
  measurement on both boards.
- Quick taps reach Paperboy as normal touch events with the existing event
  queue and ADR 0226/0227 handling.
- The `IDF5` magic change makes the first boot after the update forget the
  shown hash and repaint once.
- Sticky INT hold, E1003 reset floating, the bit-bang stub and the 100 kHz bus
  still need verification on real hardware.
