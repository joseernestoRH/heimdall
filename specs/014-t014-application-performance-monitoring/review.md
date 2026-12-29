# Review: 014-t014-application-performance-monitoring

**Feature**: 014-t014-application-performance-monitoring | **Date**: 2026-12-29

**Status**: APPROVED
<!-- APPROVED | NEEDS_REVISION | REJECTED -->

## Summary

This record carries over the [independent technical review](https://github.com/joseernestoRH/heimdall/pull/41#pullrequestreview-6545234406) of PR #41 on head `60853e18f0f0034467ac7889203ae033a6c61e2c`, whose verdict was "CODE APPROVED, DELIVERY PENDING". That review covered the approved scope of #27, the FX-028 changes, the APM domain, OTLP, storage and HTTP boundary, owner isolation and the acceptance tests. It found no new confirmed critical or major defect. The reviewer did not read every file and did not run the local suite.

The [follow-up](https://github.com/joseernestoRH/heimdall/pull/41#issuecomment-8186528583) confirmed that all four GitHub Actions workflows passed on that head and asked for no new review cycle.

`APPROVED` here is the technical review of the code. It is not human acceptance of T014, which remains pending.

## Changes after the reviewed head

The coding agent checked the difference since `60853e1`. No production code, spec, plan, contract or ADR changed.

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-033 | minor | in_scope | `backend/internal/adapters/inbound/http/apm_test.go:107-119` | Closed by FX-029. The reviewer noted that the HTTP test did not assert the p95 and p99 values. `TestAPMRoutesReturnRED` now requires p95 = 0.5 + 0.5 × 5/15 s and p99 = 1 s with `atLeast`, within 1e-9, and fails when p95 is mapped wrongly. | None. |

- The final APM demo requested by the reviewer passed on the reviewed production code. Its output is in `docs/operations/t014-ac-evidence.md`.
- `sindri fix verify --all` refreshed 14 finished repairs. Their status, cycles and earlier history are unchanged.
- The remaining changes are Sindri evidence, the manual note of US3.1, this file and `delivery.md`.

## Findings repaired by FX-028

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-029 | major | in_scope | `backend/internal/domain/apm/accumulator.go:81-86,315` | Repaired. A late cumulative series that shared its instrument start reduced 60 chart steps to 1. The export interval is now measured per producer and the time since the start is only a fallback. `TestAccumulatorSeparatesCumulativeStartFromExportInterval` and `TestAccumulatorLateSeriesProperty` failed before and pass now. ADR-0015 was revised with the developer's authorization; spec, plan and contract are unchanged. | None. |
| F-030 | major | in_scope | `backend/internal/domain/apm/red.go:224` | Repaired. The stable `rpc.status_code` is read before the older keys. `TestClassifyGRPCStatusUnderEveryKey` covers all 17 statuses, by name and number, under the three keys. | None. |
| F-031 | minor | in_scope | `backend/internal/domain/apm/accumulator.go:304,399` | Repaired. Lookback delta points and sibling series of the same producer give the interval (`TestAccumulatorExportIntervalAcrossProducersAndDeltas`). | None. |
| F-032 | minor | in_scope | `backend/internal/domain/apm/accumulator.go:399` | Repaired. An overlap with a lookback delta is partial (`TestAccumulatorWindowBoundsAndOverlaps`). | None. |

The same analysis corrected further defects of the accumulator, listed in `docs/operations/t014-ac-evidence.md`.

## Repaired and deferred in earlier rounds

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-027 | major | in_scope | `backend/internal/domain/apm/accumulator.go:304,399` | Repaired. `TestAccumulatorDeltaSeriesWithoutStartKeepsChartRates` failed before the change. Now ten startless points 60 s apart give ten steps at 10 req/s, and a lone point beside another series stays unknown with `missing_baseline`. `sindri fix verify FX-026` passed. | None. |
| F-028 | major | in_scope | `backend/internal/domain/apm/accumulator.go:499` | Repaired. `TestAccumulatorUncountedFirstPointKeepsChartSteps` failed with 1 step before the change. Now an uncounted first point leaves 60 steps at 1 req/s. `sindri fix verify FX-027` passed. | None. |
| F-023 | critical | in_scope | `backend/internal/domain/apm/accumulator.go:664` | Repaired. Before the change, `TestAccumulatorDropThenEqualCountStaysUnknown` failed with window `partial 0 ambiguous_series`. After the change, that test passed: the window and both chart steps are unknown with `ambiguous_series`. `TestAccumulatorVerifiedIdleIsNotUnknown` keeps a verified idle series at rate 0. `sindri fix verify FX-022` passed. | None. |
| F-024 | major | in_scope | `backend/internal/domain/apm/accumulator.go:81-86,315` | The reported fixtures are repaired; the repair introduced F-027, F-028 and F-029, all since repaired. Before the change, `TestAccumulatorChartRatesFollowTheAccumulationInterval` failed with 2 steps for one cumulative sample. After the change, the test passed: the cumulative sample and the 6 minute delta each produce one step whose rate matches the summary, and the chart requests equal the summary requests. A single delta with no start and no earlier point leaves the chart rate unknown with `missing_baseline`; the summary stays 5 req/s. Repeated 60 s exports still pass. `sindri fix verify FX-023` passed. | None. |
| F-025 | minor | in_scope | `docs/operations/known-limitations.md:12` | Repaired. The limitation now says a selection over 500,000 points is refused, the 20,000 series limit applies to each service, `/services` marks only that service unknown, and a service query over the limit is refused. `sindri fix verify FX-024` passed. | None. |
| F-026 | minor | non_blocking | `backend/internal/application/usecases/apm_query.go:509-530` | Deferred. The fallback still lists at most the earlier series count. The concurrent insert was not reproduced, and this repair did not change that path. | None in this repair. |

Earlier findings F-001 to F-022 keep the state recorded in the 2026-12-29 review: repaired, resolved by WU-004, or deferred. They were not reopened.

## Checks

- [x] Requirements: the independent review found the acceptance criteria covered
- [x] Architecture: the repair stays in `domain/apm` and approved documents
- [x] Constitution: behavior and limits are described as observed
- [x] Security: the repair did not change authentication, ownership or sanitizing
- [x] Quality: 12 new tests failed before the change and pass after it
- [x] Scope: only the files of FX-028 and FX-029 were changed

## Notes

- The full suite ran once on the consolidated result with ClickHouse on the disposable `127.0.0.1:18199`: `go build`, `go vet`, `go test ./...`, `go test -race ./...` and the frontend checks passed. Unchanged Go packages came from the test cache. That first `sindri validate` exited 1 only because FX-028 was still open.
- `sindri fix verify FX-028`, a second `sindri validate` and `sindri wu verify` for WU-002, WU-003 and WU-004 then passed, reusing the Go test cache. `sindri check --stage implement` passed.
- The notes above describe the state at `60853e1`. E2E later passed in CI and the demo passed in the final closure.
- F-015 to F-022 and F-026 stay deferred.
