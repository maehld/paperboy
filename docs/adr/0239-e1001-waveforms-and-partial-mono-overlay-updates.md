# 0239: E1001 waveforms and partial mono overlay updates

- Status: Accepted, implemented
- Date: 2026-12-21
- Amends: [ADR 0086](0086-four-gray-levels-on-the-e1001.md), [ADR 0087](0087-panel-settings-live-on-the-device.md)
- Answers: issue #808

## Context

The vendored Seeed `seeed_epaper` UC8179 driver carried only binary transition
LUTs (`VCOM`, `WW`, `KW`, `WK`, `KK`). ADR 0087 exposed those as the Gray4
`custom` bank, but they do not render four even gray levels. Only the panel
OTP grayscale waveform gave usable grays on the E1001. The `custom` label came
from the ESPHome wrapper, not from Seeed. Seeed_GFX calls its other path the
internal OTP waveform and writes the `LUT_*_GRAY` tables into the controller
registers for the other path.

The mono expose overlay also used the selected Gray4 waveform. With `otp`, a
1 bpp overlay paid for the long OTP grayscale waveform. The binary LUT was
available, but it was tied to the Gray4 setting.

The UC8179 also supports partial updates. Seeed_GFX uses the same partial init
sequence on the UC8179, but the E1001 board disabled partial refresh because
ADR 0086 only considered grayscale pages. A mono overlay patch can use the
partial waveform without an E1001 framebuffer change.

Seeed_GFX carries both waveform banks. It reads the panel OTP over
bidirectional SPI to choose one. The E1001 panel is write-only on this board,
so the choice remains a per-device setting.

## Decision

1. **The register Gray4 mode loads the Seeed_GFX grayscale LUTs.** The five
   42-byte `LUT_*_GRAY` tables and the register grayscale init sequence come
   from Seeed_GFX commit `0dfdd7135425be82b5bb4b4b58d74dd51ab29a59` (MIT/BSD
   terms recorded in `firmware/idf/THIRD_PARTY.md`). `otp` keeps the panel
   internal grayscale waveform. The UI names the modes `register` and `otp`.
2. **Gray4 and mono waveforms are separate settings.** NVS holds
   `panel_gray4_lut` and `panel_mono_lut`, both with `Register = 0` and
   `Otp = 1`. Only one E1001 exists, so the old `panel_lut` key and its enum
   values are replaced without a migration. Both settings are editable in the
   E1001 device web UI and apply on repaint.
3. **Mono defaults to the register binary LUT.** The binary LUT is the short
   1-bit waveform. `otp` stays selectable for the mono overlay.
4. **The E1001 advertises partial mono overlay updates.** The panel backend
   calls `seeed_epaper_panel_refresh_area` with `PARTIAL`. Partial updates use
   the UC8179 OTP partial waveform of the driver. After 20 partial refreshes a
   full mono refresh cleans ghosting. Grayscale pages stay full-refresh only.
5. **The E1001 selftest covers the new path.** `e1001-selftest` paints a full
   mono overlay and one partial mono rectangle after the gray4 patterns.
6. **The own firmware version rises to 0.5.3.**

## Alternatives

- **Use the binary LUT for Gray4.** Rejected: it does not produce four levels.
- **Probe the panel OTP at boot.** Rejected: the panel has no MISO line on the
  E1001 board.
- **Keep one waveform setting.** Rejected: OTP grayscale gives the best grays,
  while the binary LUT is shorter for 1 bpp overlays.
- **Use OTP partial updates for gray4 pages.** Rejected: the panel reduces
  partial grayscale quality and ADR 0086 keeps gray4 full-refresh only.
- **Store a new framebuffer for partial updates.** Not needed: the component
  already keeps the previous mono plane in its software framebuffer and the
  E1001 overlay buffer lives for one wake.

## Consequences

- The register Gray4 mode now renders the four levels that its documentation
  promised.
- The mono overlay avoids the grayscale waveform by default and can update only
  changed overlay strips.
- Hardware testing is still needed for register Gray4 on the panel batches, for
  the short mono waveform, and for partial updates and ghosting on the E1001.
- The partial path depends on the driver's UC8179 OTP partial init. If a panel
  rejects it, the operator can still use full mono refreshes by clearing one
  capability bit.
- The NVS settings are `panel_invert`, `panel_gray4_lut` and `panel_mono_lut`.
  The single existing E1001 must set its waveform choices once after flashing.
