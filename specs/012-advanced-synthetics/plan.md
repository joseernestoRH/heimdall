# Implementation Plan: T012 Advanced Synthetic Monitoring

**Feature**: 012-advanced-synthetics | **Date**: 2026-12-22 | **Spec**: [spec.md](spec.md)

Branch: `feat/t012-synthetics` · Base: `main` @ T011 merge · Correction head: `84c7195`.

## Summary

T012 typed probes, secrets and locations are already implemented. Timeout and check-summary location isolation are already corrected. Incident attribution in read models is implemented in the working tree. The rejected review requires proof and presentation corrections: TLS-expiry and invalid HTTP-assert fixtures, a multi-step total-deadline regression, multi-step denied-dial counts, monitor-window `locationId` assertions, an explicit unknown incident state on the overview matrix, incident identity labels, and evidence that records only measured results. Original AC-01–AC-05, T011 carryover gates, and the previous timeout/summary corrections remain regression requirements. Timeout and check-summary production behavior is not redesigned.

## Technical Context

**Language and version**: Go 1.26 backend; TypeScript / Next.js 16 frontend; Node >= 22.
**Main dependencies**: existing Heimdall modules only. No new libraries.
**Storage**: existing DynamoDB incident items already store `locationId`. Open pointers are already location-scoped. No schema migration.
**Testing**: `go test ./...`, `go test -race ./...`, DynamoDB integration, frontend lint/typecheck/unit/e2e, Demo Lab regression as previously required.
**Constraints**: hexagonal architecture, owner isolation, SSRF, secret redaction, ADR-0012 budgets, no merge/deploy/T013, do not reopen timeout or check-summary work.

## Constitution Check

| Principle | Complies | Notes |
|---|---|---|
| Specification-first | yes | This spec and plan cover the remaining incident-attribution P1 before code. |
| Hexagonal architecture | yes | Attribution stays in application/read adapters; DynamoDB remains an outbound adapter. |
| NoSQL access-pattern discipline | yes | Reuse existing location-scoped open pointers. No table scan. At most five GetOpen reads per monitor. |
| Cloud security by design | yes | Keep owner checks, tenant isolation and fail-closed unknown incident reads. |
| Operational truthfulness | yes | Evidence is updated only with measured results. |
| Reliability semantics | yes | Incomplete incident reads stay unknown rather than “none”. |
| Deterministic tests | yes | Fakes for domain/application; DynamoDB Local for adapter regression. |
| Small reviewable changes | yes | Same PR and feature; Work Units split backend attribution and UI labeling. |
| Modularity before distribution | yes | No new deployable. |

## Design

Incident reads already persist `LocationID`. HTTP DTOs, OpenAPI and the TypeScript schema add `locationId`. Empty or omitted values mean `public`. Existing fields stay required so older clients remain compatible.

Location charts keep the existing monitor-window incident list and filter markers to the chart location after normalizing empty to `public`. Incident history lists, the monitor-detail incident timeline and incident detail label the location, including retained incidents from removed locations.

Overview currently calls `GetOpenByMonitor` with a bare monitor ID, which resolves the public/legacy open pointer. The correction iterates currently configured locations (1–5), looks up each location-scoped open pointer, ignores locations that are no longer configured, and returns the oldest open incident among current locations. If any of those reads fails for a reason other than not-found, or the request deadline expires, `IncidentKnown` is false and a null incident is not treated as none.

### Affected files

| File | Action | Purpose | Requirements |
|---|---|---|---|
| `backend/internal/adapters/inbound/http/incidents.go` | modify | Include location identity on incident read DTOs | FR-018, FR-024, NFR-005 |
| `backend/internal/adapters/inbound/http/incidents_test.go` | modify | Incident read location and legacy empty-location cases | FR-018, SC-008 |
| `backend/internal/adapters/inbound/http/overview.go` | modify | Include location identity on overview open-incident refs | FR-018, FR-023 |
| `backend/internal/adapters/inbound/http/openapi_contract_test.go` | modify | Contract coverage for additive `locationId` | FR-024, NFR-005 |
| `backend/internal/application/usecases/overview.go` | modify | Query open incidents for currently configured locations | FR-021, FR-022, FR-023 |
| `backend/internal/application/usecases/overview_test.go` | modify | Public healthy + agent incident, removed location, legacy public, incomplete read | FR-021, FR-022, FR-023, SC-006, SC-007, SC-008, SC-009 |
| `docs/api/openapi.yaml` | modify | Additive incident `locationId`; empty means public | FR-024, NFR-005 |
| `frontend/src/api/schemas.ts` | modify | Accept incident `locationId`; default empty to public at the boundary | FR-018, NFR-005 |
| `frontend/src/test/fixtures.ts` | modify | Incident fixtures carry location identity | FR-018 |
| `frontend/src/components/charts/adapters.ts` | modify | Filter incident markers by location | FR-019 |
| `frontend/src/components/charts/adapters.test.ts` | modify | Marker filter and legacy empty-location cases | FR-019, SC-008 |
| `frontend/src/features/shared/SeriesPanel.tsx` | modify | Overlay only the chart location’s incidents | FR-019 |
| `frontend/src/features/monitor-detail/MonitorDetailPage.tsx` | modify | Label retained incidents on the monitor incident timeline | FR-020 |
| `frontend/src/features/monitor-detail/MonitorDetailPage.test.tsx` | modify | Per-location markers after mixed incidents | FR-019, SC-006 |
| `frontend/src/components/charts/IncidentTimeline.tsx` | modify | Include location in incident labels | FR-020 |
| `frontend/src/features/incidents/IncidentsPage.tsx` | modify | Label incident history with location | FR-020 |
| `frontend/src/features/incidents/IncidentDetailPage.tsx` | modify | Show location on incident detail | FR-018, FR-020 |
| `frontend/src/features/incidents/IncidentsPage.test.tsx` | modify | History labeling regression | FR-020 |
| `docs/adr/0012-advanced-synthetics.md` | modify | Record incident-attribution read-model rule | FR-024 |
| `docs/operations/t012-ac-evidence.md` | modify | Measured P1 correction evidence | FR-024 |
| `docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md` | modify | Incident attribution tutorial notes | FR-024 |
| `specs/012-advanced-synthetics/spec.md` | modify | Remaining correction requirements | FR-024 |
| `specs/012-advanced-synthetics/plan.md` | modify | This plan | FR-024 |
| `specs/012-advanced-synthetics/security.md` | modify | Incident-attribution security notes | FR-024, NFR-002 |
| `backend/internal/adapters/outbound/synthprobe/probes_test.go` | modify | TLS-expiry, invalid HTTP-assert, multi-step deadline and denied-dial fixtures | FR-001, FR-002, FR-005 |
| `backend/internal/adapters/inbound/http/incidents_test.go` | modify | Assert `locationId` on monitor-window incident reads | FR-018 |
| `frontend/src/features/shared/HealthMatrix.tsx` | modify | Show unknown incident state when the lookup is incomplete | FR-022, SC-009 |
| `frontend/src/features/overview/OverviewPage.test.tsx` | modify | Overview matrix unknown-incident regression | FR-022, SC-009 |
| `frontend/src/features/monitor-detail/MonitorDetailPage.tsx` | modify | Label each window incident with identity and location | FR-020 |
| `frontend/src/features/monitor-detail/MonitorDetailPage.test.tsx` | modify | Window incident identity and location labels | FR-020 |
| `frontend/src/features/incidents/IncidentsPage.test.tsx` | modify | Incident detail location labels | FR-020 |
| `docs/operations/t012-ac-evidence.md` | modify | Record only measured review-correction results | FR-001, FR-002, FR-005, FR-024 |

Previous timeout and check-summary files remain in tree and are regression-covered. Production timeout and summary behavior is not redesigned. Missing tests for those bounds may still be added.

### Contracts and data

Public contract: `docs/api/openapi.yaml`. Incident objects gain optional/additive `locationId`. Empty or omitted values mean `public`. Existing required incident fields stay. Overview `openIncident` may also carry `locationId`. No new stored fields. No incident-list query parameter is added in this increment; charts filter the existing bounded monitor-window list.

## Decisions

| Decision | Reason | Alternatives rejected |
|---|---|---|
| Add `locationId` to incident read DTOs | UI cannot filter or label incidents without the stored location | Infer location from incident ID prefixes |
| Treat empty location as public | Legacy incidents and OpenAPI compatibility | Require a migration that rewrites old rows |
| Filter chart markers from the existing monitor-window list | Narrow change; list is already bounded | New location query parameter on the incident list |
| Keep labeled retained incident history | Operators still need removed-location incidents | Hide removed-location incidents |
| Query open incidents per currently configured location | Bare monitor ID resolves only the public/legacy pointer | Keep monitor-wide `GetOpenByMonitor(m.ID)` |
| Bound overview to at most five location open-pointer reads | Matches the 1–5 location cap | Scan all historical incident rows |
| Keep one overview `openIncident` and return the oldest current incident | Preserves API compatibility | Expand overview to a list of open incidents |
| Incomplete current-location read stays unknown | Existing overview rule: never infer none | Treat a failed extra location read as no incident |
| No schema migration | Attribution is a read/presentation rule | Rewrite stored incidents |
| Do not reopen timeout or check-summary work | Those P1s were accepted as resolved on `84c7195` | Bundle unrelated refactors |
| Prove original ACs with fixtures instead of new requirement IDs | FR-001, FR-002 and FR-005 already require the missing classification, deadline and dial evidence | Invent FR-025+ for the same behavior |
| Show unknown incident state on the overview matrix | SC-009 applies when overview is shown, including the main table | Rely only on Needs attention and the KPI strip |

## Test Strategy

- HTTP/API tests: incident list/detail/window include `locationId`; empty stored location reads as public (FR-018, FR-024). Window reads must assert `locationId`, not only item count.
- Overview tests: public healthy + agent incident; removed location ignored; legacy single public monitor; incomplete read stays unknown; two current incidents return the oldest (FR-021–FR-023).
- Frontend tests: public chart does not show the agent incident; retained history is labeled; legacy fixtures without `locationId` still parse as public; overview matrix shows unknown incident state; incident detail labels location (FR-019, FR-020, FR-022).
- Protocol tests: valid and invalid TLS-expiry fixtures; HTTP assert status/header/JSON mismatch; multi-step `min(60s, monitor timeout)`; multi-step denied destination with zero dials (FR-001, FR-002, FR-005).
- Regression: original protocol, secret, SSRF, multi-location, timeout and check-summary isolation (FR-001–FR-017).
- TDD: write the failing regression first, then the production or evidence change.
- Evidence: update `docs/operations/t012-ac-evidence.md` only after the new tests and commands have been run.

## Security

Incident and overview reads remain owner-scoped. Location identity is presentation and attribution data, not an authorization bypass. An incomplete incident read fails closed as unknown. Tenant isolation is unchanged. Secret handling, SSRF and timeout/summary isolation stay as previously corrected.

## Risks and Rollback

- Risk: a truncated monitor-window incident page can omit an older incident of one location after client-side filtering; keep the existing truncation notice.
- Risk: overview now performs up to five open-pointer reads; they must stay inside the existing request deadline and mark unknown on timeout.
- Risk: frontend schemas that require `locationId` would break legacy fixtures and older payloads; treat missing values as public.
- Rollback: revert the incident-attribution commits on `feat/t012-synthetics`. No data rewrite is required. Do not merge or deploy as part of this increment.

## Original ordered work (already implemented; regression only)

1. T011 carryovers.
2. ADR-0012 + spec/security notes.
3. Domain probe specs and strategy registry.
4. Public TCP/DNS/TLS/assert/multi-step adapters.
5. Sealed secrets.
6. Locations and scheduler fanout.
7. Next.js typed forms and per-location status.
8. Handbook, backlog and AC evidence.
9. Timeout and check-summary location-isolation corrections.

## Correction order

1. Incident read `locationId` on API, OpenAPI and TypeScript schema.
2. Overview open-incident lookup for currently configured locations.
3. Per-location chart markers and labeled retained incident history.
4. Evidence, handbook, full regression.

## Rejected-review correction order

1. TLS-expiry, invalid HTTP-assert, multi-step deadline and multi-step denied-dial fixtures.
2. Monitor-window `locationId` assertions, including legacy empty location.
3. Overview matrix unknown incident state, window incident identity labels, incident-detail location assertions.
4. Evidence updated with measured results only.
