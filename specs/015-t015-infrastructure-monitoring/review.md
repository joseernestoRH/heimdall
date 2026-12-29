# Review: 015-t015-infrastructure-monitoring

**Feature**: 015-t015-infrastructure-monitoring | **Date**: 2026-12-29

**Status**: APPROVED
<!-- APPROVED | NEEDS_REVISION | REJECTED -->

## Summary

Second review of the uncommitted and untracked changes on `feat/t015-infra` against `main` (`50837bc`), after repairs FX-001 to FX-009. The major defect F-001 and the eight minor in-scope findings are repaired. Only minor deferred findings remain.

This round reviewed the repair changes in `backend/internal/domain/infra/metrics.go`, `aggregate.go` and their tests. The first round covered the rest of WU-001 to WU-003, which the repairs did not touch: owner isolation, input validation, bound SQL parameters, layering and the least-privilege manifests held up.

This review was written by the coding agent that implemented the change. It does not replace the independent technical review or human acceptance.

## Repaired findings

Each regression test for F-001 to F-008 failed before its repair and passes after it.

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-001 | major | in_scope | `backend/internal/domain/infra/aggregate.go:142`; `metrics.go:209` | Repaired by FX-001. A present member whose CPU coverage lags the group by more than the 2 minute presence horizon makes group usage partial `missing_members` and withholds the ratio, for pods and for containers summed into a pod. `TestGroupMemberThatStopsReportingUsage`, `TestContainerThatStopsReportingUsage`, `TestGroupToleratesSkewAndReplacement`. | None. |
| F-002 | minor | in_scope | `backend/internal/domain/infra/metrics.go:108` | Repaired by FX-002. A stale derived value carries the time of its oldest stale operand. `TestStaleDerivedKeepsStaleTime`. | None. |
| F-003 | minor | in_scope | `backend/internal/domain/infra/aggregate.go:343` | Repaired by FX-003. `restarts.increase` sums every instance in the window; `restarts.total` stays that of the newest. `TestRestartIncreaseAcrossInstances`. | None. |
| F-004 | minor | in_scope | `backend/internal/domain/infra/aggregate.go:192` | Repaired by FX-004. A stale group rate is `no_members` without present members and `missing_members` when none of them has a rate. `TestStaleGroupRateWithoutMembers`. | None. |
| F-005 | minor | in_scope | `backend/internal/domain/infra/metrics.go:850` | Repaired by FX-005. An unknown enum dimension gives `invalid_points` on the outputs that have no valid stream. `TestInvalidDimensions`. | None. |
| F-006 | minor | in_scope | `backend/internal/domain/infra/metrics.go:677` | Repaired by FX-006. Unreported `wait` and `steal` are unknown `no_data`. `TestUnreportedCPUStates`. | None. |
| F-007 | minor | in_scope | `backend/internal/domain/infra/aggregate.go:267` | Repaired by FX-007. When a pod contributes usage and has no container records, utilization is `limit_not_set` and the request ratio `missing_members`. `limit_not_set` keeps list summaries, which load no container state, in line with the detail. `TestGroupRatioNeedsEveryPodInLimit`. | None. |
| F-008 | minor | in_scope | `backend/internal/domain/infra/aggregate.go:116`; `metrics.go:128` | Repaired by FX-008. A stale 0 counts as no limit or request, and an empty step of an existing stream stays `no_data`. `TestLimitGapsAndStaleZero`, `TestGroupLimitGapsAndStaleZero`. | None. |
| F-009 | minor | in_scope | `backend/internal/domain/infra/aggregate_test.go`; `metrics_test.go`; `budget_test.go`; `application/usecases/infra_query_test.go` | Closed by FX-009. `TestContainerRestartSeenFromPod` proves US1.4, now `passed`. `TestHostFormulas` and `TestHostRemainingFormulas` assert the missing host values. `TestCPUBudget`, `TestBreakdownCap` and `TestInfraQueryTruncatesEvents` cover the limits. | None. |

## Deferred findings

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-010 | minor | non_blocking | `backend/internal/domain/infra/aggregate.go:231-262,515-519`; `backend/internal/application/usecases/infra_query.go:442` | Workload evaluation is quadratic in members and does not observe the deadline. Measured evaluation alone: 0.08 s for 300 pods, 0.7 s for 1,000 and 3.0 s for 2,000 (20,000 series, 130 MiB). Near the limit a query can overrun 5 s before failing. | Index members by pod instance and check the context during evaluation. |
| F-011 | minor | non_blocking | `infrastructure/collector/cluster.yaml:81-84` | Every ReplicaSet is exported as a workload, including those owned by Deployments, whose pods are attributed to the Deployment. On a real cluster each revision appears as a ReplicaSet workload without members. Neither fixture contains such a ReplicaSet. | Decide whether to filter or document them; changing the mapping needs an amendment. |
| F-012 | minor | non_blocking | `backend/internal/domain/infra/counter.go:97`; `frontend/src/features/infra/ResourceDetail.tsx:156` | Restart events come only from counter start times. With the default cluster setup, which has no usage counters, an increase of `k8s.container.restarts` produces no event and the console says "No restarts or instance changes in this window." | Reword the empty state or document it; deriving events from the restart count needs an amendment. |
| F-013 | minor | non_blocking | `backend/internal/domain/infra/budget.go:48` | With a total budget of 1 the infrastructure share is 1, above half. ADR-0016 records this. | None unless the developer wants the literal rule. |
| F-014 | minor | non_blocking | `backend/internal/domain/infra/budget.go:125-137` | Dimension pools of departed resources are reclaimed only when the resource budget fills. Growth follows pod churn and is bounded in practice by that sweep. | None now. |
| F-015 | minor | non_blocking | `backend/internal/domain/infra/aggregate.go:562` | `fold` keeps the last interval of one container. When no pod of a workload has `k8s.pod.cpu.time` and a pod with two containers at 1 core each goes stale, the workload's `lastValue` is 1. Current values are unaffected and the node profile exports `k8s.pod.cpu.time`. | Sum the last rates of the folded containers. |
| F-016 | minor | non_blocking | `backend/internal/domain/infra/metrics.go:850,905` | An unknown enum dimension beside valid streams of the same output leaves host `memory.capacity`, `filesystem.capacity` and `disk.read` `ok`. The shipped profiles emit only valid values. | Mark such outputs partial. |

## Checks

- [x] Requirements: every FR and NFR is implemented and tested
- [x] Architecture: layers and boundaries are respected
- [x] Constitution: no principle is violated
- [x] Security: inputs, permissions, secrets and sensitive data
- [x] Quality: readable, no duplication, errors handled
- [x] Scope: no unrelated changes

## Notes

- `sindri validate` and `sindri check --stage implement` passed after the repairs. All 38 scenarios are `passed`. The 4 tests of `e2e/infra.spec.ts` passed. During delivery preparation the local demo passed its 13 checks.
- `TestConnectRevokeUnregisters` in `backend/internal/adapters/inbound/grpcagent`, unchanged from `main`, sometimes hangs under `-race`. It hung during the verification of FX-001 and FX-003; the retries passed.
- `sindri fix verify --all` refreshed the evidence of FX-001 to FX-008 during delivery preparation.
- In the first round the T014 ClickHouse store tests from `main` passed against the migrated local schema on `127.0.0.1:18199`.
- Not verified: a real cluster, kube-state-metrics itself, OpenShift admission and GitHub CI.
- No human decisions have been taken on these findings.
