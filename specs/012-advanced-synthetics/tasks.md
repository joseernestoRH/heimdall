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

## Dependencies

- T002 and T003 before T004–T011.
- T012 before T013–T017.
- T018–T021 after User Story 1 and User Story 2.
- User Story 1 and User Story 2 may proceed independently after Foundation.
