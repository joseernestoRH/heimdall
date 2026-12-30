# 017-t016-distributed-tracing-service

**Feature**: 017-t016-distributed-tracing-service
**Issue**: [#29 Distributed Tracing & Service Maps](https://github.com/joseernestoRH/heimdall/issues/29)
**Pull request**: proposed against `main` from `feat/t016-tracing`. Not opened.
**State**: ready for human acceptance after exact-head CI. T016 is implemented and not accepted. Nothing was committed, merged or deployed.

## What changes and why

T016 lets an operator investigate one request path and see which services actually called each other. Search, hierarchical detail and the service map read the spans already stored by T013 and T014. No ClickHouse column is added.

- `GET /api/v1/apm/trace-search` lists at most 50 owner traces in a 1 minute to 24 hour window, with optional service identity, status, minimum duration and trace id.
- `GET /api/v1/apm/traces/{traceId}` keeps the existing first page and adds parent status, depth, clock skew, roots, incompleteness, coverage `unknown` and an optional cursor.
- `GET /api/v1/apm/service-map` returns nodes from observed service identities and edges only from a stored parent-child pair of different services. A paired client and server span counts once. `peer.service` and `server.address` never create a node or an edge.
- The console searches traces, draws a waterfall and renders the map at `/apm/map`. Producer text is shown as text. The incidents link is labelled as navigation.
- The Unified Demo Lab makes Java `/pay` call Go `/ok` on loopback with W3C trace context. The Go producer registers the W3C propagator, because OpenTelemetry Go otherwise leaves the default propagator as a no-op.

`GET /api/v1/apm/traces` and `GET /api/v1/telemetry/traces/{traceId}` keep their current contracts. The design is in `docs/adr/0017-distributed-tracing.md`.

## Requirements covered

Condensed from `sindri trace`. Files and tests for each requirement are in that matrix. Scenario evidence is in `docs/operations/t016-ac-evidence.md` and `scenarios.json`.

| Requirement | Tasks | Work Units | Evidence | Done |
|---|---|---|---|---|
| FR-001 | T003, T004, T005 | WU-001 | passed | yes |
| FR-002 | T003, T004, T005, T006 | WU-001 | passed | yes |
| FR-003 | T001, T002, T007 | WU-001 | passed | yes |
| FR-004 | T001, T002 | WU-001 | passed | yes |
| FR-005 | T011, T012, T013, T014, T015 | WU-002 | passed | yes |
| FR-006 | T011, T012 | WU-002 | passed | yes |
| FR-007 | T011, T012, T018 | WU-002 | passed | yes |
| FR-008 | T008, T009, T016, T017, T021 | WU-001, WU-002, WU-003 | passed | yes |
| FR-009 | T019, T020, T021, T022 | WU-003 | passed | yes |
| FR-010 | T006, T015, T022, T023 | WU-001, WU-002, WU-003 | passed | yes |
| FR-011 | — | WU-001, WU-002 | passed | yes |
| NFR-001 | T005, T010, T014 | WU-001, WU-002 | passed | yes |
| NFR-002 | T004, T010, T013, T018 | WU-001, WU-002 | passed | yes |
| NFR-003 | T005, T010, T014 | WU-001, WU-002 | passed | yes |
| NFR-004 | T005 | WU-001, WU-002 | passed | yes |
| NFR-005 | T003, T004, T007, T013 | WU-001, WU-002, WU-003 | passed | yes |
| NFR-006 | — | WU-001, WU-002 | passed | yes |
| NFR-007 | T007, T020 | WU-001, WU-003 | passed | yes |
| NFR-008 | — | WU-003 | passed | yes |

## How to test

- Backend, in `backend/`: `go build ./...`, `go vet ./...`, `go test ./...`, `go test -race ./...`, with `HEIMDALL_CLICKHOUSE_HTTP` pointing at a disposable ClickHouse and `HEIMDALL_REQUIRE_TELEMETRY_STORE=1`.
- Frontend, in `frontend/`: `npm run build`, `npm run lint`, `npm run typecheck`, `npm test`, `npx playwright test --project=e2e e2e/apm.spec.ts`.
- Lab: `./infrastructure/local/demo/lab.sh start`, then `python3 -B infrastructure/local/demo/lab_check.py` and `cd frontend && npm run e2e:unified`.
- Focused demos: `./infrastructure/local/demo/apm-demo.sh` and `./infrastructure/local/demo/infra-demo.sh`.

### Observed on 2026-12-30

| Gate | Result |
|---|---|
| `sindri wu verify` for WU-001 to WU-003 | Passed |
| Search of 500,000 span rows on ClickHouse 18199 | 50 traces in 1.57 s, under the 5 s deadline |
| Map scan of 500,000 paired Java and Go spans | 2 nodes and 1 edge in 1.41 s, under the 5 s deadline |
| `sindri fix verify` for FX-001 to FX-004 | Passed |
| `sindri fix verify` again for FX-001 and FX-002 after later repairs changed the same files | Passed |
| `cd frontend && npx playwright test --project=e2e e2e/apm.spec.ts` | 3 passed |
| `python3 -B infrastructure/local/demo/lab_check.py` | 12 tests, OK |
| `cd frontend && npm run e2e:unified` during WU-003 | 2 passed |
| `./infrastructure/local/demo/apm-demo.sh` and `infra-demo.sh` during WU-003 | Passed |
| `sindri validate` after the repairs and again before delivery | Passed |
| Independent review after the repairs, restored after the fingerprint refresh | APPROVED; deferred minors F-005 to F-009 remain |
| GitHub Actions exact-head CI | Not run; the tree is uncommitted |
| `lab_check.py --lifecycle` and `lab_check.py --reset` | Not run in this delivery pass |

## Risks, migration and rollback

- Migration: none. Search, hierarchy and the map read existing span columns. Historical rows are not rewritten.
- Rollback: run the previous binary. The new routes disappear. T013–T015 reads and writes stay available. No data deletion is required.
- Coverage stays `unknown` because ingest does not store a producer sample rate. Observed counts are not total traffic.
- Sampled traces under-represent the map. An edge still requires a stored parent-child pair.
- Search and map windows that scan more than 500,000 span rows are refused with 422. An owner has at most 4 APM queries in flight. Queries stop after 5 s.
- The console lists the first search page and the first span page. Later pages exist on the API. React Flow edge ids omit `environment`. See deferred findings in `review.md`.
- The Go producer must keep the W3C propagator registered. Java `/pay` fails when Go is not reachable on `127.0.0.1:8182`. See `docs/operations/known-limitations.md`.
- Not verified in this delivery pass: GitHub CI, lab lifecycle and reset, and a real deployment.

## Checklist

- [x] `sindri validate` passes
- [x] The review is approved
- [x] Documentation is updated
- [x] Scenario mapping is recorded in `scenarios.json`
- [ ] Human review, exact-head CI, acceptance and merge
