# 0286: Remove the ESPHome firmware family

- Status: Accepted, implemented
- Date: 2026-12-30
- Supersedes: [ADR 0041](0041-esphome-firmware.md) (Paperboy firmware built on ESPHome)
- Amends: [ADR 0232](0232-own-idf-firmware-family.md) (own firmware family), [ADR 0233](0233-every-firmware-sends-its-family.md) (family marker), [ADR 0236](0236-name-firmware-images-by-family.md) (image names)
- Related: [ADR 0234](0234-signed-ota-manifests.md), [ADR 0235](0235-build-and-release-the-own-idf-firmware.md), [ADR 0243](0243-port-lcd2004-to-the-own-idf-firmware.md), [ADR 0283](0283-name-the-diy-text-board-and-configure-its-i2c-bus.md)

## Context

ADR 0041 built the firmware on ESPHome. ADR 0232 replaced it with the own ESP-IDF family for Sticky, E1001 and E1003. ADR 0243 ported the LCD2004 to the own family, and ADR 0283 named that board `esp32-lcd2004`. The own firmware covers every production board.

The ESPHome family still occupied the repository, the CI workflow, the release bundle and the server. Paperboy accepted two image families, two image naming schemes and devices without a family marker. That compatibility kept old ESPHome displays working, but no device gets new ESPHome images.

## Decision

### 1. Remove the ESPHome source and build

`firmware/esphome/` is deleted. The *Firmware* workflow, the release notes, the Docker ignore rules and the repository ignore rules no longer refer to it. The *Firmware* workflow builds only the own ESP-IDF boards.

### 2. Paperboy accepts only family idf

Register and sync require `family: idf`. A missing marker, `family: esphome` or any other value answers `400`. Paperboy keeps the `family` field in the protocol and the state file for the own family.

A state file of an old ESPHome device remains on disk. It gets no firmware offer because no image of its family exists.

### 3. Only idf images are read

`parseFirmwareFileName` accepts `<hardware>-idf-v<version>.bin` only. The optional `v` and prerelease suffixes stay. Paperboy ignores `<hardware>-esphome-v<version>.bin` and legacy `<hardware>-v<version>.bin` files, logs them as ignored and serves no download for them.

Every offered image needs a valid signed `<image>.manifest`. The firmware bundle carries only idf images and their manifests. The release notes name only idf images.

### 4. Remove the legacy LCD2004 profile

The battery profile `lcd2004` existed only for the ESPHome LCD2004 image. It is removed with the family. The own board `esp32-lcd2004` keeps its mains profile.

## Consequences

- An installed display on ESPHome cannot register, sync or receive images. Flash it to the own firmware over USB before updating the server.
- The USB flash from ESPHome loses Wi-Fi settings and pairing. The operator enters them again after the flash.
- Existing ESPHome images in `bin/firmware/` are ignored and listed as ignored files. The cleanup keeps them because they carry no valid name for Paperboy.
- The repository has one firmware family, one image naming scheme and one signed manifest rule.
- ADR 0041, ADR 0233 and the `esphome-` name of ADR 0236 stay as history.
