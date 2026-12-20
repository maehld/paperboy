# 0232: An own ESP-IDF firmware family

- Status: Accepted, decision only; implementation follows issues #759, #760 and #765–#771
- Date: 2026-12-20
- Supersedes: [ADR 0041](0041-esphome-firmware.md) (Paperboy firmware built on ESPHome)
- Amends: [ADR 0042](0042-device-protocol.md) (device protocol), [ADR 0043](0043-firmware-distribution.md) (firmware distribution), [ADR 0051](0051-power-source-refresh-policy.md) (refresh policy by power source)
- Related: [ADR 0072](0072-pages-as-qoi.md), [ADR 0097](0097-page-downloads-take-the-device-key.md), [ADR 0108](0108-verify-the-tls-certificate.md), [ADR 0109](0109-pair-a-display.md), [ADR 0134](0134-readings-from-the-device.md), [ADR 0171](0171-a-ring-buffer-of-device-log-lines.md), [ADR 0188](0188-a-firmware-pin-per-device.md), [ADR 0226](0226-an-expose-view.md), [ADR 0227](0227-swipe-gestures-on-the-expose-view.md), [ADR 0229](0229-partial-overlay-updates-on-the-e1003.md)
- Answers: issue #764, builds on spike #754
- Evidence: [`docs/spikes/idf-sticky.md`](../spikes/idf-sticky.md)

## Context

ADR 0041 built the display firmware on ESPHome. The Sticky, E1001, E1003 and
LCD2004 share protocol helpers, but ESPHome owns the boot, network, OTA, panel
and settings path. ESPHome's runtime and components are GPLv3. The firmware
also fits neither the partial updates nor the inputs of the newer hardware
cleanly.

Spike #754 built a standalone ESP-IDF 5.5 firmware for one Sticky and compared
its measurements with ESPHome notes and productive instance logs. The spike
report holds the full table. The main results are:

- The gray4 panel path works with QOI as today, and a full wake takes 4.35 s.
- A raw gray4 frame saves only about 0.2–0.5 s of a full wake.
- The mono partial expose overlay takes 0.55–0.65 s instead of about 1.5 s.
- Buttons, touch, sensors, charging and deep sleep work on real hardware.
- A 22 h 45 min battery run measured about 7.5 % per day.
- OTA with A/B slots, MD5 check, image check and rollback works over Paperboy.
- The firmware has 4,578 own lines against 3,076 lines of ESPHome sources.
- Roughly 60–70 % of application code is reusable across the image displays.
- The E1001 and E1003 branches compile, but neither has run on hardware.
- Deep-sleep current, partial hygiene and a same-page baseline remain open.

The operator rejected staying on ESPHome. This ADR records the own ESP-IDF
firmware family as the target. The spike branches stay separate history until
the port to production.

## Decision

### 1. Family structure

We build our own display firmware directly on ESP-IDF with no ESPHome
dependency. Builds pin ESP-IDF 5.5 through PlatformIO `espressif32` 6.13.0, as
in the spike. The family has a shared core and a board layer with panel
drivers. The shared core owns protocol, network, provisioning, OTA, logging and
the wake cycle. The board layer owns pins, power, buttons, sensors, touch and
the panel driver.

We build three images from one source tree, one per hardware type. A universal
image would need runtime board detection before it drives any pin. The boards
differ in panel controller, power rails and sensors, and the spike tested no
such detection. The three builds share the core and version line.

The family covers Sticky, E1001 and E1003. Work proceeds in this order:
Sticky first, then E1001, then E1003. LCD2004 stays on ESPHome during the
transition. Production source belongs under `firmware/idf/` once ported. The
spike branches `spike/idf-sticky`, `spike/idf-e1001` and `spike/idf-e1003` stay
separate history until then.

### 2. Protocol, server and device behavior

The device protocol stays at [ADR 0042](0042-device-protocol.md) with one
additive family marker. Register and sync carry the marker from the own
firmware, for example `family: idf`. Paperboy keys firmware images by hardware
and family. An ESPHome device omits the marker and stays on the existing
`<hardware>-v<version>.bin` images. Paperboy offers
`<hardware>-idf-v<version>.bin` images only to devices that report the own
family. The firmware offer in the sync answer also carries the image family.
Own firmware accepts only an offer with the own family and refuses an offer
without that field, such as from an older server. Hardware names, battery
profiles, display types and the rest of the protocol keep their names.

The firmware keeps these behaviors working:

- firmware offers and distribution ([ADR 0043](0043-firmware-distribution.md), [ADR 0188](0188-a-firmware-pin-per-device.md));
- power source and refresh policy ([ADR 0051](0051-power-source-refresh-policy.md));
- device log ring and timing lines ([ADR 0171](0171-a-ring-buffer-of-device-log-lines.md));
- readings from the device ([ADR 0134](0134-readings-from-the-device.md));
- touch, swipe, expose and patch semantics ([ADR 0226](0226-an-expose-view.md), [ADR 0227](0227-swipe-gestures-on-the-expose-view.md), [ADR 0229](0229-partial-overlay-updates-on-the-e1003.md));
- TLS verification, the device key and pairing ([ADR 0108](0108-verify-the-tls-certificate.md), [ADR 0097](0097-page-downloads-take-the-device-key.md), [ADR 0109](0109-pair-a-display.md)).

This ADR amends ADR 0042 for the family marker. It also amends ADR 0043 and ADR
0051 where they name ESPHome as the firmware or assume its OTA. The offer, pin,
hold and refresh rules stay in force.

The sync answer's `image` object gains one additive `mode` field: `gray4`,
`gray16` or `mono`. It names the pixel mode and therefore the buffer the
firmware uses; it does not name a view. A missing field means the panel's
normal mode, so older firmware ignores it and new firmware works with older
servers. The expose view is the first producer of `mono`. A future mono page
uses the same mode without a new protocol field.

| Situation | `image.mode` | Answer |
|---|---|---|
| Normal Sticky or E1001 page | `gray4` or omitted | full `image` into the gray4 page buffer |
| Normal E1003 page | `gray16` or omitted | full `image` into the 16-level page buffer |
| Open or changed expose overlay | `mono` | full `image` into the mono buffer and full mono refresh |
| Selection move inside an expose window | `mono` | `image` plus `patches` into the mono buffer |
| Future mono page | `mono` | full `image` or `patches` depending on `buffer` |
| Future partial page in gray4 | `gray4` | `image` plus `patches` into the page buffer |

`partial` and `buffer` stay request capabilities; `patches` names the update
and `image.mode` names the pixel mode. The `mono` mode uses 1-bpp 2x2 dither
and, where the panel supports it, the partial refresh path. Gray4 and gray16
pages keep the panel's gray levels. QOI stays the image format
([ADR 0072](0072-pages-as-qoi.md)); the mode only sets how the device paints
it. The same patch protocol can later update normal pages or other views
without an expose field.

Raw gray4 stays spike-only because it saves only about 0.2–0.5 s of a full
wake. A later winning raw format needs an ADR 0072 successor and a firmware
rollout. Fast LUT grayscale partial pulses need an independent implementation
and a licence review.

### 3. Production requirements

ESPHome images carry no signature today; ADR 0043 relies on the MD5 offer and
LAN authenticity. Production OTA of the own family must be signed before it
replaces ESPHome on installed devices. We use Ed25519 manifests with key
management, rotation and revocation (issue #766). The spike verified only the
MD5 offer and the ESP-IDF image SHA-256. Ed25519 is production work, not a
spike result.

The firmware keeps A/B slots, ESP-IDF rollback, the pending version in NVS and
confirmation after a health check. The device verifies the MD5 of the offered
image before it flashes. OTA distribution stays with Paperboy (ADR 0043,
ADR 0188). Paperboy still tracks offers, failures and the three-attempt limit.

### 4. Production work

The table gives rough planning estimates in person-days. The linked issues
refine them before or during the work. The Sticky spike time is not included,
and hardware waiting time stays separate.

| Work | Estimate (person-days) | Issue |
|---|---|---:|
| Shared-core split and Sticky hardening | 3–5 | #767, #768 |
| Captive portal and Improv | 2–3 | #765 |
| Web UI, device settings and diagnostics | 4–6 | #765 |
| Signed OTA and key management | 2–4 | #766 |
| CI, build and release pipeline | 2–3 | #771 |
| E1001 port and hardware bring-up | 3–6 | #759 |
| E1003 port and hardware bring-up | 5–8 | #760 |
| **Total** | **21–35** | |

The total excludes hardware waiting time and the finished Sticky spike. Open
hardware checks for touch wake, the GT911 clock and deep-sleep current are in
#769 and #770.

### 5. Boundary and migration

ESPHome remains the running firmware family on installed displays until the own
family reaches parity. Existing ESPHome devices receive only needed fixes
during this transition. LCD2004 stays unchanged on ESPHome.

Paperboy keeps the two families apart by the marker above. Own images can sit
in the firmware directory during the transition, and an ESPHome device never
receives one as an OTA offer. Paperboy accepts the marker before the first own
firmware rollout. An older server ignores it and offers no own image. Own
firmware also refuses an offer without its family marker, so an older server
cannot hand it an ESPHome image. Own firmware versions follow their own line,
independent of the ESPHome versions.

The first move to own firmware needs one USB factory flash per device. The
partition layout differs, so ESPHome OTA cannot cross to the own partition
table. A factory flash loses stored Wi-Fi settings and pairing, so provisioning
and pairing happen once. The Sticky restore showed this behavior. Paperboy OTA
handles later updates and rollbacks within the own family. The rollback path to
ESPHome stays a USB factory image.

### 6. Licensing and provenance

We take drivers and adapted functions from Seeed's MIT licensed reTerminal
Sticky repository. The vendored components and adapted functions are recorded
with source, commit and licence. The MIT licence text lives in
`firmware/idf/THIRD_PARTY.md`. We copy no GPL or AGPL code from ESPHome,
Tesserae, FrameOS or OpenDisplay. Those projects are behavior references only.
Every new driver traces its source and licence before it enters the repository.

## Alternatives

- **Stay on ESPHome.** Rejected by the spike verdict. ESPHome blocks the partial
  overlay and input paths, and its runtime is GPLv3.
- **Keep raw gray4 frames as the default.** Rejected for now. The gain is small,
  and QOI covers all shipped pages.
- **Reuse code from Tesserae, FrameOS or OpenDisplay.** Rejected. Their GPL and
  AGPL licences forbid copying into Paperboy's MIT firmware.

## Consequences

- Installed devices keep ESPHome until the own family reaches parity.
- Sticky is the first production target and proves the shared core.
- E1001 follows with the UC8179 panel; E1003 brings the larger IT8951 port with
  16 grays.
- Signed OTA, provisioning and diagnostics are new production work.
- Sticky partial timing comes from one unit, and ghosting checks remain open.
- The raw gray4 path is not adopted, and normal pages keep QOI.
- The family marker and `image.mode` need small additive server changes.
- One source tree builds three hardware images; no universal runtime detection.
- The own family replaces ADR 0041, while ADR 0043 and ADR 0051 stay in force.
