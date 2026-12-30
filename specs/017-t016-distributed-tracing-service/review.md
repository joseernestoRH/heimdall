# Review: 017-t016-distributed-tracing-service

**Feature**: 017-t016-distributed-tracing-service | **Date**: 2026-12-30

**Status**: APPROVED
<!-- APPROVED | NEEDS_REVISION | REJECTED -->

## Summary

Independent review of the uncommitted T016 repair on `feat/t016-tracing` after the independent review of PR #45 at `95bb597`. Hierarchy reconstruction is linear, duplicate keep is a total order, cycle members are distinct from their descendants, and the console map identifies nodes and edges with namespace, service and environment. Search, detail and map honour cancellation after the store read. Roots stay inside the span page limit.

No critical or major finding remains. Deferred minor findings F-005, F-006, F-008 and F-009 stay recorded. This assessment does not replace the human review, and T016 is not accepted.

## Findings

No open critical or major finding.

### Closed after repair

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-001 | major | in_scope | `backend/internal/application/usecases/apm_query_test.go:472` | `TestAPMQuerySearchFiltersAndPages` asserts service identity, `minDuration`, `traceId` and a missing service. | Closed by FX-001. |
| F-002 | major | in_scope | `backend/internal/adapters/inbound/http/apm_test.go` | An OIDC viewer can search and open a trace. An ingest credential is refused on search, detail and map. | Closed by FX-002. |
| F-003 | major | in_scope | `frontend/e2e/apm.spec.ts` | `npx playwright test --project=e2e e2e/apm.spec.ts` reported `3 passed (14.6s)` in this review. | Closed by FX-003. |
| F-004 | major | in_scope | `backend/internal/application/usecases/apm_query_test.go:531` | `TestAPMQuerySearchScanLimit` asserts `MaxPoints: 1` returns `ErrAPMTooBroad`. | Closed by FX-004. |
| F-007 | minor | in_scope | `frontend/src/features/apm/ServiceMap.tsx:17` | Node ids, edge ids and list keys are `namespace/name/environment`. Labels include ` · environment`. `ServiceMap.test.tsx` and a local `/apm/map` check kept `demo/pay · dev` and `demo/pay · prod` distinct, with edges `demo/pay/dev->demo/ledger/dev` and `demo/pay/prod->demo/ledger/prod`. | Closed by FX-007. |
| F-010 | major | in_scope | `backend/internal/domain/apm/trace.go:69`; `backend/internal/application/usecases/apm_query.go:515` | `BuildTraceContext` classifies cycles and depths with memoized walks. `TestBuildTraceDeepChainStaysLinear` rebuilt an 8,000-span chain in 0.02 s. Search, detail and map check the query context after the store read and return no partial result. `TestAPMQueryTraceBoundsRoots` keeps `roots` inside the span page. | Closed by FX-010. |
| F-011 | major | in_scope | `backend/internal/domain/apm/trace.go:207`; `backend/internal/domain/apm/trace.go:263` | Duplicate keep compares start, later end, name, parent, kind, status, service identity and the remaining span fields. `TestBuildTraceDedupIgnoresArrivalOrderOnCompleteTies` keeps the same row in both arrival orders. `TestBuildTraceSeparatesCycleMembersFromDescendants` labels only `a` and `b` as `cycle`; descendant `c` stays `resolved` at depth 1. | Closed by FX-011. |
| F-012 | major | in_scope | `backend/internal/domain/apm/topology.go:40`; `backend/internal/application/usecases/apm_query.go:649` | `BuildServiceMapContext` rebuilds each trace under the query context. `TestBuildServiceMapHonorsCancellation` and `TestAPMQueryMapHonorsCancellationAfterRead` return an empty map when the context is already cancelled and the store ignores that cancellation. `TestBuildServiceMapKeepsEnvironmentsDistinct` keeps `dev` and `prod` nodes and edges apart. | Closed by FX-012. |

## Deferred findings

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-005 | minor | non_blocking | `frontend/src/features/apm/TraceSearch.tsx:66`; `frontend/src/api/client.ts:202` | The API returns `nextCursor` when more than one search page remains. The console lists the first page and never sends the cursor. | Record whether the console must page search results. |
| F-006 | minor | non_blocking | `frontend/src/features/apm/TraceWaterfall.tsx:81`; `frontend/src/api/client.ts:200` | Detail paging exists on the API. The waterfall shows the truncated notice and does not request `nextCursor`. | Record whether the console must open later span pages. |
| F-008 | minor | non_blocking | `backend/internal/domain/apm/topology_test.go:69` | `TestBuildServiceMapTruncates` asserts `Truncated`, 2 nodes and 1 edge. `Incomplete` is not asserted. | Assert `Incomplete` on a truncated map if that flag is part of the console copy. |

## Deferred evidence

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-009 | minor | non_blocking | `docs/operations/t016-ac-evidence.md` | GitHub CI, `lab_check.py --lifecycle` and `lab_check.py --reset` remain unrun on this uncommitted repair. Exact-head CI remains a delivery gate. | Confirm green exact-head CI before merge. |

## Checks

- [x] Requirements: deep traces, cancellation after the store read, duplicate ties, cycle descendants and multi-environment map identities are now asserted
- [x] Architecture: hierarchy and edges stay in `domain/apm`; stores stay behind `ports.APMStore`
- [x] Constitution: no new store or column; coverage stays `unknown`
- [x] Security: owner comes from authentication; reads filter by owner; console renders producer text as text
- [x] Quality: named regression tests, `sindri validate`, focused Playwright and a local map check were re-run in this review
- [x] Scope: changed product files stay inside the T016 Work Units and the recorded repairs; no T017 work and no storage change

## Notes

- Compared the uncommitted repair with published PR head `95bb597`. Product files: `trace.go`, `trace_test.go`, `topology.go`, `topology_test.go`, `apm_query.go`, `apm_query_test.go`, `ServiceMap.tsx`, `ServiceMap.test.tsx` and `docs/operations/t016-ac-evidence.md`.
- Read: issue #29, `spec.md`, `plan.md`, `data-model.md`, contracts, constitution, architecture overview, ordered backlog, ADR-0017, the repaired domain and query tests, and the console map.
- Re-run on 2026-12-30 with ClickHouse on `127.0.0.1:18199` and `HEIMDALL_REQUIRE_TELEMETRY_STORE=1`: `sindri validate` PASSED (backend build/vet/test/race, frontend build/lint/typecheck, 212 Vitest tests); named regression tests for the three findings; `npx playwright test --project=e2e e2e/apm.spec.ts` (`3 passed`); local console `/apm/map?window=1h` and `24h` showed `demo/pay · dev` and `demo/pay · prod` as separate nodes and edges. `/apm/map?window=7d` still refuses the 7-day window.
- `cycleMembers` and `depthOf` walk each parent chain once and reuse stored state. Cancellation is checked at the start of reconstruction, during grouping, every 64 labelled spans, and between map traces.
- Duplicate keep follows the documented earliest start, then latest end, then lowest name. Remaining equal fields keep a stable total order, so arrival order no longer decides a complete tie.
- The data model still describes a cycle as a span that reaches itself. A descendant of a cycle keeps a resolved parent and is not labelled `cycle`.
- Focused Playwright printed hydration warnings from `AppShell.tsx` theme state. The three APM tests passed.
- The IDE CLI had no session, so file reads used the editor tools.
- No ClickHouse migration, no T017 work, and no deployment are in the difference.
- Human review and exact-head CI are still required before merge. This file does not record that human approval.
