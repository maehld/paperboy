# 0255: Isolate firmware signing from firmware builds

- Status: Accepted, implemented
- Date: 2026-12-22
- Amends: [ADR 0235](0235-build-and-release-the-own-idf-firmware.md) (signing job and workflow secret)
- Related: [ADR 0234](0234-signed-ota-manifests.md), [ADR 0237](0237-factory-images-from-the-firmware-build.md)

## Context

ADR 0235 signs the own-family images inside the `build-idf` job of the
*Firmware* workflow. That job checks out the repository, installs PlatformIO and
ESP-IDF packages, runs repository build scripts and writes artifacts before it
reads `OTA_SIGNING_KEY`. A compromised build dependency or changed script in
the build job can read the key. `release.yml` also passes `secrets: inherit` to
the called *Firmware* workflow, so every repository secret can reach every job.

The key stays outside the repository and the Paperboy server. The build job
still needs only the compiled image, the version and the factory tool. It does
not need the signing key, Git history or the Go toolchain for signing.

## Decision

### 1. Separate signing job

The *Firmware* workflow has a `sign` job that runs only for a release call with
IDF boards. The `build-idf` job uploads its unsigned images as the internal
artifacts `firmware-unsigned-idf-<board>` and never reads the secret.

The `sign` job starts on a fresh runner and downloads only those unsigned
images. It checks out no repository code and runs no repository build script.
It signs every own-family OTA image with OpenSSL and the Ed25519 key from the
environment. It writes the key to a mode 0600 temporary directory and removes
that directory on every exit path. It verifies each signature and uploads the
signed images and manifests as the single internal artifact
`firmware-signed-idf`.

The bundle job downloads the ESPHome artifacts and the signed IDF artifact for
a release. For a non-release build it downloads the unsigned IDF artifacts.
The existing manifest requirement stays in the bundle job. The factory images
stay on the compile path, remain outside the OTA bundle and stay unsigned
(ADR 0237).

### 2. Protected environment and explicit secret

The `sign` job uses the GitHub environment `firmware-signing`. The repository
sets that environment to require reviewers and to allow only trusted branches
and tags. The signing secret `OTA_SIGNING_KEY` lives in that environment.

`release.yml` passes only `OTA_SIGNING_KEY` to the *Firmware* workflow. It does
not use `secrets: inherit`. The caller must pass the secret by name even when
it exists only in the environment. Environment secrets take precedence for a
job with that environment. The workflow declares the secret in its
`workflow_call` interface as optional, because non-release calls do not sign.
A missing secret fails the signing job before it uploads anything, so the
release publishes no assets.

### 3. Signing implementations

The release signing job implements the manifest bytes of ADR 0234 with its own
inline OpenSSL and Python commands. It does not call `server/cmd/ota-sign` or
`scripts/sign-idf-firmware.sh`, because both execute repository code. Local
operators keep the Go tool and the signing script for local signing and key
generation.

## Alternatives

- **Keep signing in `build-idf`.** Rejected: the build job runs downloaded
  toolchains, repository scripts and mutable build output next to the key.
- **Build a signing binary in another job and pass it to `sign`.** Rejected:
  a compromised build job could ship a binary that leaks the key in the
  signing job.
- **Check out the repository in the signing job and call the script.**
  Rejected: the signing job must not execute repository code.
- **Use `secrets: inherit` with the environment.** Rejected: it gives the
  called workflow every repository secret, not only the signing key.

## Consequences

- A compromised build step cannot read `OTA_SIGNING_KEY` in the build job.
- The signing job needs approval through the `firmware-signing` environment.
  A manual release needs the reviewer and a permitted ref.
- The manifest signing logic exists in Go and in the workflow. A change to the
  manifest format must update both implementations and their tests.
- The operator stores `OTA_SIGNING_KEY` in the `firmware-signing` environment.
  Key rotation and revocation keep the same procedures with the new location.
