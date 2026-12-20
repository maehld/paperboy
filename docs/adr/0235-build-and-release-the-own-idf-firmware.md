# 0235: Build and release the own ESP-IDF firmware

- Status: Accepted, implemented (Sticky builds locally; first GitHub Actions run pending)
- Date: 2026-12-20
- Amends: [ADR 0043](0043-firmware-distribution.md) (firmware distribution), [ADR 0232](0232-own-idf-firmware-family.md) (own firmware family), [ADR 0234](0234-signed-ota-manifests.md) (signed OTA manifests)
- Related: [ADR 0147](0147-separate-server-plugin-and-firmware-releases.md), [ADR 0150](0150-start-a-release-from-the-actions-ui.md), [ADR 0188](0188-a-firmware-pin-per-device.md)
- Answers: issue #771

## Context

Issue #771 defines the CI and release path for the own ESP-IDF firmware family
(ADR 0232). The Sticky spike produced a compiling PlatformIO project and a
signed-manifest contract (ADR 0234). The version still lived in two places:
`platformio.ini` and `src/version.h` both named `0.3.0`. The *Firmware*
workflow compiled only ESPHome images. It did not build, sign or bundle the own
family.

The local PlatformIO cache is 5.6 GB. Two parts are not needed for a Sticky
build: the RISC-V toolchain, 2.4 GB, and the download cache under
`~/.platformio/.cache`, 1.2 GB. The `espressif32` 6.13.0 platform marks
`toolchain-riscv32-esp` as required for every ESP32-S2 and ESP32-S3
environment, although the board uses Xtensa and has no ULP code. The remaining
packages include the Xtensa toolchain (1.2 GB), the ESP-IDF framework (466 MB)
and the two GDB packages (187 MB).

Local clean builds with the pinned packages take 120.8 s for `sticky` and
106.1 s for `sticky-selftest` on an 8-core machine with warm packages. The
first GitHub Actions run and its cache size are not measured yet.

## Decision

### 1. One version source

`firmware/idf/VERSION` is the single version source of the own family. It holds
one SemVer line and starts with `0.4.0-beta.1`. `firmware/idf/extra_env.py`
reads it, validates the version grammar used by the manifest and image names
(ADR 0234), and injects `PAPERBOY_FW_VERSION` as a build define. The
`platformio.ini` build flags carry only the board and selftest defines. The
fallback in `src/version.h` is `dev`, like the server build without a tag.

The image name is `<hardware>-idf-v<version>.bin`, for example
`sticky-idf-v0.4.0-beta.1.bin`, with the manifest `.bin.manifest` next to it
(ADR 0234). The *Firmware* workflow reads `VERSION` when it packages an image and
when it writes the release notes. The version and the manifest version come
from the same file.

### 2. Workflow, matrix and bundle

The *Firmware* workflow triggers on `firmware/idf/**`,
`scripts/sign-idf-firmware.sh`, `scripts/patch-platformio-idf.py` and the
workflow file next to the ESPHome paths. The `changes` job detects ESPHome
hardware and IDF boards separately and outputs two JSON lists.

The IDF board list is the set of `[env:<board>]` sections in
`firmware/idf/platformio.ini` without the `-selftest` suffix. It contains
`sticky` today. The E1001 and E1003 ports (#759, #760) add their board
directories and environments. A change under `firmware/idf/src/boards/<board>/`
builds that board. Any other file under `firmware/idf/`, the signing script,
the platform patch script or the workflow builds every IDF board.

A tag push, a manual run, a workflow call from `release.yml` or a `workflow_call`
event builds every ESPHome type and every IDF board. The bundle job combines
both families into the flat `paperboy-firmware.zip` layout of ADR 0060. Each
own-family `<image>.bin` keeps its `<image>.bin.manifest` beside it. A release
fails when an own-family image has no manifest, or when a manifest has no
image.

### 3. Build pin and toolchain cache

The CI pin is PlatformIO Core 6.2.0, Python 3.12, `platformio/espressif32`
6.13.0 and ESP-IDF 5.5.3. Python 3.12 and 3.13 work with PlatformIO 6.2.0. The
workflow installs the platform with `--skip-dependencies` and runs
`scripts/patch-platformio-idf.py` before PlatformIO resolves packages.

The patch script accepts only platform version 6.13.0. It checks the exact
RISC-V package block in `platform.py` and fails on a mismatch. It makes the
RISC-V toolchain optional unless the target is ESP32-C3 or ESP32-C6 or the
project has a `ulp/` directory. A plain ESP32-S3 build therefore skips the
2.4 GB toolchain. The script is idempotent for a cached platform.

The cache holds `~/.platformio/packages`, `~/.platformio/platforms` and
`~/.platformio/penv`. It does not hold `~/.platformio/.cache`. The cache key
names the PlatformIO Core, platform and Python pins and hashes
`firmware/idf/platformio.ini` and the patch script. The CI subset holds 2.0 GB
of packages without the RISC-V toolchain plus 72 MB of platform and Python
environment. That is about 2.1 GB uncompressed against 5.6 GB locally. A local
`zstd -3` archive of the subset is 498 MiB. The GitHub Actions cache size and
CI build time remain to be measured.

### 4. Signing and release

`release.yml` calls the *Firmware* workflow with `secrets: inherit` and
`release: true`. The IDF build signs its image only for a release call. It
writes `OTA_SIGNING_KEY` to a mode 0600 file under `$RUNNER_TEMP`, calls
`scripts/sign-idf-firmware.sh` and removes the file with a shell trap on every
exit path. A missing secret fails the release. The secret never enters the
repository, an artifact or a log line.

Pull request, `main` and manual non-release builds compile without the secret.
Their own-family images stay unsigned and are not release assets. ESPHome,
plugin and server releases keep their existing build and release behavior.

## Alternatives

- **Cache the whole `~/.platformio`.** Rejected: 5.6 GB includes a 1.2 GB
  download cache and a 2.4 GB unused RISC-V toolchain.
- **Cache only the needed paths without the platform patch.** Rejected:
  PlatformIO reinstalls the RISC-V toolchain on every run because the platform
  marks it as required.
- **Stub packages for the unused toolchains.** Rejected: a stub breaks ULP and
  RISC-V targets and hides real package errors.
- **Build with native ESP-IDF CMake or the Espressif Docker image.** Rejected
  for now: it adds a second build path and pin that can diverge from the local
  PlatformIO build. Revisit this if the platform patch becomes unsupported.
- **Sign on pull requests or on `main`.** Rejected: only a release needs the
  secret, and pull request builds must not require it.

## Consequences

- One file, `firmware/idf/VERSION`, controls the reported version, image name
  and manifest version of the own family.
- Sticky is the only own-family board in CI until #759 and #760 land. Adding a
  board takes a board directory, a `platformio.ini` environment and no workflow
  redesign.
- The CI cache is about 2.1 GB uncompressed instead of 5.6 GB. The local cache
  stays unchanged unless a developer runs the patch script and prunes packages.
- The platform patch is tied to `espressif32` 6.13.0. An upstream change or a
  new platform version fails the patch script until a reviewer updates it.
- A firmware release now requires the `OTA_SIGNING_KEY` secret. A missing or
  wrong secret blocks the release before it publishes assets.
- The first GitHub Actions run must confirm the cache size, build time and
  signing path on a hosted runner.
