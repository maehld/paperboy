# 0284: Accept the device web code in the captive portal forms

- Status: Accepted, implemented
- Date: 2026-12-30
- Amends: [ADR 0254](0254-harden-writes-to-the-device-web-ui.md)
- Related: issue #1005

## Context

ADR 0254 requires HTTP Basic authentication with the device web code on every
write to the device web UI. The captive portal forms sent their writes without
a code field and relied on the browser to show the Basic prompt after a `401`.
Captive portal popups on phones and desktops often ignore that prompt or do not
resubmit the form, so the operator cannot finish setup over the hotspot.

## Decision

1. **The captive portal forms carry the code.** Both the Wi-Fi form (`/save`)
   and the Paperboy URL form (`/url`) include a *Device web code* field named
   `web_code`.
2. **The captive portal accepts the field or Basic authentication.** The
   `/save` and `/url` handlers accept either a matching Basic password or a
   matching `web_code` field. Both use `pb_web_admin_code_matches()`.
3. **The station device page keeps HTTP Basic authentication.** Its forms have
   no code field, so the browser prompts once and caches the credential. A
   missing or wrong Basic credential there still answers `401`.
4. **A captive portal error names the code.** A missing or wrong code on the
   captive portal answers `403` with an error page and no Basic challenge. It
   leaves the settings unchanged.
5. **The other checks stay.** Same-origin, CSRF, URL validation and the URL
   change key reset of ADR 0254 apply to both routes.

## Alternatives

- **Send no `401` challenge on the captive portal but keep the old forms.**
  Rejected. Operators then see only an error page and cannot enter the code.
- **Ask for the code once and store it in a cookie.** Rejected. The hotspot has
  no session store, and a cookie adds state to a small firmware.
- **Remove authentication from the captive portal writes.** Rejected. An open
  hotspot must not let nearby clients save settings without the code.

## Consequences

- Wi-Fi and Paperboy URL setup work from the captive portal without a browser
  auth prompt.
- The station device UI keeps one Basic prompt and keeps the cached credential.
- A wrong or missing code leaves the settings unchanged on both routes.
