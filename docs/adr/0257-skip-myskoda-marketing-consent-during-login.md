# 0257: Skip optional MyŠkoda marketing consent during login

- Status: Accepted, implemented
- Date: 2026-12-23
- Amends: [ADR 0256](0256-a-myskoda-account-login-for-shared-vehicles.md)
- Answers: issue #928

## Context

ADR 0256 logs in to the unofficial MyŠkoda account API through VW Identity.
After a successful password submission, VW Identity can interject an optional
marketing consent page. The login followed every redirect whose path contains
`/consent/` as a blocking consent error, so the plugin stopped with "needs
consent" although the account needed no manual action. evcc declines this
optional page instead.

A pending terms confirmation is different. It requires the operator to accept
the terms in the MyŠkoda app or website before the login can continue.

## Decision

1. When a redirect targets a path with `/consent/marketing/`, the plugin reads
   its `callback` query and continues with that callback without consenting.
2. When the Auth0 universal login serves `/v2/login/ui/marketing-consent`, the
   plugin posts the skip form built from the `window._IDK` data of the page. It
   never opts into an unknown channel and continues without consenting.
3. A `terms-and-conditions` redirect or another `/consent/` path stays an error.
   The message asks the operator to accept the pending terms and retry.
4. Tests cover the legacy marketing callback, the Auth0 skip form, the terms
   error and the existing login redirect checks.

## Consequences

- Shared vehicle accounts complete the login without a manual marketing prompt.
- The plugin declines optional marketing channels; it does not change account
  consent settings on the server.
- A pending terms confirmation still needs one manual action in the MyŠkoda
  app or website.
- The plugin raises its version for the fix.
