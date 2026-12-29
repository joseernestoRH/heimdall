# 015-t015-infrastructure-monitoring

**Feature**: 015-t015-infrastructure-monitoring
**Issue**: [#28 Infrastructure & Kubernetes Monitoring](https://github.com/joseernestoRH/heimdall/issues/28)
**Pull request**: [#42](https://github.com/joseernestoRH/heimdall/pull/42), `feat/t015-infra` against `main`
**State**: ready for independent review and human acceptance. T015 is implemented and not accepted. Nothing was merged or deployed.

## What changes and why

T015 shows usage, limits and state of hosts, nodes, workloads, pods and containers. It classifies a fixed catalog of OTLP metrics during ingest, computes rates and ratios in `domain/infra` and serves them through owner-scoped `/api/v1/infra` routes and console pages under `/infrastructure`. Every value has a unit and a status, so missing data is stale or unknown. Restarts and recreated pods keep one history.

External OpenTelemetry collectors do the collection. The change ships host, cluster and node profiles, least-privilege manifests and a local demo. Kubernetes and OpenShift are not runtime requirements. The design is in `docs/adr/0016-infrastructure-monitoring.md`.

## Requirements covered

Condensed from `sindri trace`, which also lists files and tests. The mapping from scenarios to tests is in `docs/operations/t015-ac-evidence.md` and `scenarios.json`.

| Requirement | Tasks | Work Units | Evidence | Done |
|---|---|---|---|---|
| FR-001 | T001, T006, T008 | WU-001 | passed | yes |
| FR-002 | T001, T003, T004 | WU-001 | passed | yes |
| FR-003 | T001, T003 | WU-001 | passed | yes |
| FR-004 | T002, T003 | WU-001 | passed | yes |
| FR-005 | T002, T003 | WU-001 | passed | yes |
| FR-006 | T002, T003 | WU-001 | passed | yes |
| FR-007 | T002, T003 | WU-001 | passed | yes |
| FR-008 | T002, T003, T005 | WU-001 | passed | yes |
| FR-009 | T007, T010, T011 | WU-001 | passed | yes |
| FR-010 | T006, T007, T008, T009, T010 | WU-001 | passed | yes |
| FR-011 | T012, T013, T018 | WU-002 | passed | yes |
| FR-012 | T012, T014, T018 | WU-002 | passed | yes |
| FR-013 | T012, T013 | WU-002 | passed | yes |
| FR-014 | T012, T015 | WU-002 | passed | yes |
| FR-015 | T016, T017 | WU-002 | passed | yes |
| FR-016 | T019, T020, T021, T022 | WU-003 | passed | yes |
| FR-017 | T023, T024, T025 | WU-003 | passed | yes |
| NFR-001 | T008 | WU-001 | passed | yes |
| NFR-002 | T008 | WU-001 | passed | yes |
| NFR-003 | T008 | WU-001 | passed | yes |
| NFR-004 | T008 | WU-001 | passed | yes |
| NFR-005 | T002, T005 | WU-001 | passed | yes |
| NFR-006 | T012 | WU-002 | passed | yes |
| NFR-007 | T004, T005 | WU-001 | passed | yes |
| NFR-008 | T007, T010 | WU-001 | passed | yes |

## How to test

- Backend, in `backend/`: `go build ./...`, `go vet ./...`, `go test ./...`, `go test -race ./...`, with `HEIMDALL_CLICKHOUSE_HTTP` pointing at a disposable ClickHouse and `HEIMDALL_REQUIRE_TELEMETRY_STORE=1`.
- Frontend, in `frontend/`: `npm run build`, `npm run lint`, `npm run typecheck`, `npm test`, `npx playwright test --project=e2e`.
- Collectors: `infrastructure/collector/validate.sh`.
- Demo: `./infrastructure/local/demo/infra-demo.sh`, then `./infrastructure/local/demo/infra-demo.sh down`.

### Observed on 2026-12-29

| Gate | Result |
|---|---|
| `sindri fix verify` for FX-001 to FX-010, FX-012 and FX-017 | Passed |
| `sindri wu verify` for WU-001 to WU-003 | Passed |
| `sindri validate` | Passed |
| Independent review of `a8b92a5` | NEEDS_REVISION; its findings were repaired by FX-017 and FX-012 |
| Targeted re-review of `ff7e74c` | NEEDS_REVISION; the remaining F-010 wiring was repaired by FX-010 |
| `sindri check --stage review` | Passed; the review of the repairs was written by the implementing agent |
| `e2e/infra.spec.ts` after FX-017 and FX-012 | 4 passed |
| Full E2E suite before the repairs | 21 passed |
| `BenchmarkWorkloadNearLimit` (2,000 pods, 20,000 series) | About 0.35 s per evaluation |
| Infrastructure demo before FX-017 | 13 checks passed |
| `infrastructure/collector/validate.sh` | Passed |
| `sindri fix verify --all` | After FX-010, FX-009, FX-017, WU-002 and WU-003 refreshed in 8 executions; no repair reopened |
| GitHub Actions | Passed on `a8b92a5` and `ff7e74c`; for later commits see PR #42 |

The refresh used Sindri with SS-012 at commit `396599a` of [sindri-spec PR #22](https://github.com/joseernestoRH/sindri-spec/pull/22), run from an isolated environment with the developer's authorization. At that time the PR was an unmerged draft. Its updated prompts were not installed in this repository.

## Risks, migration and rollback

- Migration: eight additive `infra_*` columns and one skip index on the existing ClickHouse table. Older records are not shown as infrastructure.
- Rollback: run the T014 binary, which ignores the added columns. Infrastructure records then count as unidentified APM records until retention removes them.
- Reading pods exposes pod specifications, including literal environment values. The default manifests cover one namespace; cluster-wide and per-node collection are opt-in.
- Budgets and concurrency limits are per process. Any ingest credential of an owner can report any resource of that owner. See `docs/operations/known-limitations.md`.
- Not verified: a real cluster, kube-state-metrics itself, OpenShift admission and sustained load.
- Deferred non-blocking findings: F-011, F-013, F-014 and F-016, listed in `review.md`.

## Checklist

- [x] `sindri validate` passes
- [x] The review is approved
- [x] Documentation is updated
- [ ] Independent review, human acceptance and merge
