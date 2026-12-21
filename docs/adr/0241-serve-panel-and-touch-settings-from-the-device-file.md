# 0241: Serve panel and touch settings from the device file

- Status: Accepted, implemented
- Date: 2026-12-21
- Amends: [ADR 0087](0087-panel-settings-live-on-the-device.md), [ADR 0239](0239-e1001-waveforms-and-partial-mono-overlay-updates.md), [ADR 0240](0240-wake-on-touch-on-the-sticky-and-e1003.md)
- Builds on: [ADR 0070](0070-devices-in-their-own-files.md), [ADR 0042](0042-device-protocol.md)

## Context

ADR 0087 and ADR 0239 keep the E1001 panel polarity and waveforms in NVS on
the device. ADR 0240 keeps `touch_wake` there as well. The device web UI edits
these values, and the local values are the only source.

The operator UI already manages per-device behavior through the device file.
Rotation, status bar placement, alert methods, power source and firmware pin
are examples. Panel polarity, waveforms and touch wake are also per-device
settings. An operator can set them centrally in the device editor.

The E1001 has panel batches with different polarity and waveforms. The Sticky
and E1003 have different wake behavior. A wrong waveform or polarity looks
like a broken panel. The local web UI must stay usable to correct a device
without a server round trip.

## Decision

1. **The device file gains four optional keys.** `panel_invert` is a bool.
   `panel_gray4_waveform` and `panel_mono_waveform` accept `register` or `otp`.
   `touch_wake` is a bool. The parser rejects any other waveform value.
2. **An unset key leaves the device setting alone.** The encoder writes only
   set keys. The editor offers "the device's stored setting" for every field.
   It shows only the section for the reported hardware: *E1001 panel settings*
   for an E1001, and *Sticky touch settings* or *E1003 touch settings* for the
   two touch boards. Before the first sync the section stays hidden. The touch
   section also holds the existing `touch` override for the expose view; it
   stays a server-side setting and is not part of the sync settings.
3. **The sync answer gains an additive `settings` object.** It carries only the
   configured fields. A pointer keeps an explicit `false` apart from an absent
   field. Older servers omit the object, so older firmware stays unchanged.
4. **The firmware applies and stores each present field.** It writes the value
   to the same NVS keys as the device web UI. A present field wins on every
   sync. The firmware ignores a setting its board does not support. An unknown
   waveform value logs a warning and is ignored.
5. **Panel settings repaint when needed.** A changed panel setting applies
   before the next paint. If the server page is unchanged, the firmware
   repaints the current frame with the new settings.
6. **Touch wake takes effect at the next deep sleep.** The sync stores
   `touch_wake` in NVS. The sleep path reads it as before.
7. **The device web UI stays.** It remains the local immediate path for panel
   waveform tests and for toggling touch wake. A configured device-file field
   overrides a local change at the next sync.

## Alternatives

- **Always send all four settings with defaults.** Rejected. A sync would
  reset a local correction on devices whose file does not configure them.
- **Remove the device web UI.** Rejected. Panel calibration needs immediate
  visual feedback, and a device must work without the server.
- **Reuse the NVS key names in the device file.** Rejected for
  `panel_gray4_lut` and `panel_mono_lut`. The user-facing term is waveform,
  and the sync and file name the two waveforms explicitly.

## Consequences

- The operator UI sets panel and touch settings for devices across the
  instance. The device applies them at the next sync.
- Server settings take precedence over the device web UI on every sync. A
  value that the operator clears in the device file stays as last applied until
  the device web UI changes it.
- The sync answer grows by one optional object. Existing parsers ignore it.
- The device file and editor gain four keys and selects. Hardware without the
  setting ignores it silently, except for unknown waveform values.
