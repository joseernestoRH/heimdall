# Tasks: T013 OpenTelemetry Ingestion Platform

**Feature**: 013-start-discovery-planning-heimdall | **Spec**: [spec.md](spec.md) | **Plan**: [plan.md](plan.md)

<!-- Format: - [ ] T001 [P] [US1] Action with the exact file path (FR-001)
     [P]   can run in parallel: different files, no pending dependency
     [US1] user story; omit it in Setup, Foundation and Polish
     Checkboxes are updated by `sindri wu done`. Do not tick them by hand. -->

## Phase 1: Setup

- [x] T001 Confirm `main` after PR #39, create `feat/t013-otlp`, and reuse `specs/013-start-discovery-planning-heimdall/spec.md` without a new feature number or issue (FR-015)
- [x] T002 Record verified official image versions for the collector, candidate stores and Java agent in `specs/013-start-discovery-planning-heimdall/research.md` (FR-014) (NFR-006)

## Phase 2: Foundation

- [x] T003 Write failing ingest-credential domain tests in `backend/internal/domain/ingestcred/credential_test.go` (FR-001) (FR-006) (NFR-002)
- [x] T004 Implement hash, rotate overlap and revoke rules in `backend/internal/domain/ingestcred/credential.go` (FR-001) (FR-006) (NFR-002)
- [x] T005 Write failing tenant-bind, redaction, cardinality and retention tests in `backend/internal/domain/telemetry/bind_test.go`, `backend/internal/domain/telemetry/redact_test.go`, `backend/internal/domain/telemetry/cardinality_test.go` and `backend/internal/domain/telemetry/retention_test.go` (FR-002) (FR-003) (FR-007) (FR-009) (FR-011)
- [x] T006 Implement tenant bind, redaction, cardinality and retention rules in `backend/internal/domain/telemetry/bind.go`, `backend/internal/domain/telemetry/redact.go`, `backend/internal/domain/telemetry/cardinality.go` and `backend/internal/domain/telemetry/retention.go` (FR-002) (FR-003) (FR-007) (FR-009) (FR-011) (NFR-001)
- [x] T007 Create ingest, query, credential and store ports in `backend/internal/application/ports/telemetry.go` (FR-004) (FR-005) (FR-010) (NFR-001)
- [x] T008 Create in-memory credential and telemetry fakes in `backend/internal/adapters/outbound/memory/ingest_credential_repository.go` and `backend/internal/adapters/outbound/memory/telemetry_repository.go` (NFR-001)
- [x] T009 Add proposed telemetry bind addresses and budgets in `backend/internal/platform/config/config.go` and `backend/internal/platform/config/config_test.go` (FR-007) (NFR-003)

## Phase 3: User Story 6 (P1)

**Goal**: Compare Prometheus-compatible metrics plus Tempo/Loki against ClickHouse on a reproducible local workload and publish a measured ADR before freezing the telemetry adapter.

**Independent test**: Run the documented comparison workload against both candidate stacks and record only measured ingest, query, disk, resource, retention, license and operational-cost results.

- [x] T010 [US6] Add a loopback `telemetry` Compose profile with both candidate stacks in `infrastructure/local/docker-compose.yml`, `infrastructure/local/telemetry/collector-compare.yaml`, `infrastructure/local/telemetry/prometheus.yml`, `infrastructure/local/telemetry/tempo.yaml`, `infrastructure/local/telemetry/loki.yaml` and `infrastructure/local/telemetry/clickhouse.xml` (FR-014) (NFR-003)
- [x] T011 [US6] Write the comparison harness in `backend/internal/telemetrycompare/workload.go` and `backend/internal/telemetrycompare/compare_test.go` (FR-014) (SC-007)
- [x] T012 [US6] Run the comparison and record only measured results in `specs/013-start-discovery-planning-heimdall/research.md` and `docs/operations/t013-ac-evidence.md` (FR-014) (NFR-006) (SC-007)
- [x] T013 [US6] Write the measured storage ADR in `docs/adr/0014-telemetry-storage.md` with selected store, rejected alternatives and rollback (FR-012) (FR-014) (SC-007)

## Phase 4: User Story 1 (P1)

**Goal**: Authenticated ingest and owner-scoped query keep two owners isolated, including identical service names and spoofed tenant fields.

**Independent test**: Ingest identical service names for two owners, then query each owner and attempt spoofed tenant attributes or headers.

- [x] T014 [US1] Write failing credential use-case and HTTP tests in `backend/internal/application/usecases/ingest_credentials_test.go` and `backend/internal/adapters/inbound/http/telemetry_credentials_test.go` (FR-006) (NFR-002)
- [x] T015 [US1] Implement credential create, list, rotate and revoke in `backend/internal/application/usecases/ingest_credentials.go`, `backend/internal/adapters/outbound/dynamodb/ingest_credential_repository.go`, `backend/internal/adapters/outbound/dynamodb/ingest_credential_table.go`, `backend/internal/adapters/outbound/dynamodb/ingest_credential_integration_test.go`, `backend/internal/adapters/inbound/http/telemetry.go`, `backend/internal/adapters/inbound/http/server.go`, `docs/api/openapi.yaml`, `backend/internal/platform/config/config.go`, `backend/cmd/heimdall/main.go` and `backend/internal/adapters/inbound/http/openapi_contract_test.go` (FR-006) (FR-012) (FR-013) (NFR-005)
- [x] T016 [US1] Implement the AC-06 selected telemetry store adapter in `backend/internal/adapters/outbound/telemetry/store.go` and `backend/internal/adapters/outbound/telemetry/store_integration_test.go` (FR-003) (FR-010) (FR-012) (FR-014)
- [x] T017 [US1] Write failing OTLP authentication, tenant-bind and spoof tests in `backend/internal/adapters/inbound/otlp/http_test.go`, `backend/internal/adapters/inbound/otlp/grpc_test.go` and `backend/internal/application/usecases/telemetry_ingest_test.go` (FR-001) (FR-002) (FR-003) (FR-004) (NFR-002)
- [x] T018 [US1] Implement the authenticated OTLP HTTP and gRPC gateway in `backend/internal/adapters/inbound/otlp/http.go`, `backend/internal/adapters/inbound/otlp/grpc.go`, `backend/internal/adapters/inbound/otlp/server.go`, `backend/internal/application/usecases/telemetry_ingest.go`, `infrastructure/local/telemetry/collector.yaml`, `backend/internal/platform/config/config.go`, `backend/cmd/heimdall/main.go`, `backend/go.mod` and `backend/go.sum` (FR-001) (FR-002) (FR-004) (NFR-003)
- [x] T019 [US1] Prove two-owner isolation with identical `service.name` in `backend/internal/adapters/inbound/otlp/isolation_integration_test.go` (FR-003) (SC-001) (SC-002)
- [x] T020 [US1] Implement owner-scoped query independent of ingest credentials in `backend/internal/application/usecases/telemetry_query.go`, `backend/internal/application/usecases/telemetry_query_test.go`, `backend/internal/adapters/inbound/http/telemetry.go`, `backend/internal/adapters/inbound/http/telemetry_query_test.go`, `backend/internal/adapters/inbound/http/server.go` and `docs/api/openapi.yaml` (FR-005) (FR-010) (FR-013) (NFR-002) (NFR-005)

## Phase 5: User Story 2 (P1)

**Goal**: Overload keeps memory bounded and reports accepted, rejected, retried and dropped telemetry.

**Independent test**: Drive ingest above the configured budget and read the overload counters.

- [x] T021 [US2] Write failing overload, cancellation and oversize tests in `backend/internal/application/usecases/telemetry_ingest_test.go` and `backend/internal/adapters/inbound/otlp/http_test.go` (FR-007) (FR-008) (NFR-004)
- [x] T022 [US2] Enforce payload, rate, in-flight, queue, retry and collector memory limits in `backend/internal/application/usecases/telemetry_ingest.go`, `backend/internal/adapters/inbound/otlp/http.go`, `backend/internal/adapters/inbound/otlp/grpc.go`, `infrastructure/local/telemetry/collector.yaml` and `backend/internal/platform/config/config.go` (FR-007) (FR-008) (SC-003)
- [x] T023 [US2] Record accepted, rejected, retried and dropped counts and release in-flight work on cancel in `backend/internal/application/usecases/telemetry_ingest.go` and `backend/internal/adapters/inbound/otlp/server.go` (FR-008) (NFR-004) (SC-003)

## Phase 6: User Story 3 (P1)

**Goal**: Sensitive attributes are redacted before persistence and never reappear in query results or logs.

**Independent test**: Ingest records with forbidden attributes and confirm stored and returned data no longer contain the raw values.

- [x] T024 [US3] Write failing redaction persistence and log tests in `backend/internal/application/usecases/telemetry_ingest_test.go` and `backend/internal/adapters/inbound/otlp/http_test.go` (FR-009) (SC-004)
- [x] T025 [US3] Redact configured sensitive attributes before persistence and keep payloads and credentials out of logs in `backend/internal/application/usecases/telemetry_ingest.go`, `backend/internal/domain/telemetry/redact.go` and `backend/internal/adapters/inbound/otlp/server.go` (FR-009) (SC-004)

## Phase 7: User Story 4 (P1)

**Goal**: A local Java agent emits correlated metrics, spans and logs, and the owning operator can retrieve one trace.

**Independent test**: Run a local Java producer with synthetic traffic, ingest the three signals, then retrieve one trace.

- [x] T026 [US4] Add the local Java agent producer fixture in `infrastructure/local/telemetry/java-producer/Dockerfile`, `infrastructure/local/telemetry/java-producer/pom.xml` and `infrastructure/local/telemetry/java-producer/src/main/java/heimdall/demo/Producer.java` (FR-004) (SC-005)
- [x] T027 [US4] Write failing trace-retrieval tests in `backend/internal/application/usecases/telemetry_query_test.go` and `backend/internal/adapters/inbound/http/telemetry_query_test.go` (FR-010) (FR-013)
- [x] T028 [US4] Retrieve one owner-scoped trace and correlated signals, returning not found for a foreign owner, in `backend/internal/application/usecases/telemetry_query.go`, `backend/internal/adapters/inbound/http/telemetry.go`, `backend/internal/adapters/outbound/telemetry/store.go` and `backend/internal/adapters/inbound/http/java_producer_integration_test.go` (FR-005) (FR-010) (SC-005)

## Phase 8: User Story 5 (P2)

**Goal**: Telemetry older than the retention window is deleted; in-window data remains queryable; control-plane records stay unchanged.

**Independent test**: Store records on both sides of the retention boundary and run expiry.

- [x] T029 [US5] Write failing retention expiry tests in `backend/internal/domain/telemetry/retention_test.go` and `backend/internal/adapters/outbound/telemetry/store_integration_test.go` (FR-011) (SC-006)
- [x] T030 [US5] Delete expired telemetry and keep in-window records queryable in `backend/internal/application/usecases/telemetry_retention.go`, `backend/internal/adapters/outbound/telemetry/store.go`, `backend/internal/adapters/inbound/scheduler/telemetry_retention.go` and `backend/cmd/heimdall/main.go` (FR-011) (FR-012) (SC-006)

## Final Phase: Polish

- [x] T031 Write the ingest trust-model ADR in `docs/adr/0013-telemetry-ingestion.md` (FR-001) (FR-002) (FR-005) (FR-006) (FR-007) (FR-008) (FR-009)
- [x] T032 Update `docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md`, `docs/governance/ordered-backlog.md`, `docs/roadmap.md` and `docs/architecture/overview.md` with implemented T013 facts only (FR-015)
- [x] T033 Record only executed commands and measurements in `docs/operations/t013-ac-evidence.md` (NFR-006)
- [x] T034 Add a local telemetry integration gate without skipping existing DynamoDB checks in `.github/workflows/go.yml` (NFR-005) (NFR-006)
- [x] T035 Run backend, frontend, DynamoDB and Demo Lab regression for T013 (NFR-005)

## Phase 9: Review corrections

**Goal**: Close the rejected T013 review without rewriting completed Work Units.

- [x] T036 [US4] Correlate Java producer metrics to the retrieved trace identity in `backend/internal/adapters/inbound/otlp/decode.go`, `backend/internal/adapters/inbound/otlp/http_test.go` and `backend/internal/adapters/inbound/http/java_producer_integration_test.go`, changing T028 (FR-004) (FR-010) (SC-005)
- [x] T037 [US6] Unpublish unauthenticated comparison ingest and run AC-06 on the Compose network in `infrastructure/local/docker-compose.yml`, `infrastructure/local/telemetry/collector-compare.yaml`, `infrastructure/local/telemetry/prometheus.yml`, `infrastructure/local/telemetry/tempo.yaml`, `infrastructure/local/telemetry/loki.yaml` and `backend/internal/telemetrycompare/compare_test.go`, changing T010 and T011 (NFR-003) (FR-014)
- [x] T038 [US2] Apply configured ingest budgets, authenticate HTTP ingest before decode and back off store retries in `backend/cmd/heimdall/main.go`, `backend/internal/adapters/inbound/otlp/http.go`, `backend/internal/adapters/inbound/otlp/grpc.go`, `backend/internal/adapters/inbound/otlp/server.go`, `backend/internal/application/usecases/telemetry_ingest.go`, `backend/internal/adapters/inbound/otlp/http_test.go` and `backend/internal/application/usecases/telemetry_ingest_test.go`, changing T018 and T022 (FR-001) (FR-007) (NFR-002)
- [x] T039 [US5] Start telemetry retention independently of the check scheduler and set ClickHouse TTL from the configured window in `backend/cmd/heimdall/main.go`, `backend/internal/adapters/outbound/telemetry/store.go` and `backend/internal/adapters/outbound/telemetry/store_integration_test.go`, changing T030 (FR-011)
- [x] T040 [US1] Return not found for a foreign signals read, prove two-owner OTLP isolation on ClickHouse and assert the dropped counter in `backend/internal/adapters/inbound/http/telemetry.go`, `backend/internal/adapters/inbound/http/telemetry_query_test.go`, `backend/internal/application/usecases/telemetry_query.go`, `backend/internal/adapters/inbound/otlp/isolation_integration_test.go` and `backend/internal/application/usecases/telemetry_ingest_test.go`, changing T019, T020 and T023 (FR-003) (FR-008) (FR-010) (FR-013) (SC-001) (SC-003)
- [x] T041 Align `docs/adr/0014-telemetry-storage.md`, `docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md` and `docs/operations/t013-ac-evidence.md` with the implemented gateway-to-store path and re-measured AC-04/NFR-003 results, and keep unrelated T011 screenshots, `frontend/AGENTS.md` and leftover T012 artifacts out of the T013 delivery, changing T013, T032 and T033 (FR-014) (FR-015) (NFR-006)

## Phase 10: Review corrections 2026-12-27

**Goal**: Close the second rejected T013 review without rewriting completed Work Units.

- [x] T042 [US2] Accept authenticated OTLP/HTTP gzip and bound decompressed size in `backend/internal/adapters/inbound/otlp/http.go`, `backend/internal/adapters/inbound/otlp/http_test.go` and `backend/internal/adapters/inbound/otlp/server.go`, changing T018 and T038 (FR-004) (FR-007) (FR-016)
- [x] T043 [US4] Retrieve a stored owner trace up to the span cap when the ClickHouse response exceeds 4 MiB in `backend/internal/adapters/outbound/telemetry/store.go` and `backend/internal/adapters/outbound/telemetry/store_integration_test.go`, changing T016 and T028 (FR-010) (SC-009)
- [x] T044 [US1] Persist every accepted record of one ingest request together in `backend/internal/application/ports/telemetry.go`, `backend/internal/application/usecases/telemetry_ingest.go`, `backend/internal/application/usecases/telemetry_ingest_test.go`, `backend/internal/adapters/outbound/memory/telemetry_repository.go`, `backend/internal/adapters/outbound/telemetry/store.go` and `backend/internal/adapters/outbound/telemetry/store_integration_test.go`, changing T018 and T022 (FR-017) (SC-010)
- [x] T045 Align `docs/adr/0013-telemetry-ingestion.md`, `docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md` and `docs/operations/t013-ac-evidence.md` with gzip ingest, span-cap retrieval and atomic ingest, and keep unrelated T011 screenshots, `frontend/AGENTS.md`, leftover T012 artifacts and Sindri workflow files out of the T013 delivery, changing T031, T032, T033 and T041 (FR-015) (NFR-006)

## Phase 11: Review corrections 2026-12-27 evening

**Goal**: Close the 2026-12-27 NEEDS_REVISION review without rewriting completed Work Units.

- [x] T046 [US1] Restore `feat/t013-otlp`, isolate unrelated dirty files, authenticate OTLP/gRPC before application limits, add gRPC regression tests, update ADR-0013, the handbook and evidence, and run pending Playwright and Demo Lab checks in `backend/internal/adapters/inbound/otlp/grpc.go`, `backend/internal/adapters/inbound/otlp/grpc_test.go`, `docs/adr/0013-telemetry-ingestion.md`, `docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md` and `docs/operations/t013-ac-evidence.md`, changing T001, T018, T038 and T045 (FR-001) (FR-003) (FR-007) (FR-015) (FR-018) (NFR-002) (NFR-005) (NFR-006) (SC-011)

## Phase 12: PR #40 review corrections 2026-12-27

**Goal**: Close the PR #40 NEEDS_REVISION findings without rewriting completed Work Units.

- [x] T047 [US1] Make ingest-credential revocation fail closed against current stored state and concurrent rotate/revoke in `backend/internal/application/usecases/ingest_credentials.go`, `backend/internal/application/usecases/ingest_credentials_test.go`, `backend/internal/adapters/outbound/dynamodb/ingest_credential_repository.go`, `backend/internal/adapters/outbound/dynamodb/ingest_credential_integration_test.go`, `backend/internal/adapters/outbound/memory/ingest_credential_repository.go`, `docs/adr/0013-telemetry-ingestion.md` and `docs/operations/t013-ac-evidence.md`, changing T015 (FR-006) (FR-019) (NFR-002) (SC-012)
- [x] T048 [US2] Reserve ingest admission before expensive decode, bound normalized batch expansion, persist metric datapoint values and label-aware cardinality, and add HTTP/gRPC/Java regression tests in `backend/internal/adapters/inbound/otlp/decode.go`, `backend/internal/adapters/inbound/otlp/http.go`, `backend/internal/adapters/inbound/otlp/grpc.go`, `backend/internal/adapters/inbound/otlp/http_test.go`, `backend/internal/adapters/inbound/otlp/grpc_test.go`, `backend/internal/application/ports/telemetry.go`, `backend/internal/application/usecases/telemetry_ingest.go`, `backend/internal/application/usecases/telemetry_ingest_test.go`, `backend/internal/domain/telemetry/cardinality.go`, `backend/internal/adapters/outbound/telemetry/store.go`, `backend/internal/adapters/outbound/memory/telemetry_repository.go`, `backend/internal/adapters/inbound/http/java_producer_integration_test.go`, `backend/internal/adapters/inbound/http/telemetry.go`, `docs/api/openapi.yaml`, `docs/adr/0013-telemetry-ingestion.md` and `docs/operations/t013-ac-evidence.md`, changing T018, T022, T028, T036 and T046 (FR-004) (FR-007) (FR-008) (FR-018) (FR-020) (FR-021) (SC-005) (SC-013) (SC-014)
- [x] T049 [US2] Enforce one retry elapsed deadline on store attempts and make persistence of one ingest request idempotent after a lost acknowledgement in `backend/internal/application/usecases/telemetry_ingest.go`, `backend/internal/application/usecases/telemetry_ingest_test.go`, `backend/internal/application/ports/telemetry.go`, `backend/internal/adapters/outbound/telemetry/store.go`, `backend/internal/adapters/outbound/telemetry/store_integration_test.go`, `backend/internal/adapters/outbound/memory/telemetry_repository.go`, `docs/adr/0013-telemetry-ingestion.md`, `docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md` and `docs/operations/t013-ac-evidence.md`, changing T022, T023 and T044 (FR-007) (FR-008) (FR-017) (FR-022) (FR-023) (NFR-004) (SC-003) (SC-010) (SC-015) (SC-016)

## Phase 13: Review corrections 2026-12-27 later

**Goal**: Close the remaining T013 review findings without rewriting completed Work Units.

- [x] T050 [US1] Prove owner `GET /signals` metric datapoints, OIDC viewer query and credential denial, OIDC rejection of ingest-token query auth, and OTLP HTTP write-timeout alignment with the retry budget in `backend/internal/adapters/inbound/http/telemetry_query_test.go`, `backend/internal/adapters/inbound/http/telemetry_credentials_test.go`, `backend/internal/adapters/inbound/http/java_producer_integration_test.go`, `backend/internal/adapters/inbound/otlp/server.go`, `backend/internal/adapters/inbound/otlp/http_test.go`, `docs/adr/0013-telemetry-ingestion.md`, `docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md` and `docs/operations/t013-ac-evidence.md`, changing T020, T028, T047, T048 and T049 (FR-005) (FR-006) (FR-013) (FR-021) (FR-022) (FR-024) (FR-025) (FR-026) (NFR-002) (NFR-004) (NFR-006) (SC-005) (SC-017) (SC-018) (SC-019) (SC-020)

## Phase 14: Review corrections 2026-12-27 remaining

**Goal**: Close the remaining US4 scenario 4 acceptance gap without rewriting completed Work Units.

- [x] T051 [US4] Prove that two distinct metric datapoints ingested over authenticated OTLP/HTTP round-trip through owner `GET /api/v1/telemetry/traces/{traceId}/signals` and stay hidden from a foreign owner in `backend/internal/adapters/inbound/http/telemetry_query_test.go` and `docs/operations/t013-ac-evidence.md`, changing T048 and T050 (FR-003) (FR-013) (FR-021) (FR-024) (NFR-002) (NFR-006) (SC-001) (SC-014) (SC-017)

## Phase 15: Review corrections 2026-12-27 cardinality

**Goal**: Close the remaining cardinality accounting defect without rewriting completed Work Units.

- [x] T052 [US2] Validate the complete ingest batch before changing the committed series budget, reserve new series concurrently, commit reservations only after successful persistence, and roll reservations back without removing previously committed series in `backend/internal/domain/telemetry/cardinality.go`, `backend/internal/domain/telemetry/cardinality_test.go`, `backend/internal/application/usecases/telemetry_ingest.go`, `backend/internal/application/usecases/telemetry_ingest_test.go`, `docs/architecture/dynamodb-data-model.md` and `docs/operations/t013-ac-evidence.md`, changing T006, T022 and T048 (FR-007) (FR-019) (FR-021) (FR-027) (NFR-006) (SC-021)

## Dependencies

- T001 before T002 and every later task.
- T003 before T004; T005 before T006; Foundation before User Story 1.
- User Story 6 may run after Setup in parallel with Foundation.
- T013 before T016.
- T014 before T015; T017 before T018; T015, T016 and T018 before T019 and T020.
- User Story 2, User Story 3 and User Story 5 depend on User Story 1.
- User Story 4 depends on User Story 1 and User Story 3.
- Polish depends on User Stories 1–6.
- T036 depends on T028. T037 depends on T013. T038 depends on T018 and T022. T039 depends on T030. T040 depends on T019, T020 and T023. T041 depends on T036–T040.
- T042 depends on T018 and T038. T043 depends on T016 and T028. T044 depends on T018 and T022. T045 depends on T042–T044.
- T046 depends on T018, T038 and T045.
- T047 depends on T015. T048 depends on T018, T022, T028, T036 and T046. T049 depends on T022, T023, T044 and T048.
- T050 depends on T020, T028, T047, T048 and T049.
- T051 depends on T048 and T050.
- T052 depends on T006, T022 and T048.
