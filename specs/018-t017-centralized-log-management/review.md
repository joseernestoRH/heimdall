# Review: 018-t017-centralized-log-management

**Feature**: 018-t017-centralized-log-management | **Date**: 2026-12-30

**Status**: APPROVED
<!-- APPROVED | NEEDS_REVISION | REJECTED -->

## Summary

Independent review of the uncommitted T017 work on `feat/t017-logs` against `main`, including untracked files. `sindri check --stage implement` passed. `sindri validate` is PASSED (Vitest 220). This pass re-ran `npm run e2e` (26 passed, including the five `logs.spec.ts` cases), `python3 -B infrastructure/local/demo/lab_check.py` (12 OK) and `npm run e2e:unified` (2 passed). `lab.sh status` showed `logs ok`.

`GET /api/v1/logs` is protected with the read action, takes the owner from context, and refuses ingest credentials. Log ingest redacts bodies and attributes in `PrepareLog` before the store write. Severity columns are additive. ClickHouse log reads use bound parameters and filter by owner. The Log Explorer renders producer text in `<pre>`, exposes Service, Environment, Severity and Text, pages with the returned cursor, resets that cursor when the owner, window or correlated URL changes, and applies a later correlated logs URL as the search, including empty leftover filters.

F-001, F-005, F-007, F-008, F-009 and F-010 remain recorded as repaired. No critical or major in-scope finding remains. Deferred minor findings stay recorded below.

This assessment does not replace the human review, and T017 is not accepted.

## Findings

None.

## Deferred findings

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-002 | minor | non_blocking | `frontend/src/features/apm/TraceWaterfall.tsx:103` | Logs of this trace and Logs of this span always open `/logs?window=1h&...`. A 24 h APM view can hide in-window logs older than one hour. | Keep the current APM or Logs window when opening the correlated logs, if that navigation must preserve the selected range. |
| F-003 | minor | non_blocking | `backend/internal/application/checkcursor` | Retained private-agent check history can make `/overview` return 500 because `agent:` locations fail the public `StableID` check. The cursor rule is outside T017. | Repair the check cursor in a later approved task. |
| F-004 | minor | non_blocking | `infrastructure/local/telemetry/apm-java/src/main/java/demo/apm/Application.java` | The lab producer reads the current span through `Java8BytecodeBridge` and the shaded public Span interfaces. Correlation works in the unified lab. | Keep this limited to the local producer. |
| F-006 | minor | non_blocking | `backend/internal/application/usecases/log_query_test.go:27`; `backend/internal/adapters/inbound/http/logs_test.go:34` | US1.1 includes the environment filter. Those backend fixtures write only `Environment: "prod"`, so the unit tests would still pass if the environment predicate were removed. `logs.spec.ts` seeds `e2e` and `staging` and asserts exclusion against the local API. | Seed two environments in the backend fixture if the unit tests must prove exclusion without Playwright. |
| F-011 | minor | non_blocking | `frontend/src/features/logs/hooks.ts:41` | `useLogSearch` freezes `from`/`to` for the owner, window and filters so Next can reuse the issued cursor. The first page therefore keeps that issued window on poll and on Refresh. APM recomputes `Date.now()` on each poll. A log whose timestamp is after the frozen `to` stays hidden until the window or a filter changes. US1.4 asks for a new search of the same window, which the API still provides. | Recompute the first-page window on poll if the explorer must slide with wall clock time. |

## Deferred evidence

- `sindri validate` ran build, lint, typecheck, `go test`, `go test -race` and Vitest. This review also ran Playwright.
- FX-010 evidence is fresh. Later repairs changed files listed by FX-001, FX-005, FX-007, FX-008 and FX-009, so `sindri check --stage deliver` still reports those repairs as stale. `sindri fix verify` cannot re-run a done repair. FX-001, FX-005 and FX-007 are already at cycle 1; reopening them would hit `max_repair_cycles` 2.
- `acceptance.json` is still stale (`FX-009 changed the implementation`) even after this review's passing checks. Delivery must refresh acceptance through the Sindri flow.
- `docs/operations/t017-ac-evidence.md` still describes the pre-F-009 browser result and Vitest 218. That file is a WU-003 artifact and should be updated at delivery.
- `docs/architecture/overview.md` has a T017 paragraph and is outside the approved Work Unit file list. The change is documentary and matches the implemented T017 scope.
- The untracked `specs/017-t016-distributed-tracing-service/convergence.md` is a leftover T016 repair pause. It is outside the T017 Work Unit files.
- The untracked `.sindri/workflows/WF-008/` is a second T017 start that stayed `ready` and has no feature. WF-007 is the approved T017 workflow.
- Focused APM and infrastructure demos were not re-run in this review. Unified lab checks that share those modules passed.
- GitHub Actions exact-head CI was not run; the tree is uncommitted.

## Checks

- [x] Requirements: every FR and NFR is implemented and tested
- [x] Architecture: layers and boundaries are respected
- [x] Constitution: no principle is violated
- [x] Security: inputs, permissions, secrets and sensitive data
- [x] Quality: readable, no duplication, errors handled
- [x] Scope: no unrelated product changes
