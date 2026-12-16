# ADR-0005: OIDC Authorization Code + PKCE (provider-agnostic)

- **Status:** Accepted (T010)
- **Date:** 2026-12-15

## Context
T009 used a development-only `X-Heimdall-Owner-Id` stub. Production must authenticate users without trusting browser-supplied owner headers and without inventing a custom password store.

## Decision
1. Use **OpenID Connect Authorization Code flow with PKCE** for the Next.js console (server-side session cookies).
2. Remain **provider-agnostic**: configure issuer, audience, client ID and JWKS URI via environment / Secrets Manager.
3. **Reference local IdP: Keycloak** (pinned Compose image + realm import with two owners and viewer/operator/admin fixtures). Dex remains available under an optional Compose profile for legacy wiring but is not the T010 reference. Production may use Cognito, Auth0, Keycloak or any standards-compliant issuer; other providers are not claimed tested in T010.
4. The Go API validates **access tokens** (JWT): signature via JWKS, issuer, audience, expiry and allow-listed algorithms (`RS256`/`ES256`). Bounded JWKS cache refresh.
5. `HEIMDALL_DEV_OWNER_AUTH` remains available **only** on loopback with explicit config; production/hosted builds fail closed if enabled.

## Alternatives
| Option | Trade-off |
| --- | --- |
| Opaque tokens + introspection | Better revocation; adds network dependency on every request |
| Custom username/password | Higher security burden; rejected |
| Cognito-only coupling | Faster AWS path; locks core to one vendor |

## Consequences
Frontend never embeds tokens in the client bundle. Sessions use HttpOnly `Secure`/`SameSite` cookies with CSRF/origin checks on mutations. Analogous to Spring Security OAuth2 Login + Resource Server.

## Learning notes
Authentication proves *who*; authorization (ADR-0006) decides *what*. PKCE (RFC 7636) binds the code exchange to the client that started the flow.
