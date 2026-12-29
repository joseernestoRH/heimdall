# T014 AC evidence (Application Performance Monitoring)

Branch `feat/t014-apm`. No AWS deploy. No merge. WU-001 (backend APM foundations and RED), WU-002 (console and trace correlation) and WU-003 (runtime, exceptions, databases and demos) are implemented. T014 still needs validation, review and delivery, so it is not accepted. Evidence below records only commands that ran, on 2026-12-28, on the uncommitted working tree.

## WU-001 commands

ClickHouse tests used a disposable local container (ClickHouse 26.8.77.10, loopback port 18199):

```text
HEIMDALL_CLICKHOUSE_HTTP=http://127.0.0.1:18199 HEIMDALL_REQUIRE_TELEMETRY_STORE=1 sindri wu verify WU-001
```

It ran `go build ./...`, `go vet ./...`, `go test ./...` and `go test -race ./...` in `backend/`. All passed. DynamoDB tests ran as part of the suite with their ephemeral containers.

Not run: GitHub CI, frontend checks, browser tests, load or latency measurements near the query limits.

`gofmt -l` still lists `inbound/http/ratelimit.go`, `domain/identity/identity.go` and `platform/otel/http.go`. They were not changed by this work.

## Acceptance scenarios (User Story 1)

| Scenario | Tests |
|---|---|
| 1 known traffic | `domain/apm/accumulator_test.go`, `inbound/http/apm_test.go` |
| 2 combined percentile, 3 different boundaries | `domain/apm/accumulator_test.go`, `domain/apm/histogram_test.go` |
| 4 empty window, 5 no new requests, 6 reset, 7 duplicates | `domain/apm/accumulator_test.go` |
| 8 inconsistent histogram | `domain/apm/accumulator_test.go`, `inbound/otlp/decode_test.go` |
| 9 telemetry from before | `usecases/apm_query_test.go`, `outbound/telemetry/store_integration_test.go` |
| 10 foreign service | `inbound/http/apm_test.go`, `usecases/apm_query_test.go` |
| 11 database secrets, 14 process command line | `domain/telemetry/sanitize_test.go`, `usecases/telemetry_ingest_test.go`, `inbound/otlp/http_test.go` |
| 12 idle series | `domain/telemetry/cardinality_test.go` |
| 13 old and stable names, 15 shared series, 17 restart and drop recovery | `domain/apm/accumulator_test.go` |
| 16 unidentified records | `usecases/apm_query_test.go`, `inbound/http/apm_test.go`, `outbound/repocontract/apm_store.go` |

The memory and ClickHouse adapters run the same contract, `outbound/repocontract/apm_store.go`.

## Independent review

A separate read-only review of the implementation, before this work unit was closed, confirmed defects that the first green test run had not caught:

- literals or passwords reaching storage through comments, bracket names, other comment styles and account statements;
- a request overcount for cumulative points whose start equals their time;
- query memory growing with the number of points;
- OTLP/JSON metric payloads that were accepted before now being rejected, and exemplar identifiers changing case;
- series identity varying between builds for array attributes, and adapters disagreeing on unit changes;
- ClickHouse rejecting a list of long service names.

They were fixed with regression tests. A second pass on those fixes found two more sanitizer leaks introduced by them, and minor parsing and ordering cases. Those were fixed with tests; that last set of fixes was not reviewed again.

The review found no cross-owner access and no SQL injection.

## WU-002 commands

| Command | Where | Result |
|---|---|---|
| `go vet ./...`, `go test -race -count=1 ./...` with the disposable ClickHouse above | `backend/` | passed |
| `npm run lint`, `npm run typecheck`, `npm test` (149 tests) | `frontend/` | passed |
| `npm run build`, `npm run check:bundle` | `frontend/` | passed |
| `npm run e2e` (16 journeys, in-memory local stack) | `frontend/` | passed |
| `sindri wu verify WU-002` (console checks) | repository | passed |

The console tests and E2E log a hydration warning from the theme button in `AppShell.tsx`, which this work did not change.

Not run: GitHub CI, a browser run against ClickHouse, load or latency measurements.

## Acceptance scenarios (User Story 2)

| Scenario | Tests |
|---|---|
| 1 inventory with RED or unknown | `features/apm/ApmPage.test.tsx`, `e2e/apm.spec.ts` |
| 6 unidentified count on the inventory | `features/apm/ApmPage.test.tsx`, `e2e/apm.spec.ts` |
| 2 endpoint to spans | `features/apm/ServiceDetail.test.tsx`, `e2e/apm.spec.ts`, `inbound/http/apm_test.go` |
| 3 no stored trace | `features/apm/ServiceDetail.test.tsx`, `e2e/apm.spec.ts` |
| 4 old window, endpoint or owner | `features/apm/ServiceDetail.test.tsx`, `features/apm/ApmPage.test.tsx` |
| 5 failed or rejected query | `features/apm/ServiceDetail.test.tsx`, `features/apm/ApmPage.test.tsx` |

## WU-002 independent review

A read-only adversarial review found four major and four minor defects and no cross-owner access or injection:

- charts dropped the lower-bound and partial marks;
- failed refreshes were silent on the endpoint and sample panels;
- sampling a rare endpoint of a busy service was refused as too broad;
- no test would have failed if the service page showed stale data;
- span indentation could suggest the wrong parent;
- an endpoint without a method selected every method;
- span names were unbounded in responses;
- an end time past the storable range failed the whole batch on ClickHouse.

All eight were fixed with tests. The fixes were not reviewed again.

## Console limits

- The sample scan limit counts the selected spans; the 5 s deadline bounds the rest of the scan. A service-wide selection over 500,000 server spans is refused.
- A trace shows at most 1,000 spans and says when more exist.

## WU-003 commands

| Command | Where | Result |
|---|---|---|
| `go vet ./...`, `go test -race ./...` with the disposable ClickHouse above | `backend/` | passed |
| `go vet ./...`, `go test -race ./...` | `infrastructure/local/telemetry/apm-go/` | passed |
| `mvn -q -B package` (one test), inside the image build | `infrastructure/local/telemetry/apm-java/` | passed |
| `npm run typecheck`, `npm test` (156 tests), `npm run lint` | `frontend/` | passed |
| `npm run build`, `npm run check:bundle` | `frontend/` | passed |
| `npx playwright test --project=e2e` (17 journeys, in-memory local stack) | `frontend/` | passed |
| `./infrastructure/local/demo/apm-demo.sh` | repository | passed |

Not run: GitHub CI, the demo against ClickHouse, load or latency measurements.

A first E2E run without `--project=e2e` also ran the screenshot project (28 passed, 11 Demo Lab tests skipped) and rewrote the T009 screenshots. Those files were restored.

## Acceptance scenarios (User Story 3)

| Scenario | Tests |
|---|---|
| 1 Java and Go services, RED and runtime for the owner only | `apm-demo.sh` (gated, needs Docker), `inbound/http/apm_test.go`; `apm-java` and `apm-go` tests and `e2e/apm.spec.ts` cover parts only |
| 2 exception type, sanitized message, stack and trace | `domain/telemetry/sanitize_test.go`, `inbound/otlp/decode_test.go`, `inbound/http/apm_test.go`, `features/apm/Views.test.tsx`, `apm-demo.sh` |
| 3 slow database call with sanitized statement | `domain/apm/views_test.go`, `inbound/http/apm_test.go`, `features/apm/Views.test.tsx`, `apm-demo.sh` |
| 4 no runtime metrics shows unknown | `features/apm/Views.test.tsx`, `e2e/apm.spec.ts` |

Exception budgets: `usecases/telemetry_ingest_test.go` checks that exception data over the batch budget is dropped and the batch is accepted. `inbound/http/apm_test.go` checks that the T013 trace and signals queries return no exception data.

## Demo run

Demo versions: Spring Boot 4.2.1, OpenTelemetry Java agent 2.34.0 (checksum pinned in the Dockerfile), OpenTelemetry Go 1.48.0 with contrib 0.73.0.

Observed for 60 s of synthetic traffic (`/ok`, `/pay`, `/fail`):

| | `apm-java` | `apm-go` |
|---|---|---|
| Requests, error ratio | 55, 0.327 | 55, 0.327 |
| p95 | 0.46 s | 0.23 s |
| Runtime series | 36 (`jvm.*`) | 8 (`go.*`) |
| Exception | `java.lang.IllegalStateException`, `synthetic card ? declined for ?`, 47 stack lines | `*errors.errorString`, `synthetic card ? declined`, 23 stack lines |
| Slowest statement | `... WHERE customer = ? AND SLOW(?) = ?`, 0.29 s | `... WHERE customer = ? AND total > ?`, 0.20 s |

Both services returned 404 to another owner. Only `127.0.0.1:18090` (query API forwarder) was published; no OTLP port was. On a first run, the Java agent log showed no export error, so its payloads fit the default limits, and no stored attribute held a process command line. `process.executable.path` and `process.pid` are stored, as in T013.

## WU-003 independent review

A read-only adversarial review found one high, three medium and three low issues, and no cross-owner access or injection:

- error bodies wrapped in quotes leaked names and addresses through the exception message;
- some unquoted secrets and object dumps survived;
- runtime minimum, maximum and delta values came from sampled points;
- `process.runtime` series could not be told apart;
- repeated events counted one span several times;
- generated Java frames, some Go frames and long stacks were lost;
- the group limit kept whichever groups arrived first.

All were fixed with tests. The fixes were not reviewed again.


## Repairs after the SDD review

The review rejected the first delivery candidate (`specs/014-t014-application-performance-monitoring/review.md`). These commands ran on the repaired, uncommitted working tree on 2026-12-28:

| Command | Where | Result |
|---|---|---|
| `sindri fix verify` per repair, with the disposable ClickHouse above | repository | passed |
| `npm test` (160 tests) | `frontend/` | passed |
| `npx playwright test --project=e2e` (17 journeys, in-memory local stack) | `frontend/` | passed |
| `./infrastructure/local/demo/apm-demo.sh` | repository | passed |

In the demo each service showed 58 requests, error ratio 0.328 and 404 to another owner; p95 was 0.46 s (`apm-java`) and 0.23 s (`apm-go`). Runtime series, exception stacks and sanitized statements matched the run above.

Decoding cost of 4 MiB metric requests, measured once, against `main`: a batch refused for too many records allocates 267 MiB in JSON (272 on `main`) and 340 MiB in protobuf (1,133 on `main`). A batch with about 300,000 distinct resource attribute keys still allocates 715 MiB (188 on `main`).

Not run: GitHub CI, the demo against ClickHouse, load or latency measurements.

## Amendment traceability

FX-003 and FX-007 are `scope_change` records. Their original class and history stay in `repairs.json`. The approved amendment put both findings in WU-004, which was approved on 2026-12-29. The findings are resolved by that unit. They are not deferred as unfinished work.

| Finding | Work unit | Criteria | Code | Tests run on 2026-12-29 |
|---|---|---|---|---|
| FX-003 / F-003 | WU-004 | US1.16, US2.6, FR-016 | `CountUnidentified` in the memory and ClickHouse stores; `APMQuery.Services`; HTTP `unidentifiedRecords`; OpenAPI `ApmServices`; console inventory | `repocontract/apm_store.go` on memory and ClickHouse; `apm_query_test.go` `TestAPMQueryCountsUnidentifiedRecordsWithoutChangingRED`; `apm_test.go` `TestAPMServicesCountUnidentifiedRecords`; `ApmPage.test.tsx` (10 tests); `e2e/apm.spec.ts` |
| FX-007 / F-007 | WU-004 | US1.6, US1.15, US1.17, FR-006 | `accumulator.go` drop rule: same-start drop adds no requests, marks that interval `ambiguous_series`, recovers from the lower value, and ignores a drop that ends at or before `from` | `accumulator_test.go` `TestAccumulatorCumulativeResetAddsNothingNegativeOrTwice`, `TestAccumulatorInterleavedReplicasNeverOvercount`, `TestAccumulatorDropBeforeWindowKeepsLaterIncrease`, `TestAccumulatorDropIntervalIsUnknownAndLaterIncreaseRecovers`, `TestAccumulatorDropWithoutRecoveryIsUnknown`, `TestAccumulatorBucketDropKeepsRequestsAndUnknownLatency` |

Those commands passed: domain accumulator tests, the query test, the HTTP test, both store contracts, and the console test file. They were run again on 2026-12-29 and passed: `go test` for the accumulator, the unidentified query test, the unidentified HTTP test, the memory APM store, the ClickHouse APM contract on loopback port 18199, the OpenAPI contract, `ApmPage.test.tsx` (10 tests), and `npx playwright test --project=e2e` (17 journeys).

`sindri fix defer FX-003` and `sindri fix defer FX-007` then archived the original `scope_change` records. Both findings are resolved by approved WU-004. The deferral records that resolution. It does not postpone their implementation. `repairs.json` keeps the original class and history: recorded as `scope_change`, then deferred. Repair cycles stay at 0.

## ClickHouse inventory measurement

The earlier pre-repair fixture returned 503 for the whole inventory at about 2 million rows. On 2026-12-29 the same procedure ran against the disposable ClickHouse on `127.0.0.1:18199`, not the comparison store on 18123.

The container was limited to 2 CPUs. Memory was first capped at 2 GiB. The container already used about 977 MiB, so the cap was raised to 3 GiB before the insert. After the query it used 1.055 GiB of 3 GiB.

The fixture owner received 2,000,100 histogram rows for service `a-noisy` with 20,001 series, plus 9,900 rows across 99 quiet services. The store then held 2,010,000 rows for that owner, 100 services, and 20,001 series on `a-noisy`.

`APMQuery.Services` used the existing 5 s query deadline. The call finished in 1.09 s and returned 100 services: the 99 quiet services with request counts, and `a-noisy` unknown with `query_too_broad`. The page was not refused. `unidentifiedRecords` was 0 for that owner.

This measures inventory under a service over the series limit. ClickHouse latency near the 500,000 point limit remains unmeasured.

## Working tree inspection

After the earlier rsync incident, on 2026-12-29:

```text
git status --short --untracked-files=all
git diff --stat
git diff --name-status main
```

Branch `feat/t014-apm`. `HEAD` and `main` are both `05b1731`. The tree has 37 modified tracked files and 93 untracked files. Untracked paths are under `backend/`, `frontend/`, `docs/`, `specs/`, `infrastructure/`, `.cursor/` and `.sindri/`. No file outside the project, no personal data and no new credential were found. No file was deleted. Playwright started `next dev`, which appended an upgrade block to `frontend/AGENTS.md`. That file was restored to the tracked content.

## WU-004 commands

These commands ran on 2026-12-28 on the uncommitted working tree. ClickHouse checks used the disposable container on loopback port 18199, not the comparison store on 18123.

| Command | Where | Result |
|---|---|---|
| `gofmt -l` on the WU-004 Go files | `backend/` | no files listed |
| `go build ./...`, `go vet ./...` | `backend/` | passed |
| `go test ./... -count=1` and `go test -race ./... -count=1` with `HEIMDALL_CLICKHOUSE_HTTP=http://127.0.0.1:18199` and `HEIMDALL_REQUIRE_TELEMETRY_STORE=1` | `backend/` | passed |
| `npm run typecheck`, `npm run lint`, `npm test` (161 tests) | `frontend/` | passed |
| `npx playwright test --project=e2e` (17 journeys, in-memory local stack) | `frontend/` | passed |
| `sindri wu verify WU-004` with the disposable ClickHouse above | repository | passed (`WU-004: checks PASSED`) |

The amended US1.15 case expects 100 requests, partial, with `ambiguous_series`. A drop that ends before the window leaves the later increase at 30 and `ok`. A drop inside the window with a later increase is partial 30: the first chart step stays `ok` and the drop step is partial. A drop with no later increase is unknown with `ambiguous_series`. A bucket drop keeps 2 requests and makes p95 unknown with `incompatible_buckets`.

The memory and ClickHouse contract both count unidentified records for one owner and window, ignore a long identified name, and reject an empty owner. The HTTP test keeps the identified RED rate unchanged and returns `unidentifiedRecords` 0 to the other owner. The console test shows `3 unidentified records` and does not say that no telemetry arrived. The e2e journey shows `2 unidentified records`.

`sindri validate` then ran `npm run build` and the module checks above. Those commands passed. That earlier validation failed because FX-003 and FX-007 were still open.

On 2026-12-29, after those records were deferred as resolved by WU-004, `sindri wu verify` passed for WU-001, WU-002, WU-003 and WU-004. `sindri validate` then passed: build, lint, typecheck and tests. `validation.md` records PASSED. The acceptance scenario map still has four amendment scenarios pending and unreviewed. T014 remains implemented and not accepted.

Not run in this unit: GitHub CI and the demo script. ClickHouse inventory at about 2 million rows was measured; latency near the 500,000 point limit was not.

## Repair of F-023

On 2026-12-29, `TestAccumulatorDropThenEqualCountStaysUnknown` failed before the accumulator change: the window was `partial 0 ambiguous_series`. After the change, `go test ./internal/domain/apm/ -count=1` passed. A same-start drop followed by the same count is unknown with `ambiguous_series`. A verified idle series still has rate 0. `sindri fix verify FX-022` passed. F-026 stays deferred: the concurrent series-list race was not reproduced.

## Repair of F-024

On 2026-12-29, `TestAccumulatorChartRatesFollowTheAccumulationInterval` failed before the chart change: one cumulative sample in a 60 s window produced 2 steps. After the change, `go test ./internal/domain/apm/ -count=1` passed. One cumulative point of 300 requests over 60 s yields one chart step at 5 req/s. One 6 minute delta of 360 requests yields one chart step at 1 req/s. A single delta with no start and no earlier point leaves the chart rate unknown and the summary at 5 req/s. A verified idle series remains rate 0, and an empty window remains unknown. `sindri fix verify FX-023` passed.

## Repair of F-025

On 2026-12-29, `docs/operations/known-limitations.md` was updated to say that the 20,000 series limit applies to each service. `/services` marks only that service unknown. A service query over the limit is refused. A selection over 500,000 points is still refused.

## Delivery verification on 2026-12-29

These commands ran on the uncommitted `feat/t014-apm` tree. ClickHouse checks used the disposable container on `127.0.0.1:18199`, not the comparison store on `18123`.

Scenario relevance:

| Scenario | Assertions observed on 2026-12-29 |
|---|---|
| US1.15 | `TestAccumulatorInterleavedReplicasNeverOvercount` expects 100 requests, partial, `ambiguous_series`. `TestAccumulatorDropIntervalIsUnknownAndLaterIncreaseRecovers` expects partial 30 with `ambiguous_series`, and the later increase counts from the lower value. `TestAccumulatorDropWithoutRecoveryIsUnknown` expects unknown `ambiguous_series`. `TestAccumulatorDropThenEqualCountStaysUnknown` keeps a later equal count unknown with `ambiguous_series`. |
| US1.16 | `TestAPMStoreContract/unidentified_records` and `TestClickHouseAPMStoreContract/unidentified_records` count 3 records for the owner and window, list only the identified service, and return 1 for the other owner. `TestAPMQueryCountsUnidentifiedRecordsWithoutChangingRED` returns `unidentifiedRecords` 2 and keeps the identified request count. `TestAPMServicesCountUnidentifiedRecords` returns 1 and keeps the identified rate; the other owner receives 0. |
| US1.17 | `TestAccumulatorCumulativeResetAddsNothingNegativeOrTwice` expects 42 requests after a new start time. The US1.15 tests cover the same-start drop. `TestAccumulatorDropBeforeWindowKeepsLaterIncrease` expects 30 and `ok`. `TestAccumulatorDropIntervalIsUnknownAndLaterIncreaseRecovers` expects the later increase to count from the lower value. |
| US2.6 | `ApmPage.test.tsx` shows `3 unidentified records` and does not say that no telemetry arrived. The e2e journey shows `2 unidentified records`. |

| Command | Result |
|---|---|
| Targeted US1.15, US1.16, US1.17 and US2.6 tests above | passed |
| `npx playwright test --project=e2e` | 17 passed |
| `./infrastructure/local/demo/apm-demo.sh` | passed; `apm-java` and `apm-go` each 55 requests, error ratio 0.327, 404 for another owner |
| `go test ./... -count=1` and `go test -race ./... -count=1` with ClickHouse on `18199` | passed after the disposable table was truncated; earlier uncached runs failed while that table held 3,057,026 rows and the TTL alter exceeded the store timeout |
| `npm run lint`, `npm run typecheck`, `npm test` (161 tests), `npm run build`, `npm run check:bundle` | passed |

A first uncached `go test ./... -count=1` failed `TestClickHouseTTLMatchesConfiguredRetentionWindow` and `TestClickHouseExpireRemovesOldRecordsAndKeepsInWindow` with a ClickHouse deadline. A concurrent `go test -race ./... -count=1` failed `TestConnectRevokeUnregisters` after the 10 minute package timeout. Those commands passed on the later quiet re-run. GitHub CI was not run. T014 remains implemented and not accepted.

## Repair of F-027 and F-028

On 2026-12-29, delivery preparation found two chart regressions left by the F-024 repair. Both new tests failed before the change.

- F-027: `TestAccumulatorDeltaSeriesWithoutStartKeepsChartRates` failed with every chart step unknown (`missing_baseline`). The interval of a delta series without start times is now decided when the series is complete. Ten points 60 s apart give ten steps at 10 req/s. A lone point with no interval stays unknown on the chart. `sindri fix verify FX-026` passed.
- F-028: `TestAccumulatorUncountedFirstPointKeepsChartSteps` failed with 1 step instead of 60. The time since the start of a cumulative stream now widens the chart only when its first point is counted from zero.

`go test ./internal/domain/apm -count=1` passed. `npx playwright test --project=e2e` passed 17 journeys. `./infrastructure/local/demo/apm-demo.sh` passed with 58 requests and error ratio 0.328 for each service, and 404 for another owner.

Delivery is on hold. The installed Sindri (`1741bc8`) marks the evidence of a finished repair stale when a later change touches one of its files, and offers no way to verify it again without recording a failure or a recurrence. No finished repair was reopened for that purpose.

## Consolidated repair of F-029 to F-032

On 2026-12-29 the developer authorized one consolidated repair of the accumulator and asked to stop further review cycles. Sindri runs one repair at a time and each verification runs the whole suite, so F-029, F-030, F-031 and F-032 share repair FX-028. The spec, plan and API contract were not changed. ADR-0015 records the revised chart rule.

What the analysis of the accumulator found and changed:

- The time since a cumulative start was treated as the export interval (F-029). The interval is now measured once per producer, and that time is only a fallback.
- An endpoint filter hid the sibling series that show the interval. They now inform the interval without being counted.
- Gaps between sparse deltas with start times were treated as export intervals. Only their own duration is used now.
- The list of observed intervals grew with the number of points. It is now bounded per producer.
- A producer seen only in the lookback could widen the chart when its series carried no latest time.
- Lookback deltas were ignored for intervals and overlaps (F-031, F-032).
- An ambiguous delta made later idle points of other series unknown, depending on series order, and a conflicting cumulative duplicate did not affect later idle points of its own stream. Doubt now stays within its stream.
- Duplicates that differed only in state gave a result that depended on order.
- `rpc.status_code`, the stable gRPC key in semconv v1.45.0, was ignored (F-030).

Coverage in `accumulator_test.go` and `red_test.go`:

| Property | Tests |
|---|---|
| Conservation of requests; chart agrees with summary | `TestAccumulatorProperties` (300 seeded cases), `checkChart` in every table |
| Independence between series of one producer | `TestAccumulatorProperties`, `TestAccumulatorDoubtStaysInItsSeries`, `TestAccumulatorIdleAfterConflictInTheSameStreamIsUnknown` |
| Cumulative start versus export interval; late series | `TestAccumulatorSeparatesCumulativeStartFromExportInterval`, `TestAccumulatorLateSeriesProperty` (200 seeded cases), `TestAccumulatorEndpointChartUsesItsProducerInterval`, `TestAccumulatorExportIntervalAcrossProducersAndDeltas` |
| Overlaps and window bounds | `TestAccumulatorWindowBoundsAndOverlaps`, `TestAccumulatorDuplicatesDifferingInStateDoNotDependOnOrder` |
| Restarts, drops, equal values, missing data | `TestAccumulatorRestartsDropsAndMissingData` |
| gRPC classification | `TestClassifyGRPCStatusUnderEveryKey`, `TestClassifyGRPCPrefersTheNewestKey`, `TestAccumulatorCountsStableGRPCErrors` |

Before the change, 12 of the new top-level tests failed. After it, `go test ./internal/domain/apm -count=1` and the `APM` tests of `usecases`, `inbound/http` and `outbound/memory` passed. This section was written before the full suite ran, because editing it later would invalidate the repair evidence. The outcome is in `specs/014-t014-application-performance-monitoring/review.md` and in the pull request.

## Final closure on 2026-12-29

The [independent technical review](https://github.com/joseernestoRH/heimdall/pull/41#pullrequestreview-6545234406) of PR #41 approved the code at `60853e1`. All four GitHub Actions workflows passed on that commit, including Playwright E2E.

- HTTP evidence (F-033, FX-029): `TestAPMRoutesReturnRED` now also asserts p95 = 0.5 + 0.5 × 5/15 s and p99 = 1 s with `atLeast`, within 1e-9. `go test ./internal/adapters/inbound/http -run TestAPMRoutesReturnRED -count=1` passed. The same test failed when a temporary `go test -overlay` copy of `apm.go` returned p50 as p95. No production code changed.
- `./infrastructure/local/demo/apm-demo.sh` ran on the production code of `60853e1` and exited 0. The demo was then stopped.

```text
sending traffic for about 60 s
ok   services: ['apm-go', 'apm-java']
     apm-java requests=55 errorRatio=0.32727272727272727 p95=0.4618055555555556
ok   apm-java RED has requests and errors
ok   apm-java runtime: 36 series, ['jvm.class.count', 'jvm.class.loaded', 'jvm.class.unloaded', 'jvm.cpu.count', 'jvm.cpu.recent_utilization', 'jvm.cpu.time']
     apm-java exception type='java.lang.IllegalStateException' message='synthetic card ? declined for ?' stackLines=47
ok   apm-java exception has a stack and a trace
ok   apm-java exceptions show no literal
     apm-java database system='h2' statement='SELECT id FROM orders WHERE customer = ? AND SLOW(?) = ?' calls=18 max=0.278270958
ok   apm-java slow statement
ok   apm-java statements show no literal
ok   apm-java slowest database trace resolves
ok   apm-java is not found for another owner
     apm-go requests=55 errorRatio=0.32727272727272727 p95=0.22708333333333333
ok   apm-go RED has requests and errors
ok   apm-go runtime: 8 series, ['go.config.gogc', 'go.goroutine.count', 'go.memory.allocated', 'go.memory.allocations', 'go.memory.gc.goal', 'go.memory.used']
     apm-go exception type='*errors.errorString' message='synthetic card ? declined' stackLines=23
ok   apm-go exception has a stack and a trace
ok   apm-go exceptions show no literal
     apm-go database system='postgresql' statement='SELECT id FROM orders WHERE customer = ? AND total > ?' calls=18 max=0.20135325
ok   apm-go slow statement
ok   apm-go statements show no literal
ok   apm-go slowest database trace resolves
ok   apm-go is not found for another owner
```

The hold described under "Repair of F-027 and F-028" is lifted by SS-012, which refreshes the evidence of finished repairs. The gate results are in `specs/014-t014-application-performance-monitoring/delivery.md`.
