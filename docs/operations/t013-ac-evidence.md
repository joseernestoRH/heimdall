# T013 AC evidence (OpenTelemetry Ingestion Platform)

Implementation branch `feat/t013-otlp` from `main` @ `ee426bb` after [PR #39](https://github.com/joseernestoRH/heimdall/pull/39). No AWS deploy. No merge. T013 is implemented and pending acceptance. T014 stays blocked until T013 is accepted. Evidence below records only commands that ran.

## AC-06 storage comparison

Status: measured on 2026-12-26. Adapter implementation followed [ADR-0014](../adr/0014-telemetry-storage.md).

Commands:

```text
docker compose -f infrastructure/local/docker-compose.yml --profile telemetry up -d
cd backend && go test ./internal/telemetrycompare -count=1
cd backend && HEIMDALL_RUN_TELEMETRY_COMPARE=1 go test ./internal/telemetrycompare -count=1 -v
```

Observed:

- Default `go test ./internal/telemetrycompare -count=1` passed. `TestCompareCandidatesWhenEnabled` skipped unless `HEIMDALL_RUN_TELEMETRY_COMPARE=1`.
- Enabled comparison passed in 4.79s.
- Workload: 240 records, two owners, identical `service.name=checkout`.

| Candidate | Ingest | Rate | Query | Disk | CPU / memory |
|---|---|---|---|---|---|
| ClickHouse + collector | 132599 µs | 1810.0 records/s | 21772 µs | 43010000 B | ClickHouse 24.27% / 454.9 MiB; collector 2.49% / 47.87 MiB |
| Prometheus + Tempo + Loki | 165047 µs | 1454.1 records/s | 14472 µs | 1467000 B | Prometheus 1.15% / 44.07 MiB; Tempo 4.39% / 239.3 MiB; Loki 25.57% / 110.9 MiB |

Retention observed:

- ClickHouse `SHOW CREATE TABLE heimdall.otel_traces` included `TTL toDateTime(Timestamp) + toIntervalDay(7)`.
- A two-second ClickHouse TTL fixture deleted the expired row and left the in-window row (`fixture_remaining=1`).
- Prometheus flags reported `storage.tsdb.retention.time=1w`.
- Loki runtime config reported `retention_period: 1w`.
- Tempo runtime config reported `block_retention: 168h`.
- Seven-day deletion was not waited out on either candidate.

Licenses recorded from the planning research: ClickHouse and Prometheus Apache-2.0; Tempo and Loki AGPL-3.0-only.

Decision: [ADR-0014](../adr/0014-telemetry-storage.md) selects ClickHouse. DynamoDB remains the control-plane store.

Re-run on 2026-12-26 after implementation, same commands:

```text
cd backend && go test ./internal/telemetrycompare -count=1
cd backend && HEIMDALL_RUN_TELEMETRY_COMPARE=1 go test ./internal/telemetrycompare -count=1 -v
```

Observed re-run:

- Default compare package passed. Enabled comparison passed in 4.45s.
- ClickHouse: ingest 197862 µs, 1213.0 records/s, query 35277 µs, disk 125800000 B, ClickHouse 21.73% / 664.6 MiB, collector 5.27% / 53.97 MiB, `fixture_remaining=1`, `otel_traces_ttl=true`.
- Prometheus + Tempo + Loki: ingest 183578 µs, 1307.3 records/s, query 19245 µs, disk 1850750 B, Prometheus 11.60% / 69.06 MiB, Tempo 0.61% / 85.98 MiB, Loki 1.49% / 103.2 MiB, retention `prometheus=1w loki=1w tempo=168h`.

The re-run is later lab evidence. The ADR-0014 selection remains the original measured table.

## AC-01 tenant isolation

Commands:

```text
cd backend && go test ./internal/adapters/inbound/otlp -count=1 -run TestTwoOwnersWithCheckoutStayIsolated -v
cd backend && go test ./internal/domain/telemetry ./internal/application/usecases ./internal/adapters/inbound/otlp ./internal/adapters/inbound/http -count=1 -run 'TestTwoOwnersWithCheckoutStayIsolated|TestOTLPHTTP|TestOTLPGRPC|TestTelemetry|TestBindOwner' -v
```

Observed:

- `TestTwoOwnersWithCheckoutStayIsolated` PASS. Two owners ingested identical `service.name=checkout`. Cross-owner reads failed. Spoofed `heimdall.owner_id` and `X-Heimdall-Owner-Id` returned 403 and stored nothing for the other owner.
- `TestBindOwnerUsesCredentialTenant`, `TestBindOwnerRejectsSpoofedTenantAttributes`, `TestTelemetryIngestBindsCredentialOwnerAndRejectsSpoof`, `TestTelemetryIngestRejectsMissingOrRevokedCredential` PASS.
- `TestOTLPHTTPRejectsMissingCredentialAndStoresNothing`, `TestOTLPHTTPAcceptsAuthenticatedTrace`, `TestOTLPHTTPAcceptsAuthenticatedMetricsAndLogs`, `TestOTLPGRPCAcceptsAuthenticatedTraceAndRejectsMissingCredential` PASS.
- `TestTelemetryQueryRejectsIngestCredentialAndForeignOwner` PASS. Ingest Bearer token query returned 401. Foreign owner query returned 404.
- `TestTelemetryCredentialCreateListRotateRevoke` PASS.
- `TestClickHouseStoreRequiresOwnerAndIsolatesReads` PASS with `HEIMDALL_REQUIRE_TELEMETRY_STORE=1`.

## AC-02 overload

Commands:

```text
cd backend && go test ./internal/application/usecases ./internal/adapters/inbound/otlp ./internal/domain/telemetry -count=1 -run 'TestTelemetryIngestRejectsDecodedRecordOverflow|TestTelemetryIngestAccountsOverloadAndRetries|TestTelemetryIngestCancellationReleasesInFlight|TestOTLPHTTPRejectsOversizedPayloadBeforeStorage|TestSeriesBudgetRejectsOverflow|TestForbiddenMetricLabel' -v
```

Observed:

- `TestOTLPHTTPRejectsOversizedPayloadBeforeStorage` PASS.
- `TestTelemetryIngestRejectsDecodedRecordOverflow` PASS. Overflow stored nothing and incremented rejected.
- `TestTelemetryIngestAccountsOverloadAndRetries` PASS. Snapshot recorded accepted, rejected and retried counts.
- `TestTelemetryIngestCancellationReleasesInFlight` PASS.
- `TestSeriesBudgetRejectsOverflow` and `TestForbiddenMetricLabel` PASS.
- `infrastructure/local/telemetry/collector.yaml` keeps `memory_limiter` first with `limit_mib: 512`.

## AC-03 redaction

Commands:

```text
cd backend && go test ./internal/domain/telemetry ./internal/application/usecases ./internal/adapters/inbound/otlp -count=1 -run 'TestRedact|TestTelemetryIngestRedactsSensitiveAttributesBeforeStore|TestOTLPHTTPRedactsSensitiveAttributesAndOmitsSecretsFromErrors' -v
```

Observed:

- `TestRedactRemovesSensitiveAttributes` and `TestRedactIsCaseInsensitive` PASS.
- `TestTelemetryIngestRedactsSensitiveAttributesBeforeStore` PASS.
- `TestOTLPHTTPRedactsSensitiveAttributesAndOmitsSecretsFromErrors` PASS. Password and authorization values were absent from storage and omitted from errors.

## AC-04 Java producer trace retrieval

Commands:

```text
cd backend && HEIMDALL_RUN_JAVA_PRODUCER=1 go test ./internal/adapters/inbound/http -count=1 -run TestJavaProducerTraceRetrieval -v
```

Observed:

- First enabled run in this continuation passed in 5.73s after rebuilding `heimdall-java-producer:local`.
- Owner query returned 200. Foreign owner returned 404. Correlated signals were present.
- Default `go test` without `HEIMDALL_RUN_JAVA_PRODUCER=1` skipped `TestJavaProducerTraceRetrieval`.
- `TestTelemetryQueryReturnsOwnerTraceAndCorrelatedSignals` and `TestTelemetryQueryCapsSpanRetrievalAtOneThousand` PASS.

## AC-05 retention

Commands:

```text
cd backend && go test ./internal/domain/telemetry -count=1 -run 'TestExpired|TestNormalizeRetentionDays' -v
cd backend && HEIMDALL_REQUIRE_TELEMETRY_STORE=1 go test ./internal/adapters/outbound/telemetry -count=1 -v
```

Observed:

- `TestExpiredHonorsRetentionWindow`, `TestExpiredHonorsShortFixtureWindow` and `TestNormalizeRetentionDays` PASS.
- `TestClickHouseExpireRemovesOldRecordsAndKeepsInWindow` PASS. The old record disappeared and the in-window record remained.

## Regression

Commands:

```text
sindri run test --module backend
sindri run lint --module backend
cd backend && HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1 go test ./internal/adapters/outbound/dynamodb -count=1 -run 'TestMonitorRepositoryIntegrationContract|TestMonitorRepositoryInfrastructureFailures|TestUpdateErrorClassification|TestInfrastructureErrorsCreateAndUpdate|TestCheckRepositoryIntegration|TestIncidentRepositoryIntegration|TestIncidentReaderIntegration|TestIngestCredentialRepositoryIntegration' -v
cd frontend && npm run lint
cd frontend && npm run typecheck
cd frontend && npm test
cd frontend && npm run build
cd frontend && npm run check:bundle
cd frontend && npm run e2e
cd infrastructure/local && docker compose -f docker-compose.yml -f docker-compose.agents.yml --profile demo --profile agents up -d --build
cd frontend && HEIMDALL_E2E_DEMO=1 HEIMDALL_E2E_AGENTS=1 npm run e2e:demo
```

Observed:

- `sindri run test --module backend` PASS (`go test ./...` and `go test -race ./...`).
- `sindri run lint --module backend` (`go vet ./...`) PASS.
- Named DynamoDB integration suite PASS, including `TestIngestCredentialRepositoryIntegration`.
- Frontend lint, typecheck, unit tests (129), production build and `check:bundle` PASS.
- Frontend Playwright console e2e: 14 passed.
- Demo Lab rebuilt from the current tree. API logs showed DynamoDB ingest-credential store, in-memory telemetry store, and authenticated OTLP ingest on loopback `127.0.0.1:4318` / `127.0.0.1:4317` inside the container. Existing monitor, check, incident and agent tables stayed in use.
- Demo Lab Playwright with agents: 11 passed.

`.github/workflows/go.yml` keeps `HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1` and the existing DynamoDB integration step. It adds a ClickHouse service and `HEIMDALL_REQUIRE_TELEMETRY_STORE=1`. Exact-head GitHub CI for this branch has not been run.

## Review corrections

Re-measured on 2026-12-26 after WU-012 through WU-016. Only commands that ran are recorded. Unrelated dirty files `docs/screenshots/t011/*.png`, `frontend/AGENTS.md`, `specs/012-advanced-synthetics/review.md` and `.sindri/workflows/WF-003`–`WF-006` stay out of the T013 delivery.

### AC-04 correlated metric and log retrieval

Commands:

```text
cd backend && go test ./internal/adapters/inbound/otlp -count=1 -run TestOTLPHTTPCorrelatesMetricExemplarToTrace -v
cd backend && HEIMDALL_RUN_JAVA_PRODUCER=1 go test ./internal/adapters/inbound/http -count=1 -run TestJavaProducerTraceRetrieval -v
```

Observed:

- `TestOTLPHTTPCorrelatesMetricExemplarToTrace` PASS.
- `TestJavaProducerTraceRetrieval` PASS in 5.78s. The test failed unless both `http.server.duration` and `checkout ok` were retrievable for the producer trace. Owner query returned 200. Foreign owner returned 404.
- ClickHouse then showed one `owner-a` checkout trace with span `GET /checkout`, metric `http.server.duration` and log `checkout ok` on `trace_id=d75bfd2eb0d2adcf65e5f1b27a400e33`.

### NFR-003 unpublished comparison ingest

Commands:

```text
curl -sS -m 2 -X POST http://127.0.0.1:4318/v1/traces
curl -sS -m 2 -X POST http://127.0.0.1:14318/v1/traces
curl -sS -m 2 -X POST http://127.0.0.1:19092/api/v1/otlp/v1/metrics
curl -sS -m 2 -X POST http://127.0.0.1:13100/otlp/v1/logs
docker ps --filter name=heimdall-telemetry --format '{{.Names}} {{.Ports}}'
cd backend && go test ./internal/telemetrycompare -count=1
cd backend && HEIMDALL_RUN_TELEMETRY_COMPARE=1 go test ./internal/telemetrycompare -count=1 -timeout 8m -v
```

Observed:

- Host connections to `4317`, `4318`, `14317`, `14318`, `19092` and `13100` failed with connection refused.
- Query-only host ports remained: ClickHouse `127.0.0.1:18123` ping 200 and Tempo `127.0.0.1:13200` ready 200.
- Comparison containers published no ingest ports: collector-compare `4317-4318/tcp`, Prometheus `9090/tcp`, Loki `3100/tcp`. Tempo published only `127.0.0.1:13200`.
- Default compare package passed. Enabled comparison passed in 30.30s on the Compose network.
- ClickHouse: ingest 13518229 µs, 17.8 records/s, query 13502 µs, disk 280100000 B, ClickHouse 20.76% / 985.8 MiB, collector 0.82% / 56.47 MiB, `fixture_remaining=1`, `otel_traces_ttl=true`.
- Prometheus + Tempo + Loki: ingest 10672807 µs, 22.5 records/s, query 178614 µs, disk 2716600 B, Prometheus 0.36% / 40.7 MiB, Tempo 0.38% / 505.7 MiB, Loki 1.31% / 75.22 MiB, retention `prometheus=1w loki=1w tempo=168h`.

The ADR-0014 selection remains the original measured table. This re-run is later lab evidence after comparison ingest moved onto the Compose network, so ingest is slower than the original host-published run.

### Other correction gates

Commands:

```text
cd backend && go test ./internal/adapters/inbound/otlp -count=1 -run 'TestOTLPHTTPUnauthenticatedInvalidJSONReturnsUnauthorized|TestOTLPHTTPEnforcesConfiguredPayloadAndRecordLimits|TestTwoOwnersStayIsolatedOnClickHouse' -v
cd backend && go test ./internal/application/usecases -count=1 -run 'TestTelemetryIngestRetriesWaitBetweenStoreAttempts|TestTelemetryIngestRetriesStayInsideElapsedBudget|TestTelemetryIngestOverloadIncrementsDropped' -v
cd backend && go test ./internal/adapters/inbound/http -count=1 -run TestTelemetryQueryReturnsOwnerTraceAndCorrelatedSignals -v
cd backend && go test ./internal/adapters/outbound/telemetry -count=1 -run 'TestClickHouseTTLMatchesConfiguredRetentionWindow|TestClickHouseExpireRemovesOldRecordsAndKeepsInWindow' -v
```

Observed:

- Unauthenticated invalid JSON returned unauthorized. A non-default payload or record limit was enforced.
- Store-write retries waited and stayed inside the elapsed budget. Overload incremented the dropped counter.
- Two-owner OTLP isolation on ClickHouse PASS. Foreign signals query returned 404.
- ClickHouse TTL matched a 14-day configured window. In-window records remained queryable.
- `sindri run test --module backend` PASS (`go test ./...` and `go test -race ./...`).
- `sindri run lint --module backend` (`go vet ./...`) PASS.

## Amendment corrections (2026-12-27)

Re-measured after WU-018 through WU-020. Only commands that ran are recorded. Unrelated dirty files `docs/screenshots/t011/*.png`, `frontend/AGENTS.md`, `specs/012-advanced-synthetics/review.md` and `.sindri/workflows/WF-003`–`WF-006` stay out of the T013 delivery.

### FR-016 / SC-008 gzip ingest

Commands:

```text
cd backend && go test ./internal/adapters/inbound/otlp -count=1 -run 'TestOTLPHTTPAcceptsAuthenticatedGzipTrace|TestOTLPHTTPRejectsGzipDecompressedOversizeBeforeStorage|TestOTLPHTTPRejectsUnsupportedContentEncoding|TestOTLPHTTPUnauthenticatedGzipReturnsUnauthorized' -v
```

Observed:

- `TestOTLPHTTPAcceptsAuthenticatedGzipTrace` PASS.
- `TestOTLPHTTPRejectsGzipDecompressedOversizeBeforeStorage` PASS.
- `TestOTLPHTTPRejectsUnsupportedContentEncoding` PASS.
- `TestOTLPHTTPUnauthenticatedGzipReturnsUnauthorized` PASS.

### FR-010 / SC-009 span-cap retrieval

Commands:

```text
cd backend && HEIMDALL_REQUIRE_TELEMETRY_STORE=1 go test ./internal/adapters/outbound/telemetry -count=1 -run 'TestClickHouseGetTraceReturnsSpansWhenSerializedResponseExceedsIngestBudget|TestClickHouseStoreRequiresOwnerAndIsolatesReads' -v
```

Observed:

- `TestClickHouseGetTraceReturnsSpansWhenSerializedResponseExceedsIngestBudget` PASS in 2.21s. The owning operator retrieved every stored span when the serialized ClickHouse response exceeded 4 MiB. A foreign owner received not found.
- `TestClickHouseStoreRequiresOwnerAndIsolatesReads` PASS.

### FR-017 / SC-010 atomic ingest

Commands:

```text
cd backend && go test ./internal/application/usecases -count=1 -run 'TestTelemetryIngestFailedLaterRecordStoresNothing|TestTelemetryIngestSuccessfulRequestStoresEveryRecord|TestTelemetryIngestRetryAfterFailedRequestDoesNotDuplicatePartialBatch' -v
cd backend && HEIMDALL_REQUIRE_TELEMETRY_STORE=1 go test ./internal/adapters/outbound/telemetry -count=1 -run TestClickHouseWriteBatchStoresAllOrNothing -v
```

Observed:

- `TestTelemetryIngestFailedLaterRecordStoresNothing` PASS. A failed request stored nothing.
- `TestTelemetryIngestSuccessfulRequestStoresEveryRecord` PASS. A successful request stored every accepted span.
- `TestTelemetryIngestRetryAfterFailedRequestDoesNotDuplicatePartialBatch` PASS. Retry after a failed request stored exactly the two spans of that request.
- `TestClickHouseWriteBatchStoresAllOrNothing` PASS. A successful batch stored both spans. A batch with a missing owner stored nothing.

### Amendment regression

Commands:

```text
sindri run test --module backend
sindri run lint --module backend
sindri run test --module frontend
sindri run lint --module frontend
sindri run typecheck --module frontend
```

Observed:

- `sindri run test --module backend` PASS (`go test ./...` and `go test -race ./...`).
- `sindri run lint --module backend` (`go vet ./...`) PASS.
- Frontend unit tests PASS (22 files, 129 tests).
- Frontend lint and typecheck PASS.

Playwright, Demo Lab e2e, the named DynamoDB integration suite and `TestJavaProducerTraceRetrieval` were not re-run in this amendment pass.

## Review correction (2026-12-27 evening)

Re-measured after WU-022 on `feat/t013-otlp`. Only commands that ran are recorded. Unrelated dirty files `docs/screenshots/t011/*.png`, `frontend/AGENTS.md`, `specs/012-advanced-synthetics/review.md` and `.sindri/workflows/WF-003`–`WF-006` remain on disk and stay out of the T013 delivery. No T013 commit was made on `main`.

### FR-018 / SC-011 gRPC authentication before application limits

Commands:

```text
git switch feat/t013-otlp
cd backend && go test ./internal/adapters/inbound/otlp -count=1 -run 'TestOTLPGRPC' -v
```

Observed:

- Checkout is `feat/t013-otlp` at `ee426bb`, matching `main`. Local T013 changes were preserved.
- `TestOTLPGRPCAcceptsAuthenticatedTraceAndRejectsMissingCredential` PASS.
- `TestOTLPGRPCRejectsMissingInvalidAndRevokedCredentialsAndStoresNothing` PASS. Missing, invalid and revoked credentials returned unauthenticated and stored nothing.
- `TestOTLPGRPCUnauthenticatedOversizedRequestDoesNotPersistOrConsumeQuota` PASS. An unauthenticated oversized gRPC request stored nothing. A later authenticated ingest for that owner still succeeded under a burst-1 quota.
- `TestOTLPGRPCUnauthenticatedRecordOverflowReturnsUnauthorizedAndLeavesQuota` PASS. An unauthenticated batch above the decoded record limit returned unauthenticated, stored nothing, and left the owner quota unused.
- `TestOTLPGRPCAuthenticatedRecordOverflowRejectedAfterCredentialCheck` PASS. An authenticated batch above the decoded record limit returned `ResourceExhausted`, stored nothing, and counted a rejection.
- `TestOTLPGRPCTwoOwnersWithCheckoutStayIsolated` PASS. Two owners ingested `service.name=checkout`. A spoofed `X-Heimdall-Owner-Id` returned permission denied. Cross-owner reads failed.

### Correction regression

Commands:

```text
sindri run test --module backend
sindri run lint --module backend
sindri run test --module frontend
sindri run lint --module frontend
sindri run typecheck --module frontend
cd frontend && npm run e2e
cd infrastructure/local && docker compose -f docker-compose.yml -f docker-compose.agents.yml --profile demo --profile agents up -d --build
curl -sS -m 2 -X POST http://127.0.0.1:4318/v1/traces
curl -sS -m 2 http://127.0.0.1:4317
docker ps --filter name=heimdall --format '{{.Names}} {{.Ports}} {{.Status}}'
cd frontend && HEIMDALL_E2E_DEMO=1 HEIMDALL_E2E_AGENTS=1 npm run e2e:demo
```

Observed:

- `sindri run test --module backend` PASS (`go test ./...` and `go test -race ./...`).
- `sindri run lint --module backend` (`go vet ./...`) PASS.
- Frontend unit tests PASS (22 files, 129 tests). Frontend lint and typecheck PASS.
- Frontend Playwright console e2e: 14 passed.
- Demo Lab rebuilt from the current tree. API logs showed DynamoDB ingest-credential store, in-memory telemetry store, and authenticated OTLP ingest on loopback `127.0.0.1:4318` / `127.0.0.1:4317` inside the container. The API published `127.0.0.1:8080` and `127.0.0.1:9443`. Host connections to `4318` and `4317` failed with connection refused.
- Demo Lab Playwright with agents: 11 passed.

## Scope isolation (2026-12-27)

Re-measured after the remaining WU-022 scope finding. Only commands that ran are recorded. Functional OTLP code was not changed. Checkout remained `feat/t013-otlp` at `ee426bb`. No `git reset --hard` or `git clean` was used.

Commands:

```text
git stash push --include-untracked -m "t013-scope-isolation-unrelated-2026-12-27" -- docs/screenshots/t011/ac04-agent-revoked.png docs/screenshots/t011/ac05-agent-detail.png docs/screenshots/t011/ac05-agents-list.png docs/screenshots/t011/ac05-viewer-agents.png frontend/AGENTS.md specs/012-advanced-synthetics/review.md .sindri/workflows/WF-003 .sindri/workflows/WF-004 .sindri/workflows/WF-005 .sindri/workflows/WF-006
git stash list
git stash show --include-untracked --name-only stash@{0}
git status --porcelain=v1 -u
git diff --name-only main
git ls-files --others --exclude-standard
sindri status
cd backend && go test ./internal/adapters/inbound/otlp -count=1 -run 'TestOTLPGRPC'
sindri run test --module backend
```

Observed:

- Identified stash: `stash@{0}: On feat/t013-otlp: t013-scope-isolation-unrelated-2026-12-27`.
- Verifiable backup outside the repository: `/Users/joserodriguezhenriquez/Documents/workspace/LABS/heimdall-t013-unrelated-backup-20261227`. SHA-256 of the backup, the pre-stash files and the stash contents matched for the four T011 screenshots, `frontend/AGENTS.md`, `specs/012-advanced-synthetics/review.md` and `WF-003`–`WF-006`.
- After the stash, `docs/screenshots/t011/*.png` and `frontend/AGENTS.md` matched `HEAD`. The leftover T012 review and `WF-003`–`WF-006` were absent from the working tree.
- `git diff --name-only main` plus untracked files contained T013 files only. The unrelated paths were absent.
- Ignored Sindri pointers remained: `.sindri/current` = `013-start-discovery-planning-heimdall`, `.sindri/current-workflow` = `WF-006`. `sindri status` continued to report the T013 feature.
- `go test ./internal/adapters/inbound/otlp -count=1 -run 'TestOTLPGRPC'` PASS.
- `sindri run test --module backend` PASS (`go test ./...` and `go test -race ./...`).
- T013 ingest, query and store files remained in the working tree, including `backend/internal/adapters/inbound/otlp/grpc.go`.

## Delivery validation (2026-12-27)

Re-measured during `/sindri.deliver`. Only commands that ran are recorded. Functional OTLP code was not changed in this pass.

Commands:

```text
sindri validate
```

Observed:

- `sindri validate` PASSED: backend build, frontend build, backend lint (`go vet`), frontend lint, frontend typecheck, backend `go test ./...`, backend `go test -race ./...`, and frontend unit tests (22 files, 129 tests).
- Playwright, Demo Lab e2e, the Java producer gate, the ClickHouse store gate, the named DynamoDB integration suite and the AC-06 comparison harness were not re-run in this delivery pass.
- Exact-head GitHub CI for this branch has not been run.

## PR #40 review corrections (2026-12-27)

### FR-019 / SC-012 fail-closed revocation

Commands:

```text
cd backend && go test ./internal/application/usecases -count=1 -run 'TestAuthenticateRejectsStaleHashIndexAfterRevoke|TestServiceRotateCannotResurrectInterleavedRevoke|TestRotateCannotResurrectConcurrentRevoke|TestIngestCredentialRevokeFailsClosed|TestTelemetryIngestRejectsMissingOrRevokedCredential' -v
cd backend && HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1 go test ./internal/adapters/outbound/dynamodb -count=1 -run TestIngestCredentialRepositoryIntegration -v
sindri run test --module backend
sindri run lint --module backend
```

Observed:

- `TestIngestCredentialRevokeFailsClosed` PASS.
- `TestAuthenticateRejectsStaleHashIndexAfterRevoke` PASS. A stale hash-index record without `revokedAt` still failed authentication after the current item was revoked. Ingest with that secret stored nothing.
- `TestServiceRotateCannotResurrectInterleavedRevoke` PASS. Rotate that interleaved with revoke returned denied and left the credential revoked.
- `TestRotateCannotResurrectConcurrentRevoke` PASS. A stale rotated item could not overwrite a revoked credential.
- `TestTelemetryIngestRejectsMissingOrRevokedCredential` PASS. Revoked ingest stored nothing.
- `TestIngestCredentialRepositoryIntegration` PASS with DynamoDB Local. After revoke, `FindByHash` returned the current revoked item and `Matches` failed. A rotate Put after revoke returned conflict and did not resurrect the credential.
- `sindri run test --module backend` PASS (`go test ./...` and `go test -race ./...`).
- `sindri run lint --module backend` (`go vet ./...`) PASS.

### FR-020 / FR-021 / SC-013 / SC-014 admission bounds and metric datapoints

Commands:

```text
cd backend && go test ./internal/adapters/inbound/otlp ./internal/application/usecases -count=1 -run 'TestOTLPHTTPRoundTripsTwoMetricDatapoints|TestOTLPHTTPRejectsForbiddenDatapointLabelAndCardinalityOverflow|TestOTLPHTTPConcurrentLargeRequestsStayAdmittedAndRelease|TestOTLPGRPCRoundTripsTwoMetricDatapoints|TestOTLPGRPCRejectsForbiddenDatapointLabelAndCardinalityOverflow|TestOTLPGRPCUnauthenticatedRequestDoesNotTransformOrConsumeQuota|TestTelemetryIngestKeepsMetricDatapointsAndRejectsLabelCardinality|TestTelemetryIngestRejectsNormalizedBatchOverflowAndReleasesAdmission' -v
cd backend && HEIMDALL_RUN_JAVA_PRODUCER=1 go test ./internal/adapters/inbound/http -count=1 -run TestJavaProducerTraceRetrieval -v
sindri run test --module backend
sindri run lint --module backend
```

Observed:

- `TestOTLPHTTPRoundTripsTwoMetricDatapoints` PASS. HTTP stored two datapoints with values `1.5` and `9.25`, timestamps and `http.route` labels.
- `TestOTLPGRPCRoundTripsTwoMetricDatapoints` PASS. gRPC stored the same two datapoints.
- `TestOTLPHTTPRejectsForbiddenDatapointLabelAndCardinalityOverflow` PASS. `user.id` and a second labeled series were rejected and stored nothing extra.
- `TestOTLPGRPCRejectsForbiddenDatapointLabelAndCardinalityOverflow` PASS.
- `TestOTLPHTTPConcurrentLargeRequestsStayAdmittedAndRelease` PASS. A second concurrent large request was not admitted while the first held the in-flight slot; a later request succeeded after release.
- `TestOTLPGRPCUnauthenticatedRequestDoesNotTransformOrConsumeQuota` PASS. Unauthenticated gRPC returned unauthorized and a later authenticated request still succeeded.
- `TestTelemetryIngestKeepsMetricDatapointsAndRejectsLabelCardinality` PASS.
- `TestTelemetryIngestRejectsNormalizedBatchOverflowAndReleasesAdmission` PASS.
- `TestJavaProducerTraceRetrieval` PASS with `HEIMDALL_RUN_JAVA_PRODUCER=1`. The retrieved metric kept value, timestamp and `http.route=/checkout`.
- `sindri run test --module backend` PASS (`go test ./...` and `go test -race ./...`).
- `sindri run lint --module backend` (`go vet ./...`) PASS.

### FR-022 / FR-023 / SC-015 / SC-016 retry deadline and idempotent persistence

Commands:

```text
cd backend && go test ./internal/application/usecases -count=1 -run 'TestTelemetryIngestSlowStoreStopsAtRetryDeadlineAndReleasesSlot|TestTelemetryIngestLostAckDoesNotDuplicateAndReconcileSucceeds|TestTelemetryIngestUnreachableReconcileFailsClosed|TestTelemetryIngestRetriesStayInsideElapsedBudget|TestTelemetryIngestCancellationReleasesInFlight|TestTelemetryIngestFailedLaterRecordStoresNothing' -v
cd backend && go test ./internal/adapters/outbound/telemetry -count=1 -run TestClickHouseWriteBatchStoresAllOrNothing -v
sindri run test --module backend
sindri run lint --module backend
```

Observed:

- `TestTelemetryIngestSlowStoreStopsAtRetryDeadlineAndReleasesSlot` PASS. A blocking store returned inside the elapsed budget, recorded a drop, and a later ingest succeeded.
- `TestTelemetryIngestLostAckDoesNotDuplicateAndReconcileSucceeds` PASS. After a committed write whose acknowledgement was lost, ingest succeeded and the trace still had two spans.
- `TestTelemetryIngestUnreachableReconcileFailsClosed` PASS. When reconciliation could not reach the store, ingest failed. This evidence does not claim that nothing was stored under that partition.
- `TestTelemetryIngestRetriesStayInsideElapsedBudget` PASS.
- `TestTelemetryIngestCancellationReleasesInFlight` PASS.
- `TestTelemetryIngestFailedLaterRecordStoresNothing` PASS.
- `TestClickHouseWriteBatchStoresAllOrNothing` PASS, including a repeated write of the same batch identity that left two spans.
- One earlier `sindri run test --module backend` failed because the ClickHouse idempotency fixture reused batch identity `batch-1` against leftover local rows. The fixture now uses a unique batch identity. After that correction, `sindri run test --module backend` PASS (`go test ./...` and `go test -race ./...`).
- `sindri run lint --module backend` (`go vet ./...`) PASS.
- AC-01 through AC-06 remain mandatory. The Java producer, ClickHouse store and DynamoDB credential gates above were re-run during this amendment. Frontend, Playwright, Demo Lab and exact-head GitHub CI were not re-run in this implement pass.

### FR-024 / FR-025 / FR-026 / SC-017 / SC-018 / SC-019 / SC-020 query datapoints, OIDC RBAC and HTTP write timeout

Commands:

```text
cd backend && go test ./internal/adapters/inbound/http ./internal/adapters/inbound/otlp -count=1 -run 'TestOTLPHTTPWriteTimeoutMatchesRetryElapsedBudget|TestTelemetryQueryReturnsOwnerTraceAndCorrelatedSignals|TestTelemetryQueryOIDCRejectsIngestCredentialAndAllowsMember|TestTelemetryOIDCViewerCanQueryAndCannotManageCredentials|TestTelemetryQueryRejectsIngestCredentialAndForeignOwner|TestTelemetryCredentialCreateListRotateRevoke' -v
cd backend && go test ./internal/adapters/inbound/http -count=1 -run 'TestTelemetryQueryReturnsOwnerTraceAndCorrelatedSignals|TestTelemetryQueryOIDCRejectsIngestCredentialAndAllowsMember|TestTelemetryOIDCViewerCanQueryAndCannotManageCredentials' -v
cd backend && HEIMDALL_RUN_JAVA_PRODUCER=1 go test ./internal/adapters/inbound/http -count=1 -run TestJavaProducerTraceRetrieval -v
sindri run test --module backend
sindri run lint --module backend
```

Observed:

- `TestTelemetryQueryReturnsOwnerTraceAndCorrelatedSignals` PASS. Owner `GET /signals` returned metric values `1.5` and `9.25`, the stored timestamp, `http.route` labels and `traceId=tr-java`. A foreign owner received not found.
- `TestJavaProducerTraceRetrieval` PASS in 7.97s with `HEIMDALL_RUN_JAVA_PRODUCER=1`. Owner `GET /signals` returned `http.server.duration` with a value at least 1, a timestamp and `http.route=/checkout`, plus the log `checkout ok`. Foreign owner `GET /signals` returned 404.
- `TestTelemetryOIDCViewerCanQueryAndCannotManageCredentials` PASS. An OIDC viewer queried that owner's trace and signals. Viewer create, list, rotate and revoke of ingest credentials returned 403.
- `TestTelemetryQueryOIDCRejectsIngestCredentialAndAllowsMember` PASS. An ingest credential presented as the OIDC query Bearer returned 401 on the trace and signals routes. A valid member token queried the trace.
- `TestOTLPHTTPWriteTimeoutMatchesRetryElapsedBudget` PASS. The listener write timeout was at least the configured 20s retry elapsed budget and the 15s default, and remained finite.
- Previous fail-closed revocation, admission, metric persistence, retry deadline and idempotent batch tests remained in the backend suite.
- `sindri run test --module backend` PASS (`go test ./...` and `go test -race ./...`).
- `sindri run lint --module backend` (`go vet ./...`) PASS.
- AC-01 through AC-06 remain mandatory. ClickHouse store, DynamoDB credential, telemetry comparison, frontend, Playwright, Demo Lab and exact-head GitHub CI were not re-run as separate gated commands in this WU-026 implement pass.

### FR-003 / FR-013 / FR-021 / FR-024 / SC-014 / SC-017 OTLP ingest then owner GET /signals

Commands:

```text
cd backend && go test ./internal/adapters/inbound/http -count=1 -run TestTelemetryQueryReturnsOTLPMetricDatapointsForOwner -v
sindri run test --module backend
sindri run lint --module backend
```

Observed:

- `TestTelemetryQueryReturnsOTLPMetricDatapointsForOwner` PASS. The test created an owner-a ingest credential, posted two authenticated OTLP/HTTP datapoints with the same trace identity, and did not write the telemetry store directly. Owner `GET /api/v1/telemetry/traces/{traceId}/signals` returned values `1.5` and `9.25`, distinct timestamps, `http.route` labels `/checkout` and `/health`, and the same `traceId`. Owner-b `GET /signals` returned 404.
- Production code was not changed. The test passed against the existing ingest and query path.
- Previous WU-023 through WU-026 corrections remained in the backend suite.
- `sindri run test --module backend` PASS (`go test ./...` and `go test -race ./...`).
- `sindri run lint --module backend` (`go vet ./...`) PASS.
- AC-01 through AC-06 remain mandatory. ClickHouse store, DynamoDB credential, telemetry comparison, frontend, Playwright, Demo Lab and exact-head GitHub CI were not re-run as separate gated commands in this WU-027 implement pass.

### FR-007 / FR-019 / FR-021 / FR-027 / SC-021 series reservation, commit and rollback

Commands:

```text
cd backend && go test ./internal/domain/telemetry ./internal/application/usecases -count=1 -run 'TestSeriesBudget|TestTelemetryIngestRejectedMixedBatchDoesNotConsumeSeriesBudget|TestTelemetryIngestFailedPersistenceReleasesReservedSeries|TestTelemetryIngestConcurrentRequestsCannotExceedMaxSeries|TestTelemetryIngestSuccessfulPersistenceCommitsSeriesReservation|TestTelemetryIngestRepeatedExistingSeriesDoNotConsumeCapacity|TestTelemetryIngestCancellationReleasesReservedSeries' -v
cd backend && go test ./internal/domain/telemetry ./internal/application/usecases -race -count=1 -run 'TestSeriesBudget|TestTelemetryIngestRejectedMixedBatchDoesNotConsumeSeriesBudget|TestTelemetryIngestFailedPersistenceReleasesReservedSeries|TestTelemetryIngestConcurrentRequestsCannotExceedMaxSeries|TestTelemetryIngestSuccessfulPersistenceCommitsSeriesReservation|TestTelemetryIngestRepeatedExistingSeriesDoNotConsumeCapacity|TestTelemetryIngestCancellationReleasesReservedSeries' -v
cd backend && go test ./internal/domain/telemetry ./internal/application/usecases -race -count=20 -run 'TestSeriesBudgetConcurrentReserveCannotExceedMax|TestTelemetryIngestConcurrentRequestsCannotExceedMaxSeries|TestTelemetryIngestRejectedMixedBatchDoesNotConsumeSeriesBudget|TestTelemetryIngestFailedPersistenceReleasesReservedSeries|TestTelemetryIngestCancellationReleasesReservedSeries'
sindri run test --module backend
sindri run lint --module backend
```

Observed:

- `TestTelemetryIngestRejectedMixedBatchDoesNotConsumeSeriesBudget` PASS. A mixed batch with a valid `/checkout` series and forbidden `user.id` was denied and stored nothing. A later valid `/health` series succeeded with `MaxSeries=1`.
- `TestTelemetryIngestFailedPersistenceReleasesReservedSeries` PASS. Failed persistence stored nothing, and a later distinct series succeeded with `MaxSeries=1`.
- `TestTelemetryIngestConcurrentRequestsCannotExceedMaxSeries` PASS. Two concurrent distinct series with `MaxSeries=1` stored exactly one series.
- `TestTelemetryIngestSuccessfulPersistenceCommitsSeriesReservation` PASS. After a successful persist, a second distinct series was denied with `MaxSeries=1`.
- `TestTelemetryIngestRepeatedExistingSeriesDoNotConsumeCapacity` PASS. Repeating the committed series succeeded, and a new series was denied.
- `TestTelemetryIngestCancellationReleasesReservedSeries` PASS. A canceled metric ingest released the reserved series, and a later distinct series succeeded.
- Domain tests `TestSeriesBudgetRollbackReleasesReservation`, `TestSeriesBudgetCommitKeepsSeries`, `TestSeriesBudgetRollbackDoesNotRemoveCommitted`, `TestSeriesBudgetRepeatDoesNotConsumeCapacity` and `TestSeriesBudgetConcurrentReserveCannotExceedMax` PASS.
- The race-enabled cardinality commands PASS, including 20 repeats of the concurrent and leak regressions.
- `docs/architecture/dynamodb-data-model.md` now records hash-index lookup followed by a consistent current credential read.
- Previous WU-023 through WU-027 corrections remained in the backend suite.
- `sindri run test --module backend` PASS (`go test ./...` and `go test -race ./...`).
- `sindri run lint --module backend` (`go vet ./...`) PASS.
- AC-01 through AC-06 remain mandatory. ClickHouse store, DynamoDB credential, telemetry comparison, frontend, Playwright, Demo Lab and exact-head GitHub CI were not re-run as separate gated commands in this WU-028 implement pass.

### PR #40 remaining findings: unambiguous series identity and ClickHouse batch idempotency

Commands:

```text
cd backend && go test ./internal/domain/telemetry ./internal/application/usecases -count=1 -run 'TestSeriesIdentityDistinguishesDelimiterCollisions|TestTelemetryIngestRejectsDistinctSeriesWithCollidingLabelDelimiters' -v
cd backend && HEIMDALL_REQUIRE_TELEMETRY_STORE=1 go test ./internal/adapters/outbound/telemetry -count=1 -run TestClickHouseWriteBatchStoresAllOrNothing -v
cd backend && go test ./internal/domain/telemetry ./internal/application/usecases ./internal/adapters/outbound/telemetry -race -count=10 -run 'TestSeriesIdentityDistinguishesDelimiterCollisions|TestTelemetryIngestRejectsDistinctSeriesWithCollidingLabelDelimiters|TestClickHouseWriteBatchStoresAllOrNothing'
cd backend && HEIMDALL_REQUIRE_TELEMETRY_STORE=1 go test ./internal/adapters/outbound/telemetry -count=1 -v
cd backend && HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1 go test ./internal/adapters/outbound/dynamodb -count=1 -run 'TestIngestCredentialRepositoryIntegration|TestMonitorRepositoryIntegrationContract' -v
cd backend && HEIMDALL_RUN_JAVA_PRODUCER=1 go test ./internal/adapters/inbound/http -count=1 -run TestJavaProducerTraceRetrieval -v
cd backend && HEIMDALL_RUN_TELEMETRY_COMPARE=1 go test ./internal/telemetrycompare -count=1 -v
sindri validate
```

Observed:

- Before the correction, `{"a":"b|c=d"}` and `{"a":"b","c":"d"}` produced the same `checkout|requests|a=b|c=d` identity. Concurrent ClickHouse `WriteBatch` of one two-span batch stored 4 rows.
- After the correction, `TestSeriesIdentityDistinguishesDelimiterCollisions` PASS. Distinct delimiter-bearing label sets no longer share an identity. Repeated labels with a different map order keep the same identity.
- `TestTelemetryIngestRejectsDistinctSeriesWithCollidingLabelDelimiters` PASS. With `MaxSeries=1`, the second distinct colliding series was denied and stored nothing. Repeating the committed series succeeded.
- `TestClickHouseWriteBatchStoresAllOrNothing` PASS, including two concurrent writes of the same batch identity that left two spans. Twenty sequential repeats of that ClickHouse test PASS.
- The race-enabled identity and concurrent-batch command PASS.
- `HEIMDALL_REQUIRE_TELEMETRY_STORE=1 go test ./internal/adapters/outbound/telemetry -count=1 -v` PASS.
- `TestIngestCredentialRepositoryIntegration` and `TestMonitorRepositoryIntegrationContract` PASS with `HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1`.
- `TestJavaProducerTraceRetrieval` PASS in 8.62s with `HEIMDALL_RUN_JAVA_PRODUCER=1`.
- `TestCompareCandidatesWhenEnabled` PASS in 41.83s with `HEIMDALL_RUN_TELEMETRY_COMPARE=1`. ClickHouse ingest 17222510 µs, 13.9 records/s, query 25096 µs. Prometheus + Tempo + Loki ingest 16594449 µs, 14.5 records/s, query 179822 µs. This later lab run does not replace the ADR-0014 selection table.
- `sindri validate` PASSED: backend build, frontend build, backend lint, frontend lint, frontend typecheck, backend `go test ./...`, backend `go test -race ./...`, frontend unit tests (22 files, 129 tests).
- AC-01 through AC-06 remain mandatory. Frontend Playwright, Demo Lab and exact-head GitHub CI for this uncommitted correction were not re-run in this pass. The previous head `c53801f` had green PR #40 checks.

## Contracts

- [ADR-0013](../adr/0013-telemetry-ingestion.md) records transport, credentials, budgets and tenant binding.
- [ADR-0014](../adr/0014-telemetry-storage.md) records the measured store selection.
- Handbook T013 modules describe the implemented pipeline.
