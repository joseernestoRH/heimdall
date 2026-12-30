# 018-t017-centralized-log-management

**Feature**: 018-t017-centralized-log-management

**Issue**: [#30](https://github.com/joseernestoRH/heimdall/issues/30) `[T017][P1] Centralized Log Management` (OPEN). T017 is not accepted.

## What changes and why

T017 adds owner-scoped centralized log search on the existing T013 OTLP ingest path and telemetry store. Severity is stored on additive columns. Approved secret fixtures in log bodies and attributes are redacted before persistence. `GET /api/v1/logs` searches one owner window with service, environment, severity, trace, span and a bounded substring, pages with a cursor bound to owner, window and filters, and refuses a foreign trace with the same 404 as a missing one.

The console gains a Log Explorer that renders producer text as text, and T016 traces can open the logs of that trace or span. A later correlated logs URL applies that URL as the search, including empty leftover filters. The unified lab emits Java and Go logs on the Java-to-Go trace plus uncorrelated logs. Roadmap and backlog record that T016 was accepted via PR #45 and that issue #29 is closed.

No Loki, Elasticsearch, query language, independent demo, destructive migration, T018–T021 work, or deployment is included.

## Requirements covered

From `sindri trace` after this delivery validate:

| Requirement | Tasks | Work Units | Evidence | Done |
|---|---|---|---|---|
| FR-001 | T003, T004, T005, T006 | WU-001 | passed | yes |
| FR-002 | T001, T002, T004, T005 | WU-001 | passed | yes |
| FR-003 | T001, T002, T003, T006 | WU-001 | passed | yes |
| FR-004 | T007, T008, T009, T010, T011 | WU-002 | passed | yes |
| FR-005 | T012 | WU-002 | passed | yes |
| FR-006 | T011, T012, T013, T017 | WU-002, WU-003 | passed | yes |
| FR-007 | T013, T017 | WU-002, WU-003 | passed | yes |
| FR-008 | T015, T016, T017, T018 | WU-003 | passed | yes |
| FR-009 | T005, T006, T010 | WU-001, WU-002 | passed | yes |
| FR-010 | T019, T020 | WU-003 | passed | yes |
| FR-011 | T012, T020, T021, T022 | WU-002, WU-003 | passed | yes |
| FR-012 | T021 | WU-003 | passed | yes |
| NFR-001 | T011, T014 | WU-002 | passed | yes |
| NFR-002 | T010, T011, T014 | WU-002 | passed | yes |
| NFR-003 | T011, T014 | WU-002 | passed | yes |
| NFR-004 | T007, T008, T011 | WU-002 | passed | yes |
| NFR-005 | T009, T010, T012, T013 | WU-002 | passed | yes |
| NFR-006 | - | WU-001, WU-002 | passed | yes |
| NFR-007 | T003, T006, T020 | WU-001, WU-003 | passed | yes |
| NFR-008 | T005 | WU-001 | passed | yes |
| NFR-009 | T009, T010 | WU-002 | passed | yes |

Issue mapping: AC-01 US1.1–US1.3; AC-02 US2.1–US2.2; AC-03 US4.1; AC-04 US3.4; AC-05 US1.6, NFR-001, NFR-002.

## How to test

```text
export HEIMDALL_CLICKHOUSE_HTTP=http://127.0.0.1:18199
export HEIMDALL_REQUIRE_TELEMETRY_STORE=1
sindri validate
cd backend && go test ./internal/adapters/outbound/telemetry -count=1 -run 'TestClickHouseLogStoreContract|TestClickHouseStoresLogSeverityAndKeepsLegacyRowsReadable'
cd frontend && npm run e2e
./infrastructure/local/demo/lab.sh stop
./infrastructure/local/demo/lab.sh start
./infrastructure/local/demo/lab.sh status
python3 -B infrastructure/local/demo/lab_check.py
cd frontend && npm run e2e:unified
```

Observed on 2026-12-30:

- `sindri validate`: PASSED (Vitest 220)
- ClickHouse log contract and legacy severity: passed
- `npm run e2e`: 26 passed
- `lab.sh status`: `logs ok`
- `lab_check.py`: 12 OK
- `npm run e2e:unified`: 2 passed
- Browser as alice: Service `apm-java`, open a Java-to-Go trace, **Logs of this trace** listed only that trace's Java and Go logs and cleared the leftover service filter; 7-day window reported logs cover at most 24 hours

Exact-head GitHub Actions CI was not run. Focused APM and infrastructure demos were not re-run in this delivery pass.

## Risks, migration and rollback

- Body redaction is best effort. A secret outside the approved patterns can still be stored. Historical rows are not rewritten.
- ClickHouse schema change is additive (`severity_text`, `severity_number`, `body_truncated`). No column is dropped.
- Search is bounded: 1 minute to 24 hours, 50 logs per page, 500,000 scanned rows, 5 s, 4 in-flight queries shared with APM.
- Opening logs from a T016 trace uses the 1 hour window (deferred F-002).
- Incidents still have no stored trace or log id, so the console offers labelled navigation and does not claim causation.
- The first explorer page keeps the issued `from`/`to` so paging can reuse the cursor (deferred F-011).
- Rollback: previous binary. Unused log routes disappear. Additive columns may remain unread. No DynamoDB change. No deployment was performed.
- Deferred: F-002, F-003 (`agent:` check cursors, outside T017), F-004, F-006.
- FX-001, FX-005 and FX-007 evidence is stale after later repairs. Do not reopen those done repairs: each is already at cycle 1 of `max_repair_cycles` 2.

## Checklist

- [x] `sindri validate` passes
- [x] The review is approved
- [x] Documentation is updated
