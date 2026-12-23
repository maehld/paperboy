# 0258: Follow MyŠkoda consent redirects during login

- Status: Accepted, implemented
- Date: 2026-12-23
- Amends: [ADR 0256](0256-a-myskoda-account-login-for-shared-vehicles.md), [ADR 0257](0257-skip-myskoda-marketing-consent-during-login.md)
- Answers: issue #930

## Context

The VW Identity login redirects through `/signin-service/v1/consent/users/...`
after the password step. That path is a normal part of the login chain. The
plugin rejected every redirect whose path contained `/consent/` before it
followed the URL, so the account login still stopped with "needs consent".
evcc follows these redirects and only fails when the chain ends on a consent
page that needs a manual action.

## Decision

1. Follow `/consent/` redirects like other login redirects. Do not treat a
   redirect target as a blocking consent page.
2. When the redirect chain ends with a page, report consent only for a final
   consent page. The plugin detects a `terms-and-conditions` path, a query
   with `updated`, or a `/consent/` path on the final page. The message asks
   the operator to accept the pending terms in the MyŠkoda app or website.
3. Keep the marketing consent skip of ADR 0257 before following its callback.
4. Add a regression test for the redirect chain through
   `/signin-service/v1/consent/users/...` to the `myskoda://` callback and keep
   the terms error test.

## Consequences

- A normal account login with the VW Identity consent redirect completes.
- A real terms page or a consent page that needs a click still shows a clear
  message and remains a manual step in the app or website.
- The plugin raises its version for the fix.
