# 0234: Signed OTA manifests for the own firmware family

- Status: Accepted, implemented (Sticky builds; not tested on hardware)
- Date: 2026-12-20
- Amends: [ADR 0043](0043-firmware-distribution.md) (firmware distribution), [ADR 0232](0232-own-idf-firmware-family.md) (own firmware family)
- Related: [ADR 0042](0042-device-protocol.md), [ADR 0188](0188-a-firmware-pin-per-device.md), [ADR 0233](0233-every-firmware-sends-its-family.md)
- Answers: issue #766

## Context

ADR 0232 makes Ed25519-signed OTA a production requirement for the own
ESP-IDF firmware family. The Sticky spike verified only the MD5 offer, the
ESP-IDF app image SHA-256 and bootloader rollback. The MD5 comes from the
Paperboy server over the same LAN connection as the image, so it proves no
authenticity. The server and the firmware need one unambiguous signed byte
sequence, and the private signing key must stay out of the repository and out
of the Paperboy server.

## Decision

### 1. Manifest format

Every own-family image `<hardware>-idf-v<version>.bin` has a manifest file
`<hardware>-idf-v<version>.bin.manifest` next to it. The manifest is a fixed
eight-line LF text format, schema 1:

```text
paperboy-ota-v1
schema: 1
hardware: sticky
family: idf
version: 0.3.0
sha256: <64 lowercase hex characters>
key_id: <16 lowercase hex characters>
signature: <128 lowercase hex characters>
```

The signed bytes are the header and the lines `schema` through `key_id`,
each terminated by one LF. The `signature` line is not part of the signed
bytes. The signature is a standard Ed25519 signature (RFC 8032) over those
bytes. There is no JSON canonicalization and no optional field.

- `hardware` is the device hardware name, for example `sticky`.
- `family` is `idf`.
- `version` is the firmware version without the leading `v`.
- `sha256` is the SHA-256 of the complete image file.
- `key_id` is the first 8 bytes of SHA-256 of the 32-byte Ed25519 public key,
  as 16 lowercase hex characters.
- `signature` is the 64-byte Ed25519 signature as 128 lowercase hex characters.

The parser is strict: exact line order, lowercase hex, exact lengths and no
extra lines, spaces or CR characters.

### 2. Keys and release signing

We use Go's standard `crypto/ed25519` for key generation and signing. The tool
is `server/cmd/ota-sign` (`go run ./server/cmd/ota-sign`).

- `keygen -out <file>` writes a 32-byte Ed25519 seed as 64 lowercase hex
  characters to a mode 0600 file and prints only the key id, public key and a
  C++ table entry.
- `sign -key <file> -image <image.bin>` writes `<image>.bin.manifest`. The
  hardware and version default to the image file name.
- `verify -manifest <file> -image <image.bin> -public-key <hex>` verifies the
  format, image hash and signature.
- `scripts/sign-idf-firmware.sh <dir> <key-file>` signs every own-family image
  in a directory.

The private seed lives only on the operator machine outside the repository and
in a GitHub Actions secret. It never enters the repository, a build artifact,
a log line or the Paperboy server. The firmware pins only public keys in
`firmware/idf/src/core/ota_keys.h`, as a table of key id and 32-byte key. The
first key id is `bdd7adf57c8b93ab`.

Release automation writes the secret to a 0600 temporary file in the runner and
calls the signing script before it packs `paperboy-firmware.zip`. Issue #771
finalizes the workflow; the script and the manifest contract are ready for it.

**Rotation.** Generate a new key with `keygen`. Add its public key to
`ota_keys.h` and build a firmware that trusts both the old and the new key.
Sign and release that firmware with the old key, because devices in the field
trust only the old key. After the rollout, sign new images with the new key and
update the release secret. Remove the old public key in a later firmware once
no device needs it.

**Revocation.** Remove the compromised key id from `ota_keys.h` and ship a
firmware signed by a remaining trusted key. Devices reject manifests whose
key id is not pinned. If the only trusted key is compromised, restore devices
over USB. Delete the secret from release automation and re-sign images with a
new key.

### 3. Server

Paperboy reads `<image>.manifest` next to each own-family image in
`bin/firmware/`. It validates the strict format, schema 1, hardware, family,
version, SHA-256 against the image bytes, key id format and signature format.
Paperboy has no public keys and does not verify the signature; the device does.
An own-family image with a missing or invalid manifest is withheld from offers
and logs one line per file. An ESPHome image needs no manifest and keeps its
old offer.

The firmware offer in the sync answer stays additive:

```json
{
  "version": "0.3.0",
  "path": "/firmware/sticky-idf-v0.3.0.bin",
  "md5": "...",
  "family": "idf",
  "manifest": {
    "schema": 1,
    "hardware": "sticky",
    "family": "idf",
    "version": "0.3.0",
    "sha256": "...",
    "key_id": "bdd7adf57c8b93ab",
    "signature": "..."
  }
}
```

ESPHome offers omit `manifest`. The firmware bundle installs manifest files
next to images. The prune keeps a manifest with its image and removes both
when the image is pruned. The firmware page shows the manifest state and key
id of every own-family image. A signed manifest placed by hand next to an
image works the same way.

### 4. Firmware

Own firmware refuses an own-family offer without valid signed manifest fields.
Before the update screen, it checks schema, hardware, family, version, key id
against `PB_OTA_KEYS`, and the Ed25519 signature over the canonical bytes. It
rejects an unknown or revoked key id with a clear log line.

During the download it computes MD5 and SHA-256. Before it calls
`esp_ota_set_boot_partition`, it compares both digests with the offer and the
signed manifest, and `esp_ota_end` validates the ESP-IDF app image. A failure
aborts the update, logs the reason, stores no pending version and reports
`firmware update to <version> failed` on the next wake as before. The A/B
slots, pending version in NVS and health-check confirmation stay unchanged.

ESP-IDF 5.5 ships mbedTLS 3.6, which does not implement Ed25519. The firmware
therefore uses a small own RFC 8032 Ed25519 verification and SHA-512
implementation in `src/core/ed25519.cpp`, with no new dependency. The Sticky
build compiles; the host check covers RFC 8032 vectors. Hardware testing
remains open.

## Alternatives

- **Canonical JSON.** Rejected: escaping, number formats and key order make
  cross-language canonicalization fragile.
- **Keep MD5 and ESP-IDF SHA-256 only.** Rejected: both values come from the
  untrusted server path and prove no authenticity.
- **Copy Tesserae's Ed25519 code.** Rejected: its licence is AGPL and ADR 0232
  forbids copying GPL or AGPL code. Tesserae is a behaviour reference only.
- **Put the public keys in Paperboy.** Rejected: the device must verify
  authenticity on its own, and pinned keys travel with the firmware.

## Consequences

- An attacker on the LAN cannot make an own-family device flash a different
  image without the release key.
- Old own-family firmware that ignores `manifest` stays protocol-compatible,
  but it does not verify signatures. The own family is not yet deployed on
  installed devices.
- Losing the signing key blocks new OTA releases until the firmware trusts a
  new key; the backup of the key and the rotation procedure matter.
- The Ed25519 verification adds code size and about one signature check per
  update. It runs before the update screen and does not touch normal wakes.
- Issue #771 wires the secret into the release workflow. Until then the
  operator signs images locally with the tool or the script.
