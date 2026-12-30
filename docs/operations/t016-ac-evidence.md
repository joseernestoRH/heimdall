# T016 AC evidence (Distributed Tracing and Service Maps)

Branch `feat/t016-tracing`. No deployment. No merge. T016 is not accepted.

## WU-001 commands

Run on 2026-12-29 and 2026-12-30 on the uncommitted working tree, with a disposable local ClickHouse 26.8.77.10 on loopback port 18199.

```text
HEIMDALL_CLICKHOUSE_HTTP=http://127.0.0.1:18199 HEIMDALL_REQUIRE_TELEMETRY_STORE=1 go test ./internal/adapters/outbound/memory ./internal/adapters/outbound/telemetry ./internal/application/usecases ./internal/adapters/inbound/http ./internal/adapters/inbound/otlp ./internal/domain/apm -count=1
```

Those packages passed, including `TestClickHouseAPMStoreContract` and `TestOTLPHTTPMultiServiceTraceKeepsParentLinks`.

```text
cd frontend && npm test -- src/features/apm/ApmPage.test.tsx src/features/apm/ServiceDetail.test.tsx src/features/apm/Views.test.tsx src/features/apm/TraceSearch.test.tsx src/features/apm/TraceWaterfall.test.tsx
cd frontend && npm run typecheck && npm run lint
```

The listed Vitest files passed. The full frontend suite passed 210 tests. Typecheck and lint passed.

One ad hoc measurement, with a temporary test that was removed afterwards, wrote 500,000 span rows for one owner on ClickHouse 18199. Search of that 1 h window returned 50 traces in 1.57 s. Detail of one two-span trace returned in 23 ms. Both stayed under the 5 s deadline, so the proposed limits were kept.

```text
HEIMDALL_CLICKHOUSE_HTTP=http://127.0.0.1:18199 HEIMDALL_REQUIRE_TELEMETRY_STORE=1 sindri wu verify WU-001
```

That command ran `go build ./...`, `go vet ./...`, `go test ./...` and `go test -race ./...` in `backend/` and reported `WU-001: checks PASSED`.

Focused Playwright and GitHub CI were not run in that Work Unit pass.

## Acceptance scenarios (User Story 1)

| Scenario | Tests |
|---|---|
| 1 parent links, depth and duration | `domain/apm/trace_test.go`, `inbound/otlp/http_test.go`, `TraceSearch.test.tsx` |
| 2 missing parent | `domain/apm/trace_test.go`, `TraceWaterfall.test.tsx` |
| 3 clock skew | `domain/apm/trace_test.go`, `TraceWaterfall.test.tsx` |
| 4 duplicate span ids | `domain/apm/trace_test.go`, `usecases/apm_query_test.go` |
| 5 cycle | `domain/apm/trace_test.go` |
| 6 truncated page and cursor | `usecases/apm_query_test.go` |
| 7 owner isolation and equal 404 | `inbound/http/apm_test.go`, `usecases/apm_query_test.go`, `repocontract/apm_store.go` |
| 8 search filters and paging | `usecases/apm_query_test.go` (`TestAPMQuerySearchFiltersAndPages` asserts service, namespace, environment, minimum duration and trace id) |
| 9 viewer read and ingest credential refused | `inbound/http/apm_test.go` (`TestAPMOIDCViewerCanSearchAndOpenTrace`; ingest credentials refused on search, detail and map) |

## WU-002 commands

Run on 2026-12-30 on the uncommitted working tree, with the same ClickHouse on 18199.

```text
go test ./internal/domain/apm ./internal/application/usecases ./internal/adapters/inbound/http -count=1
cd frontend && npm test && npm run typecheck && npm run lint && npm run build && npm run check:bundle
```

The domain, query and HTTP packages passed, including `TestAPMQueryMapUsesObservedParentsOnly`. The frontend suite passed 211 tests. Typecheck, lint, the production build and the bundle check passed. `@xyflow/react` is pinned at 13.1.0 (MIT).

One ad hoc measurement, with a temporary test that was removed afterwards, wrote 500,000 span rows of paired Java and Go spans. The map scan returned 2 nodes and 1 edge in 1.41 s, under the 5 s deadline, so the proposed 200 node and 500 edge limits were kept.

```text
HEIMDALL_CLICKHOUSE_HTTP=http://127.0.0.1:18199 HEIMDALL_REQUIRE_TELEMETRY_STORE=1 sindri wu verify WU-002
```

That command reported `WU-002: checks PASSED`. A previous run failed in `internal/adapters/inbound/grpcagent` `TestConnectRevokeUnregisters`, a package this work does not touch; a later rerun of that package passed.

Focused Playwright and GitHub CI were not run in that Work Unit pass.

## Acceptance scenarios (User Story 2)

| Scenario | Tests |
|---|---|
| 1 paired call counts once | `domain/apm/topology_test.go`, `usecases/apm_query_test.go` |
| 2 peer attributes create no edge | `domain/apm/topology_test.go`, `inbound/http/apm_test.go` |
| 3 one service, no edge | `domain/apm/topology_test.go` |
| 4 coverage unknown | `domain/apm/topology_test.go`, `ServiceMap.test.tsx` |
| 5 truncation | `domain/apm/topology_test.go` |
| 6 owner isolation | `usecases/apm_query_test.go`, `inbound/http/apm_test.go` |
| 7 console navigation | `ServiceMap.test.tsx` |

## WU-003 commands

Run on 2026-12-30 on the uncommitted working tree. The first `lab.sh start` timed out waiting for the cross-service trace: Java sent `traceparent`, and the Go producer ignored it because OpenTelemetry Go leaves the default propagator as a no-op. José approved adding `infrastructure/local/telemetry/apm-go/main.go` so the producer registers `propagation.TraceContext{}`.

```text
cd infrastructure/local/telemetry/apm-go && go test ./... -count=1
docker run --rm -v "$PWD/infrastructure/local/telemetry/apm-java:/src" -w /src maven:3.9.11-eclipse-temurin-21 mvn -q -B test
cd backend && go test ./internal/infraprofile -run TestUnifiedLab -count=1
./infrastructure/local/demo/apm-demo.sh
./infrastructure/local/demo/infra-demo.sh
./infrastructure/local/demo/lab.sh start
python3 -B infrastructure/local/demo/lab_check.py
./infrastructure/local/demo/lab.sh status
cd frontend && npm run e2e:unified
```

The Go producer tests, the Java producer tests, and `TestUnifiedLab` passed. The focused APM demo checks passed before and after the Go propagator change. The focused infrastructure demo checks passed. After the propagator change, `lab.sh start` returned `lab: ready at http://localhost:3000`. `lab_check.py` ran 12 tests and reported OK. `lab.sh status` reported `trace ok`. Playwright `e2e:unified` passed 2 tests, including the waterfall of both services, the Java-to-Go edge, and owner-b isolation.

```text
HEIMDALL_CLICKHOUSE_HTTP=http://127.0.0.1:18199 HEIMDALL_REQUIRE_TELEMETRY_STORE=1 sindri wu verify WU-003
```

That command reported `WU-003: checks PASSED`.

Not run: GitHub CI, `lab_check.py --lifecycle`, `lab_check.py --reset`.

## Acceptance scenarios (User Story 3)

| Scenario | Evidence |
|---|---|
| 1 Java-to-Go trace with a shared parent link | `lab_check.py` `test_apm_and_infrastructure` |
| 2 console waterfall shows both services | `frontend/e2e/unified-lab.spec.ts` |
| 3 map edge from Java to Go | `lab_check.py`, `frontend/e2e/unified-lab.spec.ts` |
| 4 owner-b isolation | `lab_check.py` `test_other_owner_sees_nothing`, `frontend/e2e/unified-lab.spec.ts` |
| 5 focused demos still pass | `apm-demo.sh`, `infra-demo.sh` |

## Repair evidence

Run on 2026-12-30 on the uncommitted working tree, after the review findings F-001 to F-004.

```text
cd frontend && npx playwright test --project=e2e e2e/apm.spec.ts
```

That command started the focused local stack and reported `3 passed (13.4s)`, including search, the waterfall, the service map and labelled incident navigation.

`TestAPMQuerySearchFiltersAndPages` now asserts the service, namespace, environment, minimum duration and trace id filters. `TestAPMQuerySearchScanLimit` asserts that search refuses a scan over the point limit. `TestAPMOIDCViewerCanSearchAndOpenTrace` asserts that an OIDC viewer can search and open a trace, and that an ingest credential is refused on search, detail and map.

## Repair evidence after the PR #45 review

Run on 2026-12-30 on the uncommitted working tree, after findings F-007, F-010, F-011 and F-012.

```text
cd backend && go test ./internal/domain/apm ./internal/application/usecases ./internal/adapters/inbound/http -count=1
cd frontend && npm test -- src/features/apm/ServiceMap.test.tsx
```

Those packages passed. `TestBuildTraceDeepChainStaysLinear` reconstructs an 8,000-span chain in under 1 s. `TestBuildTraceHonorsCancellation`, `TestAPMQueryTraceHonorsCancellationAfterRead`, `TestAPMQuerySearchHonorsCancellationAfterRead` and `TestAPMQueryMapHonorsCancellationAfterRead` return no partial result when the query context is already cancelled and the store ignores that cancellation. `TestAPMQueryTraceBoundsRoots` keeps the roots list inside the span page limit. `TestBuildTraceDedupIgnoresArrivalOrderOnCompleteTies` keeps the same duplicate when timestamps and name tie. `TestBuildTraceSeparatesCycleMembersFromDescendants` labels only the cycle members as `cycle`. `TestBuildServiceMapKeepsEnvironmentsDistinct` and `ServiceMap.test.tsx` keep `dev` and `prod` nodes and edges distinct, including the drawn environment labels.

## Repair evidence after the remaining F-007 review

Run on 2026-12-30 on the uncommitted working tree.

```text
cd backend && go test ./internal/application/usecases -count=1 -run 'TestAPMQuerySearchHonorsCancellationWhenEmpty|TestAPMQueryTraceHonorsCancellationAfterRead|TestAPMQueryMapHonorsCancellationWhenEmpty'
cd frontend && npm test -- src/features/apm/ServiceMap.test.tsx
```

Those commands passed: Vitest reported `3 passed`, and the named Go cancellation tests passed. `ServiceMap.test.tsx` now identifies nodes as `JSON.stringify([namespace, name, environment])` and edges as the serialized pair of those tuples. The slash regression uses namespaces and names that contain `/` and asserts four distinct node ids and two distinct edge ids. `TestAPMQuerySearchHonorsCancellationWhenEmpty` returns an error for a cancelled empty search when the store ignores cancellation. Search, detail and map also check `ctx.Err()` before returning a successful result.

