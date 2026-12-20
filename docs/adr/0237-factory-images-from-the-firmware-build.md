# 0237: Factory images from the firmware build

- Status: Accepted, implemented
- Date: 2026-12-20
- Amends: [ADR 0235](0235-build-and-release-the-own-idf-firmware.md) (workflow artifacts and release assets)
- Related: [ADR 0232](0232-own-idf-firmware-family.md), [ADR 0234](0234-signed-ota-manifests.md), [ADR 0059](0059-firmware-bundle.md), [ADR 0060](0060-download-from-releases.md)
- Answers: issue #790

## Context

Issue #783 added `scripts/build-idf-factory.sh`. It merges the bootloader,
partition table, OTA data and app from one PlatformIO build into a factory
image for USB or browser flashing. The *Firmware* workflow compiled each board
and packaged only the OTA app image, so factory images stayed local build
artifacts.

Issue #785 needs factory images for browser flashing. A factory image must
not enter `paperboy-firmware.zip`: the download client installs every image in
the bundle as an OTA firmware image, and the `-factory` suffix would parse as a
version prerelease. The image also needs no signed manifest because no device
downloads it over OTA. One archive for the factory images gives the browser
flasher a single download for all boards.

A second PlatformIO compile per board would waste build time and cache work.
The compile already produces every input of the merge.

## Decision

### 1. One compile, then merge

The IDF build job runs `pio run -e <board>` once. The package step calls
`scripts/build-idf-factory.sh --no-build -o <file> <board>` on those outputs.
The script does not compile again, so each board still compiles once.

### 2. Separate factory zip

The factory image is named
`<hardware>-idf-v<version>-factory.bin`, for example
`sticky-idf-v0.4.0-factory.bin`. The IDF job uploads it as the internal artifact
`firmware-factory-idf-<board>`. The `bundle-factory` job downloads those
artifacts and packs the images flat into `paperboy-factory-firmware.zip`. It
uploads that zip as the artifact `paperboy-factory-firmware`.

The release workflow downloads every `paperboy-*` artifact, so a firmware
release attaches `paperboy-factory-firmware.zip` beside
`paperboy-firmware.zip` and includes both in `SHA256SUMS`. The release notes
list the factory images in the zip and name the `0x0` flash offset. A build
with only ESPHome changes skips the factory zip because no IDF board changed.

The factory zip stays separate from `paperboy-firmware.zip`. Its images have no
`<image>.manifest`, are not signed by `OTA_SIGNING_KEY`, and the signing script
skips `*-factory.bin` files. The OTA bundle and the manifest contract stay
unchanged.

### 3. Triggers and documentation

A change to `scripts/build-idf-factory.sh` builds every IDF board, like changes
to the signing script and the platform patch script.

## Alternatives

- **Put the factory image in `paperboy-firmware.zip`.** Rejected: the download
  client would install it as an OTA image and parse `-factory` as a version
  prerelease. The OTA bundle stays a set of downloadable app images.
- **Sign the factory image.** Rejected: devices never download a factory image
  over OTA, so a manifest adds no verification at flash time.
- **Run `scripts/build-idf-factory.sh` without `--no-build`.** Rejected: it
  compiles the same board a second time.

## Consequences

- Every *Firmware* workflow run with IDF changes publishes a factory image
  artifact for each changed IDF board and one `paperboy-factory-firmware.zip`,
  also on pull requests and `main`.
- A firmware release carries two firmware zip assets: `paperboy-firmware.zip`
  for OTA updates and `paperboy-factory-firmware.zip` for USB or browser
  flashing. The browser flasher of issue #785 can consume the factory zip later.
- Paperboy keeps ignoring the factory zip: it is outside the OTA bundle and
  not offered to devices.
- The merge adds only one esptool step per board after the compile.
