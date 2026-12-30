[← Design documents](README.md) · [Paperboy](../../README.md)

# Delivery

One repository ships three deliverables – Paperboy, the plugins and the firmware – each with its own release train ([ADR 0056](../adr/0056-repository-layout-and-release-trains.md), [ADR 0147](../adr/0147-separate-server-plugin-and-firmware-releases.md)). One tag is one release.

## Release trains

| Tag | Release contains | Version |
|---|---|---|
| `server-vX.Y.Z` | The server binaries | The SemVer version of the server |
| `plugins-YYYY.MM.DD[.N]` | The plugin zips | A date; every plugin keeps its `VERSION` |
| `firmware-YYYY.MM.DD[.N]` | The firmware bundle and the own-family factory bundle | A date; ESPHome images keep their `fw_version`, own IDF images share `firmware/idf/VERSION` |

Several tags may point to the same commit. A second release of a train on the same day appends `.1`, `.2`, and so on. A suffix (`server-v1.4.0-rc.1`, `plugins-2026.11.21-rc.1`) becomes a prerelease. Only the `latest` channel installs those; the `stable` channel skips them ([ADR 0089](../adr/0089-release-channels.md)). `scripts/check-release-tag.sh` checks the shape of the tag before the build. The `vX.Y.Z` train ends; its releases stay as history.

| Asset | Content |
|---|---|
| `paperboy-<os>-<arch>[.exe]` | The binary for Linux and Windows, amd64 and arm64 |
| `paperboy-plugins-<os>-<arch>.zip` | `plugins/<plugin>-v<version>` for the platform, installed as `bin/plugins/<plugin>-v<version>`, plus the licences of the weather pictograms, the Shopicons and Noto Emoji |
| `paperboy-firmware.zip` | One flat bundle with the legacy `lcd2004` ESPHome image and the own-family image of every IDF board, installs as `bin/firmware/` ([ADR 0059](../adr/0059-firmware-bundle.md), [0060](../adr/0060-download-from-releases.md), [0063](../adr/0063-constant-firmware-bundle-name.md)); own-family images carry a signed `<image>.manifest` next to them ([ADR 0234](../adr/0234-signed-ota-manifests.md)) |
| `paperboy-factory-firmware.zip` | One flat zip with the merged factory image `<hardware>-idf-v<version>-factory.bin` of every own IDF board for USB or browser flashing at `0x0`; it stays outside the OTA bundle and has no manifest ([ADR 0237](../adr/0237-factory-images-from-the-firmware-build.md)) |
| `SHA256SUMS` | The checksums that an instance verifies before it installs anything |

## Starting a release

A release starts from a tag or from the Actions UI ([ADR 0150](../adr/0150-start-a-release-from-the-actions-ui.md)). In the UI choose *Release* → *Run workflow*, the train, the version and the branch. An empty version is today in UTC for plugins and firmware. The workflow creates the tag with the release, so a failed build leaves no tag. A tag push behaves as before. The Actions list shows the tag as the run title of a tag push. A manual run shows its train and version, or `today (UTC)` for an empty version.

## Workflows

Only `release.yml` creates a GitHub release. The other workflows build for changes and pull requests and never run on a tag.

Every action pins a full commit SHA, with its version tag as a comment. The *Release* workflow grants `contents: write` only to its `release` job. Every other job has `contents: read`; the image job also has `packages: write`.

| Workflow | Job |
|---|---|
| *CI* | `gofmt`, `go vet`, tests on Linux with the race detector and on Windows, documentation and tag checks, a browser-script smoke test and a cross-build on every change |
| *Plugins* | Builds the plugin zips for linux/amd64, linux/arm64 and windows/amd64 for a change under `plugins/`, `sdk/` or the module files; fails a pull request that changed `plugins/cmd/<plugin>` without raising its `VERSION`, and one that changed `sdk/plugin` or `sdk/render` without raising every plugin's version ([ADR 0107](../adr/0107-plugin-builds-reach-installations.md)) |
| *Firmware* | Runs the Ed25519 signature and OTA manifest host tests, compiles only the affected ESPHome hardware types with the pinned ESPHome and the affected IDF boards with the pinned PlatformIO and ESP-IDF, plus each board's selftest environment; merges each IDF compile into a factory image and packs them into a separate factory zip; bundles both families into one OTA archive; a release builds all enabled types, signs the own-family images in a separate job under the protected `firmware-signing` environment and attaches the factory zip |
| *Docker* | Checks the container image on a pull request without pushing ([ADR 0148](../adr/0148-the-container-image-is-the-primary-server-artifact.md)) |
| *Release* | Starts from a tag or from the Actions UI, builds the server binaries, calls *Plugins* and *Firmware* for the train, builds and pushes the image for a server release, attaches the assets with `SHA256SUMS`, writes notes per train and sets the newest final server release as GitHub's latest |

The *setup-go* steps key the Go module cache on `server/go.mod`, `plugins/go.mod` and `sdk/go.mod`. The repository root has no `go.mod`; `go.work` binds the three modules (ADR 0146).

ESPHome compiles only the legacy `lcd2004` in CI. The builds for `sticky`, `e1001` and `e1003` are disabled while ESPHome is phased out. Their configurations remain in the repository. A change to `lcd2004.yaml`, `text-common.yaml` or `paperboy.h` builds `lcd2004`. A change under `firmware/idf/` builds the affected IDF boards; a shared file builds all boards. The own-family board list is the set of `[env:<board>]` sections in `firmware/idf/platformio.ini` without the `-selftest` suffix. The list currently holds `sticky`, `e1001`, `e1003` and `esp32-lcd2004`. A change to `scripts/build-idf-factory.sh`, `scripts/sign-idf-firmware.sh`, `scripts/patch-platformio-idf.py` or the workflow builds all IDF boards.

Rules for the version stamping:

- The server's version comes from Go's VCS stamping, so a release build needs the full history (`fetch-depth: 0`). A build without a repository reports `dev`.
- The ESPHome firmware images carry `fw_version` in their name (`<hardware>-esphome-v<version>.bin`). The own-family images carry `firmware/idf/VERSION` in their name (`<hardware>-idf-v<version>.bin`). The release tag labels the bundle by date ([ADR 0147](../adr/0147-separate-server-plugin-and-firmware-releases.md)) and names no image version. The *Firmware* workflow compiles the same images in CI, so a tag ships what was tested.
- `firmware/idf/VERSION` is the single version source of the own family ([ADR 0235](../adr/0235-build-and-release-the-own-idf-firmware.md)). `firmware/idf/extra_env.py` validates it and injects `PAPERBOY_FW_VERSION` into the PlatformIO build. `platformio.ini` carries no version flag, and the fallback in `src/version.h` is `dev`. The workflow and the release notes read the same file. The factory image carries the same version with a `-factory` suffix ([ADR 0237](../adr/0237-factory-images-from-the-firmware-build.md)).

The container image is the primary server artifact. A server release builds and pushes it before the release appears. A final release gets `X.Y.Z` and `X.Y`; the newest final server release also gets `latest` ([ADR 0248](../adr/0248-latest-tags-follow-the-newest-server-version.md)). A prerelease keeps only its full version. An older final server release keeps its own tags and leaves `latest` unchanged. No `main` build and no plugin or firmware release publishes an image. A pull request only builds the image to check it. GitHub's latest badge names the newest final server release; a prerelease, an older final release and a plugin or firmware release do not take it.

The own family builds with PlatformIO Core 6.2.0, Python 3.12 and `platformio/espressif32` 6.13.0 (ESP-IDF 5.5.3). The CI cache holds `~/.platformio/packages`, `~/.platformio/platforms` and `~/.platformio/penv`, not the download cache under `~/.platformio/.cache`. `scripts/patch-platformio-idf.py` limits the forced RISC-V toolchain to RISC-V targets and projects with a `ulp/` directory. A plain ESP32-S3 build therefore skips the 2.4 GB RISC-V toolchain. The cache key includes the Core, platform and Python pins plus the hashes of `platformio.ini` and the patch script. The local cache is 5.6 GB; the CI subset is about 2.1 GB uncompressed (498 MiB with local `zstd -3`; ADR 0235). The GitHub Actions cache size and the first CI build time remain to be measured.

Own-family firmware images are signed before they enter the bundle ([ADR 0234](../adr/0234-signed-ota-manifests.md)). The manifest is a fixed LF text format. It holds schema, hardware, family, version, image SHA-256, key id and signature. The Ed25519 signature covers the canonical header through the `key_id` line. `server/cmd/ota-sign` generates keys, signs images and verifies manifests; `scripts/sign-idf-firmware.sh` signs every own-family OTA image in a directory locally and skips factory images ([ADR 0237](../adr/0237-factory-images-from-the-firmware-build.md)). The private signing seed lives outside the repository and in the GitHub Actions secret `OTA_SIGNING_KEY`. It never reaches the Paperboy server or a build artifact. Public keys are pinned in `firmware/idf/src/core/ota_keys.h`. Key rotation adds a new public key to the firmware before releases switch to the new secret. Revocation removes the compromised key from the firmware and ships a new image signed by a remaining key.

`release.yml` calls the *Firmware* workflow with `release: true` and the single secret `OTA_SIGNING_KEY` ([ADR 0255](../adr/0255-isolate-firmware-signing.md)). The `sign` job runs in the protected environment `firmware-signing` and checks out no repository code. It downloads only the built own-family images, signs them with OpenSSL and uploads `<image>.manifest` next to each image. The job writes the secret to a mode 0600 temporary directory and removes it on every exit path. A missing secret fails the release. Pull request, `main` and manual non-release builds compile without the secret and leave own-family images unsigned. The bundle requires a signed manifest for every own-family image in a release. Its flat layout carries each `<image>.manifest` next to `<image>.bin` ([ADR 0235](../adr/0235-build-and-release-the-own-idf-firmware.md)). The IDF build merges the factory image from the same compile with `scripts/build-idf-factory.sh --no-build`. A separate bundle job packs those images flat into `paperboy-factory-firmware.zip` and releases it beside the OTA bundle. The factory images stay out of the OTA bundle, are not signed and have no manifest ([ADR 0237](../adr/0237-factory-images-from-the-firmware-build.md)).

## The download client

A `download` section enables the release checks ([ADR 0060](../adr/0060-download-from-releases.md), [0062](../adr/0062-plugin-updates-and-download-control.md)):

```yaml
download:
  source: https://github.com/maehld/paperboy
  token: ${GITHUB_TOKEN}
  interval: 24h
  plugin_interval: 12h
  firmware_interval: 7d
  plugin_channel: stable
  firmware_channel: latest
```

Each train checks at startup and then when its own interval has passed. `plugin_interval` and `firmware_interval` default to `interval`; every interval defaults to 24 hours and is at least 1 hour ([ADR 0190](../adr/0190-check-the-release-trains-separately.md)). `POST /ui/download` with `train=plugins` or `train=firmware` starts one train's check at once.

One check builds one client for its train and then:

1. Reads the release list of the train. The list is cached with its ETag in `cache/releases/<train>/cache.json`, with its archive, so an unchanged answer costs no request and no rate limit ([ADR 0090](../adr/0090-download-cache-and-inventory.md)). A download stays a `.part` file in `cache/tmp/` until its checksum matches. Paperboy then renames it into the train directory.
2. Picks the newest release with a wanted asset. The tag prefix does not matter; the asset names the train. `latest` takes prereleases; `stable` skips them and also refuses a version with a suffix inside a release that is not flagged as a prerelease. A plugin pin bypasses the channel.
3. Installs the program of a configured plugin that has none as `bin/plugins/<plugin>-v<version>`, and a newer version next to an older downloaded one. An unversioned program and a pin stay. A pin resolves each plugin independently across the releases, newest first. A pin without a matching release reports an error and does not block other updates.
4. Installs every image of the newest firmware bundle as `bin/firmware/<hardware>-esphome-v<version>.bin` or `<hardware>-idf-v<version>.bin` ([ADR 0061](../adr/0061-install-every-bundle-image.md), [ADR 0232](../adr/0232-own-idf-firmware-family.md), [ADR 0236](../adr/0236-name-firmware-images-by-family.md)). Legacy `<hardware>-v<version>.bin` files stay valid ESPHome images ([ADR 0236](../adr/0236-name-firmware-images-by-family.md)). A device pin selects the offered image and does not restrict the download ([ADR 0188](../adr/0188-a-firmware-pin-per-device.md)). Own-family images bring their signed `<image>.manifest` next to them ([ADR 0234](../adr/0234-signed-ota-manifests.md)); Paperboy withholds an own-family image whose manifest is missing or invalid.
5. Verifies each archive's `.part` file against the release's `SHA256SUMS` before it gets its final cache name. Unpacks it one level below `bin/plugins/` or `bin/firmware/`, with protection against `..`, absolute paths, links and oversized entries. An existing file is never overwritten.

One asset may be at most 128 MiB, and one file inside an archive at most 32 MiB. A larger asset fails the check. A transfer has no total deadline and may run as long as it keeps sending bytes. It fails after 30 seconds without data.

A train with nothing to install still reads its source and records the check and the bundle it would use. A lock per train prevents two checks of the same train from overlapping, and a failure in one train neither blocks nor hides the other.

The inventory is never touched automatically. A check keeps one archive per asset: the previous one is dropped after the next one was installed.

## The Paperboy version

`checkPaperboyRelease` names a newer Paperboy without installing it ([ADR 0101](../adr/0101-a-hint-about-a-newer-paperboy.md)). It reads the `server-vX.Y.Z` train and compares the newest release with the version that was stamped into the running binary. The hint is a third, read-only train and runs on `download.interval` ([ADR 0190](../adr/0190-check-the-release-trains-separately.md)).

- The channel follows the running version: a final version hears about finals, a prerelease also about prereleases.
- A development build and a source without a Paperboy release stay silent.
- The dashboard shows `2.14.0 is available` with the version as the link, but only for the public GitHub host.
- Both release train pages have a `Paperboy` row with the state of the comparison.
- The journal gets one line per version.

## Versions and names

`server/internal/semver` parses the versions in program and image names: `1.4`, `1.4.0`, `1.4.0-rc.1`, `1.4.0-beta.3`. Missing parts count as zero, so `1.4` equals `1.4.0`. A final version ranks above every suffix, numeric identifiers compare as numbers, the rest lexically. The package is called `semver` because `paperboy` already has a `version` variable for the stamped build version. A firmware image carries an optional family segment before the version: `esphome-` (`sticky-esphome-v0.4.0.bin`, [ADR 0236](../adr/0236-name-firmware-images-by-family.md)) or `idf-` (`sticky-idf-v0.4.0.bin`, [ADR 0232](../adr/0232-own-idf-firmware-family.md)). Legacy `<hardware>-v<version>.bin` stays accepted as ESPHome ([ADR 0236](../adr/0236-name-firmware-images-by-family.md)).

## Pruning

The maintenance page lists what *Preview* would delete, and the button deletes exactly that ([ADR 0090](../adr/0090-download-cache-and-inventory.md), [0154](../adr/0154-split-the-release-trains-and-add-maintenance.md)). While the configuration is degraded, it refuses every delete because pins and devices are unknown. It also removes the state of devices without a device file and the history of deleted objects. The inventory is `bin/`; `config/`, `state/` and `cache/` are not inventories. `prune.go` keeps:

- the resolved program of every plugin,
- every image a device pins,
- what a device of a hardware type and family reports or is offered as firmware,
- a manifest with the image it belongs to ([ADR 0234](../adr/0234-signed-ota-manifests.md)),
- names without a version,
- the newest two versions per plugin, hardware type and firmware family.

## Decisions

[ADR 0056](../adr/0056-repository-layout-and-release-trains.md) (release trains), [0147](../adr/0147-separate-server-plugin-and-firmware-releases.md) (separate releases), [0148](../adr/0148-the-container-image-is-the-primary-server-artifact.md) (the image is primary), [0150](../adr/0150-start-a-release-from-the-actions-ui.md) (releases from the UI) · [0059](../adr/0059-firmware-bundle.md), [0061](../adr/0061-install-every-bundle-image.md), [0063](../adr/0063-constant-firmware-bundle-name.md) (the firmware bundle) · [0060](../adr/0060-download-from-releases.md), [0062](../adr/0062-plugin-updates-and-download-control.md) (downloads and intervals) · [0075](../adr/0075-plugin-versions.md), [0107](../adr/0107-plugin-builds-reach-installations.md) (a version per plugin) · [0089](../adr/0089-release-channels.md) (channels and prereleases) · [0090](../adr/0090-download-cache-and-inventory.md) (cache and inventory) · [0101](../adr/0101-a-hint-about-a-newer-paperboy.md) (a hint about a newer Paperboy) · [0190](../adr/0190-check-the-release-trains-separately.md) (a check per train) · [0183](../adr/0183-a-role-based-instance-layout-and-the-v3-migration.md) (the role-based layout, `bin/` and `cache/`) · [0234](../adr/0234-signed-ota-manifests.md) (signed OTA manifests) · [0235](../adr/0235-build-and-release-the-own-idf-firmware.md) (own firmware build, versioning and release) · [0236](../adr/0236-name-firmware-images-by-family.md) (firmware image family names) · [0237](../adr/0237-factory-images-from-the-firmware-build.md) (factory images from the firmware build) · [0255](../adr/0255-isolate-firmware-signing.md) (isolated firmware signing)
