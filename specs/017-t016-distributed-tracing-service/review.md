# Review: 017-t016-distributed-tracing-service

**Feature**: 017-t016-distributed-tracing-service | **Date**: 2026-12-30

**Status**: APPROVED
<!-- APPROVED | NEEDS_REVISION | REJECTED -->

## Summary

Independent review of the uncommitted T016 change on `feat/t016-tracing` against `main` at `aaf0711`, after repairs FX-001 to FX-004. Hierarchy, observed-span map, additive routes, console search/waterfall/map and the Unified Demo Lab Java-to-Go path still match the approved plan. The earlier major gaps are closed: search filters and the search scan limit are asserted, an OIDC viewer can search and open a trace, an ingest credential is refused on search, detail and map, and the focused Playwright suite was re-run.

Delivery re-opened FX-001 and FX-002 only to refresh fingerprints after later repairs changed the same files. Those checks passed again. Product behavior did not change in that refresh. No critical or major finding remains. Deferred minor findings F-005 to F-009 stay recorded. This assessment does not replace the human review, and T016 is not accepted.

## Findings

No open critical or major finding.

### Closed after repair

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-001 | major | in_scope | `backend/internal/application/usecases/apm_query_test.go:465` | `TestAPMQuerySearchFiltersAndPages` now writes `apm-java` and `apm-go` traces with namespace and environment, and asserts that service identity, `minDuration` 1.5, `traceId` and a missing service keep or drop the expected traces. The 2026-12-30 run of that test passed. | Closed by FX-001. |
| F-002 | major | in_scope | `backend/internal/adapters/inbound/http/apm_test.go:200`; `backend/internal/adapters/inbound/http/apm_test.go:453`; `docs/operations/t016-ac-evidence.md:44` | `TestAPMOIDCViewerCanSearchAndOpenTrace` grants `RoleViewer` under OIDC, returns 200 for search and detail of `tr-viewer`, and returns 401 when an ingest credential calls search, detail or map. The ingest loop in `TestAPMRoutesDoNotRevealForeignServices` also covers `/api/v1/apm/service-map`. The US1.9 evidence row now cites that viewer test. The 2026-12-30 run of those HTTP tests passed. | Closed by FX-002. |
| F-003 | major | in_scope | `docs/operations/t016-ac-evidence.md:115`; `frontend/e2e/apm.spec.ts:143` | `cd frontend && npx playwright test --project=e2e e2e/apm.spec.ts` was re-run in this review and reported `3 passed (13.2s)`, exit 0. The suite covers search, the waterfall, the service map and labelled incident navigation. The evidence file records the command and result. | Closed by FX-003. |
| F-004 | major | in_scope | `backend/internal/application/usecases/apm_query_test.go:484` | `TestAPMQuerySearchScanLimit` writes two spans and asserts that `MaxPoints: 1` returns `ErrAPMTooBroad`. The 2026-12-30 run of that test passed. | Closed by FX-004. |

## Deferred findings

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-005 | minor | non_blocking | `frontend/src/features/apm/TraceSearch.tsx:66`; `frontend/src/api/client.ts:202` | The API returns `nextCursor` when more than one search page remains. The console lists the first page and never sends the cursor. FR-001 paging is on the API. An owner with more than 50 matching traces cannot open the later page from this screen. | Record whether the console must page search results. |
| F-006 | minor | non_blocking | `frontend/src/features/apm/TraceWaterfall.tsx:81`; `frontend/src/api/client.ts:200` | Detail paging exists on the API. The waterfall shows the truncated notice and does not request `nextCursor`. US1.6 is stated for the API. | Record whether the console must open later span pages. |
| F-007 | minor | non_blocking | `frontend/src/features/apm/ServiceMap.tsx:36` | Node ids include `environment`. Edge ids use namespace and name only. Two edges with the same service names in different environments would share one React Flow id. The list below the graph still shows each API edge. | Include environment in the React Flow edge id if multi-environment maps must stay distinct in the graph. |
| F-008 | minor | non_blocking | `backend/internal/domain/apm/topology_test.go:39` | `TestBuildServiceMapTruncates` asserts `Truncated`, 2 nodes and 1 edge. `BuildServiceMap` also sets `Incomplete` when truncated. That flag is not asserted. | Assert `Incomplete` on a truncated map if that flag is part of the console copy. |

## Deferred evidence

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-009 | minor | non_blocking | `docs/operations/t016-ac-evidence.md:103` | GitHub CI, `lab_check.py --lifecycle` and `lab_check.py --reset` remain unrun on this uncommitted tree. T016 is not accepted. Exact-head CI remains a delivery gate. | Confirm green exact-head CI before merge. |

## Checks

- [x] Requirements: US1.8 filters, US1.9 viewer read, the search scan limit and the focused Playwright suite are now asserted or recorded
- [x] Architecture: hierarchy and edges stay in `domain/apm`; stores stay behind `ports.APMStore`
- [x] Constitution: no new store or column; coverage and unrun checks are described as observed
- [x] Security: owner comes from authentication; reads filter by owner; ClickHouse values are bound; span names use `DisplayName`; console renders producer text as text; ingest credentials are refused on the new routes
- [x] Quality: repaired tests and the focused Playwright suite were re-run in this review; deferred minors remain
- [x] Scope: changed product files match the approved Work Units, including the approved `apm-go/main.go` propagator

## Notes

- Compared with `main`: 33 tracked files and the untracked domain, console, ADR, evidence and spec artifacts of this feature, including `scenarios.json` and `delivery.md`.
- Read: issue #29, `spec.md`, `plan.md`, `work-units.json`, contracts, constitution, architecture overview, ordered backlog, ADR-0017, the repaired query and HTTP tests, search handler, ClickHouse `ScanTraceSpans` and `TraceRows`, console search/waterfall/map, lab checks, OpenAPI search parameters and `t016-ac-evidence.md`.
- Re-run in this delivery review, with ClickHouse on `127.0.0.1:18199` and `HEIMDALL_REQUIRE_TELEMETRY_STORE=1`: `sindri fix verify` for FX-001 and FX-002 (backend build, vet, `go test` and `go test -race`), `go test` of the use-case, HTTP, domain, memory and ClickHouse packages, `sindri check --stage implement`, focused Playwright `e2e/apm.spec.ts` (`3 passed`), and `python3 -B infrastructure/local/demo/lab_check.py` (12 tests, OK).
- `sindri validate` is re-run after this review restores `APPROVED`. Exact-head GitHub CI remains unrun on the uncommitted tree.
- Verified in code: search passes `service`, `namespace`, `environment`, `status`, `minDuration` and `traceId` to `APMQuery.Search`; `traceMatches` applies identity, status and duration; the store scan applies `TraceID`; map edges still require a resolved parent-child pair of different services.
- HTTP search tests still call `/apm/trace-search` with only `from` and `to`. Filter correctness is asserted in `TestAPMQuerySearchFiltersAndPages`, which is the layer that implements those filters.
- Lab viewer check `test_viewer_reads_but_cannot_write` still reads `detail_paths`, which lists `/apm/endpoints` and not the new search, detail or map routes. US1.9 is proved by the OIDC HTTP test.
- Focused Playwright printed hydration warnings from `AppShell.tsx` theme state. The three APM tests passed.
- The IDE CLI had no session, so file reads used the editor tools.
- No ClickHouse migration, no T017 work, and no deployment are in the difference.
- Human review and exact-head CI are still required before merge. This file does not record that human approval.
