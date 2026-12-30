# Tasks: 018-t017-centralized-log-management

**Feature**: 018-t017-centralized-log-management | **Spec**: [spec.md](spec.md) | **Plan**: [plan.md](plan.md)

<!-- Checkboxes are updated by `sindri wu done`. Do not tick them by hand. -->

## Phase 1: US2: Ingest, redaction and storage (WU-001)

**Independent test**: An OTLP HTTP and gRPC log with a secret fixture is stored with severity and without that secret.

- [x] T001 [US2] Write severity, body-redaction, attribute-redaction and body-bound tests in backend/internal/domain/telemetry/log_test.go and backend/internal/domain/telemetry/redact_test.go (FR-002, FR-003)
- [x] T002 [US2] Implement severity mapping, body redaction and the body bound in backend/internal/domain/telemetry/log.go and backend/internal/domain/telemetry/redact.go (FR-002, FR-003)
- [x] T003 [US2] Add severity fields to backend/internal/application/ports/telemetry.go and apply log redaction before persistence in backend/internal/application/usecases/telemetry_ingest.go with backend/internal/application/usecases/telemetry_ingest_test.go (FR-001, FR-003, NFR-007)
- [x] T004 [US2] Copy OTLP severity in backend/internal/adapters/inbound/otlp/decode.go with backend/internal/adapters/inbound/otlp/decode_test.go (FR-001, FR-002)
- [x] T005 [US2] Persist and read the additive severity columns in backend/internal/adapters/outbound/telemetry/store.go, backend/internal/adapters/outbound/memory/telemetry_repository.go, backend/internal/adapters/outbound/telemetry/store_integration_test.go and backend/internal/adapters/inbound/otlp/http_test.go and backend/internal/adapters/inbound/otlp/grpc_test.go (FR-001, FR-002, FR-009, NFR-008)
- [x] T006 [US2] Prove HTTP and gRPC ingest redaction and retention compatibility in backend/internal/adapters/inbound/otlp/http_test.go, backend/internal/adapters/inbound/otlp/grpc_test.go and backend/internal/adapters/outbound/telemetry/store_integration_test.go (FR-001, FR-003, FR-009, NFR-007)

## Phase 2: US1 and US3: Query, security and correlation (WU-002)

**Independent test**: A known log fixture filters and pages without duplicates, and a foreign trace id is refused.

- [x] T007 [US1] Write identity, order, substring and cursor tests in backend/internal/domain/telemetry/log_test.go (FR-004, NFR-004)
- [x] T008 [US1] Implement identity, order and substring match in backend/internal/domain/telemetry/log.go (FR-004, NFR-004)
- [x] T009 [US1] Add the log-search port in backend/internal/application/ports/telemetry.go and the shared contract in backend/internal/adapters/outbound/repocontract/log_store.go (FR-004, NFR-005, NFR-009)
- [x] T010 [US1] Implement owner-scoped search in backend/internal/adapters/outbound/memory/log_store.go and backend/internal/adapters/outbound/telemetry/log_store.go, with backend/internal/adapters/outbound/memory/log_store_test.go and backend/internal/adapters/outbound/telemetry/store_integration_test.go (FR-004, FR-009, NFR-002, NFR-005, NFR-009)
- [x] T011 [US1] Implement bounded search, cancellation and the shared query slot in backend/internal/application/usecases/log_query.go with backend/internal/application/usecases/log_query_test.go (FR-004, FR-006, NFR-001, NFR-002, NFR-003, NFR-004)
- [x] T012 [US1] Expose GET /api/v1/logs in backend/internal/adapters/inbound/http/logs.go and backend/internal/adapters/inbound/http/server.go, with backend/internal/adapters/inbound/http/logs_test.go, wire backend/cmd/heimdall/main.go, and document docs/api/openapi.yaml (FR-005, FR-006, FR-011, NFR-005)
- [x] T013 [US3] Prove correlated and uncorrelated logs, foreign trace 404, viewer read and ingest-credential refusal in backend/internal/adapters/inbound/http/logs_test.go and backend/internal/adapters/inbound/otlp/http_test.go (FR-006, FR-007, NFR-005)
- [x] T014 [US1] Measure search against local ClickHouse and record the result in docs/operations/t017-ac-evidence.md and docs/adr/0018-centralized-logs.md (NFR-001, NFR-002, NFR-003)

## Phase 3: US4 and US5: Console, lab and documentation (WU-003)

**Independent test**: The explorer renders log text as text, opens a correlated trace, and the unified lab shows Java and Go logs for owner-a only.

- [x] T015 [US4] Add log schemas, client and query keys in frontend/src/api/schemas.ts, frontend/src/api/client.ts and frontend/src/api/queryKeys.ts (FR-008)
- [x] T016 [US4] Add the Log Explorer in frontend/src/features/logs/LogExplorer.tsx, frontend/src/features/logs/hooks.ts and frontend/app/(console)/logs/page.tsx, with frontend/src/features/logs/LogExplorer.test.tsx, and link it from frontend/src/components/layout/AppShell.tsx (FR-008)
- [x] T017 [US3] Add bidirectional trace navigation in frontend/src/features/apm/TraceWaterfall.tsx and frontend/src/features/logs/LogExplorer.tsx, with frontend/src/features/apm/TraceWaterfall.test.tsx, and keep incident navigation labelled (FR-006, FR-007, FR-008)
- [x] T018 [US4] Add frontend/e2e/logs.spec.ts for search, XSS text rendering, trace navigation and the unsupported 7-day window, and include that spec in frontend/playwright.config.ts (FR-008)
- [x] T019 [US5] Emit correlated and uncorrelated OTLP logs from infrastructure/local/telemetry/apm-java/src/main/java/demo/apm/Application.java and infrastructure/local/telemetry/apm-go/main.go, with their existing tests (FR-010)
- [x] T020 [US5] Wait for those logs in infrastructure/local/demo/lab.py and infrastructure/local/demo/lab_check.py, and extend backend/internal/infraprofile/unified_lab_test.go and frontend/e2e/unified-lab.spec.ts (FR-010, FR-011, NFR-007)
- [x] T021 [US5] Record T016 acceptance and T017 limits in docs/roadmap.md, docs/governance/ordered-backlog.md, docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md, docs/operations/demo-lab.md, docs/operations/known-limitations.md and docs/operations/t017-ac-evidence.md (FR-011, FR-012)
- [x] T022 [US5] Re-run the focused log, APM and unified lab checks and record the commands in docs/operations/t017-ac-evidence.md (FR-011)

## Dependencies

- WU-002 depends on WU-001.
- WU-003 depends on WU-002.
