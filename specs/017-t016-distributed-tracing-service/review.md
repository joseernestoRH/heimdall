# Review: 017-t016-distributed-tracing-service

**Feature**: 017-t016-distributed-tracing-service | **Date**: 2026-12-30

**Status**: APPROVED
<!-- APPROVED | NEEDS_REVISION | REJECTED -->

## Summary

Independent review of the uncommitted T016 repair on `feat/t016-tracing` after PR #45 at `e13332a`. Service map node ids are the JSON serialization of `[namespace, name, environment]`, and edge ids are the JSON serialization of the pair of those tuples. Names and namespaces that contain `/` stay distinct. Search, detail and map check `ctx.Err()` after the store read and again before returning a successful result, including a cancelled empty search.

No critical or major finding remains. Deferred minor findings F-005, F-006, F-008 and F-009 stay recorded. This assessment does not replace the human review, and T016 is not accepted.

## Findings

No open critical or major finding.

### Closed after repair

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-001 | major | in_scope | `backend/internal/application/usecases/apm_query_test.go` | Search filter tests assert service identity, duration and trace id. | Closed by FX-001. |
| F-002 | major | in_scope | `backend/internal/adapters/inbound/http/apm_test.go` | An OIDC viewer can search and open a trace. An ingest credential is refused on search, detail and map. | Closed by FX-002. |
| F-003 | major | in_scope | `frontend/e2e/apm.spec.ts` | `npx playwright test --project=e2e e2e/apm.spec.ts` reported `3 passed (13.5s)` in this review. | Closed by FX-003. |
| F-004 | major | in_scope | `backend/internal/application/usecases/apm_query_test.go` | Search refuses a scan over the point limit. | Closed by FX-004. |
| F-007 | minor | in_scope | `frontend/src/features/apm/ServiceMap.tsx:17`; `backend/internal/application/usecases/apm_query.go:515` | Node ids are `JSON.stringify([namespace, name, environment])`. Edge ids serialize the pair of those tuples. `ServiceMap.test.tsx` kept `["a/b","c","prod"]` distinct from `["a","b/c","prod"]`. A local `/apm/map` check rendered four nodes and two edges for those slash-bearing identities, and the first node link opened `/apm/service?service=b%2Fc&namespace=a&environment=prod`. Search, detail and map return `ctx.Err()` before a successful result. `TestAPMQuerySearchHonorsCancellationWhenEmpty` fails a cancelled empty search when the store ignores cancellation. | Closed by FX-007. |
| F-010 | major | in_scope | `backend/internal/domain/apm/trace.go` | Hierarchy reconstruction stays linear and honours cancellation after the store read. | Closed by FX-010. |
| F-011 | major | in_scope | `backend/internal/domain/apm/trace.go` | Duplicate keep is a total order. Only cycle members are labelled `cycle`. | Closed by FX-011. |
| F-012 | major | in_scope | `backend/internal/domain/apm/topology.go`; `backend/internal/application/usecases/apm_query.go` | Map reconstruction honours cancellation after the store read. | Closed by FX-012. |

## Deferred findings

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-005 | minor | non_blocking | `frontend/src/features/apm/TraceSearch.tsx:66`; `frontend/src/api/client.ts:202` | The API returns `nextCursor` when more than one search page remains. The console lists the first page and never sends the cursor. | Record whether the console must page search results. |
| F-006 | minor | non_blocking | `frontend/src/features/apm/TraceWaterfall.tsx:81`; `frontend/src/api/client.ts:200` | Detail paging exists on the API. The waterfall shows the truncated notice and does not request `nextCursor`. | Record whether the console must open later span pages. |
| F-008 | minor | non_blocking | `backend/internal/domain/apm/topology_test.go:69` | `TestBuildServiceMapTruncates` asserts `Truncated`, 2 nodes and 1 edge. `Incomplete` is not asserted. | Assert `Incomplete` on a truncated map if that flag is part of the console copy. |

## Deferred evidence

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-009 | minor | non_blocking | `docs/operations/t016-ac-evidence.md` | Exact-head CI for this uncommitted repair remains a delivery gate. | Confirm green exact-head CI before merge. |

## Checks

- [x] Requirements: slash-bearing map identities stay distinct, and cancelled search, detail and map return no successful result
- [x] Architecture: hierarchy and edges stay in `domain/apm`; stores stay behind `ports.APMStore`; the console still renders producer text as text
- [x] Constitution: no new store or column; coverage stays `unknown`
- [x] Security: owner comes from authentication; reads filter by owner
- [x] Quality: named regressions, `sindri validate`, focused Playwright and a local map check were re-run in this review
- [x] Scope: changed product files stay inside WU-002 and the recorded FX-007 files; no T017 work and no storage change

## Notes

- Compared the uncommitted repair with published PR head `e13332a`. Product files: `ServiceMap.tsx`, `ServiceMap.test.tsx`, `apm_query.go`, `apm_query_test.go` and `docs/operations/t016-ac-evidence.md`.
- Read: issue #29, `spec.md`, `plan.md`, contracts, constitution, architecture overview, ordered backlog, ADR-0017, the repaired map and query tests.
- Re-run on 2026-12-30 with ClickHouse on `127.0.0.1:18199` and `HEIMDALL_REQUIRE_TELEMETRY_STORE=1`: `sindri validate` PASSED (backend build/vet/test/race, frontend build/lint/typecheck, 213 Vitest tests); `ServiceMap.test.tsx` (`3 passed`); named cancellation tests; `npx playwright test --project=e2e e2e/apm.spec.ts` (`3 passed`); local console `/apm/map?window=1h` showed four slash-bearing nodes. `/apm/map?window=7d` still refuses the 7-day window.
- Display labels still join namespace and name with `/`, so two slash-bearing identities can share the same visible label. The graph ids, list keys and service links remain distinct. This review does not open a new finding for that label text.
- Focused Playwright printed hydration warnings from `AppShell.tsx` theme state. The three APM tests passed.
- The IDE CLI had no session, so file reads used the editor tools.
- No ClickHouse migration, no T017 work, and no deployment are in the difference.
- Human review and exact-head CI are still required before merge. This file does not record that human approval.
