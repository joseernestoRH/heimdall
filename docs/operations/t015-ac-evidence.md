# T015 AC evidence (Infrastructure & Kubernetes Monitoring)

Branch `feat/t015-infra`. No deployment. No merge. T015 is not accepted.

## WU-001 commands

Run on 2026-12-29 on the uncommitted working tree, with a disposable local ClickHouse 26.8.77.10 on loopback port 18199.

```text
HEIMDALL_CLICKHOUSE_HTTP=http://127.0.0.1:18199 HEIMDALL_REQUIRE_TELEMETRY_STORE=1 sindri wu verify WU-001
```

It runs `go build ./...`, `go vet ./...`, `go test ./...` and `go test -race ./...` in `backend/`. On the first run the race step failed in `internal/adapters/inbound/grpcagent`, a package this work does not touch; the output of that failure was not kept. A rerun of `go test -race ./...` passed. The recorded result of the final verification is in `specs/015-t015-infrastructure-monitoring/evidence/WU-001.json`.

One ad hoc measurement, with a temporary test that was removed afterwards, read 500,000 points from ClickHouse in about 2.6 s.

Not run: GitHub CI and sustained load tests.

## Acceptance scenarios (User Story 1)

| Scenario | Tests |
|---|---|
| 1 container usage and limits | `domain/infra/metrics_test.go`, `usecases/infra_query_test.go`, `inbound/http/infra_test.go` |
| 2 host formulas, 11 missing limit, 14 unusable points | `domain/infra/metrics_test.go` |
| 3 workload, 5 recreated and replaced pods, 12 group limit | `domain/infra/aggregate_test.go`, `usecases/infra_query_test.go` |
| 4 restart | `domain/infra/identity_test.go`, `domain/infra/aggregate_test.go`, `inbound/http/infra_test.go` |
| 6 reset, 7 baseline and gaps | `domain/infra/counter_test.go` |
| 8 duplicates and order, 9 attribution | `domain/infra/property_test.go` |
| 10 stale | `domain/infra/metrics_test.go`, `domain/infra/aggregate_test.go`, `inbound/http/infra_test.go` |
| 13 unclassified | `domain/infra/identity_test.go`, `inbound/otlp/infra_decode_test.go` |
| 15 isolation | `inbound/http/infra_test.go`, `usecases/infra_query_test.go`, `outbound/memory/infra_store_test.go` |
| 16 budgets | `usecases/infra_ingest_test.go`, `domain/infra/budget_test.go` |
| 17 APM exclusion | `outbound/memory/infra_store_test.go`, `outbound/telemetry/infra_store_integration_test.go` |
| 18 rollback | `outbound/telemetry/infra_store_integration_test.go` |
| 19 scan limits, 20 concurrency and deadline | `usecases/infra_query_test.go` |
| 21 transports | `inbound/otlp/infra_ingest_test.go` |

## WU-002 commands

`infrastructure/collector/validate.sh` was run locally on 2026-12-29: the three profiles passed `otelcol-contrib validate`, kubeconform 0.6.7 accepted 22 objects for Kubernetes 1.31.0 in strict mode, and the real collector's output for the three fixtures matched the recordings. The Go checks are recorded in `specs/015-t015-infrastructure-monitoring/evidence/WU-002.json`.

Not run: kube-state-metrics itself, any cluster apply, OpenShift admission, GitHub CI.

## Acceptance scenarios (User Story 2)

| Scenario | Tests in `backend/internal/infraprofile` |
|---|---|
| 1 allowlist and limits, 5 transport, 7 OpenShift | `profile_test.go` |
| 2 default permissions, 3 forbidden access, 4 pod security, 6 mutations | `manifest_test.go` |
| 8 no cluster dependency | `boundary_test.go`, `application/arch_test.go` |
| 9 recorded output | `fixture_test.go` |

## WU-003 commands

Run locally on 2026-12-29 on the uncommitted working tree.

- `./infrastructure/local/demo/infra-demo.sh` passed its 13 checks twice with the real collector. In the second run the constrained workload used 0.505 of 0.5 cores and 67 % of 128 MiB. The workload `web` showed a limit of 1.5 cores because the replaced pod still counted within the 2 minute presence horizon.
- `go test -race -count=1 ./internal/infraprofile` in `backend/` and `go test -race -count=1 ./...` in `infrastructure/local/telemetry/infra-fixture` passed.
- `npm run e2e` in `frontend/` passed 21 tests, 4 of them in `e2e/infra.spec.ts`. `sindri wu verify WU-003` covers build, lint, typecheck and unit tests; its result is in `specs/015-t015-infrastructure-monitoring/evidence/WU-003.json`.
- The pages were browsed against the running demo: [inventory](../screenshots/t015/inventory.png), [workload](../screenshots/t015/workload.png), [stale](../screenshots/t015/stale.png).

Not run: GitHub CI, the `demo-lab` Playwright project, browsers other than Chromium.

## Acceptance scenarios (User Story 3)

| Scenario | Tests |
|---|---|
| 1 inventory | `InfraPage.test.tsx`, `e2e/infra.spec.ts` |
| 2 workload detail, 3 data states and gaps, 4 lifecycle marks | `ResourceDetail.test.tsx`, `format.test.ts`, `e2e/infra.spec.ts` |
| 5 slow responses | `InfraPage.test.tsx`, `ResourceDetail.test.tsx` |
| 6 empty, failure and 7 days | `InfraPage.test.tsx`, `ResourceDetail.test.tsx`, `e2e/infra.spec.ts` |
| 7 fixture scenario | `infra-fixture/main_test.go` |
| 8 demo definition | `infraprofile/demo_test.go` |

## Repairs after review

Run on 2026-12-29 on the uncommitted working tree. Details are in `specs/015-t015-infrastructure-monitoring/review.md`.

| Repair | Change | Tests |
|---|---|---|
| FX-001 | Group CPU notices a member that stopped reporting | `TestGroupMemberThatStopsReportingUsage`, `TestContainerThatStopsReportingUsage`, `TestGroupToleratesSkewAndReplacement` |
| FX-002 | Time of a stale derived value | `TestStaleDerivedKeepsStaleTime` |
| FX-003 | Restart increase over all instances | `TestRestartIncreaseAcrossInstances` |
| FX-004 | No invented 0 for a stale group rate | `TestStaleGroupRateWithoutMembers` |
| FX-005 | Reason for invalid dimensions | `TestInvalidDimensions` |
| FX-006 | Unreported iowait and steal | `TestUnreportedCPUStates` |
| FX-007 | No ratio when a pod lacks container records | `TestGroupRatioNeedsEveryPodInLimit` |
| FX-008 | Stale zero limits and gaps | `TestLimitGapsAndStaleZero`, `TestGroupLimitGapsAndStaleZero` |
| FX-009 | Missing assertions | `TestContainerRestartSeenFromPod`, `TestHostRemainingFormulas`, `TestCPUBudget`, `TestBreakdownCap`, `TestInfraQueryTruncatesEvents` |

- The regression tests of FX-001 to FX-008 failed before their repair. `sindri fix verify` passed for each of the nine repairs.
- `TestConnectRevokeUnregisters` in `internal/adapters/inbound/grpcagent`, unchanged from `main`, sometimes hangs under `-race`. It hung during FX-001 and FX-003 and passed on retry.
- `sindri validate` passed and all 38 scenarios are `passed`.
- `npm run e2e -- e2e/infra.spec.ts` passed 4 tests.
- `./infrastructure/local/demo/infra-demo.sh` passed its 13 checks. The constrained workload used 0.513 of 0.5 cores and 68 % of 128 MiB. `web` kept an `ok` utilization across the replacement.

## Repairs after the independent review

Run on 2026-12-29 after the [review of `a8b92a5`](https://github.com/joseernestoRH/heimdall/pull/42#pullrequestreview-6552575748). The regression tests failed before the change.

| Repair | Change | Tests |
|---|---|---|
| FX-017 | Workload fallback per pod instance and metric | `TestWorkloadFallbackPerPod`, `TestWorkloadMixedSourcesKeepCoverageRules` |
| FX-017 | Deterministic handling of temporality conflicts | `TestDuplicatesWithDifferentTemporality`, `TestNoRateAcrossTemporalityChange`, `TestPropertyTemporalityOrder` |
| FX-017 (F-010) | Indexed members and cancellation during evaluation | `TestEvaluationStopsWhenCancelled`, `TestInfraQueryCancelledComputationReturnsNothing`, `BenchmarkWorkloadNearLimit` |
| FX-017 (F-015) | Stale rate of a pod summed from containers | `TestStaleFoldedRate` |
| FX-012 (F-012) | Empty lifecycle state speaks of observed events | `ResourceDetail.test.tsx` |

- `go test -run XXX -bench BenchmarkWorkloadNearLimit ./internal/domain/infra` evaluates 2,000 pods with 20,000 series and 500,000 points over 120 steps. On an Apple M4 Pro one evaluation took about 0.35 s, against about 1.9 s with the previous code on the same input.
- With a temporary test on that input, evaluation returned the deadline error within 2 ms of deadlines between 5 and 200 ms.

## Repair after the targeted re-review

Run on 2026-12-29 after the [re-review of `ff7e74c`](https://github.com/joseernestoRH/heimdall/pull/42#pullrequestreview-6552886415). FX-017 had left the main evaluation in `InfraQuery.Detail` without the query context.

| Repair | Change | Tests |
|---|---|---|
| FX-010 (F-010) | The main detail evaluation receives the query context and returns its cancellation error | `TestInfraDetailEvaluationObservesContext` |

- The test cancels the request once it observes the main detail evaluation running, and requires `context.Canceled`, an empty result and no listing of children afterwards. It failed before the change and passes after it.
