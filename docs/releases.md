[← Paperboy](../README.md)

# Releases and downloads

## Releases

GitHub releases are the distribution point ([ADR 0056](adr/0056-repository-layout-and-release-trains.md), [ADR 0147](adr/0147-separate-server-plugin-and-firmware-releases.md)). One tag is one release; the three deliverables release separately:

| Tag | Contains |
|---|---|
| `server-vX.Y.Z` | server binaries only; `X.Y.Z` is the server version |
| `plugins-YYYY.MM.DD[.N]` | plugin zips only; the date labels the set |
| `firmware-YYYY.MM.DD[.N]` | firmware bundle only; the date labels the bundle |

Several tags may point to the same commit. The first release of a train on a day has no sequence; a second gets `.1`, `.2`. A tag with `-rc.N` or `-beta.N` is a prerelease. `scripts/check-release-tag.sh` checks the shape of a tag before the build.

The tag names the release, not what is inside. Every plugin and every firmware image carries its own version, and that version changes only with a change ([ADR 0043](adr/0043-firmware-distribution.md), [0075](adr/0075-plugin-versions.md)).

| Asset | Use |
|---|---|
| `paperboy-linux-amd64`, `paperboy-linux-arm64`, `paperboy-windows-amd64.exe` | the Paperboy binary for that platform |
| `paperboy-plugins-<os>-<arch>.zip` | unpack in `<instance>/bin/`: creates `bin/plugins/` with `<plugin>-v<version>` of every shipped plugin |
| `paperboy-firmware.zip` | unpack in `<instance>/bin/`: creates `bin/firmware/` with `<hardware>-v<version>.bin` of every hardware type, and later `<hardware>-idf-v<version>.bin` for the own family ([ADR 0043](adr/0043-firmware-distribution.md), [0059](adr/0059-firmware-bundle.md), [0060](adr/0060-download-from-releases.md), [0063](adr/0063-constant-firmware-bundle-name.md), [0232](adr/0232-own-idf-firmware-family.md)) |
| `SHA256SUMS` | checksums of all assets of the release |

The container image is the primary server artifact. The `server-v*` release builds and pushes it, and the release waits for it. It is published as `ghcr.io/maehld/paperboy` (`X.Y.Z`, `X.Y` and `latest`; a prerelease gets only its full version, so it never replaces `X.Y` or `latest`). The binaries stay attached as secondary assets. No `main` build and no plugin or firmware release publishes an image.

To create a release, push the tag of the train:

```sh
git tag server-v3.30.0 && git push origin server-v3.30.0
git tag plugins-2026.11.21 && git push origin plugins-2026.11.21
git tag firmware-2026.11.21 && git push origin firmware-2026.11.21
```

You can also start a release in the GitHub Actions UI: *Release* → *Run workflow*, choose the train, the version and the branch. The workflow creates the tag with the release; an empty version is today in UTC for plugins and firmware.

The *Release* workflow builds only that train's assets, builds and pushes the image for a server release, attaches the assets to one release and writes notes per train. The newest final server release is GitHub's latest; a prerelease and a plugin or firmware release do not take the badge. The Docker tag `latest` means the newest final server release. A tag with a suffix (`server-v1.4.0-rc.1`, `plugins-2026.11.21-rc.1`) becomes a prerelease; only the `latest` channel installs it ([ADR 0089](adr/0089-release-channels.md), see [Downloads](#downloads)).

## Upgrading to v4

v4 changes the instance layout ([ADR 0183](adr/0183-a-role-based-instance-layout-and-the-v3-migration.md)). The old binary cannot read a v4 instance, and the v4 binary refuses a v3 instance. Both directions fail safe.

1. Stop Paperboy.
2. Back up the instance directory.
3. Run `paperboy migrate -instance <dir> --dry-run` and read the report.
4. Run `paperboy migrate -instance <dir>`. Add `--with-state` to put `state/devices/` and `state/plugins/` into the snapshot as well.
5. Start Paperboy with `-instance <dir>`.

The migration moves the content to `config/`, `bin/` and `state/history/`, splits `plugins:` into `config/plugins/<name>.yaml`, removes the battery keys and sets the current format, 5. It keeps the old config content under `state/migrations/v3-<stamp>/`; with `--with-state` that snapshot also holds `state/devices/` and `state/plugins/`. It needs no plugin secrets, because it validates the staged tree without expanding `${VAR}`. It never copies `state/`. A rollback is a copy of that snapshot back to the instance root. The removed battery thresholds no longer apply: every device now uses the code profile of its hardware type. A battery device that had no block before gets the warning at 20 % and the update gate at 30 %.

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

The migration also removes `style.text_size`, `style.padding` and `style.rule` from every page. A positive numeric `style.divider` becomes `true`; `divider: 0` and `divider: null` mean no divider and go. The migration removes every cell `style` block. The pages keep their content and their grid. `--dry-run` converts and loads a staged copy, so it reports the same errors as the real run.

A new image type without `text_scale` uses 100 %. The editor suggests `ppi / 72` in a dialog calculator, and *Apply* writes it. A rollback is a copy of the snapshot back to `config/`, with the old server.

The v4 migration above moved the instance root. Both changes run in one command today, so a v3 instance ends at format 5.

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
- **Firmware**: every image of the bundle lands in `bin/firmware/` as `<hardware>-v<version>.bin` or `<hardware>-idf-v<version>.bin` ([ADR 0061](adr/0061-install-every-bundle-image.md), [ADR 0232](adr/0232-own-idf-firmware-family.md)). A device file pins the image its sync offers with `firmware: v1.2.3`; that is also how you roll back one device. The download always takes the newest bundle, so a pin never selects a release ([ADR 0188](adr/0188-a-firmware-pin-per-device.md)). Paperboy offers an update only with `firmware.update: auto`.
- **Channels** ([ADR 0089](adr/0089-release-channels.md)): `stable` (default) installs only releases that GitHub does not mark as a prerelease. It also refuses a version with a suffix inside an unflagged release. `latest` installs prereleases too. A version may carry a suffix (`weather-v1.4.0-rc.1`, `e1001-v1.4.0-rc.1.bin`), so an rc and the final are two files, and a plugin pin can name either. A channel never downgrades: after a switch from `latest` to `stable`, the newer program stays; use a pin for a rollback. A plugin pin bypasses the channel and can select an rc from a prerelease. A firmware pin names an image that is on disk ([ADR 0188](adr/0188-a-firmware-pin-per-device.md)).
- **Paperboy itself** is never updated by the check ([ADR 0101](adr/0101-a-hint-about-a-newer-paperboy.md)). It only names a newer release: the dashboard shows `2.14.0 is available` with the version as the link to the release, and both release pages add a `Paperboy` row with that text or `up to date`. The hint runs on `interval` as its own read-only check. The channel follows the running binary: a final release hears about finals only, a version with a prefix (`1.4.0-rc.1`) about prereleases too, so a stable instance is never pointed at an rc. A local build (`dev`, a commit without a tag) has no version to compare and says so. Replace the binary by hand; the hint downloads nothing.
- A program **without** a version in `bin/plugins/` (`weather`) always wins. It is your build. Paperboy neither replaces nor pins it. Download such a plugin by hand, or delete the program to give the plugin back to the releases.
- Programs and images are never overwritten, so they pile up. The *Maintenance* page shows the size of both inventories and a **Preview**. The preview lists what a cleanup would delete. It keeps the version in use and every version a pin names. It also keeps the firmware a device reports or is offered, files without a version, and the newest two versions of every plugin and hardware type ([ADR 0090](adr/0090-download-cache-and-inventory.md)). If you delete a newer plugin file, Paperboy rolls back to the older one for the rest of the run. A `version` pin keeps the older one across restarts, and a firmware pin keeps the older image on offer.
- Paperboy cleans the download cache under `cache/releases/`. It keeps one archive per train and asset, and drops the previous one after the next is verified and installed. The learned entry lists stay, so a pin costs no download.
- Each release page shows its own source, interval, channel, last check, running check and the bundle that train's last check used. It shows the program and version behind every plugin, with the time each program and image arrived. A plugin version a pin selects carries `(pinned)`, so the pin needs no column of its own; a firmware image a device pins carries `(pinned by <id>)` ([ADR 0188](adr/0188-a-firmware-pin-per-device.md)). The firmware page also shows the images in `bin/firmware/`, the ignored files and notes when a running version is not one the channel would deliver — not for a pinned plugin version, because a plugin pin bypasses the channel. The dashboard warns about each failing train with its error and a link to its page, and names a newer Paperboy release. Each page polls itself every five seconds and morphs its sections in place, so a running check appears without a reload; the cleanup preview keeps its list still and does not poll at all ([ADR 0106](adr/0106-self-updating-pages-with-htmx.md)).
