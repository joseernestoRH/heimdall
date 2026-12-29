# Tasks: 014-t014-application-performance-monitoring

**Feature**: 014-t014-application-performance-monitoring | **Spec**: [spec.md](spec.md) | **Plan**: [plan.md](plan.md)

<!-- Format: - [x] T001 [P] [US1] Action with the exact file path (FR-001)
     [P]   can run in parallel: different files, no pending dependency
     [US1] user story; omit it in Setup, Foundation and Polish
     Checkboxes are updated by `sindri wu done`. Do not tick them by hand. -->

## Phase 1: US1: backend RED foundations (WU-001)

**Independent test**: A synthetic OTLP fixture yields hand-computed RED through the API.

- [x] T001 [US1] Write RED, reset, duplicate, baseline and histogram quantile tests in backend/internal/domain/apm/red_test.go, backend/internal/domain/apm/histogram_test.go and backend/internal/domain/apm/accumulator_test.go (FR-003, FR-004, FR-005, FR-006)
- [x] T002 [US1] Implement the rules in backend/internal/domain/apm/red.go, backend/internal/domain/apm/histogram.go and backend/internal/domain/apm/accumulator.go (FR-003, FR-004, FR-005, FR-006)
- [x] T003 [US1] Write and implement statement sanitizing and command line removal in backend/internal/domain/telemetry/sanitize_test.go and backend/internal/domain/telemetry/sanitize.go (FR-008, FR-015)
- [x] T004 [US1] Write and implement idle series expiry with a fake clock in backend/internal/domain/telemetry/cardinality_test.go and backend/internal/domain/telemetry/cardinality.go (FR-014)
- [x] T005 [US1] Keep typed metric fields for JSON and protobuf in backend/internal/adapters/inbound/otlp/decode.go with backend/internal/adapters/inbound/otlp/decode_test.go, and extend backend/internal/application/ports/telemetry.go (FR-002, NFR-003, NFR-007)
- [x] T006 [US1] Apply sanitizing before storage in backend/internal/application/usecases/telemetry_ingest.go with backend/internal/application/usecases/telemetry_ingest_test.go (FR-008, FR-015)
- [x] T007 [US1] Define the query port in backend/internal/application/ports/apm.go and its contract suite in backend/internal/adapters/outbound/repocontract/apm_store.go (FR-001, FR-007)
- [x] T008 [US1] Implement the port in backend/internal/adapters/outbound/memory/apm_store.go and backend/internal/adapters/outbound/telemetry/apm_store.go and add columns in backend/internal/adapters/outbound/telemetry/store.go (FR-002, FR-007, NFR-009)
- [x] T009 [US1] Implement limits and queries in backend/internal/application/usecases/apm_query.go with backend/internal/application/usecases/apm_query_test.go (FR-001, FR-007, NFR-001, NFR-002, NFR-004, NFR-005)
- [x] T010 [US1] Expose services, endpoints and red in backend/internal/adapters/inbound/http/apm.go, wire backend/cmd/heimdall/main.go and document docs/api/openapi.yaml (FR-007, FR-013)
- [x] T011 [US1] Prove HTTP and gRPC ingest to query, owner isolation and rollback in backend/internal/adapters/inbound/otlp/http_test.go and backend/internal/adapters/outbound/telemetry/store_integration_test.go (FR-002, FR-013, NFR-007, NFR-008)
- [x] T012 [US1] Record the decision in docs/adr/0015-apm-read-model.md and observed evidence in docs/operations/t014-ac-evidence.md (FR-013)

## Phase 2: US2: console and trace correlation (WU-002)

**Independent test**: An operator goes from the inventory to the spans of a sample trace.

- [x] T013 [US2] Keep span end, kind, status and parent in backend/internal/adapters/inbound/otlp/decode.go and both stores (FR-009)
- [x] T014 [US2] Add sample trace and span routes in backend/internal/adapters/inbound/http/apm.go with tests in backend/internal/adapters/inbound/http/apm_test.go (FR-009, NFR-004)
- [x] T015 [US2] Write console state, owner switch and window tests in frontend/src/features/apm/ApmPage.test.tsx and frontend/src/features/apm/ServiceDetail.test.tsx (FR-010)
- [x] T016 [US2] Build the inventory and service pages in frontend/src/features/apm/ApmPage.tsx, frontend/src/features/apm/ServiceDetail.tsx, frontend/src/features/apm/RedCharts.tsx and frontend/src/features/apm/TraceSamples.tsx (FR-007, FR-009, FR-010, NFR-009)
- [x] T017 [US2] Add the navigation entry in frontend/src/components/layout/AppShell.tsx and the journey in frontend/e2e/apm.spec.ts (FR-010)

## Phase 3: US3: runtime, exceptions, databases and demos (WU-003)

**Independent test**: Both demos show RED, runtime, exceptions and database calls for their owner.

- [x] T018 [US3] Write and implement runtime, exception and database grouping in backend/internal/domain/apm/views_test.go and backend/internal/domain/apm/views.go (FR-011)
- [x] T019 [US3] Keep bounded, sanitized exception events on the span row in backend/internal/adapters/inbound/otlp/decode.go and both stores (FR-011, FR-008, NFR-006, NFR-007)
- [x] T020 [US3] Add the runtime, exceptions and database routes in backend/internal/adapters/inbound/http/apm.go (FR-011)
- [x] T021 [US3] Build the three views in frontend/src/features/apm/RuntimeView.tsx, frontend/src/features/apm/ExceptionsView.tsx and frontend/src/features/apm/DatabaseView.tsx with frontend/src/features/apm/Views.test.tsx (FR-010, FR-011)
- [x] T022 [US3] Verify official versions and build the Java demo in infrastructure/local/telemetry/apm-java/pom.xml (FR-012)
- [x] T023 [US3] Build the Go demo in infrastructure/local/telemetry/apm-go/main.go with infrastructure/local/telemetry/apm-go/main_test.go (FR-012)
- [x] T024 [US3] Add the loopback overlay infrastructure/local/docker-compose.apm.yml and the run script infrastructure/local/demo/apm-demo.sh (FR-012)
- [x] T025 [US3] Run the demos, record observed evidence and update docs/operations/demo-lab.md and docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md (FR-012, FR-013)

## Phase 4: Amendment of unidentified telemetry and cumulative drops (WU-004)

**Independent test**: An empty `service.name` is counted and left out of identified RED, and a cumulative drop with the same start time is unknown for that interval and recovers from the lower value.

- [x] T026 [US1] Write tests for a verifiable restart, an unverifiable cumulative drop, later recovery, a drop before the window, a start-time change and a partial window in backend/internal/domain/apm/accumulator_test.go, and keep the existing reset and shared-series tests, changing only the expectation of the amended US1.15 case, changes T001 (FR-005, FR-006)
- [x] T027 [US1] Apply the amended cumulative drop rule in backend/internal/domain/apm/accumulator.go, changes T002 (FR-005, FR-006)
- [x] T028 [US1] Write unidentified-record count, owner isolation and window tests in backend/internal/adapters/outbound/repocontract/apm_store.go, backend/internal/application/usecases/apm_query_test.go and backend/internal/adapters/inbound/http/apm_test.go, changes T007 (FR-001, FR-016)
- [x] T029 [US1] Count empty service names in backend/internal/adapters/outbound/memory/apm_store.go and backend/internal/adapters/outbound/telemetry/apm_store.go, return the count from backend/internal/application/usecases/apm_query.go and backend/internal/adapters/inbound/http/apm.go, and document it in docs/api/openapi.yaml, changes T008, T009 and T010 (FR-007, FR-013, FR-016)
- [x] T030 [US2] Show the unidentified count in frontend/src/features/apm/ApmPage.tsx with frontend/src/features/apm/ApmPage.test.tsx and frontend/e2e/apm.spec.ts, changes T016 (FR-010, FR-016)
- [x] T031 Record the amended rules in docs/adr/0015-apm-read-model.md and docs/operations/known-limitations.md, record observed evidence in docs/operations/t014-ac-evidence.md, and set the real T014 state, not accepted, in docs/roadmap.md and docs/governance/ordered-backlog.md, changes T012 (FR-013, FR-016)

## Dependencies

WU-001, then WU-002, then WU-003, then WU-004. Each has its own review before the next. WU-004 does not rewrite the finished units.
