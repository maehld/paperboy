[← Paperboy](../README.md)

# Releases and downloads

## Releases

GitHub releases are the distribution point ([ADR 0056](adr/0056-repository-layout-and-release-trains.md), [ADR 0147](adr/0147-separate-server-plugin-and-firmware-releases.md)). One tag is one release; the three deliverables release separately:

| Tag | Contains |
|---|---|
| `server-vX.Y.Z` | server binaries only; `X.Y.Z` is the server version |
| `plugins-YYYY.MM.DD[.N]` | plugin zips only; the date labels the set |
| `firmware-YYYY.MM.DD[.N]` | firmware bundle and own-family factory bundle; the date labels the release, ESPHome images keep their YAML `fw_version` and own-family images share `firmware/idf/VERSION` |

Several tags may point to the same commit. The first release of a train on a day has no sequence; a second gets `.1`, `.2`. A tag with `-rc.N` or `-beta.N` is a prerelease. `scripts/check-release-tag.sh` checks the shape of a tag before the build.

The tag names the release, not what is inside. Every plugin and every firmware image carries its own version, and that version changes only with a change ([ADR 0043](adr/0043-firmware-distribution.md), [0075](adr/0075-plugin-versions.md)).

| Asset | Use |
|---|---|
| `paperboy-linux-amd64`, `paperboy-linux-arm64`, `paperboy-windows-amd64.exe` | the Paperboy binary for that platform |
| `paperboy-plugins-<os>-<arch>.zip` | unpack in `<instance>/bin/`: creates `bin/plugins/` with `<plugin>-v<version>` of every shipped plugin |
| `paperboy-firmware.zip` | unpack in `<instance>/bin/`: creates `bin/firmware/` with the legacy `lcd2004-esphome-v<version>.bin` and `<hardware>-idf-v<version>.bin` of every own IDF board with its signed `<image>.manifest` ([ADR 0043](adr/0043-firmware-distribution.md), [0059](adr/0059-firmware-bundle.md), [0060](adr/0060-download-from-releases.md), [0063](adr/0063-constant-firmware-bundle-name.md), [0232](adr/0232-own-idf-firmware-family.md), [0234](adr/0234-signed-ota-manifests.md), [0235](adr/0235-build-and-release-the-own-idf-firmware.md), [0236](adr/0236-name-firmware-images-by-family.md)) |
| `paperboy-factory-firmware.zip` | flat zip with the merged factory image `<hardware>-idf-v<version>-factory.bin` of every own IDF board for USB or browser flashing at `0x0`; it is not in the OTA bundle and has no manifest ([ADR 0237](adr/0237-factory-images-from-the-firmware-build.md)) |
| `SHA256SUMS` | checksums of all assets of the release |

The container image is the primary server artifact. The `server-v*` release builds and pushes it, and the release waits for it. It is published as `ghcr.io/maehld/paperboy` (`X.Y.Z`, `X.Y` and `latest`; a prerelease gets only its full version, so it never replaces `X.Y` or `latest`). Only the newest final server release updates `latest`; an older patch release leaves it unchanged ([ADR 0248](adr/0248-latest-tags-follow-the-newest-server-version.md)). The binaries stay attached as secondary assets. No `main` build and no plugin or firmware release publishes an image.

To create a release, push the tag of the train:

```sh
git tag server-v3.30.0 && git push origin server-v3.30.0
git tag plugins-2026.11.21 && git push origin plugins-2026.11.21
git tag firmware-2026.11.21 && git push origin firmware-2026.11.21
```

You can also start a release in the GitHub Actions UI: *Release* → *Run workflow*, choose the train, the version and the branch. The workflow creates the tag with the release; an empty version is today in UTC for plugins and firmware.

The *Release* workflow builds only that train's assets. It attaches them to one release and writes notes per train. For a server release it also builds and pushes the image. A firmware release builds the legacy `lcd2004` ESPHome image and every own IDF board, signs the own-family images in the protected `firmware-signing` environment with the `OTA_SIGNING_KEY` secret and attaches `paperboy-factory-firmware.zip` beside the OTA bundle ([ADR 0237](adr/0237-factory-images-from-the-firmware-build.md), [ADR 0255](adr/0255-isolate-firmware-signing.md)). Without that secret the release fails. The newest final server release is GitHub's latest; a prerelease, an older final server release and a plugin or firmware release do not take the badge. The Docker tag `latest` names the newest final server release; an older final release leaves it unchanged. A tag with a suffix (`server-v1.4.0-rc.1`, `plugins-2026.11.21-rc.1`) becomes a prerelease; only the `latest` channel installs it ([ADR 0089](adr/0089-release-channels.md), see [Downloads](#downloads)).

## Plugin config editor

The plugin page at `/ui/config/plugins/<name>` builds its fields from the plugin's `describe.Config` declaration. Lists, maps and objects use the recursive element schema and open an editor; without JavaScript they keep a YAML textarea ([ADR 0269](adr/0269-a-schema-for-plugin-config-arrays-and-maps.md)). A save validates declared types, nested schema fields, required keys and enums in Paperboy, and cross-field rules in the plugin before it writes. Install the plugin programs of the current release: protocol 17 adds `validate_config` ([ADR 0267](adr/0267-a-plugin-config-form-and-a-validation-request.md)), and protocol 18 adds the element schema. An older plugin keeps the static checks and its configure path; a plugin without a declaration keeps the generic YAML block. A rejected save leaves the file and history unchanged.

## Upgrading to format 6

Format 6 replaces the image page grid with a split layout and removes the display type `grid` ([ADR 0261](adr/0261-a-split-layout-for-image-pages.md)). It also raises the plugin protocol to 15, which removes the widget `sizes` spans; install the current plugin programs before the migration.

1. Stop Paperboy and replace the binary and the plugin programs.
2. Back up the instance directory.
3. Start Paperboy with `-instance <dir>`.
4. Open `/ui/migrate` in the browser and sign in with the UI password of the old manifest.
5. Read the dry-run report.
6. Confirm *Migrate now*. The server returns to the dashboard without a restart.

The migration snapshots `config/` under `state/migrations/v5-<stamp>/` for a format 5 instance; a format 4 or v3 instance keeps its `v4-` or `v3-` snapshot. It removes `variants` and puts every image page into one row of widgets. Empty grid cells disappear. Each variant file becomes a standalone page named `<page>-<label>` with the title of its parent; update any plan that needs it. Text pages keep their cells. The device API answers `503` during migration mode, and plugins stay stopped. The command `paperboy migrate -instance <dir> [--dry-run]` stays for recovery and automation and takes the stopped server.


## Upgrading to v4

v4 changes the instance layout ([ADR 0183](adr/0183-a-role-based-instance-layout-and-the-v3-migration.md)). The old binary cannot read a v4 instance, and the v4 binary refuses a v3 instance. Both directions fail safe.

1. Stop Paperboy.
2. Back up the instance directory.
3. Run `paperboy migrate -instance <dir> --dry-run` and read the report.
4. Run `paperboy migrate -instance <dir>`. Add `--with-state` to put `state/devices/` and `state/plugins/` into the snapshot as well.
5. Start Paperboy with `-instance <dir>`.

The migration moves the content to `config/`, `bin/` and `state/history/`, splits `plugins:` into `config/plugins/<name>.yaml`, removes the battery keys and sets the current format, 6 after the format 5 and format 6 steps. It keeps the old config content under `state/migrations/v3-<stamp>/`; with `--with-state` that snapshot also holds `state/devices/` and `state/plugins/`. It needs no plugin secrets, because it validates the staged tree without expanding `${VAR}`. It never copies `state/`. A rollback is a copy of that snapshot back to the instance root. The removed battery thresholds no longer apply: every device now uses the code profile of its hardware type. A battery device that had no block before gets the warning at 20 % and the update gate at 30 %.

## Upgrading to format 5

Format 5 uses logical pixels and a display text scale ([ADR 0208](adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md)). It replaces the point-based page style and the `ppi`-based text size of format 4. A v3 instance goes directly to format 5 in one run.

1. Stop Paperboy.
2. Back up the instance directory.
3. Install the plugin programs of the current release into `bin/plugins/`. Protocol 13 rejects older programs at the version check ([ADR 0058](adr/0058-plugin-protocol-version-check.md), [0208](adr/0208-the-layout-uses-logical-pixels-and-a-display-scale.md), [0218](adr/0218-the-display-type-sets-the-list-density.md), [0224](adr/0224-remove-widget-actions.md)).
4. Run `paperboy migrate -instance <dir> --dry-run` and read the report.
5. Run `paperboy migrate -instance <dir>`. Add `--with-state` for a v3 snapshot with `state/devices/` and `state/plugins/`.
6. Start Paperboy with `-instance <dir>`.
7. Review the display types in the editor and adjust `text_scale` if needed.

A format 4 instance snapshots `config/` under `state/migrations/v4-<stamp>/`; a v3 instance uses `v3-<stamp>/`. The migration writes `format: 5` and changes each image display type once:

```text
text_scale_new = clamp(round((text_scale_old or 1) × ppi / 72, 2), 0.5, 10)
```

The new factor keeps the old text pixels when it lies in 0.5 to 10.0. `ppi` accepts 20 to 1000, so the conversion clamps a factor outside that range: 20 ppi yields 0.5 and 800 ppi yields 10. The report names every clamp.

The migration also removes `style.text_size`, `style.padding` and `style.rule` from every page. A positive numeric `style.divider` becomes `true`; `divider: 0` and `divider: null` mean no divider and go. The migration removes every cell `style` block. The pages keep their content; format 6 then converts the grid to a split layout ([ADR 0261](adr/0261-a-split-layout-for-image-pages.md)). `--dry-run` converts and loads a staged copy, so it reports the same errors as the real run.

A new image type without `text_scale` uses 100 %. The editor suggests `ppi / 72` in a dialog calculator, and *Apply* writes it. A rollback is a copy of the snapshot back to `config/`, with the old server.

The v4 migration above moved the instance root. Both changes and format 6 run in one migration today, so a v3 instance ends at format 6.

## Downloads

A `download` section makes Paperboy fetch plugin programs and firmware images from the releases ([ADR 0060](adr/0060-download-from-releases.md)). Paperboy verifies every file against the `SHA256SUMS` of the release.

```yaml
download:
  source: https://github.com/maehld/paperboy  # optional, this is the default
  token: ${GITHUB_TOKEN}                     # optional: rate limits, private forks
  interval: 24h                              # optional: the hint and the default of both trains, at least 1h
  plugin_interval: 12h                       # optional: the plugin train's interval (default: interval)
  firmware_interval: 24h                     # optional: the firmware train's interval (default: interval)
  plugin_channel: stable                     # optional: stable (default) or latest (ADR 0089)
  firmware_channel: stable                   # optional: stable or latest, per train
```

A bare `download:` key is enough. It uses the official source and checks every 24 hours. Without the section, the checks stay off.

- Each train checks at startup and then after its own interval (default 24 h) in the background ([ADR 0190](adr/0190-check-the-release-trains-separately.md)). The *Plugin binaries* and *Firmware* pages (`/ui/system/plugins`, `/ui/system/firmware`) have a **Check now** button that starts the check of that page's train at once. A failure of one train neither blocks nor hides the other. An instance without internet keeps working.
- **Plugins**: a configured plugin without a program gets the newest one as `bin/plugins/<plugin>-v<version>` (`weather-v1.4.0`, `weather-v1.4.0.exe` on Windows). Paperboy updates a downloaded program when the plugin zip has a higher version of that plugin. An unchanged plugin stays as it is, however many releases pass ([ADR 0075](adr/0075-plugin-versions.md)); that is why shared plugin code raises every plugin version ([ADR 0107](adr/0107-plugin-builds-reach-installations.md)). The old file stays, and only that plugin restarts. A `version` pin names a plugin version (`v1.4.0`) and never moves.
- **Firmware**: every image of the bundle lands in `bin/firmware/` as `<hardware>-esphome-v<version>.bin` or `<hardware>-idf-v<version>.bin` ([ADR 0061](adr/0061-install-every-bundle-image.md), [ADR 0232](adr/0232-own-idf-firmware-family.md), [ADR 0236](adr/0236-name-firmware-images-by-family.md)). Legacy `<hardware>-v<version>.bin` files stay readable as ESPHome ([ADR 0236](adr/0236-name-firmware-images-by-family.md)). An own-family image brings its signed `<image>.manifest` next to it ([ADR 0234](adr/0234-signed-ota-manifests.md)). Paperboy withholds an own-family image whose manifest is missing or invalid and logs one line; the firmware page shows the manifest state. A device file pins the image its sync offers with `firmware: v1.2.3`; that is also how you roll back one device. The download always takes the newest bundle, so a pin never selects a release ([ADR 0188](adr/0188-a-firmware-pin-per-device.md)). Paperboy offers an update only with `firmware.update: auto`.
- **Channels** ([ADR 0089](adr/0089-release-channels.md)): `stable` (default) installs only releases that GitHub does not mark as a prerelease. It also refuses a version with a suffix inside an unflagged release. `latest` installs prereleases too. A version may carry a suffix (`weather-v1.4.0-rc.1`, `e1001-esphome-v1.4.0-rc.1.bin`), so an rc and the final are two files, and a plugin pin can name either. A channel never downgrades: after a switch from `latest` to `stable`, the newer program stays; use a pin for a rollback. A plugin pin bypasses the channel and can select an rc from a prerelease. A firmware pin names an image that is on disk ([ADR 0188](adr/0188-a-firmware-pin-per-device.md)).
- **Paperboy itself** is never updated by the check ([ADR 0101](adr/0101-a-hint-about-a-newer-paperboy.md)). It only names a newer release. The dashboard shows `2.14.0 is available` with the version as the link to the release. Both release pages add a `Paperboy` row with that text or `up to date`. The hint runs on `interval` as its own read-only check. The channel follows the running binary: a final release hears about finals only. A version with a prefix (`1.4.0-rc.1`) also hears about prereleases, so a stable instance is never pointed at an rc. A local build (`dev`, a commit without a tag) has no version to compare and says so. Replace the binary by hand; the hint downloads nothing.
- A program **without** a version in `bin/plugins/` (`weather`) always wins. It is your build. Paperboy neither replaces nor pins it. Download such a plugin by hand, or delete the program to give the plugin back to the releases.
- Programs and images are never overwritten, so they pile up. The *Maintenance* page shows the size of both inventories and a **Preview**. The preview lists what a cleanup would delete. It keeps the version in use and every version a pin names. It keeps the firmware a device reports or is offered. It also keeps files without a version and the newest two versions of every plugin and hardware type ([ADR 0090](adr/0090-download-cache-and-inventory.md)). A manifest stays with its image and is removed with it ([ADR 0234](adr/0234-signed-ota-manifests.md)). If you delete a newer plugin file, Paperboy rolls back to the older one for the rest of the run. A `version` pin keeps the older one across restarts, and a firmware pin keeps the older image on offer.
- Paperboy cleans the download cache under `cache/releases/`. It keeps one archive per train and asset, and drops the previous one after the next is verified and installed. The learned entry lists stay, so a pin costs no download.
- Each release page shows its own source, interval, channel, last check, running check and the bundle that train's last check used. It shows the program and version behind every plugin, with the time each program and image arrived. A plugin version a pin selects carries `(pinned)`, so the pin needs no column of its own. A firmware image a device pins carries `(pinned by <id>)` ([ADR 0188](adr/0188-a-firmware-pin-per-device.md)). The firmware page also shows the images in `bin/firmware/`. It names their manifest state and key id for the own family. It lists the ignored files and notes when a running version is not one the channel would deliver. A pinned plugin version is not such a note, because a plugin pin bypasses the channel. The dashboard warns about each failing train with its error and a link to its page. It also names a newer Paperboy release. Each page polls itself every five seconds and morphs its sections in place, so a running check appears without a reload. The cleanup preview keeps its list still and does not poll at all ([ADR 0106](adr/0106-self-updating-pages-with-htmx.md)).

## Signing own-firmware images

Own-family images need an Ed25519-signed manifest `<image>.manifest` next to the image ([ADR 0234](adr/0234-signed-ota-manifests.md)). The manifest is a fixed LF text format with schema, hardware, family, version, image SHA-256, key id and signature. Paperboy validates the format, fields, image SHA-256 and signature format; the firmware verifies the signature against the public keys pinned in `firmware/idf/src/core/ota_keys.h`.

The private signing key is a 32-byte Ed25519 seed stored as 64 hex characters in a mode 0600 file outside the repository, for example `~/.config/paperboy/ota-signing-key`. Keep it out of the repository, build artifacts, logs and the Paperboy server. Back it up safely. Store the same file content as the GitHub Actions secret `OTA_SIGNING_KEY` in the protected environment `firmware-signing` for release automation.

Generate a new key pair with the Go tool:

```sh
mkdir -p ~/.config/paperboy && chmod 700 ~/.config/paperboy
GOTOOLCHAIN=go1.27.0 go run ./server/cmd/ota-sign keygen -out ~/.config/paperboy/ota-signing-key
```

The command prints the key id, public key and a C++ table entry. It never prints the private seed. Add the entry to `firmware/idf/src/core/ota_keys.h` and build the firmware that should trust that key.

Sign an image or a directory of images:

```sh
GOTOOLCHAIN=go1.27.0 go run ./server/cmd/ota-sign sign -key ~/.config/paperboy/ota-signing-key -image bin/firmware/sticky-idf-v0.5.3.bin
scripts/sign-idf-firmware.sh bin/firmware ~/.config/paperboy/ota-signing-key
```

The manifest lands next to the image as `<image>.manifest`. A signed manifest placed by hand in `bin/firmware/` works the same way. Verify a manifest with `ota-sign verify -manifest <file> -image <image> -public-key <64 hex>`. The command needs at least one trusted public key and verifies the signature.

Create the environment `firmware-signing` in the repository settings with required reviewers and deployment rules for the trusted branches and tags. To store the key in GitHub Actions, set the environment secret from the key file without printing it:

```sh
gh secret set OTA_SIGNING_KEY --env firmware-signing < ~/.config/paperboy/ota-signing-key
```

A firmware release signs every own-family OTA image in the isolated `sign` job of the *Firmware* workflow ([ADR 0235](adr/0235-build-and-release-the-own-idf-firmware.md), [ADR 0255](adr/0255-isolate-firmware-signing.md)). `release.yml` calls the *Firmware* workflow with `release: true` and passes only `OTA_SIGNING_KEY`. The `sign` job runs in the protected `firmware-signing` environment on a fresh runner without a checkout or repository build code. It downloads only the compiled own-family images, writes `OTA_SIGNING_KEY` to a mode 0600 temporary directory, produces the manifests with OpenSSL and removes the directory on every exit path. A missing secret fails the release, and the bundle requires a manifest for every own-family image. Pull request, `main` and manual non-release builds compile without the secret; their own-family images stay unsigned and are not release assets. The image name comes from `firmware/idf/VERSION`; the manifest carries the same version. Factory images need no manifest and are not signed; the signing job skips `*-factory.bin` files ([ADR 0237](adr/0237-factory-images-from-the-firmware-build.md)). The factory images ship in the separate flat `paperboy-factory-firmware.zip`. Local signing uses `scripts/sign-idf-firmware.sh` or `server/cmd/ota-sign`.

**Rotate a key** in this order:

1. Generate a new key with `ota-sign keygen`.
2. Add the new public key to `ota_keys.h` and build a firmware that trusts both the old and the new key.
3. Sign that firmware with the old key, because devices in the field trust only the old key, and release it.
4. After the rollout, sign new images with the new key and update the `OTA_SIGNING_KEY` secret in `firmware-signing`.
5. Remove the old public key in a later firmware once no device needs it.

**Revoke a key** after a compromise:

1. Remove the compromised key id from `ota_keys.h`.
2. Build a firmware signed by a remaining trusted key and release it. Devices reject the removed key id as unknown or revoked.
3. Replace the `OTA_SIGNING_KEY` secret in `firmware-signing` with a new key and re-sign images.
4. If no trusted key remains, restore devices over USB. A device with no pinned key cannot accept an OTA update.
