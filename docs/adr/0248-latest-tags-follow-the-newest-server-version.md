# 0248: The latest tags follow the newest server version

- Status: Accepted, implemented
- Date: 2026-12-22
- Builds on: ADR 0147 (separate releases), ADR 0148 (the image is primary), ADR 0149 (the newest final server release is GitHub's latest)
- Amends: the badge rule of ADR 0149

## Context

ADR 0149 makes GitHub's latest badge name the newest final server release. GitHub moves the badge to the newest created release, so a tag push can publish an older version after a newer one. Such a backport then moves the badge backwards. The Docker tag `latest` has the same problem: every final server release enables it, so an older patch release replaces the image of the newer version.

## Decision

A final `server-v*` release compares its SemVer version with the existing final `server-v*` tags. Only a release newer than every other final server release sets the Docker tag `latest` and `make_latest: true`. An older final release still publishes its version and `X.Y` tags, its binaries and its release. It leaves `latest` and the badge with the newer release. A prerelease keeps its rule and never sets either.

## Consequences

- Releasing an older server patch does not move `latest` or the GitHub latest badge backwards.
- An operator who wants the older version uses the full `X.Y.Z` tag, as before.
- Releasing server versions out of order stays possible for backports, but no longer changes the moving tag.
