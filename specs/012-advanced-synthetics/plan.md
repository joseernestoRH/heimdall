# Implementation Plan: T012 Advanced Synthetic Monitoring

**Feature**: 012-advanced-synthetics | **Date**: 2026-12-22 | **Spec**: [spec.md](spec.md)

Branch: `feat/t012-synthetics` · Base: `main` @ T011 merge · Correction head: `599c9ad`.

## Summary

T012 typed probes, secrets and locations are already implemented. This increment closes the two remaining P1 findings on PR #37: nested typed-probe timeouts must stay inside the monitor budget, including overflow rejection, cancellation and scheduler worker release; current status, summaries, overview and charts must stay isolated to currently configured locations after removal or reassignment. Original AC-01–AC-05 and T011 carryover gates remain regression requirements.

## Technical Context

**Language and version**: Go 1.26 backend; TypeScript / Next.js 16 frontend; Node >= 22.
**Main dependencies**: existing Heimdall modules only. No new libraries.
**Storage**: existing DynamoDB check items already store `locationId`. No schema migration.
**Testing**: `go test ./...`, `go test -race ./...`, DynamoDB integration, frontend lint/typecheck/unit/e2e, Demo Lab regression as previously required.
**Constraints**: hexagonal architecture, owner isolation, SSRF, secret redaction, ADR-0012 budgets, no merge/deploy/T013.

## Constitution Check

| Principle | Complies | Notes |
|---|---|---|
| Specification-first | yes | This spec and plan cover the remaining P1 corrections before code. |
| Hexagonal architecture | yes | Timeout rules stay in domain/application; HTTP and DynamoDB remain adapters. |
| NoSQL access-pattern discipline | yes | Reuse existing per-monitor check query and optional `locationId` filter. No table scan. |
| Cloud security by design | yes | Keep SSRF, fail-closed validation and tenant isolation. |
| Operational truthfulness | yes | Evidence is updated only with measured results. |
| Reliability semantics | yes | Deadlines, cancellation and worker release are explicit. |
| Deterministic tests | yes | Fakes for domain/application; DynamoDB Local for adapter regression. |
| Small reviewable changes | yes | Same PR and feature; Work Units split timeout and location work. |
| Modularity before distribution | yes | No new deployable. |

## Design

Timeout path: decode nested whole seconds with the existing overflow-safe conversion, reject out-of-range values, default omitted nested timeouts to the monitor timeout, then validate the typed spec against `min(monitor timeout, 60s)`. Execution wraps typed probes in the monitor timeout and parent cancellation. Multi-step total deadline becomes `min(60s, monitor timeout)`; each step remains capped by remaining budget. Persisted invalid timeouts fail closed or are capped; they never run unbounded. Scheduler `Execute` returns after cancel/deadline so the worker semaphore is released.

Location path: current status is resolved per currently configured location, independent of the statistics window. Window aggregation, overview rows and UI charts/timelines consume only currently configured locations. History listing may still return labeled rows from removed locations. Empty legacy location IDs remain `public`. Read budgets stay in place; location filtering reuses the existing check-query filter.

### Affected files

| File | Action | Purpose | Requirements |
|---|---|---|---|
| `backend/internal/adapters/inbound/http/duration.go` | modify | Reuse overflow-safe second conversion for nested timeouts | FR-008, NFR-004 |
| `backend/internal/adapters/inbound/http/duration_test.go` | modify | Nested timeout conversion cases | FR-008, NFR-004 |
| `backend/internal/adapters/inbound/http/probe_dto.go` | modify | Convert and default nested timeouts without overflow | FR-008, FR-009 |
| `backend/internal/adapters/inbound/http/monitors.go` | modify | Reject invalid nested timeouts on create and PATCH | FR-008 |
| `backend/internal/adapters/inbound/http/t012_api_test.go` | modify | Create/PATCH timeout and location isolation API cases | FR-008, FR-012 |
| `backend/internal/adapters/inbound/http/openapi_contract_test.go` | modify | Contract coverage for nested timeout bounds | FR-011 |
| `backend/internal/domain/probe/spec.go` | modify | Bound every typed timeout to the approved budget | FR-002, FR-009 |
| `backend/internal/domain/probe/spec_test.go` | modify | Domain timeout validation | FR-002, FR-008, FR-009 |
| `backend/internal/domain/monitor/monitor.go` | modify | Validate probe timeouts against monitor timeout | FR-008, FR-009 |
| `backend/internal/application/usecases/create_monitor.go` | modify | Persist only budget-valid typed probes | FR-008 |
| `backend/internal/application/usecases/update_monitor.go` | modify | Revalidate nested timeouts when timeout or probe changes | FR-008 |
| `backend/internal/application/usecases/create_monitor_test.go` | modify | Create-path timeout regression | FR-008, FR-009 |
| `backend/internal/application/usecases/run_due_check.go` | modify | Apply monitor timeout to typed execution | FR-009, FR-010 |
| `backend/internal/application/usecases/run_due_check_test.go` | modify | Cancellation and cap of typed probes | FR-010 |
| `backend/internal/adapters/inbound/scheduler/scheduler.go` | modify | Bound public execution context to monitor timeout | FR-010 |
| `backend/internal/adapters/inbound/scheduler/scheduler_test.go` | modify | Worker release after cancel/deadline | FR-010 |
| `backend/internal/adapters/outbound/synthprobe/tcp.go` | modify | Honor parent deadline; no unbounded fallback | FR-009, FR-010 |
| `backend/internal/adapters/outbound/synthprobe/dns.go` | modify | Honor parent deadline; no unbounded fallback | FR-009, FR-010 |
| `backend/internal/adapters/outbound/synthprobe/tls.go` | modify | Honor parent deadline; no unbounded fallback | FR-009, FR-010 |
| `backend/internal/adapters/outbound/synthprobe/http_assert.go` | modify | Honor parent deadline; no unbounded fallback | FR-009, FR-010 |
| `backend/internal/adapters/outbound/synthprobe/multi_step.go` | modify | Total deadline `min(60s, remaining monitor budget)` | FR-002, FR-010 |
| `backend/internal/adapters/outbound/synthprobe/registry.go` | modify | Pass execution budget into typed runners | FR-009, FR-010 |
| `backend/internal/adapters/outbound/synthprobe/probes_test.go` | modify | Runner timeout, cancel and fail-closed cases | FR-002, FR-010 |
| `backend/internal/application/usecases/monitor_checks.go` | modify | Status and window reads scoped to current locations | FR-012, FR-013, FR-015, FR-016 |
| `backend/internal/application/usecases/monitor_checks_test.go` | modify | Rebind/removal, window independence, bounded reads | FR-012, FR-013, FR-015, FR-016 |
| `backend/internal/application/usecases/overview.go` | modify | Overview isolation through the same summary path | FR-012 |
| `backend/internal/application/usecases/overview_test.go` | modify | Overview after location removal | FR-012 |
| `frontend/src/api/client.ts` | modify | Pass optional location filter on check history | FR-014, FR-015 |
| `frontend/src/features/shared/queries.ts` | modify | Load latency series per current location | FR-014 |
| `frontend/src/features/shared/SeriesPanel.tsx` | modify | Render independent location series | FR-014 |
| `frontend/src/components/charts/adapters.ts` | modify | Keep series construction from joining locations | FR-014 |
| `frontend/src/features/monitor-detail/MonitorDetailPage.tsx` | modify | Single remaining location uses isolated summary and charts | FR-012, FR-014 |
| `frontend/src/features/monitor-detail/MonitorDetailPage.test.tsx` | modify | UI regression for rebind/removal | FR-012, FR-014 |
| `frontend/src/features/monitor-detail/ChecksTable.tsx` | modify | Keep labeled history; do not mix into current series | FR-015 |
| `docs/api/openapi.yaml` | modify | Nested timeout min/max and location isolation notes | FR-011, FR-017 |
| `docs/adr/0012-advanced-synthetics.md` | modify | Record timeout-vs-monitor budget if the ADR budget table needs the rule | FR-017 |
| `docs/operations/t012-ac-evidence.md` | modify | Measured P1 correction evidence | FR-017 |
| `docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md` | modify | Timeout and location-isolation tutorial notes | FR-017 |
| `specs/012-advanced-synthetics/spec.md` | modify | Remaining correction requirements | FR-017 |
| `specs/012-advanced-synthetics/plan.md` | modify | This plan | FR-017 |
| `specs/012-advanced-synthetics/security.md` | modify | Timeout and location-isolation security notes | FR-017, NFR-003 |

Original T012 implementation files remain in tree and are regression-covered by FR-001, FR-003, FR-005, FR-006 and FR-007.

### Contracts and data

Public contract: `docs/api/openapi.yaml`. Nested `timeoutSeconds` gain minimum 1 and maximum 60. Runtime still rejects a nested timeout above the monitor timeout. Check history already accepts `locationId`. No new stored fields.

## Decisions

| Decision | Reason | Alternatives rejected |
|---|---|---|
| Nested timeout bound is `1s .. min(monitor timeout, 60s)` | Matches existing monitor timeout rules and ADR-0012 60s cap | Independent 60s nested cap that can exceed a shorter monitor timeout |
| Convert nested seconds with the existing overflow-safe helper | Monitor-level timeouts already reject overflow and negatives | Keep `secondsOr`, which multiplies before any bound check |
| Omitted nested timeout inherits monitor timeout | Preserves legacy defaulting through the monitor budget | Keep 5s/10s runner fallbacks that ignore the monitor timeout |
| Cap typed execution with monitor timeout and parent context | Scheduler currently passes a lifecycle context and typed runners ignore `m.Timeout` | Rely only on nested spec timeouts |
| Multi-step total deadline is `min(60s, monitor timeout)` | AC-02 remains 60s maximum; monitor timeout can be shorter | Always use 60s even when the monitor timeout is 10s |
| Current reads filter to currently configured locations | After reduce-to-one, unfiltered window stats contaminate the remaining location | Delete historical checks on rebind |
| Keep labeled history of removed locations | Operators still need retained observations; AC-04 forbids mixing them into current results | Hide removed-location history entirely |
| Reuse check-query `locationId` filter | Filter already exists on list/history adapters | New table or GSI for this correction |
| Frontend series request current locations separately | Unfiltered series currently join mixed samples | Client-side filtering only, which can exhaust page budgets on mixed history |
| No schema migration | Isolation is a read/presentation rule | Rewrite or TTL retained checks |

## Test Strategy

- Domain unit tests: nested timeout bounds, omitted defaults, invalid persisted specs (FR-002, FR-008, FR-009).
- HTTP/API tests: create and PATCH rejection, overflow, OpenAPI contract (FR-008, FR-011).
- Use-case and runner tests: monitor-timeout cap, cancel, fail-closed persisted data (FR-009, FR-010).
- Scheduler tests: worker release after deadline/cancel (FR-010).
- Summary/overview tests: rebind, removal, window independence, missing observation, bounded reads (FR-012, FR-013, FR-015, FR-016).
- Frontend tests: isolated single-location summary and unjoined charts after rebind (FR-012, FR-014).
- Regression: original protocol, secret, SSRF, multi-location and carryover evidence (FR-001, FR-003–FR-007).
- TDD for each P1: write the failing regression first, then the production change.

## Security

Create and PATCH remain owner-scoped and server-validated. Nested timeouts are untrusted input. Summary, overview and history keep the existing ownership check. Location filters never grant access to another owner's monitor. Secret handling is unchanged. Denied destinations remain non-dialed. Fail closed on invalid stored timeout data rather than executing with an unbounded context.

## Risks and Rollback

- Risk: DynamoDB location filtering still scans mixed pages; bounded-read tests must show budgets still hold.
- Risk: frontend page budgets could starve a quiet location if mixed history is loaded unfiltered; series loads should request current locations.
- Risk: lowering monitor timeout on PATCH must not leave a stored nested timeout above the new budget.
- Rollback: revert the correction commits on `feat/t012-synthetics`. No data rewrite is required. Do not merge or deploy as part of this increment.

## Original ordered work (already implemented; regression only)

1. T011 carryovers.
2. ADR-0012 + spec/security notes.
3. Domain probe specs and strategy registry.
4. Public TCP/DNS/TLS/assert/multi-step adapters.
5. Sealed secrets.
6. Locations and scheduler fanout.
7. Next.js typed forms and per-location status.
8. Handbook, backlog and AC evidence.

## Correction order

1. Timeout validation and conversion.
2. Runtime cap, cancellation and worker release.
3. Location-scoped status, summary and overview.
4. UI charts, timelines and labeled history.
5. OpenAPI, evidence, handbook, full regression.
