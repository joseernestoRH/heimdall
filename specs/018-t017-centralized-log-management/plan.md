# Implementation Plan: T017 Centralized Log Management

**Feature**: 018-t017-centralized-log-management | **Date**: 2026-12-30 | **Spec**: [spec.md](spec.md)

## Summary

Reuse authenticated OTLP ingest, the telemetry store port and T013 retention. Persist log severity on additive columns, redact log bodies and attributes before storage, add owner-scoped `GET /api/v1/logs`, and put a Log Explorer in the existing console. The Unified Lab emits correlated Java and Go logs. The roadmap and backlog record T016 acceptance. Three sequential Work Units, one pull request. No implementation starts until the Work Units are approved.

## Technical Context

**Language and version**: Go 1.26, TypeScript strict, Next.js 16, React 19, as pinned in the repository.
**Main dependencies**: no new store and no new query language. The console reuses the existing shell, window selector and text rendering.
**Storage**: ClickHouse table `heimdall.telemetry_records`, or the in-memory adapter. Existing log rows already store `body`, `attributes`, `trace_id`, `span_id`, `ts`, service identity and environment. Severity is not stored today.
**Testing**: Go tests with `-race`, shared adapter contract, real local ClickHouse, OTLP HTTP and gRPC, Vitest, Playwright, Unified Lab, exact-head CI.
**Constraints**: loopback-only ingest, owner from authentication, additive contracts, no deployment.

## Constitution Check

| Principle | Complies | Notes |
|---|---|---|
| Specification-first | yes | This plan precedes code. |
| Hexagonal architecture | yes | Log identity, redaction policy and correlation live in domain/application. Storage stays behind ports. |
| NoSQL access-pattern discipline | yes | DynamoDB is untouched. |
| Cloud security by design | yes | No new egress, no published ingest port. |
| Operational truthfulness | yes | Query limits are proposed until measured. Incident links stay labelled when no stored identifier exists. |
| Reliability semantics | yes | Cursors, late arrivals, duplicates, cancellation and rollback are specified. |
| Deterministic tests | yes | Fixtures fix times, ids and secrets. |
| Small reviewable changes | yes | Three Work Units, one ADR. |
| Deployment portability | yes | No cloud service added. |

## Design

1. **Ingest**: keep `/v1/logs` HTTP and the gRPC logs service. Copy OTLP severity text and number onto the record. Apply the existing attribute-key redaction, then the log-body policy, before `WriteBatch`.
2. **Storage**: add `severity_text` and `severity_number` with defaults, following the T014/T015 additive `ALTER ... ADD COLUMN IF NOT EXISTS` pattern. Historical rows stay readable with empty severity. No column is dropped. No row is rewritten.
3. **Identity and paging**: a stored log has no OTLP unique id. The query identity is a digest of owner, timestamp, service identity, environment, redacted body, redacted attributes, trace id and span id. Two stored rows with the same identity are collapsed for search. Order is timestamp descending, then identity. The cursor is bound to owner, window and filters.
4. **Query**: new `ports.LogStore` or an extension of the telemetry port lists owner logs in a window with optional service, environment, severity, trace id, span id and bounded substring. Application code enforces the deadline, scan cap and in-flight slot. `GET /telemetry/traces/{traceId}/signals` stays unchanged.
5. **HTTP**: `GET /api/v1/logs` uses the existing query identity. Viewers may read. Ingest credentials are refused. A foreign trace id is the same 404 as a missing one.
6. **Correlation**: a log links to a T016 trace only from a stored `traceId` of the same owner. A span link requires a stored `spanId`. An incident link requires a stored identifier. The current incident record has `ownerId` and `monitorId` only, so the console offers labelled navigation and does not claim causation.
7. **Console**: add Logs to the existing shell. Filters, paging, text rendering and links to `/apm` traces. Trace detail gains a logs link for the same trace or span.
8. **Lab**: the existing Java and Go producers emit OTLP logs on the Java-to-Go trace, plus one uncorrelated log. No new demo and no published ingest port.
9. **Docs**: ADR-0018, OpenAPI, handbook, known limitations, evidence, roadmap and ordered backlog. The backlog sync of T016 acceptance is included and reviewed before implementation.

### Why additive columns are required

`decode.go` does not copy severity. `ports.Record` has no severity field. ClickHouse `telemetry_records` has no severity column. A severity filter cannot be reconstructed from body or attributes without inventing a level. T016 avoided columns because parent id and service identity were already stored. That reason does not apply here.

### Body redaction policy

This policy is best effort. It does not claim to find every secret.

- Drop attribute keys already covered by `telemetry.Redact`.
- In a log body, replace the value of `password`, `secret`, `token`, `authorization`, `api-key`, `apikey` and `cookie` assignments, and replace `Bearer` tokens, with `[redacted]`.
- Apply the same body scan to attribute values whose keys are not already dropped.
- Bound the stored body. The proposed cap is 8 KiB. A longer body is truncated and marked.
- Do not rewrite rows stored before this policy.

### Affected files

The exact list per Work Unit is confirmed in `work-units.json` after this plan is accepted.

| Area | Main files | Requirements |
|---|---|---|
| Domain | `backend/internal/domain/telemetry/` redaction, identity and severity tests | FR-002, FR-003, FR-004 |
| Application | `ports/telemetry.go`, `usecases/telemetry_ingest.go`, a log query use case | FR-001, FR-003, FR-004, FR-006, NFR-002, NFR-003 |
| Adapters | OTLP decode HTTP/gRPC, memory and ClickHouse stores, shared contract, `http` log handler, `server.go`, `cmd/heimdall/main.go` | FR-001, FR-005, FR-009, NFR-005, NFR-009 |
| Console | `frontend/src/api/`, a logs feature, AppShell, APM trace detail | FR-008 |
| Lab | `infrastructure/local/telemetry/apm-java/`, `apm-go/`, `lab_check.py`, unified e2e | FR-010 |
| Docs | `docs/api/openapi.yaml`, ADR-0018, handbook, roadmap, backlog, known limitations, T016 acceptance text | FR-011, FR-012 |

### Contracts and data

The plan stage adds `data-model.md` and `contracts/log-api.md` before Work Units are approved.

## Decisions

| Decision | Reason | Alternatives rejected |
|---|---|---|
| Additive severity columns | Severity is not stored today | Infer severity from body text |
| Redact bodies before persistence | AC-02 and the T014 known gap | Redact only on read |
| New `GET /api/v1/logs` | Signals listing is trace-scoped and must stay compatible | Overload `/signals` |
| Substring text filter | Issue forbids an arbitrary query language | Full-text index or query DSL |
| Incident correlation only by stored id | Incidents have no trace id | Correlate by service name |
| Newest-first paging | Operators inspect recent logs | Oldest-first, which fights the explorer |
| Shared 4-query telemetry slot | ClickHouse is already bounded per owner | A second independent quota |
| Reuse T013 retention | Issue requires configurable retention already implemented | A second expiry path |
| Spec folder `018-...` | `017-...` is T016 | Renumber existing specs |
| Documentary T016 sync in this feature | Backlog still says T016 is not accepted | Start T017 on stale predecessor text |

## Budgets

Inherited from the accepted APM envelope in ADR-0015 and ADR-0017. These numbers are proposed limits, not a measured T017 latency. ClickHouse was not measured for log search during this plan.

| Limit | Value |
|---|---|
| Window | 1 minute to 24 hours |
| Search page | 50 logs |
| Scan | 500,000 log rows, then 422 |
| Deadline | 5 s |
| In flight | 4 per owner, shared with APM queries |
| Text filter | 255 characters, substring, no operators |
| Other filters | 255 characters, no control characters |
| Stored body | 8 KiB, then explicit truncation |
| Ordering | timestamp descending, then log identity |
| Retention | T013 default 7 days, max 30 days |

WU-002 measures search at the proposed bound. If the 5 s deadline cannot be met, that Work Unit lowers the limit and records the measurement before it is done.

## Failure Modes

- **Authorization**: a foreign trace id and a missing trace id return the same 404. A cursor of another owner is refused.
- **Redaction miss**: best-effort body scan; residual risk is recorded in known limitations.
- **Unknown severity**: stored and listed as `unknown`; a severity filter does not match it.
- **Duplicates**: one identity yields one search row.
- **Late arrival**: a new search of the same window includes it.
- **Too broad**: 422, no partial page presented as complete.
- **Busy or cancelled**: 429 or a failed query; the slot is released.
- **XSS**: producer text is rendered as text.
- **Invented incident cause**: a shared service name creates no incident correlation.
- **Compatibility**: T013 signals, T016 traces and maps, RED and infrastructure queries keep their current responses.
- **Rollback**: previous binary. Additive columns may remain unread. No historical row is rewritten. No DynamoDB change.

## Test Strategy

| Level | Proves | Requirements |
|---|---|---|
| Domain unit, test-first | Body and attribute redaction, severity mapping, identity, substring match | FR-002, FR-003, FR-004, FR-007 |
| Adapter contract on memory and ClickHouse | Owner filter, paging, scan bound, cancellation, expiry | FR-004, FR-009, NFR-002, NFR-005, NFR-009 |
| OTLP HTTP and gRPC to store | Severity, redaction and correlation survive ingest | FR-001, FR-002, FR-003, FR-006 |
| HTTP | Auth, roles, validation, 404 equivalence, 422, 429, ingest credential refusal | FR-005, FR-006, NFR-003, NFR-004, NFR-005 |
| Vitest and Playwright | Explorer, XSS, trace navigation, stale owner switch | FR-008 |
| Unified Lab | Correlated Java and Go logs, one uncorrelated log, owner-b isolation | FR-010, FR-011 |

The matrix also covers equal timestamps, invalid cursors, late arrivals, timeout, concurrency, retention, and the end-to-end path from ingest to the Log Explorer.

## Security

Owner identity comes only from authentication. Every read and write includes that owner. Client tenant fields cannot select another owner. Parameters are bounded. ClickHouse values stay bound parameters. Log bodies are redacted before storage and rendered as text. Ingest credentials cannot query logs. Viewer read stays allowed.

## Risks and Rollback

- Body redaction is best effort. A secret that does not match the policy can still be stored.
- Additive columns change the ClickHouse schema. The change is non-destructive and uses defaults.
- A 24 h log scan can be expensive. The scan limit and the measurement gate bound it.
- Newest-first paging plus late arrivals can change a later search. A cursor page stays stable for the issued identity set.
- The current incident model cannot prove a log-to-incident cause. The console must not invent one.
- Rollback: deploy the previous binary. Leave additive columns in place. Revert the Work Unit commits. Restore the previous producers. No DynamoDB change. Retention still expires old telemetry.

## Work Units proposed

These units are a proposal. They are not approved until a person accepts them after `tasks`.

| Unit | Scope | Depends on |
|---|---|---|
| WU-001 | Ingest, severity, redaction, additive storage, retention compatibility | none |
| WU-002 | Log search API, owner isolation, cursors, budgets, trace correlation | WU-001 |
| WU-003 | Log Explorer, bidirectional trace navigation, Unified Lab logs, docs including T016 acceptance | WU-002 |

## Documentation sync before implementation

`docs/governance/ordered-backlog.md` and `docs/roadmap.md` still describe T016 as implemented on `feat/t016-tracing` and not accepted. PR #45 is merged as `85a21b8` and issue #29 is closed. FR-012 puts that correction in this feature. The text change waits for plan and Work Unit approval, and is reviewed with the rest of the scope before code.
