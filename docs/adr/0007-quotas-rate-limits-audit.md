# ADR-0007: Quotas, rate limits and audit logging

- **Status:** Accepted (T010)
- **Date:** 2026-12-15

## Context
Before public multi-user exposure, Heimdall needs resource quotas, request velocity bounds and auditable actions without logging secrets.

## Decision
1. **Quotas:** per-owner max monitors (config `HEIMDALL_OWNER_MONITOR_QUOTA`, default 50). Enforced on create via repository count + conditional create; concurrent overflow documented as best-effort under single-writer assumption, with a race test.
2. **Rate limits:** in-process token bucket per owner (and coarse global) in the HTTP adapter. Documented as **per-replica** until a distributed limiter is justified.
3. **Audit:** structured log/event `actor, action, resourceType, resourceId, ownerId, result, time` — never raw tokens, webhook URLs with credentials, or query secrets (redact).
4. SSRF controls remain as implemented in T002/T005; document egress defense-in-depth limitations for Fargate security groups + app policy.

## Alternatives
Redis/DynamoDB distributed rate limiter — deferred (cost/complexity for single-task MVP).

## Consequences
Analogous to Spring filters + Bucket4j. Quotas control totals; rate limits control velocity; neither replaces RBAC.
