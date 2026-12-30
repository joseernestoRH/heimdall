# Tasks: 017-t016-distributed-tracing-service

**Feature**: 017-t016-distributed-tracing-service | **Spec**: [spec.md](spec.md) | **Plan**: [plan.md](plan.md)

<!-- Checkboxes are updated by `sindri wu done`. Do not tick them by hand. -->

## Phase 1: US1: Trace investigation (WU-001)

**Independent test**: A known multi-service fixture returns the ingested parent links, and the console waterfall shows them.

- [x] T001 [US1] Write hierarchy, duplicate, cycle, orphan, clock-skew and duration tests in backend/internal/domain/apm/trace_test.go (FR-003, FR-004)
- [x] T002 [US1] Implement those rules in backend/internal/domain/apm/trace.go (FR-003, FR-004)
- [x] T003 [US1] Extend the query port in backend/internal/application/ports/apm.go and the contract in backend/internal/adapters/outbound/repocontract/apm_store.go (FR-001, FR-002, NFR-005)
- [x] T004 [US1] Implement search and paged detail in backend/internal/adapters/outbound/memory/apm_store.go and backend/internal/adapters/outbound/telemetry/apm_store.go, with backend/internal/adapters/outbound/memory/apm_store_test.go and backend/internal/adapters/outbound/telemetry/store_integration_test.go (FR-001, FR-002, NFR-002, NFR-005)
- [x] T005 [US1] Implement search and hierarchical detail in backend/internal/application/usecases/apm_query.go with backend/internal/application/usecases/apm_query_test.go (FR-001, FR-002, NFR-001, NFR-003, NFR-004)
- [x] T006 [US1] Expose the routes in backend/internal/adapters/inbound/http/apm.go and backend/internal/adapters/inbound/http/server.go, with backend/internal/adapters/inbound/http/apm_test.go, and document docs/api/openapi.yaml (FR-002, FR-010)
- [x] T007 [US1] Prove ingest to query and owner isolation in backend/internal/adapters/inbound/otlp/http_test.go (FR-003, NFR-005, NFR-007)
- [x] T008 [US1] Add console search and waterfall in frontend/src/api/schemas.ts, frontend/src/api/client.ts, frontend/src/features/apm/hooks.ts, frontend/src/features/apm/TraceSamples.tsx, frontend/src/features/apm/TraceSearch.tsx and frontend/src/features/apm/TraceWaterfall.tsx, with frontend/src/features/apm/TraceSearch.test.tsx and frontend/src/features/apm/TraceWaterfall.test.tsx (FR-008)
- [x] T009 [US1] Extend frontend/e2e/apm.spec.ts for search and waterfall (FR-008)
- [x] T010 [US1] Measure search and detail against local ClickHouse and record the result in docs/operations/t016-ac-evidence.md (NFR-001, NFR-002, NFR-003)

## Phase 2: US2: Service map (WU-002)

**Independent test**: A paired client and server span yields one edge, and a peer name alone yields none.

- [x] T011 [US2] Write edge, pairing, peer-attribute, truncation and coverage tests in backend/internal/domain/apm/topology_test.go (FR-005, FR-006, FR-007)
- [x] T012 [US2] Implement the map rules in backend/internal/domain/apm/topology.go (FR-005, FR-006, FR-007)
- [x] T013 [US2] Add the map scan to backend/internal/application/ports/apm.go, backend/internal/adapters/outbound/repocontract/apm_store.go, backend/internal/adapters/outbound/memory/apm_store.go and backend/internal/adapters/outbound/telemetry/apm_store.go (FR-005, NFR-002, NFR-005)
- [x] T014 [US2] Query the map in backend/internal/application/usecases/apm_query.go with backend/internal/application/usecases/apm_query_test.go (FR-005, NFR-001, NFR-003)
- [x] T015 [US2] Expose GET /apm/service-map in backend/internal/adapters/inbound/http/apm.go and backend/internal/adapters/inbound/http/server.go, with backend/internal/adapters/inbound/http/apm_test.go, and document docs/api/openapi.yaml (FR-005, FR-010)
- [x] T016 [US2] Add the map page in frontend/src/api/schemas.ts, frontend/src/api/client.ts, frontend/src/features/apm/ServiceMap.tsx, frontend/app/(console)/apm/map/page.tsx and frontend/src/features/apm/ServiceDetail.tsx, with frontend/src/features/apm/ServiceMap.test.tsx, and pin @xyflow/react in frontend/package.json and frontend/package-lock.json (FR-008)
- [x] T017 [US2] Extend frontend/e2e/apm.spec.ts for the map and labelled incident navigation (FR-008)
- [x] T018 [US2] Measure the map scan and record docs/adr/0017-distributed-tracing.md and docs/operations/t016-ac-evidence.md (FR-007, NFR-002)

## Phase 3: US3: Unified Demo Lab evidence (WU-003)

**Independent test**: The started lab shows one Java-to-Go trace and the matching edge for owner-a only.

- [x] T019 [US3] Call the Go service from the Java payment handler in infrastructure/local/telemetry/apm-java/src/main/java/demo/apm/Application.java with infrastructure/local/telemetry/apm-java/src/test/java/demo/apm/ApplicationTest.java (FR-009)
- [x] T020 [US3] Wait for the cross-service trace in infrastructure/local/demo/lab.py and infrastructure/local/demo/lab_check.py, and extend backend/internal/infraprofile/unified_lab_test.go (FR-009, NFR-007)
- [x] T021 [US3] Extend frontend/e2e/unified-lab.spec.ts for the waterfall, the map and owner-b isolation (FR-008, FR-009)
- [x] T022 [US3] Update docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md, docs/roadmap.md, docs/governance/ordered-backlog.md, docs/operations/demo-lab.md, docs/operations/known-limitations.md and docs/operations/t016-ac-evidence.md (FR-009, FR-010)
- [x] T023 [US3] Re-run the focused APM and unified lab checks and record the commands in docs/operations/t016-ac-evidence.md (FR-010)
