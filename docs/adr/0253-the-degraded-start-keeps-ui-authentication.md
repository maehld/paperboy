# 0253: The degraded start keeps UI authentication

- Status: Accepted, implemented
- Date: 2026-12-22
- Amends: ADR 0047 (reload the configuration on change), ADR 0096 (a password for the operator UI), ADR 0136 (harden the operator UI)

## Context

[ADR 0047](0047-config-reload.md) starts the server in degraded mode when `config/paperboy.yaml` is not usable at startup. The degraded configuration had an empty `ui` section. Then `ui.password` and `ui.hosts` were both empty, and the UI checks skipped both values ([ADR 0096](0096-a-password-for-the-operator-ui.md), [ADR 0136](0136-harden-the-operator-ui.md)). Thus every UI route and its API were reachable from the network while a broken display, device or plugin file was repaired.

## Decision

1. **Read the ui section on its own.** A degraded start reads `ui` from `config/paperboy.yaml` without the rest of the manifest. A broken display, device or plugin file no longer drops the password or the host list.
2. **Keep the password.** The reader expands `${VAR}` in `ui.password` with the same rules as the loader. A configured password stays required.
3. **Keep the host list.** The reader checks and normalizes `ui.hosts` with the same rules as the loader. A configured host list stays enforced.
4. **Fall back to loopback.** If the manifest or its `ui` section cannot be read, the UI accepts loopback clients only. This covers a missing or malformed file, an unset `${VAR}` and an invalid host entry. The connection address decides, not a forwarding header.
5. **End with the first usable file.** The normal reload of [ADR 0047](0047-config-reload.md) then applies the full configuration.

## Consequences

- A degraded start no longer opens the operator UI to the network.
- An operator repairs a broken file from this machine or through the retained password and host list.
- A reverse proxy on another machine cannot reach the degraded UI until the configuration is valid again.
- The UI answer names the reason, and the log records the refused request.
