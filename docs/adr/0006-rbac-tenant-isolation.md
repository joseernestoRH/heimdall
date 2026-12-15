# ADR-0006: RBAC and tenant (owner) isolation

- **Status:** Accepted (T010)
- **Date:** 2026-12-15

## Context
Monitors and incidents are already keyed by `ownerId`. Production must map an authenticated subject to one or more owners with explicit roles and deny cross-owner access by default.

## Decision
1. Persist memberships: `(subject, ownerId) → role` where role ∈ `{viewer, operator, admin}`.
2. After JWT validation, resolve membership for the requested owner (header `X-Heimdall-Owner-Id` is an **owner selection hint** only when the subject is a member; never authoritative alone). Preferred path: session/API selects active owner from memberships.
3. Permission matrix (deny by default):
   - **viewer:** read monitors/checks/incidents/overview
   - **operator:** viewer + create/update/pause/resume monitors
   - **admin:** operator + delete monitors + manage memberships (future UI)
4. Every HTTP use-case path carries `ownerId` from verified membership; cross-owner IDs return 404/403 without leakage.
5. In-memory membership adapter for tests/local Keycloak users (env grants); DynamoDB adapter for AWS.

## Alternatives
| Option | Trade-off |
| --- | --- |
| Single global admin | Too coarse for multi-tenant |
| Role in JWT claims only | Harder to revoke; couples IdP |

## Consequences
Analogous to Spring `@PreAuthorize` + tenant filter. Tests must cover wrong-audience JWT and cross-tenant resource IDs.
