# 0254: Authenticate writes to the device web UI

- Status: Accepted, implemented
- Date: 2026-12-22
- Amends: [ADR 0244](0244-device-actions-and-wake-settings-in-the-device-web-ui.md)
- Related: [ADR 0042](0042-device-protocol.md), [ADR 0109](0109-pair-a-display.md), [ADR 0232](0232-own-idf-firmware-family.md)

## Context

The own firmware serves the device web UI on port 80 on the station network.
The UI changes the Paperboy URL, panel settings, wake settings and Wi-Fi
settings. It also sleeps, signals, restarts and factory-resets the device.

`same_origin_request()` accepted a request when `Origin` and `Referer` were both
missing. Any LAN client could post `/reset` or `/url` with no browser headers.
A browser form post also needs a token against cross-site requests. A CSRF
token alone is not authentication: any LAN client can read it from a GET page
and send matching headers itself.

`provision_set_url()` saved a new Paperboy URL and kept the stored device key.
The next sync sent `Authorization: Bearer <key>` to the new host. A hostile
host could collect the key that Paperboy issued to the display.

## Decision

1. **A persistent device web code guards writes.** The firmware generates
   8 characters from the pairing alphabet without `I`, `O`, `0` and `1` at
   first boot. It stores the code as `web_code` in the `paperboy` NVS namespace.
   The code stays across wakeups and OTA updates. A factory reset erases it and
   the next boot generates a new code.
2. **The device shows the web code only locally.** The onboarding setup screens
   show `WEB CODE <code>` in the header area. The LCD2004 setup rows include
   the code. The UART0 `show` command prints `web_code: <code>`. The web UI and
   its diagnostics never show the code.
3. **A write needs HTTP Basic authentication.** Every state-changing POST
   requires the Basic password to match the stored `web_code`. The user name is
   ignored, the comparison checks every character and the code is accepted in
   lower case. A missing or wrong credential answers `401` with
   `WWW-Authenticate: Basic realm="Paperboy device"`. The browser prompts once
   and caches the credential for later writes. Read-only GET pages stay open on
   the local network.
4. **CSRF and same-origin checks stay.** Every write form carries a per-boot
   CSRF token in a hidden `csrf` field. A handler also accepts the
   `X-Paperboy-CSRF` header. The token has 128 random bits from `esp_random()`
   and compares in constant time. `same_origin_request()` refuses a request
   without both `Origin` and `Referer`. A present header must name the request
   `Host`, and `Sec-Fetch-Site: cross-site` is refused.
5. **A changed Paperboy URL clears the device key.** `provision_set_url()`
   compares the old and new URL. When they differ, it clears the stored `key`
   in NVS and in RAM before it saves the URL. This applies to the web UI and
   the UART0 `url` command. The next cycle registers again, and a configured
   Paperboy returns the key for the same MAC.

## Alternatives

- **Use the pairing code as the web UI password.** Rejected. The pairing code
  exists only during setup and pairing, so it cannot guard later panel
  calibration. It is also a short temporary server challenge.
- **Keep a CSRF token alone.** Rejected. The token is readable from the open
  GET page, so a direct LAN client can replay it.
- **Add a password field to each form.** Rejected. The operator would type the
  code for every action. HTTP Basic lets the browser cache the credential.
- **Keep same-origin checks alone.** Rejected. A LAN client can set any header
  and an empty header set passed the old check.
- **Clear the key only on a different host name.** Rejected. Another path or
  scheme can reach another service behind the same host. Clearing on every URL
  change is safe because registration returns the key for a configured MAC.

## Consequences

- A direct LAN client without the device web code cannot change device settings.
- The operator reads the code on the setup screen or with `show` over UART0.
  Writes prompt for a user name and password; the user name is ignored.
- The code travels over plain HTTP on the LAN, like the device key and pages.
- Changing the Paperboy URL starts one registration cycle. The display keeps
  its state because Paperboy keeps the key per MAC.
- A factory reset rotates the code together with every other local setting.
