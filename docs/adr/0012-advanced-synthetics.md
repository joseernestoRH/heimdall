# ADR-0012: Advanced synthetic monitoring

**Status:** Accepted for T012 implementation on `feat/t012-synthetics`, 2026-12-17. [Issue](https://github.com/joseernestoRH/heimdall/issues/25)

## Context

Heimdall needs protocol and semantic failure detection beyond single public/private HTTP GETs: TCP, DNS, TLS expiry, HTTP assertions, and bounded multi-step API checks, with independent per-location results and opaque secrets.

## Decisions

### Probe contracts

Versioned discriminated probe specifications registered by type (`http`, `tcp`, `dns`, `tls_expiry`, `http_assert`, `multi_step`). Unknown types are rejected at validation. Legacy monitors without a probe type behave as public/private HTTP as today.

### Execution placement (T012)

New probe types run on the **public worker** only. Private agents remain HTTP-alias executors. Agent protocol extension for non-HTTP probes is out of scope for this ADR.

### Snapshot job binding

Remote (and public) jobs snapshot monitor binding/version at dispatch. Commit/accept authorize against the **job snapshot** plus agent certificate conditions. Concurrent rebind or delete of the live monitor does not rewrite in-flight authorization; in-flight slots finish under the snapshotted assignment. Documented and tested.

### Secrets

Owner-scoped sealed secret items in the control plane. APIs and jobs carry opaque secret IDs only. Ciphertext is resolved in the authorized execution environment. Demo Lab uses a non-committed envelope key file. Extracted step values must not become unvalidated destinations; secrets never appear in logs, history, or UI.

### Locations

Monitors carry an explicit `locations[]` (1–5) of `{type:public}` or `{type:agent, agentId}`. Legacy monitors migrate as a single implied location (public HTTP or the bound private agent). Each location produces an independent check identity and independent incident/history semantics. No fabricated fleet aggregate across locations. After a location is removed or rebound, current status, summary, overview and charts use only currently configured locations. Retained checks from a removed location stay labeled history and do not change the remaining location’s current result.

### Budgets (T012)

| Limit | Value |
| --- | --- |
| Multi-step max steps | 5 |
| Multi-step total deadline | `min(60s, monitor timeout)` |
| Nested probe timeout | `1s .. min(monitor timeout, 60s)`; omitted inherits the monitor timeout |
| Max response body | 256 KiB |
| Max extract per value / total | 4 KiB / 16 KiB |
| Locations per monitor | 5 |
| Agent MaxJobs / Workers | 32 / 4 (unchanged) |

Change requires a new ADR revision.

## Consequences

- OpenAPI and DynamoDB monitor items gain probe spec + locations attributes.
- Check stable IDs include location.
- Scheduler fans out up to five location jobs per due tick within outstanding quotas.
- Cost note: checks/day ≈ monitors × locations × 86400 / intervalSeconds.
- Rollback: disable new probe types in config, drain multi-location monitors to single location, revoke secret grants; do not start a pre-T012 scheduler against multi-location rows without a documented down-migration.

## Out of scope

Browser automation, arbitrary scripts, public regional provisioning, cloud deploy, agent-side TCP/DNS/TLS/multi-step.
