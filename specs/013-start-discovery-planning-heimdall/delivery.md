# 013-start-discovery-planning-heimdall

**Feature**: 013-start-discovery-planning-heimdall
**Issue**: [#26 OpenTelemetry Ingestion Platform](https://github.com/joseernestoRH/heimdall/issues/26)
**Branch**: `feat/t013-otlp` from `main` @ `ee426bb`
**Status**: committed for pull request against `main`. T013 stays pending acceptance. Human review and exact-head GitHub CI remain required.

## What changes and why

T013 adds a tenant-safe OpenTelemetry ingest and query foundation for metrics, traces and logs. Producers send OTLP to authenticated Heimdall listeners. The server derives `ownerId` from a revocable ingest credential, rejects spoofed tenant fields, applies bounded budgets, redacts sensitive attributes and writes one ingest request atomically to `TelemetryStore`. Query uses the existing owner membership model and returns one stored trace plus correlated signals. DynamoDB remains the control plane. ClickHouse is the local telemetry store selected by [ADR-0014](../../docs/adr/0014-telemetry-storage.md). Existing monitor, check, incident, agent and secret tables are not migrated.

The live path is the authenticated Heimdall gateway. The Compose collector and AC-06 comparison stack are lab evidence. Unauthenticated comparison ingest ports stay unpublished. Local OTLP listeners bind loopback. HTTP authenticates before decode and accepts gzip after authentication. gRPC may apply transport receive-size limits first, then authenticates before application limits.

No T014 APM UI, AWS deploy, merge or extra GitHub issues are part of this delivery. T013 stays pending acceptance. T014 stays blocked until T013 is accepted.

## Requirements covered

`sindri trace` reported every requirement as done. Condensed matrix:

| Requirement | Work Units | Tests | Done |
|---|---|---|---|
| FR-001 | WU-002, WU-006, WU-011, WU-014, WU-022 | OTLP HTTP/gRPC, ingest, query, bind, isolation | yes |
| FR-002 | WU-002, WU-006, WU-011 | bind, ingest, isolation, spoof rejection | yes |
| FR-003 | WU-002, WU-005, WU-006, WU-016, WU-022 | two-owner isolation, ClickHouse owner filter, query | yes |
| FR-004 | WU-002, WU-006, WU-009, WU-012, WU-018 | HTTP/gRPC ingest of traces, metrics and logs; Java producer | yes |
| FR-005 | WU-002, WU-006, WU-009, WU-011 | query membership, ingest token cannot query | yes |
| FR-006 | WU-002, WU-004, WU-011 | credential create/list/rotate/revoke, DynamoDB integration | yes |
| FR-007 | WU-002, WU-007, WU-011, WU-014, WU-018, WU-022 | payload, records, gzip, rate, series, retention config | yes |
| FR-008 | WU-007, WU-011, WU-016 | overload counters, retries, dropped, cancellation | yes |
| FR-009 | WU-002, WU-008, WU-011 | redaction before store, generic errors | yes |
| FR-010 | WU-002, WU-005, WU-006, WU-009, WU-012, WU-016, WU-019 | owner trace retrieval, span cap, oversized store response | yes |
| FR-011 | WU-002, WU-010, WU-015 | retention window, ClickHouse expire/TTL | yes |
| FR-012 | WU-003, WU-004, WU-005, WU-010 | additive credential table, ClickHouse store | yes |
| FR-013 | WU-004, WU-006, WU-009, WU-016 | owner-scoped query contract, OpenAPI | yes |
| FR-014 | WU-001, WU-003, WU-005, WU-013, WU-017 | AC-06 comparison harness | yes |
| FR-015 | WU-001, WU-011, WU-017, WU-021, WU-022 | handbook, backlog, roadmap, ADRs | yes |
| FR-016 | WU-018 | gzip accept, oversize, unsupported encoding, unauthenticated gzip | yes |
| FR-017 | WU-020 | atomic WriteBatch, failed request stores nothing | yes |
| FR-018 | WU-022 | gRPC auth before record limit and rejection accounting | yes |
| NFR-001 | WU-002 | domain/application import boundaries | yes |
| NFR-002 | WU-002, WU-004, WU-006, WU-014, WU-022 | fail-closed ingest and query auth | yes |
| NFR-003 | WU-002, WU-003, WU-006, WU-013, WU-017 | loopback ingest, unpublished comparison ports | yes |
| NFR-004 | WU-007 | cancellation releases in-flight work | yes |
| NFR-005 | WU-004, WU-006, WU-011, WU-022 | existing HTTP contracts, frontend remaining green | yes |
| NFR-006 | WU-001, WU-003, WU-011, WU-017, WU-021, WU-022 | evidence records only commands that ran | yes |

Full file lists are available from `sindri trace`.

## How to test

Observed in this delivery pass:

```text
sindri validate
```

`sindri validate` PASSED: backend build, frontend build, backend lint, frontend lint, frontend typecheck, backend `go test ./...`, backend `go test -race ./...`, frontend unit tests (22 files, 129 tests). Report: `specs/013-start-discovery-planning-heimdall/validation.md`.

Previously recorded T013 evidence, not re-run in this delivery pass, lives in [`docs/operations/t013-ac-evidence.md`](../../docs/operations/t013-ac-evidence.md):

```text
cd backend && go test ./internal/adapters/inbound/otlp ./internal/adapters/inbound/http ./internal/application/usecases ./internal/domain/telemetry ./internal/domain/ingestcred -count=1
cd backend && HEIMDALL_REQUIRE_TELEMETRY_STORE=1 go test ./internal/adapters/outbound/telemetry -count=1
cd backend && HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1 go test ./internal/adapters/outbound/dynamodb -count=1 -run TestIngestCredentialRepositoryIntegration
cd backend && HEIMDALL_RUN_JAVA_PRODUCER=1 go test ./internal/adapters/inbound/http -count=1 -run TestJavaProducerTraceRetrieval
cd backend && HEIMDALL_RUN_TELEMETRY_COMPARE=1 go test ./internal/telemetrycompare -count=1
docker compose -f infrastructure/local/docker-compose.yml --profile telemetry up -d
cd frontend && npm run e2e
cd frontend && HEIMDALL_E2E_DEMO=1 HEIMDALL_E2E_AGENTS=1 npm run e2e:demo
```

Local operator path after credentials exist:

1. Start the API on loopback with the existing owner identity.
2. Create an ingest credential on `POST /api/v1/telemetry/credentials`.
3. POST OTLP to `http://127.0.0.1:4318/v1/traces` with `Authorization: Bearer <ingest token>`.
4. Retrieve the trace with `GET /api/v1/telemetry/traces/{traceId}` as the owning operator.

Exact-head GitHub CI has not been run.

## Risks, migration and rollback

Risks:

- Lab budgets (4 MiB, 10k records, 50 rps) are proposed local limits, not measured production capacity.
- ClickHouse is the local telemetry store. DynamoDB Local is not a production self-hosted database.
- Production exposure still requires threat-model review, auth, TLS, monitoring and incident recovery.
- ClickHouse store tests skip unless ClickHouse is reachable, except when `HEIMDALL_REQUIRE_TELEMETRY_STORE=1`. CI sets that gate.
- The named DynamoDB evidence step in `.github/workflows/go.yml` still lists the pre-T013 repository tests. `TestIngestCredentialRepositoryIntegration` runs under `go test ./...` when DynamoDB Local can start.
- README still describes an earlier MVP status line. Delivery added T013 local usage and documentation links without rewriting that pre-existing status text.
- Unrelated local files remain isolated in stash `t013-scope-isolation-unrelated-2026-12-27` and backup `/Users/joserodriguezhenriquez/Documents/workspace/LABS/heimdall-t013-unrelated-backup-20261227`. They are not part of this delivery.
- An AI review does not replace the human review required before merge.

Migration:

- Additive DynamoDB table `heimdall-ingest-credentials` for credential hashes.
- Additive ClickHouse table `heimdall.telemetry_records` when `HEIMDALL_CLICKHOUSE_ENDPOINT` is set.
- No rewrite of existing monitor, check, incident, membership, agent or secret tables.

Rollback:

- Revoke ingest credentials.
- Stop the `telemetry` Compose profile and delete local ClickHouse volumes.
- Delete additive credential records.
- Revert T013 commits.
- Monitors, checks, incidents, agents and secrets remain.

## Checklist

- [x] `sindri validate` passes
- [x] The review is approved
- [x] Documentation is updated
