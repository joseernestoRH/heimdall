# Tasks: T012 Advanced Synthetic Monitoring

**Feature**: 012-advanced-synthetics | **Spec**: [spec.md](spec.md) | **Plan**: [plan.md](plan.md)

## Phase 1: Setup

- [x] T001 [P] Confirm `feat/t012-synthetics` and reuse `specs/012-advanced-synthetics/spec.md` without a new feature number (FR-017)

## Phase 2: Foundation

- [x] T002 Write failing domain timeout tests in `backend/internal/domain/probe/spec_test.go` (FR-002) (FR-008) (FR-009) (NFR-004)
- [x] T003 Write failing create/PATCH timeout tests in `backend/internal/adapters/inbound/http/t012_api_test.go` (FR-008) (FR-011)
- [x] T004 Convert nested timeouts with overflow-safe helpers in `backend/internal/adapters/inbound/http/duration.go` and `backend/internal/adapters/inbound/http/probe_dto.go` (FR-008) (FR-009) (NFR-004)
- [x] T005 Bound every typed timeout to the monitor budget in `backend/internal/domain/probe/spec.go` and `backend/internal/domain/monitor/monitor.go` (FR-002) (FR-009) (NFR-001)

## Phase 3: User Story 1 (P1)

**Goal**: Nested typed-probe timeouts stay inside the monitor budget, including overflow rejection, cancellation and worker release.

**Independent test**: Create/PATCH typed probes with invalid nested timeouts; run with cancel/deadline; confirm the worker is released.

- [x] T006 [US1] Reject over-budget nested timeouts on create and PATCH in `backend/internal/adapters/inbound/http/monitors.go`, `backend/internal/application/usecases/create_monitor.go` and `backend/internal/application/usecases/update_monitor.go` (FR-008) (NFR-002)
- [x] T007 [US1] Apply the monitor timeout to typed execution in `backend/internal/application/usecases/run_due_check.go` (FR-009) (FR-010)
- [x] T008 [US1] Cap TCP, DNS, TLS, HTTP assert and multi-step runners in `backend/internal/adapters/outbound/synthprobe/tcp.go`, `dns.go`, `tls.go`, `http_assert.go`, `multi_step.go` and `registry.go` (FR-002) (FR-009) (FR-010)
- [x] T009 [US1] Release the scheduler worker after cancel or deadline in `backend/internal/adapters/inbound/scheduler/scheduler.go` (FR-010)
- [x] T010 [US1] Add runner, use-case and scheduler regression tests in `backend/internal/adapters/outbound/synthprobe/probes_test.go`, `backend/internal/application/usecases/run_due_check_test.go`, `backend/internal/application/usecases/create_monitor_test.go` and `backend/internal/adapters/inbound/scheduler/scheduler_test.go` (FR-002) (FR-008) (FR-010)
- [x] T011 [US1] Declare nested timeout bounds in `docs/api/openapi.yaml` and cover them in `backend/internal/adapters/inbound/http/openapi_contract_test.go` and `backend/internal/adapters/inbound/http/duration_test.go` (FR-011)

## Phase 4: User Story 2 (P1)

**Goal**: Current status, summaries, overview and charts use only currently configured locations after removal or reassignment.

**Independent test**: Record two locations, rebind or remove one, then read status, summary, overview, charts and history.

- [x] T012 [US2] Write failing summary and overview isolation tests in `backend/internal/application/usecases/monitor_checks_test.go` and `backend/internal/application/usecases/overview_test.go` (FR-012) (FR-013) (FR-015) (FR-016)
- [x] T013 [US2] Scope status and window reads to current locations in `backend/internal/application/usecases/monitor_checks.go` (FR-012) (FR-013) (FR-015) (FR-016) (NFR-002)
- [x] T014 [US2] Keep overview isolation on the shared summary path in `backend/internal/application/usecases/overview.go` (FR-012)
- [x] T015 [US2] Load check series per current location in `frontend/src/api/client.ts`, `frontend/src/api/queryKeys.ts` and `frontend/src/features/shared/queries.ts` (FR-014) (FR-015)
- [x] T016 [US2] Render isolated location charts and labeled history in `frontend/src/features/shared/SeriesPanel.tsx`, `frontend/src/components/charts/adapters.ts`, `frontend/src/features/monitor-detail/MonitorDetailPage.tsx` and `frontend/src/features/monitor-detail/ChecksTable.tsx` (FR-012) (FR-014) (FR-015)
- [x] T017 [US2] Add frontend isolation tests in `frontend/src/features/monitor-detail/MonitorDetailPage.test.tsx` and `frontend/src/components/charts/adapters.test.ts` (FR-012) (FR-014)

## Phase 5: User Story 3 (P1)

**Goal**: Original T012 acceptance and T011 carryover gates remain evidenced after the corrections.

**Independent test**: Re-run protocol, secret, SSRF, multi-location and carryover evidence.

- [x] T018 [US3] Re-run original typed-probe, secret, SSRF and multi-location regression covering `backend/internal/adapters/outbound/synthprobe/probes_test.go` and `backend/internal/adapters/inbound/http/t012_api_test.go` (FR-001) (FR-003) (FR-004) (FR-005) (FR-006) (NFR-003)
- [x] T019 [US3] Keep T011 carryover evidence current in `docs/operations/t012-ac-evidence.md` (FR-007)

## Final Phase: Polish

- [x] T020 Update `docs/adr/0012-advanced-synthetics.md`, `docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md`, `specs/012-advanced-synthetics/spec.md`, `specs/012-advanced-synthetics/plan.md` and `specs/012-advanced-synthetics/security.md` (FR-017)
- [x] T021 Run backend, frontend and integration regression for the correction (FR-001) (FR-016) (NFR-001) (NFR-003)

## Phase 6: User Story 4 (P1)

**Goal**: Incident read models attribute each incident to its location. Charts, history and overview stop mixing locations.

**Independent test**: Public healthy + agent incident; removed location; legacy single public monitor; incomplete overview incident read.

- [x] T022 [US4] Write failing incident `locationId` read tests in `backend/internal/adapters/inbound/http/incidents_test.go` and `backend/internal/adapters/inbound/http/openapi_contract_test.go` (FR-018) (FR-024) (NFR-005)
- [x] T023 [US4] Write failing overview location-incident tests in `backend/internal/application/usecases/overview_test.go` (FR-021) (FR-022) (FR-023)
- [x] T024 [US4] Include location identity on incident and overview read DTOs in `backend/internal/adapters/inbound/http/incidents.go` and `backend/internal/adapters/inbound/http/overview.go` (FR-018) (FR-024) (NFR-005)
- [x] T025 [US4] Query open incidents for currently configured locations in `backend/internal/application/usecases/overview.go` (FR-021) (FR-022) (FR-023) (NFR-002)
- [x] T026 [US4] Publish additive incident `locationId` in `docs/api/openapi.yaml` (FR-024) (NFR-005)
- [x] T027 [US4] Write failing per-location marker and labeled-history tests in `frontend/src/features/monitor-detail/MonitorDetailPage.test.tsx`, `frontend/src/components/charts/adapters.test.ts` and `frontend/src/features/incidents/IncidentsPage.test.tsx` (FR-019) (FR-020)
- [x] T028 [US4] Accept incident `locationId` in `frontend/src/api/schemas.ts` and `frontend/src/test/fixtures.ts` (FR-018) (NFR-005)
- [x] T029 [US4] Filter location-chart markers in `frontend/src/components/charts/adapters.ts` and `frontend/src/features/shared/SeriesPanel.tsx` (FR-019)
- [x] T030 [US4] Label retained incident history in `frontend/src/features/monitor-detail/MonitorDetailPage.tsx`, `frontend/src/components/charts/IncidentTimeline.tsx`, `frontend/src/features/incidents/IncidentsPage.tsx` and `frontend/src/features/incidents/IncidentDetailPage.tsx` (FR-020)
- [x] T031 [US4] Update `docs/adr/0012-advanced-synthetics.md`, `docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md`, `docs/operations/t012-ac-evidence.md`, `specs/012-advanced-synthetics/spec.md`, `specs/012-advanced-synthetics/plan.md` and `specs/012-advanced-synthetics/security.md` (FR-024)
- [x] T032 [US4] Re-run original T012, timeout and check-summary regression without reopening those corrections (FR-001) (FR-007) (FR-016) (NFR-001) (NFR-003)

## Dependencies

- T002 and T003 before T004–T011.
- T012 before T013–T017.
- T018–T021 after User Story 1 and User Story 2.
- User Story 1 and User Story 2 may proceed independently after Foundation.
- T022 and T023 before T024–T026.
- T027 before T028–T030.
- T031–T032 after User Story 4 implementation.
- T033–T036 after WU-001 and WU-004.
- T037 after WU-005.
- T038–T040 after WU-006.
- T041 after T033–T040.

## Phase 7: Rejected-review corrections

**Goal**: Prove original AC-01, AC-02 and AC-05, close remaining incident-attribution presentation and assertion gaps, and record only measured evidence.

**Independent test**: Run the new TLS, HTTP-assert, deadline, denied-dial, window `locationId`, overview-matrix and incident-label tests, then update evidence from those results.

- [x] T033 [US3] Add valid and invalid TLS-expiry fixtures in `backend/internal/adapters/outbound/synthprobe/probes_test.go`, changes T018 (FR-001)
- [x] T034 [US3] Add invalid HTTP-assert status, header and JSON fixtures in `backend/internal/adapters/outbound/synthprobe/probes_test.go`, changes T018 (FR-001)
- [x] T035 [US1] Add a multi-step total-deadline regression, including a monitor timeout below 60 seconds, in `backend/internal/adapters/outbound/synthprobe/probes_test.go`, changes T010 (FR-002)
- [x] T036 [US3] Add multi-step denied-destination counting-dialer tests, including a later step, in `backend/internal/adapters/outbound/synthprobe/probes_test.go`, changes T018 (FR-005)
- [x] T037 [US4] Assert `locationId` on monitor-window incident reads, including legacy empty location as public, in `backend/internal/adapters/inbound/http/incidents_test.go`, changes T022 (FR-018)
- [x] T038 [US4] Show an explicit unknown incident state on overview matrix rows in `frontend/src/features/shared/HealthMatrix.tsx` and `frontend/src/features/overview/OverviewPage.test.tsx`, changes T030 (FR-022)
- [x] T039 [US4] Label each monitor-window incident with identity and location in `frontend/src/features/monitor-detail/MonitorDetailPage.tsx` and `frontend/src/features/monitor-detail/MonitorDetailPage.test.tsx`, changes T030 (FR-020)
- [x] T040 [US4] Assert incident-detail location labels for public, agent and legacy payloads in `frontend/src/features/incidents/IncidentsPage.test.tsx`, changes T030 (FR-020)
- [x] T041 Update `docs/operations/t012-ac-evidence.md` with measured review-correction results only, changes T031 (FR-001) (FR-002) (FR-005) (FR-024)
