# 0236: Name firmware images by family

- Status: Accepted, implemented
- Date: 2026-12-20
- Amends: [ADR 0232](0232-own-idf-firmware-family.md) (the ESPHome image name), [ADR 0235](0235-build-and-release-the-own-idf-firmware.md) (bundle and release image names)
- Related: [ADR 0043](0043-firmware-distribution.md), [ADR 0059](0059-firmware-bundle.md), [ADR 0060](0060-download-from-releases.md), [ADR 0063](0063-constant-firmware-bundle-name.md), [ADR 0089](0089-release-channels.md), [ADR 0188](0188-a-firmware-pin-per-device.md)
- Answers: issue #787

## Context

ADR 0232 introduced the own ESP-IDF firmware family and named its images
`<hardware>-idf-v<version>.bin`. ESPHome images kept `<hardware>-v<version>.bin`.
Paperboy keys images by hardware and family and sends the family marker from
the device. The filenames therefore named the own family explicitly but left
the ESPHome family implicit.

The old ESPHome name is in installed instances, old release bundles and
hand-placed images. Renaming those files would break downloads and pins that
point at existing images. New builds can use a family segment without touching
what is already on disk.

## Decision

### 1. Both families name their segment

ESPHome build and bundle images are named
`<hardware>-esphome-v<version>.bin`, for example
`sticky-esphome-v2.20.0.bin`. Own-family images keep
`<hardware>-idf-v<version>.bin`. The ESPHome `build.ps1`, the *Firmware*
workflow, release notes and docs emit only the new ESPHome name. The own-family
name and signed manifest contract stay unchanged.

### 2. Paperboy reads the segment and the legacy name

`parseFirmwareFileName` accepts an optional `esphome-` or `idf-` segment
before the version. A legacy `<hardware>-v<version>.bin` stays valid as the
ESPHome family. The parser keeps the optional `v` and the existing prerelease
rules (ADR 0089).

No file is renamed or migrated. Existing images, old bundles and hand-placed
images remain readable. A new release writes only the `esphome-` name. Flat
and nested directories keep their precedence (ADR 0060), and pruning keys
images by hardware, family and version as before (ADR 0090).

Device pins, release channels and offers stay independent of the filename
segment. Only own-family images carry a signed manifest (ADR 0234).

## Consequences

- Image names show the family on disk and in release notes.
- Existing ESPHome images and old bundles keep working without a migration.
- Old and new names can coexist on an instance. They parse to the same
  hardware, family and version; the newest version still wins and no file is
  renamed.
- The naming rules of ADR 0232 and ADR 0235 are amended here; their original
  text stays as history.
