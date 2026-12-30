# Review: 018-t017-centralized-log-management

**Feature**: 018-t017-centralized-log-management | **Date**: 2026-12-30

**Status**: APPROVED
<!-- APPROVED | NEEDS_REVISION | REJECTED -->

## Summary

Independent review of the uncommitted T017 repairs on `feat/t017-logs` against `main`, including untracked Sindri evidence. `sindri check --stage implement` passed. `sindri validate` is PASSED (Vitest 220). This pass re-ran the new regression tests against loopback ClickHouse 18199, `npm run e2e` (26 passed, including the five `logs.spec.ts` cases) and `lab.sh status` (`logs ok`). The running unified lab image was last started from the previous commit and does not prove the uncommitted backend repairs.

`GET /api/v1/logs` still takes the owner from context. `PrepareLog` now redacts JSON secret keys, `Authorization: Basic` credentials and complete `Cookie`/`Set-Cookie` header values before the store write. Search identity includes severity text and number, so logs that share a timestamp and body but differ in severity stay distinct and page independently of arrival order. Search keeps at most one page plus the next identity, stores identity keys instead of every matching body, and returns `ctx.Err()` when the query is cancelled.

F-012, F-013 and F-014 are repaired as FX-011, FX-012 and FX-013. No critical or major in-scope finding remains. Deferred minor findings stay recorded below.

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
| F-015 | minor | non_blocking | `specs/018-t017-centralized-log-management/data-model.md:31`; `specs/018-t017-centralized-log-management/plan.md:35`; `docs/adr/0018-centralized-logs.md:12` | ADR-0018 now names severity in the identity digest. `data-model.md` and `plan.md` still omit severity from that digest, and ADR-0018 still describes body redaction as Bearer tokens and assignment patterns even though ingest also redacts JSON secret keys, Basic credentials and Cookie headers. Search and ingest tests cover the repaired behaviour. Those two spec files are outside the Work Unit file list. | Align the remaining identity and redaction sentences with ADR-0018 and the tests if the specification must list every hashed field and redaction pattern. |

## Deferred evidence

- `sindri validate` ran build, lint, typecheck, `go test`, `go test -race` and Vitest. This review also ran Playwright e2e.
- FX-011, FX-012 and FX-013 evidence match the current repair files. FX-011 and FX-012 were reopened at cycle 0 because later repairs changed overlapping files; after `sindri fix fail`, `start`, `verify` and `done` they are at cycle 1 and MATCH. WU-001 evidence was refreshed with `sindri wu verify WU-001`.
- FX-001, FX-005 and FX-007 remain stale because later WU-003 repairs changed the same frontend files. Sindri 0.1.0 has no refresh command for a done repair. `sindri fix verify` requires `in_progress`. Those three repairs are already at cycle 1, and `sindri fix fail` at `quality.max_repair_cycles` 2 would set them `blocked`. Reopening them would alter the gate. FX-008, FX-009 and FX-010 evidence still MATCH.
- `acceptance.json` stays stale until review is APPROVED and `sindri validate` clears it through the Sindri flow.
- `docs/operations/t017-ac-evidence.md` still describes the earlier browser pass. That file is a WU-003 artifact.
- `docs/architecture/overview.md` has a T017 paragraph and is outside the approved Work Unit file list.
- The untracked `specs/017-t016-distributed-tracing-service/convergence.md` is a leftover T016 repair pause. It is outside the T017 Work Unit files.
- The untracked `.sindri/workflows/WF-008/` is a second T017 start that stayed `ready` and has no feature. WF-007 is the approved T017 workflow.
- Focused APM and infrastructure demos and `npm run e2e:unified` were not re-run in this review. The unified lab image does not include these uncommitted backend repairs. `lab.sh status` still reported `logs ok` for the running lab.
- GitHub Actions exact-head CI for the repair commit is pending until the existing PR #46 is updated.

## Checks

- [x] Requirements: every FR and NFR is implemented and tested
- [x] Architecture: layers and boundaries are respected
- [x] Constitution: no principle is violated
- [x] Security: inputs, permissions, secrets and sensitive data
- [x] Quality: readable, no duplication, errors handled
- [x] Scope: no unrelated product changes
