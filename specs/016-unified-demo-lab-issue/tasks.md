# Tasks: 016-unified-demo-lab-issue

**Feature**: 016-unified-demo-lab-issue | **Spec**: [spec.md](spec.md) | **Plan**: [plan.md](plan.md)

<!-- Checkboxes are updated by `sindri wu done`. Do not tick them by hand. -->

## Phase 1: Foundation

- [x] T001 Write the policy test in backend/internal/infraprofile/unified_lab_test.go (NFR-002, NFR-004, FR-008)
- [x] T002 Define the overlay in infrastructure/local/docker-compose.unified.yml (FR-001, FR-003, NFR-002, NFR-004)

## Phase 2: User Story 1 (P1)

**Independent test**: Start from empty stores and query every module.

- [x] T003 [US1] Implement start and seeding in infrastructure/local/demo/lab.sh and infrastructure/local/demo/lab.py (FR-001, FR-002, FR-003, NFR-003)
- [x] T004 [US1] Add the browser journey in frontend/e2e/unified-lab.spec.ts and register it in frontend/playwright.config.ts and frontend/package.json (FR-001, NFR-001)

## Phase 3: User Story 2 (P1)

**Independent test**: Query as owner-b and as a viewer, and revoke a credential.

- [x] T005 [US2] Add data, isolation and authorization checks in infrastructure/local/demo/lab_check.py (FR-002, FR-003, NFR-001, NFR-003)

## Phase 4: User Story 3 (P2)

**Independent test**: Restart, stop and reset the lab.

- [x] T006 [US3] Implement repeat start, recovery, status, stop and reset in infrastructure/local/demo/lab.py (FR-004, FR-005, FR-006, FR-007)
- [x] T007 [US3] Add lifecycle checks in infrastructure/local/demo/lab_check.py (FR-004, FR-005, FR-006, FR-007)

## Phase 5: User Story 4 (P3)

**Independent test**: Follow the documented commands.

- [x] T008 [US4] Document the lab in README.md, docs/operations/demo-lab.md and docs/operations/known-limitations.md (FR-009)
- [x] T009 [P] [US4] Record T015 acceptance in docs/governance/ordered-backlog.md, docs/roadmap.md and docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md (FR-009)

## Final Phase: Polish

- [x] T010 Add the CI job in .github/workflows/unified-lab.yml (NFR-005)
- [x] T011 Record results in docs/operations/unified-lab-ac-evidence.md (FR-008, FR-009)

## Dependencies

All tasks belong to WU-001 and run in the listed order, except that T005 may precede T004.
