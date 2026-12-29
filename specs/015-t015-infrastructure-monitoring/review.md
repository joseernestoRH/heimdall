# Review: 015-t015-infrastructure-monitoring

**Feature**: 015-t015-infrastructure-monitoring | **Date**: 2026-12-29

**Status**: APPROVED
<!-- APPROVED | NEEDS_REVISION | REJECTED -->

## Summary

Third review, after the [independent technical review](https://github.com/joseernestoRH/heimdall/pull/42#pullrequestreview-6552575748) of `a8b92a5` in PR #42 returned NEEDS_REVISION. Its three major findings and the minor findings F-012 and F-015 are repaired. The [targeted re-review](https://github.com/joseernestoRH/heimdall/pull/42#pullrequestreview-6552886415) of `ff7e74c` found that the main detail evaluation still ignored the query context, which FX-010 repairs. The approved contracts are unchanged.

`APPROVED` here is the assessment of the coding agent that wrote the repairs. It does not replace the targeted independent re-review or human acceptance.

## Findings of the independent review

The regression tests failed before the repair and pass after it. The three major findings and F-015 were repaired together as FX-017. F-012 belongs to WU-003 and has its own record in the same change.

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-017 | major | in_scope | `backend/internal/domain/infra/aggregate.go:519` | Repaired by FX-017. Workload fallback was global, so a pod reporting only through containers was left out when another pod reported directly. Each pod instance and metric now picks one source. `TestWorkloadFallbackPerPod` covers direct, fallback and mixed sources in current values, summaries, charts and ratios; `TestWorkloadMixedSourcesKeepCoverageRules` covers a source that stops. | None. |
| F-018 | major | in_scope | `backend/internal/domain/infra/metrics.go:523`; `counter.go` | Repaired by FX-017. Duplicates at one time with different temporality depended on arrival order. They now give an unknown `ambiguous_series` interval, and no interval reaches back across a change of temporality. `TestDuplicatesWithDifferentTemporality`, `TestNoRateAcrossTemporalityChange`, `TestPropertyTemporalityOrder`. | None. |
| F-010 | major | in_scope | `backend/internal/domain/infra/aggregate.go:598`; `metrics.go:589`; `application/usecases/infra_query.go:452` | Repaired by FX-017 and FX-010. Containers and present members are indexed by pod instance, and finishing and evaluation stop when the deadline passes, for list and detail. FX-017 left the main evaluation in `Detail` on `ev.Evaluate`; FX-010 passes the query context through `ev.EvaluateContext` and returns its error. `TestInfraDetailEvaluationObservesContext` cancels the request while that evaluation runs and failed before FX-010. `TestEvaluationStopsWhenCancelled` expires the context at every check. `BenchmarkWorkloadNearLimit` took about 0.35 s against 1.9 s before. | None. |
| F-012 | minor | in_scope | `frontend/src/features/infra/ResourceDetail.tsx:156` | Repaired by FX-012. The empty state says that no lifecycle events were observed and notes a grown restart count without inventing times. | None. |
| F-015 | minor | in_scope | `backend/internal/domain/infra/aggregate.go:576` | Repaired by FX-017. The stale rate of a pod summed from containers is the sum of their last rates. `TestStaleFoldedRate`. | None. |

## Repaired in the previous round

Each regression test for F-001 to F-008 failed before its repair and passes after it.

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-001 | major | in_scope | `backend/internal/domain/infra/aggregate.go`; `metrics.go` | Repaired by FX-001. A present member whose CPU coverage lags the group by more than the 2 minute presence horizon makes group usage partial `missing_members` and withholds the ratio, for pods and for containers summed into a pod. `TestGroupMemberThatStopsReportingUsage`, `TestContainerThatStopsReportingUsage`, `TestGroupToleratesSkewAndReplacement`. | None. |
| F-002 | minor | in_scope | `backend/internal/domain/infra/metrics.go` | Repaired by FX-002. A stale derived value carries the time of its oldest stale operand. `TestStaleDerivedKeepsStaleTime`. | None. |
| F-003 | minor | in_scope | `backend/internal/domain/infra/aggregate.go` | Repaired by FX-003. `restarts.increase` sums every instance in the window; `restarts.total` stays that of the newest. `TestRestartIncreaseAcrossInstances`. | None. |
| F-004 | minor | in_scope | `backend/internal/domain/infra/aggregate.go` | Repaired by FX-004. A stale group rate is `no_members` without present members and `missing_members` when none of them has a rate. `TestStaleGroupRateWithoutMembers`. | None. |
| F-005 | minor | in_scope | `backend/internal/domain/infra/metrics.go` | Repaired by FX-005. An unknown enum dimension gives `invalid_points` on the outputs that have no valid stream. `TestInvalidDimensions`. | None. |
| F-006 | minor | in_scope | `backend/internal/domain/infra/metrics.go` | Repaired by FX-006. Unreported `wait` and `steal` are unknown `no_data`. `TestUnreportedCPUStates`. | None. |
| F-007 | minor | in_scope | `backend/internal/domain/infra/aggregate.go` | Repaired by FX-007. When a pod contributes usage and has no container records, utilization is `limit_not_set` and the request ratio `missing_members`. `limit_not_set` keeps list summaries, which load no container state, in line with the detail. `TestGroupRatioNeedsEveryPodInLimit`. | None. |
| F-008 | minor | in_scope | `backend/internal/domain/infra/aggregate.go`; `metrics.go` | Repaired by FX-008. A stale 0 counts as no limit or request, and an empty step of an existing stream stays `no_data`. `TestLimitGapsAndStaleZero`, `TestGroupLimitGapsAndStaleZero`. | None. |
| F-009 | minor | in_scope | `backend/internal/domain/infra/aggregate_test.go`; `metrics_test.go`; `budget_test.go`; `application/usecases/infra_query_test.go` | Closed by FX-009. `TestContainerRestartSeenFromPod` proves US1.4, now `passed`. `TestHostFormulas` and `TestHostRemainingFormulas` assert the missing host values. `TestCPUBudget`, `TestBreakdownCap` and `TestInfraQueryTruncatesEvents` cover the limits. | None. |

## Deferred findings

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-011 | minor | non_blocking | `infrastructure/collector/cluster.yaml:81-84` | Every ReplicaSet is exported as a workload, including those owned by Deployments, whose pods are attributed to the Deployment. On a real cluster each revision appears as a ReplicaSet workload without members. Neither fixture contains such a ReplicaSet. | Decide whether to filter or document them; changing the mapping needs an amendment. |
| F-013 | minor | non_blocking | `backend/internal/domain/infra/budget.go:48` | With a total budget of 1 the infrastructure share is 1, above half. ADR-0016 records this. | None unless the developer wants the literal rule. |
| F-014 | minor | non_blocking | `backend/internal/domain/infra/budget.go:125-137` | Dimension pools of departed resources are reclaimed only when the resource budget fills. Growth follows pod churn and is bounded in practice by that sweep. | None now. |
| F-016 | minor | non_blocking | `backend/internal/domain/infra/metrics.go:915,970` | An unknown enum dimension beside valid streams of the same output leaves host `memory.capacity`, `filesystem.capacity` and `disk.read` `ok`. The shipped profiles emit only valid values. | Mark such outputs partial. |

## Checks

- [x] Requirements: every FR and NFR is implemented and tested
- [x] Architecture: layers and boundaries are respected
- [x] Constitution: no principle is violated
- [x] Security: inputs, permissions, secrets and sensitive data
- [x] Quality: readable, no duplication, errors handled
- [x] Scope: no unrelated changes

## Notes

- `sindri validate` and `sindri check --stage implement` passed after the repairs. All 38 scenarios are `passed`. The 4 tests of `e2e/infra.spec.ts` passed after FX-017 and FX-012 and were not rerun after FX-010. The local demo passed its 13 checks before them.
- `TestConnectRevokeUnregisters` in `backend/internal/adapters/inbound/grpcagent`, unchanged from `main`, sometimes hangs under `-race`. It hung during the verification of FX-001, FX-003 and FX-017; the retries passed.
- `sindri fix verify --all` refreshed the evidence of 10 finished repairs after FX-017, and of FX-009, FX-017, WU-002 and WU-003 after FX-010.
- In the first round the T014 ClickHouse store tests from `main` passed against the migrated local schema on `127.0.0.1:18199`.
- Not verified: a real cluster, kube-state-metrics itself and OpenShift admission. GitHub CI passed on `a8b92a5` and `ff7e74c`.
- The developer asked for these repairs in one intervention.
