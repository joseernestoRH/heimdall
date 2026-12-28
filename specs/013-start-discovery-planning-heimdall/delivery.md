# 013-start-discovery-planning-heimdall

**Feature**: 013-start-discovery-planning-heimdall
**Issue**: [#26 OpenTelemetry Ingestion Platform](https://github.com/joseernestoRH/heimdall/issues/26)
**Branch**: `feat/t013-otlp` from `main` @ `ee426bb`
**Status**: committed for pull request against `main`. T013 stays pending acceptance. Human review and exact-head GitHub CI remain required.

## What changes and why

T013 adds a tenant-safe OpenTelemetry ingest and query foundation for metrics, traces and logs. Producers send OTLP to authenticated Heimdall listeners. The server derives `ownerId` from a revocable ingest credential, rejects spoofed tenant fields, applies bounded budgets, redacts sensitive attributes and writes one ingest request atomically to `TelemetryStore`. Query uses the existing owner membership model and returns one stored trace plus correlated signals. DynamoDB remains the control plane. ClickHouse is the local telemetry store selected by [ADR-0014](../../docs/adr/0014-telemetry-storage.md). Existing monitor, check, incident, agent and secret tables are not migrated.

The live path is the authenticated Heimdall gateway. The Compose collector and AC-06 comparison stack are lab evidence. Unauthenticated comparison ingest ports stay unpublished. Local OTLP listeners bind loopback. HTTP authenticates before decode and accepts gzip after authentication. gRPC may apply transport receive-size limits first, then authenticates before application limits.

Since the first PR #40 commits, review amendments added fail-closed revocation against the current stored credential, admission before expensive decode, metric datapoint fidelity, a single retry elapsed deadline, idempotent persistence of one ingest request, owner `GET /signals` datapoint retrieval, OIDC viewer and ingest-token query checks, OTLP HTTP write-timeout alignment, an end-to-end OTLP/HTTP then `GET /signals` proof, and concurrency-safe series reservation. Metric ingest now validates the complete batch, reserves new series, commits the reservation only after successful persistence, and rolls back on validation failure, storage failure, exhausted retries or cancellation. Rollback never removes a previously committed series. Repeating an already committed series does not consume additional capacity.

No T014 APM UI, AWS deploy, merge or extra GitHub issues are part of this delivery. T013 stays pending acceptance. T014 stays blocked until T013 is accepted.

## Requirements covered

`sindri trace` reported every requirement as done. Condensed matrix:

| Requirement | Work Units | Tests | Done |
|---|---|---|---|
| FR-001 | WU-002, WU-006, WU-011, WU-014, WU-022 | OTLP HTTP/gRPC, ingest, query, bind, isolation | yes |
| FR-002 | WU-002, WU-006, WU-011 | bind, ingest, isolation, spoof rejection | yes |
| FR-003 | WU-002, WU-005, WU-006, WU-016, WU-022, WU-027 | two-owner isolation, ClickHouse owner filter, query | yes |
| FR-004 | WU-002, WU-006, WU-009, WU-012, WU-018, WU-024 | HTTP/gRPC ingest of traces, metrics and logs; Java producer | yes |
| FR-005 | WU-002, WU-006, WU-009, WU-011, WU-026 | query membership, ingest token cannot query | yes |
| FR-006 | WU-002, WU-004, WU-011, WU-023, WU-026 | credential create/list/rotate/revoke, fail-closed revoke | yes |
| FR-007 | WU-002, WU-007, WU-011, WU-014, WU-018, WU-022, WU-024, WU-025, WU-028 | payload, records, gzip, rate, series reservation, retention config | yes |
| FR-008 | WU-007, WU-011, WU-016, WU-024, WU-025 | overload counters, retries, dropped, cancellation | yes |
| FR-009 | WU-002, WU-008, WU-011 | redaction before store, generic errors | yes |
| FR-010 | WU-002, WU-005, WU-006, WU-009, WU-012, WU-016, WU-019 | owner trace retrieval, span cap, oversized store response | yes |
| FR-011 | WU-002, WU-010, WU-015 | retention window, ClickHouse expire/TTL | yes |
| FR-012 | WU-003, WU-004, WU-005, WU-010 | additive credential table, ClickHouse store | yes |
| FR-013 | WU-004, WU-006, WU-009, WU-016, WU-026, WU-027 | owner-scoped query contract, OpenAPI, GET /signals | yes |
| FR-014 | WU-001, WU-003, WU-005, WU-013, WU-017 | AC-06 comparison harness | yes |
| FR-015 | WU-001, WU-011, WU-017, WU-021, WU-022 | handbook, backlog, roadmap, ADRs | yes |
| FR-016 | WU-018 | gzip accept, oversize, unsupported encoding, unauthenticated gzip | yes |
| FR-017 | WU-020, WU-025 | atomic WriteBatch, failed request stores nothing | yes |
| FR-018 | WU-022, WU-024 | gRPC auth before record limit and rejection accounting | yes |
| FR-019 | WU-023, WU-028 | current credential read after hash lookup, concurrent rotate/revoke | yes |
| FR-020 | WU-024 | admission before decode, gRPC auth before transform | yes |
| FR-021 | WU-024, WU-026, WU-027, WU-028 | metric value, timestamp, labels, forbidden labels | yes |
| FR-022 | WU-025, WU-026 | retry elapsed deadline, cancellation reaches store | yes |
| FR-023 | WU-025 | stable batch identity, lost-ack reconcile | yes |
| FR-024 | WU-026, WU-027 | owner GET /signals metric datapoints | yes |
| FR-025 | WU-026 | OIDC viewer query allowed, credential management forbidden | yes |
| FR-026 | WU-026 | OTLP HTTP write timeout at least retry elapsed budget | yes |
| FR-027 | WU-028 | reserve, commit after persist, rollback without consuming MaxSeries | yes |
| NFR-001 | WU-002 | domain/application import boundaries | yes |
| NFR-002 | WU-002, WU-004, WU-006, WU-014, WU-022, WU-023, WU-026, WU-027 | fail-closed ingest and query auth | yes |
| NFR-003 | WU-002, WU-003, WU-006, WU-013, WU-017 | loopback ingest, unpublished comparison ports | yes |
| NFR-004 | WU-007, WU-025, WU-026 | cancellation releases in-flight work | yes |
| NFR-005 | WU-004, WU-006, WU-011, WU-022 | existing HTTP contracts, frontend remaining green | yes |
| NFR-006 | WU-001, WU-003, WU-011, WU-017, WU-021, WU-022, WU-023–WU-028 | evidence records only commands that ran | yes |

Full file lists are available from `sindri trace`.

### Acceptance scenarios

| Scenario | Proof |
|---|---|
| US1.1 two owners, same `checkout` | `TestTwoOwnersWithCheckoutStayIsolated`, `TestTwoOwnersStayIsolatedOnClickHouse`, `TestOTLPGRPCTwoOwnersWithCheckoutStayIsolated` |
| US1.2 spoofed tenant | `TestBindOwnerRejectsSpoofedTenantAttributes`, `TestTelemetryIngestBindsCredentialOwnerAndRejectsSpoof` |
| US1.3 missing/revoked credential | `TestOTLPHTTPRejectsMissingCredentialAndStoresNothing`, `TestOTLPGRPCRejectsMissingInvalidAndRevokedCredentialsAndStoresNothing`, `TestTelemetryIngestRejectsMissingOrRevokedCredential` |
| US1.4 query independent of ingest credential | `TestTelemetryQueryRejectsIngestCredentialAndForeignOwner`, `TestTelemetryQueryIsOwnerScoped` |
| US1.5 OIDC viewer query | `TestTelemetryOIDCViewerCanQueryAndCannotManageCredentials` |
| US1.6 OIDC viewer cannot manage credentials | `TestTelemetryOIDCViewerCanQueryAndCannotManageCredentials` |
| US1.7 ingest token on OIDC query API | `TestTelemetryQueryOIDCRejectsIngestCredentialAndAllowsMember` |
| US1.8 unauthenticated gRPC, including overflow | `TestOTLPGRPCUnauthenticatedRecordOverflowReturnsUnauthorizedAndLeavesQuota`, `TestOTLPGRPCUnauthenticatedRequestDoesNotTransformOrConsumeQuota` |
| US1.9 stale hash after revoke | `TestAuthenticateRejectsStaleHashIndexAfterRevoke` |
| US1.10 concurrent rotate/revoke | `TestServiceRotateCannotResurrectInterleavedRevoke`, `TestRotateCannotResurrectConcurrentRevoke` |
| US2.1 overload accounting | `TestTelemetryIngestAccountsOverloadAndRetries`, `TestTelemetryIngestOverloadIncrementsDropped` |
| US2.2 cancellation releases slot | `TestTelemetryIngestCancellationReleasesInFlight` |
| US2.3 oversized payload | `TestOTLPHTTPRejectsOversizedPayloadBeforeStorage` |
| US2.4 authenticated gzip | `TestOTLPHTTPAcceptsAuthenticatedGzipTrace`, `TestOTLPHTTPRejectsGzipDecompressedOversizeBeforeStorage` |
| US2.5 later record fails | `TestTelemetryIngestFailedLaterRecordStoresNothing` |
| US2.6 authenticated gRPC application limit | `TestOTLPGRPCAuthenticatedRecordOverflowRejectedAfterCredentialCheck` |
| US2.7 concurrent admission | `TestOTLPHTTPConcurrentLargeRequestsStayAdmittedAndRelease` |
| US2.8 retry elapsed budget | `TestTelemetryIngestSlowStoreStopsAtRetryDeadlineAndReleasesSlot`, `TestTelemetryIngestRetriesStayInsideElapsedBudget` |
| US2.9 lost acknowledgement | `TestTelemetryIngestLostAckDoesNotDuplicateAndReconcileSucceeds`, `TestClickHouseWriteBatchStoresAllOrNothing` |
| US2.10 HTTP write timeout | `TestOTLPHTTPWriteTimeoutMatchesRetryElapsedBudget` |
| US2.11 series reservation lifecycle | `TestTelemetryIngestRejectedMixedBatchDoesNotConsumeSeriesBudget`, `TestTelemetryIngestFailedPersistenceReleasesReservedSeries`, `TestTelemetryIngestConcurrentRequestsCannotExceedMaxSeries`, `TestTelemetryIngestSuccessfulPersistenceCommitsSeriesReservation`, `TestTelemetryIngestRepeatedExistingSeriesDoNotConsumeCapacity`, `TestTelemetryIngestCancellationReleasesReservedSeries`, `TestSeriesBudgetRollbackDoesNotRemoveCommitted` |
| US3.1 redaction before store | `TestTelemetryIngestRedactsSensitiveAttributesBeforeStore` |
| US3.2 logs and errors omit secrets | `TestOTLPHTTPRedactsSensitiveAttributesAndOmitsSecretsFromErrors` |
| US4.1 Java producer | `TestJavaProducerTraceRetrieval` with `HEIMDALL_RUN_JAVA_PRODUCER=1` (gated; recorded in evidence) |
| US4.2 oversized serialized trace | `TestClickHouseGetTraceReturnsSpansWhenSerializedResponseExceedsIngestBudget` (store-level; query uses the same store method) |
| US4.3 foreign owner trace | `TestTelemetryQueryRejectsIngestCredentialAndForeignOwner` |
| US4.4 two datapoints via GET /signals | `TestTelemetryQueryReturnsOTLPMetricDatapointsForOwner`. gRPC two-datapoint round-trip is `TestOTLPGRPCRoundTripsTwoMetricDatapoints` at `ListSignals`. |
| US4.5 forbidden labels and cardinality overflow | `TestOTLPHTTPRejectsForbiddenDatapointLabelAndCardinalityOverflow`, `TestOTLPGRPCRejectsForbiddenDatapointLabelAndCardinalityOverflow` |
| US5.1 / US5.2 retention | `TestClickHouseExpireRemovesOldRecordsAndKeepsInWindow` |
| US6.1 / US6.2 storage comparison | AC-06 commands recorded in `docs/operations/t013-ac-evidence.md` and ADR-0014 |

## How to test

Observed in this delivery pass:

```text
sindri validate
```

`sindri validate` PASSED: backend build, frontend build, backend lint, frontend lint, frontend typecheck, backend `go test ./...`, backend `go test -race ./...`, frontend unit tests (22 files, 129 tests). Report: `specs/013-start-discovery-planning-heimdall/validation.md`.

WU-028 cardinality commands recorded in evidence, not re-run as a separate named pass in this delivery:

```text
cd backend && go test ./internal/domain/telemetry ./internal/application/usecases -count=1 -run 'TestSeriesBudget|TestTelemetryIngestRejectedMixedBatchDoesNotConsumeSeriesBudget|TestTelemetryIngestFailedPersistenceReleasesReservedSeries|TestTelemetryIngestConcurrentRequestsCannotExceedMaxSeries|TestTelemetryIngestSuccessfulPersistenceCommitsSeriesReservation|TestTelemetryIngestRepeatedExistingSeriesDoNotConsumeCapacity|TestTelemetryIngestCancellationReleasesReservedSeries' -v
cd backend && go test ./internal/domain/telemetry ./internal/application/usecases -race -count=1 -run 'TestSeriesBudget|TestTelemetryIngestRejectedMixedBatchDoesNotConsumeSeriesBudget|TestTelemetryIngestFailedPersistenceReleasesReservedSeries|TestTelemetryIngestConcurrentRequestsCannotExceedMaxSeries|TestTelemetryIngestSuccessfulPersistenceCommitsSeriesReservation|TestTelemetryIngestRepeatedExistingSeriesDoNotConsumeCapacity|TestTelemetryIngestCancellationReleasesReservedSeries' -v
```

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
5. Retrieve correlated metric datapoints with `GET /api/v1/telemetry/traces/{traceId}/signals`.

Exact-head GitHub CI has not been run.

## Risks, migration and rollback

Risks:

- Lab budgets (4 MiB, 10k records, 50 rps, 10k series) are proposed local limits, not measured production capacity.
- ClickHouse is the local telemetry store. DynamoDB Local is not a production self-hosted database.
- Production exposure still requires threat-model review, auth, TLS, monitoring and incident recovery.
- ClickHouse store tests skip unless ClickHouse is reachable, except when `HEIMDALL_REQUIRE_TELEMETRY_STORE=1`.
- Default backend tests skip DynamoDB credential integration unless DynamoDB Local can start or `HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1` is set.
- `TestJavaProducerTraceRetrieval` and `TestCompareCandidatesWhenEnabled` skip unless their environment gates are set. Earlier evidence records those runs.
- US4.2 proof of a >4 MiB serialized retrieval is store-level `GetTrace`, not the HTTP operator route. The query path uses the same store method and does not apply the ingest 4 MiB cap.
- Retention expiry is proved on ClickHouse `Expire`. The poller itself has no dedicated test.
- OpenAPI contract tests cover credential create/list, not the trace or signals routes. Those routes are published in `docs/api/openapi.yaml` and covered by query tests.
- If the store cannot be reached to confirm whether an ambiguous write landed, ingest fails closed and does not claim that nothing was stored.
- FR-021 still says cardinality counts each decoded point. FR-027 and the implementation treat a repeated existing series as capacity-neutral. Capacity is unique series identity.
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
