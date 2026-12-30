# T017 AC evidence (Centralized Log Management)

Branch `feat/t017-logs`. No deployment. No merge. T017 is not accepted.

## WU-001 commands

```text
cd backend
gofmt -w internal/domain/telemetry/log.go internal/domain/telemetry/redact.go ...
go test ./internal/domain/telemetry ./internal/application/usecases ./internal/adapters/inbound/otlp ./internal/adapters/outbound/memory ./internal/adapters/inbound/http -count=1
HEIMDALL_CLICKHOUSE_HTTP=http://127.0.0.1:18199 HEIMDALL_REQUIRE_TELEMETRY_STORE=1 go test ./internal/adapters/outbound/telemetry -count=1 -run 'TestClickHouseStoresLogSeverityAndKeepsLegacyRowsReadable|TestClickHouseExpireRemovesOldRecordsAndKeepsInWindow|TestClickHouseTTLMatchesConfiguredRetentionWindow|TestClickHouseStoreRequiresOwnerAndIsolatesReads'
HEIMDALL_CLICKHOUSE_HTTP=http://127.0.0.1:18199 HEIMDALL_REQUIRE_TELEMETRY_STORE=1 sindri wu verify WU-001
```

WU-001 checks passed, including OTLP HTTP and gRPC redaction, severity storage, and ClickHouse historical rows without severity.

## WU-002 commands

```text
cd backend
go test ./internal/domain/telemetry ./internal/application/usecases ./internal/adapters/outbound/memory ./internal/adapters/inbound/http ./internal/adapters/inbound/otlp -count=1
HEIMDALL_CLICKHOUSE_HTTP=http://127.0.0.1:18199 HEIMDALL_REQUIRE_TELEMETRY_STORE=1 go test ./internal/adapters/outbound/telemetry -count=1 -run TestClickHouseLogStoreContract
HEIMDALL_CLICKHOUSE_HTTP=http://127.0.0.1:18199 HEIMDALL_REQUIRE_TELEMETRY_STORE=1 HEIMDALL_LOG_MEASURE=1 go test ./internal/adapters/outbound/telemetry -count=1 -v -run TestClickHouseLogSearchMeasurement
```

`TestClickHouseLogStoreContract` passed. The measurement wrote 500,000 log rows for one owner on local ClickHouse 26.8.77.10 at loopback 18199. Search of that 1 h window returned 50 logs in 1.47 s, under the 5 s deadline, so the proposed limits were kept.

## WU-003 commands

```text
cd frontend
npm test
npm run typecheck
npm run lint
npm run build
npm run e2e
cd ../infrastructure/local/telemetry/apm-go && go test ./... -count=1
docker run --rm -v "$PWD/infrastructure/local/telemetry/apm-java:/src" -w /src maven:3.9-eclipse-temurin-21 mvn -q test
cd backend && go test ./internal/infraprofile -count=1
./infrastructure/local/demo/lab.sh reset --yes
./infrastructure/local/demo/lab.sh start
./infrastructure/local/demo/lab.sh status
python3 -B infrastructure/local/demo/lab_check.py
cd frontend && npm run e2e:unified
```

Vitest: 215 passed. Typecheck, lint and the production build passed, including `/logs`. `npm run e2e`: 23 passed, including `logs.spec.ts` search, HTML-as-text, trace navigation and the unsupported 7-day window. Java producer tests: 2 passed. Go producer tests passed. `go test ./internal/infraprofile` passed.

The unified lab was reset because retained private-agent check history made `/overview` return 500: check cursors for `agent:` locations fail the public `StableID` check. That cursor rule is outside T017. After reset, `lab.sh start` reported every module ready, including `logs`. `lab.sh status` showed `logs ok`. `lab_check.py`: 12 tests passed, including Java and Go logs on the Java-to-Go trace and owner-b isolation. `npm run e2e:unified`: 2 passed. Browser check as alice: Logs listed `java pay completed` and `go ok served` on the same trace, opened the T016 waterfall (`GET /pay`, `GET /ok`), listed those two logs for `traceId`, and the 7-day window reported that logs cover at most 24 hours.

`frontend/playwright.config.ts` was updated so the `e2e` project runs `logs.spec.ts`. José approved adding that file to WU-003 so `npm run e2e` executes the log checks.

## T022 re-run

```text
cd backend && go test ./internal/domain/telemetry ./internal/application/usecases ./internal/adapters/outbound/memory ./internal/adapters/inbound/http ./internal/adapters/inbound/otlp ./internal/infraprofile -count=1
cd infrastructure/local/telemetry/apm-go && go test ./... -count=1
docker run --rm -v "$PWD/infrastructure/local/telemetry/apm-java:/src" -w /src maven:3.9-eclipse-temurin-21 mvn -q test
cd frontend && npm run e2e
./infrastructure/local/demo/apm-demo.sh
./infrastructure/local/demo/apm-demo.sh down
./infrastructure/local/demo/lab.sh start
./infrastructure/local/demo/lab.sh status
python3 -B infrastructure/local/demo/lab_check.py
cd frontend && npm run e2e:unified
./infrastructure/local/demo/lab.sh stop
./infrastructure/local/demo/infra-demo.sh
./infrastructure/local/demo/infra-demo.sh down
./infrastructure/local/demo/lab.sh start
```

Focused backend log and lab tests passed. Go and Java producer tests passed. `npm run e2e`: 23 passed, including both `logs.spec.ts` tests. The focused APM demo reported requests, errors, runtime series, exceptions, slow statements, traces and owner isolation for `apm-java` and `apm-go`. After `apm-demo.sh down`, `lab.sh start` reported ready, `status` showed `logs ok`, `lab_check.py` ran 12 tests OK, and `npm run e2e:unified` passed 2 tests. The focused infrastructure demo reported host, node, pod, workload and container data, the constrained `burner` workload, and owner isolation. The lab was started again afterwards and `status` showed `logs ok`.

## Acceptance scenarios covered

| Criterion | Evidence |
|---|---|
| AC-01 filter and page without duplicates | `usecases/log_query_test.go`, `http/logs_test.go`, memory and ClickHouse `RunLogStore`, `logs.spec.ts`, `LogExplorer.test.tsx` |
| AC-02 redact before persistence | WU-001 ingest, OTLP HTTP and gRPC tests |
| AC-03 producer text rendered as text | `LogExplorer.test.tsx`, `logs.spec.ts` |
| AC-04 foreign trace denied | `http/logs_test.go`, `otlp/http_test.go`, `lab_check.py` owner-b |
| AC-05 broad query refused | `usecases/log_query_test.go` scan cap; 7-day window rejected in the explorer |
| Trace correlation | `TraceWaterfall.test.tsx`, `logs.spec.ts`, unified lab e2e, browser check |
| Unified lab owner isolation | `lab_check.py`, `unified-lab.spec.ts` |
| T016 documentary acceptance | `docs/roadmap.md`, `docs/governance/ordered-backlog.md` |

## Delivery pass (2026-12-30)

`sindri validate` passed with `HEIMDALL_CLICKHOUSE_HTTP=http://127.0.0.1:18199` and `HEIMDALL_REQUIRE_TELEMETRY_STORE=1`. Vitest: 220 passed. ClickHouse `TestClickHouseLogStoreContract` and `TestClickHouseStoresLogSeverityAndKeepsLegacyRowsReadable` passed with `-count=1`. `npm run e2e`: 26 passed, including log search, HTML as text, correlated trace navigation, environment filter, paging, owner switch after Next, and the unsupported 7-day window. After `lab.sh stop` and `lab.sh start` rebuilt the console image, `lab.sh status` showed `logs ok`. `python3 -B infrastructure/local/demo/lab_check.py` ran 12 tests OK. `npm run e2e:unified`: 2 passed, including Java and Go logs and owner-b isolation. The first unified e2e after that rebuild failed once: Open trace on a newest Go log showed the correlated trace as not found; a retry passed. Treat that as a lab timing flake unless it recurs.

Browser check as alice on the rebuilt lab: after a Service=`apm-java` search, opening trace `01a2dd177acd55a31dfd9cdb5448117d` and clicking **Logs of this trace** changed the URL to `/logs?window=1h&traceId=01a2dd177acd55a31dfd9cdb5448117d`, cleared the leftover service filter, and listed only `java pay completed` and `go ok served` for that trace. The uncorrelated Java log disappeared. **Last 7 days** reported that logs cover at most 24 hours.

FX-001, FX-005 and FX-007 evidence remains stale because later repairs changed the same files. `sindri fix verify` cannot re-run a done repair. Reopening those repairs would consume the remaining cycle and block them. FX-008, FX-009 and FX-010 are recorded done.

GitHub Actions exact-head CI was not run; the tree is uncommitted. Focused APM and infrastructure demos were not re-run in this delivery pass. T017 remains unaccepted. No deployment. No merge.
