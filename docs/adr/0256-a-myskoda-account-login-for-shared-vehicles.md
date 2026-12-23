# 0256: MyŠkoda account login for shared vehicles

- Status: Accepted, implemented
- Date: 2026-12-23
- Builds on: [ADR 0049](0049-plugin-widgets.md) (plugin widgets), [ADR 0081](0081-plugin-state-over-the-protocol.md) (plugin state), [ADR 0126](0126-a-schedule-event-for-plugin-demand.md) (demand-driven reads), [ADR 0075](0075-plugin-versions.md) (a version per plugin)
- Answers: issue #921

## Context

The MyŠkoda Public API of the `myskoda` plugin needs an API key that the main
user of a vehicle creates in the MyŠkoda app. A shared or rental vehicle has
another main user, so its account cannot create a key for the vehicle. The
MyŠkoda app shows those vehicles through an older, unofficial API at
`mysmob.api.connect.skoda-auto.cz`. evcc uses that API with the MyŠkoda account
e-mail and password.

The old API has no vehicle snapshot call. It answers separate endpoints for
vehicle information, status, charging, charging profiles, air conditioning,
auxiliary heating, active ventilation, odometer and parking position. Its
field names differ from the public API in a few places. The login runs through
VW Identity with an authorization code and PKCE, exchanges the code at the
Skoda service and rotates the refresh token.

Škoda marks the old API as out of service. It can change or stop at any time.
The account password is a long-lived credential and the login can ask for
terms or consent in the MyŠkoda app or website.

## Decision

1. **Keep the Public API as the default path.** `api_key` continues to use the
   official API and its stored state. `email` and `password` select the
   unofficial account API. The parser accepts one of the two credential pairs
   and rejects both together.
2. **Log in like evcc.** The plugin requests VW Identity with PKCE. The legacy
   flow reads the CSRF token and template model from the login page. It posts
   e-mail and password and follows the redirect to the `myskoda://` code. A
   newer identity page with a universal login gets the credentials in one post.
   The plugin exchanges the code at the Skoda service. It renews the access
   token at the refresh endpoint and returns to the login when the refresh
   fails. The login uses only the standard library.
3. **Keep tokens in memory only.** The account tokens and the password never
   enter `state/plugins/myskoda/state.json`. A restart logs in again when the
   next fetch is due. The stored state keeps a fingerprint of e-mail and
   password, so changed credentials discard it.
4. **Read the old endpoints and map them onto the existing vehicle model.**
   The plugin sends the bearer token and the MyŠkoda app headers to the
   separate endpoints and assembles the same `vehicle` structure as the public
   API. The widgets, values, refresh rules and state format stay unchanged.
   The vehicle information endpoint is required. A failing optional endpoint
   leaves its part absent, and a `429` or rate-limit header extends the wait.
5. **Document the limitation.** The plugin page names the unofficial source,
   the account credentials, the multiple requests per refresh and the open
   consent prompts. The plugin raises its version in the same commit.

## Consequences

- A shared or rental vehicle works with the account of the driver.
- The old API can break without notice. The public API path stays independent
  of that risk.
- The operator stores the account password in the configuration, preferably
  through environment variables. The state holds a hash only.
- One refresh costs up to nine GET requests. The default of one hour keeps the
  load low, and a display that does not need the page costs no request.
- Terms or marketing consent can block the login until the operator accepts
  the prompt in the app or website.
- No new dependency is needed. The login parser handles the fields of the
  current MyŠkoda app login and fails with a clear message when the page
  changes.
