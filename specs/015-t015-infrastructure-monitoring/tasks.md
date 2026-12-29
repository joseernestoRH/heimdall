# Tasks: 015-t015-infrastructure-monitoring

**Feature**: 015-t015-infrastructure-monitoring | **Spec**: [spec.md](spec.md) | **Plan**: [plan.md](plan.md)

<!-- Checkboxes are updated by `sindri wu done`. Do not tick them by hand. -->

## Phase 1: US1: Resource model, ingestion and queries (WU-001)

**Independent test**: A synthetic OTLP fixture yields hand-computed usage and limits through the API.

- [x] T001 [US1] Write identity, catalog and classification tests in backend/internal/domain/infra/identity_test.go (FR-001, FR-002, FR-003)
- [x] T002 [US1] Write counter, formula, aggregation, budget and property tests in backend/internal/domain/infra/counter_test.go, backend/internal/domain/infra/metrics_test.go, backend/internal/domain/infra/aggregate_test.go, backend/internal/domain/infra/budget_test.go and backend/internal/domain/infra/property_test.go (FR-004, FR-005, FR-006, FR-007, FR-008, NFR-005)
- [x] T003 [US1] Implement the rules in backend/internal/domain/infra/identity.go, backend/internal/domain/infra/catalog.go, backend/internal/domain/infra/counter.go, backend/internal/domain/infra/metrics.go, backend/internal/domain/infra/aggregate.go, backend/internal/domain/infra/budget.go (FR-002, FR-003, FR-004, FR-005, FR-006, FR-007, FR-008)
- [x] T004 [US1] Classify metrics before attributes merge in backend/internal/adapters/inbound/otlp/decode.go with backend/internal/adapters/inbound/otlp/infra_decode_test.go and extend backend/internal/application/ports/telemetry.go (FR-002, NFR-007)
- [x] T005 [US1] Enforce infrastructure budgets in backend/internal/application/usecases/telemetry_ingest.go with backend/internal/application/usecases/infra_ingest_test.go (FR-008, NFR-005, NFR-007)
- [x] T006 [US1] Define the port in backend/internal/application/ports/infra.go and its contract in backend/internal/adapters/outbound/repocontract/infra_store.go (FR-001, FR-010)
- [x] T007 [US1] Store and read the fields in backend/internal/adapters/outbound/memory/infra_store.go, backend/internal/adapters/outbound/telemetry/infra_store.go and backend/internal/adapters/outbound/telemetry/store.go, and exclude them in backend/internal/adapters/outbound/memory/apm_store.go and backend/internal/adapters/outbound/telemetry/apm_store.go (FR-009, FR-010, NFR-008)
- [x] T008 [US1] Implement bounded queries in backend/internal/application/usecases/infra_query.go with backend/internal/application/usecases/infra_query_test.go (FR-001, FR-010, NFR-001, NFR-002, NFR-003, NFR-004)
- [x] T009 [US1] Expose the routes in backend/internal/adapters/inbound/http/infra.go, wire backend/cmd/heimdall/main.go and document docs/api/openapi.yaml (FR-010)
- [x] T010 [US1] Prove ingest to query and rollback in backend/internal/adapters/inbound/otlp/infra_ingest_test.go and backend/internal/adapters/outbound/telemetry/infra_store_integration_test.go (FR-009, FR-010, NFR-008)
- [x] T011 [US1] Record decisions and evidence in docs/adr/0016-infrastructure-monitoring.md and docs/operations/t015-ac-evidence.md (FR-009)

## Phase 2: US2: Collection profiles and security (WU-002)

**Independent test**: Profiles and manifests pass offline validation and recorded collector output is classified.

- [x] T012 [US2] Write policy tests with broken inputs in backend/internal/infraprofile/profile_test.go, backend/internal/infraprofile/manifest_test.go, backend/internal/infraprofile/boundary_test.go (FR-011, FR-012, FR-013, FR-014, NFR-006)
- [x] T013 [US2] Write the profiles infrastructure/collector/host.yaml, infrastructure/collector/cluster.yaml and infrastructure/collector/node.yaml (FR-011, FR-013)
- [x] T014 [US2] Write default and optional manifests under infrastructure/k8s/collector/namespace/rbac.yaml, infrastructure/k8s/collector/cluster-wide/rbac.yaml and infrastructure/k8s/collector/node/rbac.yaml (FR-012)
- [x] T015 [US2] Add the OpenShift variant in infrastructure/k8s/collector/openshift/networkpolicy.yaml and infrastructure/k8s/collector/openshift/README.md (FR-014)
- [x] T016 [US2] Add fixtures and offline validation in infrastructure/collector/validate.sh and infrastructure/collector/fixtures/metrics (FR-015)
- [x] T017 [US2] Record collector output and verify it in backend/internal/infraprofile/fixture_test.go (FR-015)
- [x] T018 [US2] Document operation and evidence in docs/operations/runbooks.md and docs/operations/t015-ac-evidence.md (FR-011, FR-012)

## Phase 3: US3: Dashboard, local demo and end-to-end tests (WU-003)

**Independent test**: An operator goes from the inventory to a container, and the demo script passes.

- [x] T019 [US3] Write component tests in frontend/src/features/infra/InfraPage.test.tsx, frontend/src/features/infra/ResourceDetail.test.tsx, frontend/src/features/infra/format.test.ts (FR-016)
- [x] T020 [US3] Add API types and access in frontend/src/api/schemas.ts, frontend/src/api/client.ts and frontend/src/features/infra/hooks.ts (FR-016)
- [x] T021 [US3] Build the pages in frontend/src/features/infra/InfraPage.tsx, frontend/src/features/infra/ResourceDetail.tsx and frontend/src/features/infra/InfraCharts.tsx and link them in frontend/src/components/layout/AppShell.tsx (FR-016)
- [x] T022 [US3] Add the browser journey in frontend/e2e/infra.spec.ts (FR-016)
- [x] T023 [US3] Build the fixture in infrastructure/local/telemetry/infra-fixture/main.go with infrastructure/local/telemetry/infra-fixture/main_test.go (FR-017)
- [x] T024 [US3] Add the demo in infrastructure/local/docker-compose.infra.yml and infrastructure/local/demo/infra-demo.sh with backend/internal/infraprofile/demo_test.go (FR-017)
- [x] T025 [US3] Run the demo and record evidence in docs/operations/t015-ac-evidence.md, docs/operations/demo-lab.md and docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md (FR-017)
