# 014-t014-application-performance-monitoring

**Feature**: 014-t014-application-performance-monitoring
**Issue**: [#27 Application Performance Monitoring](https://github.com/joseernestoRH/heimdall/issues/27)
**Pull request**: [#41](https://github.com/joseernestoRH/heimdall/pull/41), `feat/t014-apm` against `main`
**State**: ready for human acceptance. T014 is implemented and not accepted. Nothing was merged or deployed.

## What changes and why

T014 explains the latency and errors of a service. It computes request rate, error ratio and latency percentiles from OTLP server duration histograms, per service and endpoint, and adds owner-scoped `/api/v1/apm` routes, console pages under `/apm`, trace samples, runtime, exception and database views, and local Java and Go demos. Database statements and exception data are sanitized before storage. The design is in `docs/adr/0015-apm-read-model.md`.

## Requirements covered

Condensed from `sindri trace`, which also lists files and tests. The mapping from scenarios to tests is in `docs/operations/t014-ac-evidence.md` and `scenarios.json`.

| Requirement | Tasks | Work Units | Evidence | Done |
|---|---|---|---|---|
| FR-001 | T007, T009, T028 | WU-001, WU-004 | passed | yes |
| FR-002 | T005, T008, T011 | WU-001 | passed | yes |
| FR-003 | T001, T002 | WU-001 | passed | yes |
| FR-004 | T001, T002 | WU-001 | passed | yes |
| FR-005 | T001, T002, T026, T027 | WU-001, WU-004 | passed | yes |
| FR-006 | T001, T002, T026, T027 | WU-001, WU-004 | passed | yes |
| FR-007 | T007, T008, T009, T010, T016, T029 | WU-001, WU-002, WU-004 | passed | yes |
| FR-008 | T003, T006, T019 | WU-001, WU-003 | passed | yes |
| FR-009 | T013, T014, T016 | WU-002 | passed | yes |
| FR-010 | T015, T016, T017, T021, T030 | WU-002, WU-003, WU-004 | passed | yes |
| FR-011 | T018, T019, T020, T021 | WU-003 | passed | yes |
| FR-012 | T022, T023, T024, T025 | WU-003 | passed | yes |
| FR-013 | T010, T011, T012, T025, T029, T031 | WU-001, WU-002, WU-003, WU-004 | passed | yes |
| FR-014 | T004 | WU-001 | passed | yes |
| FR-015 | T003, T006 | WU-001 | passed | yes |
| FR-016 | T028, T029, T030, T031 | WU-004 | passed | yes |
| NFR-001 | T009 | WU-001 | passed | yes |
| NFR-002 | T009 | WU-001 | passed | yes |
| NFR-003 | T005 | WU-001 | passed | yes |
| NFR-004 | T009, T014 | WU-001, WU-002 | passed | yes |
| NFR-005 | T009 | WU-001 | passed | yes |
| NFR-006 | T019 | WU-003 | passed | yes |
| NFR-007 | T005, T011, T019 | WU-001, WU-003 | passed | yes |
| NFR-008 | T011 | WU-001 | passed | yes |
| NFR-009 | T008, T016 | WU-001, WU-002 | passed | yes |

## How to test

- Backend, in `backend/`: `go build ./...`, `go vet ./...`, `go test ./...`, `go test -race ./...`, with `HEIMDALL_CLICKHOUSE_HTTP` pointing at a disposable ClickHouse and `HEIMDALL_REQUIRE_TELEMETRY_STORE=1`.
- Frontend, in `frontend/`: `npm run build`, `npm run lint`, `npm run typecheck`, `npm test`, `npx playwright test --project=e2e`.
- Demo: `./infrastructure/local/demo/apm-demo.sh`, then `./infrastructure/local/demo/apm-demo.sh down`.

### Observed on 2026-12-29

| Gate | Result |
|---|---|
| Independent technical review of `60853e1` | Code approved |
| Four GitHub Actions workflows on `60853e1`, including E2E | Passed |
| Final APM demo | Passed: 55 requests and error ratio 0.327 per service, 404 for another owner |
| `sindri fix verify FX-029` (p95/p99 HTTP assertion) | Passed |
| `sindri fix verify --all` | 14 finished repairs refreshed in 8 executions; no repair reopened |
| `sindri validate` | Passed |
| `sindri check --stage review` | Passed |
| GitHub Actions on the closing commit | Runs after the push; see PR #41 |

The refresh used Sindri with SS-012 at commit `396599a` of [sindri-spec PR #22](https://github.com/joseernestoRH/sindri-spec/pull/22), run from an isolated environment. At that time the PR was an unmerged draft with passing CI and pending independent review. Its updated prompts were not installed in this repository.

## Risks, migration and rollback

- Migration: additive columns and skip indexes on the existing ClickHouse table. Older records show as unknown in APM.
- Rollback: run the previous binary, which ignores the added columns. Sanitized data stays sanitized.
- Sanitizing is best effort. Series and concurrency limits are per process. ClickHouse latency near the 500,000 point limit is unmeasured. See `docs/operations/known-limitations.md`.
- Deferred non-blocking findings: F-015 to F-022 and F-026, listed in `repairs.json`.

## Checklist

- [x] `sindri validate` passes
- [x] The review is approved
- [x] Documentation is updated
- [ ] Human acceptance and merge
