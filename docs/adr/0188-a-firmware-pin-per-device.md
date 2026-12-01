# 0188: A firmware pin per device

- Status: Accepted
- Date: 2026-12-01
- Supersedes: [ADR 0060](0060-download-from-releases.md) (the instance-wide `firmware.version` pin and its download bypass)
- Amends: [ADR 0061](0061-install-every-bundle-image.md) (the pin no longer narrows the installation), [ADR 0089](0089-release-channels.md) (a firmware pin no longer bypasses the channel)
- Related: [ADR 0043](0043-firmware-distribution.md) (firmware distribution), [ADR 0061](0061-install-every-bundle-image.md) (every bundle image), [ADR 0089](0089-release-channels.md) (channels), [ADR 0183](0183-a-role-based-instance-layout-and-the-v3-migration.md) (the role-based layout), issue #526

## Context

`firmware.version` in the manifest pinned every device to one image ([ADR 0060](0060-download-from-releases.md)). It also made the download fetch the release whose bundle carried that image and bypass the channel ([ADR 0061](0061-install-every-bundle-image.md), [ADR 0089](0089-release-channels.md)).

Devices differ by hardware type, and they can stay on different versions. A global pin cannot express that. The device file's `firmware: hold` only stops updates; it cannot name a target.

## Decision

1. A device file pins its own image: `firmware: v1.2.3`, `hold` or empty. Empty offers the newest image of the device's hardware. The version is a SemVer; the leading `v` is optional.
2. The sync offers the pinned image of the hardware the device reports. An empty field offers the newest image. A pin whose image is missing logs a line and offers nothing.
3. The download always installs the newest bundle of the channel. A firmware pin no longer selects a release and no longer bypasses the channel. A plugin pin still does ([ADR 0089](0089-release-channels.md)).
4. The prune keeps every image a device pins. The firmware page names the devices that pin an image.
5. `firmware.version` is deprecated. The manifest still parses, but the key has no effect. The manifest page offers *Move the pin to the devices*: it writes the pin into every device file without one and removes the key. The move follows the editor rules: hash check, atomic write and a history version per file. `paperboy migrate` does the same for a v3 instance.
6. The device editor offers the newest image, `hold` and the versions on disk. A version without an image for the reported hardware stays visible with a note.

## Consequences

- Each device can roll back or stay on its version, independent of the others.
- An operator who pinned globally runs the move once. Until then, the key has no effect and every device gets the newest image.
- A pin to an image that is not on disk offers nothing. The download does not fetch an older release for it, so the operator places the file by hand or restores it from a backup.
- The move writes device files, so it needs a writable `config/`. A refused move leaves every file as it is, and a second run pins the rest.
- The prune keeps a pinned image even when it is not one of the newest two. A forgotten pin keeps its image on disk.
