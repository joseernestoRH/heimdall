# Implementation Plan: T016 Distributed Tracing and Service Maps

**Feature**: 017-t016-distributed-tracing-service | **Date**: 2026-12-29 | **Spec**: [spec.md](spec.md)

## Summary

Read the spans already stored by T013 and T014, rebuild trace hierarchy and service edges in a pure domain package, and expose them through additive owner-scoped APIs and the existing console. The Unified Demo Lab gains one Java-to-Go call. No ClickHouse migration. Three sequential Work Units, one pull request.

## Technical Context

**Language and version**: Go 1.26, TypeScript strict, Next.js 16, React 19, as pinned in the repository.
**Main dependencies**: no new Go module. The map adds `@xyflow/react`, pinned from the official package at implementation after the licence and the existing bundle check. The waterfall adds no library.
**Storage**: ClickHouse table `heimdall.telemetry_records`, or the in-memory adapter. Columns already written: `trace_id`, `span_id`, `parent_span_id`, `span_kind`, `status_code`, `ts`, `end_ts`, service identity and the redacted `attributes` map. DynamoDB is unchanged.
**Testing**: Go tests with `-race`, shared adapter contract, real local ClickHouse, Vitest, Playwright, Unified Lab, exact-head CI.
**Constraints**: loopback-only ingest, owner from authentication, additive contracts, no deployment.

## Constitution Check

| Principle | Complies | Notes |
|---|---|---|
| Specification-first | yes | This plan precedes code. |
| Hexagonal architecture | yes | Hierarchy and edges live in `domain/apm`; storage stays behind ports. |
| NoSQL access-pattern discipline | yes | DynamoDB is untouched. |
| Cloud security by design | yes | No new egress, no published ingest port. |
| Operational truthfulness | yes | Coverage stays `unknown` when the sample rate is unknown. Limits are proposed, not measured capacity. |
| Reliability semantics | yes | Duplicates, partial pages, cancellation and rollback are specified. |
| Deterministic tests | yes | Fixtures fix ids, times and order. |
| Small reviewable changes | yes | Three Work Units, one ADR. |
| Deployment portability | yes | No cloud service added. |

## Design

1. **Domain** (`backend/internal/domain/apm/trace.go`, `topology.go`): deduplicate span ids, walk parents, label orphans, cycles, several roots and clock skew, and count each cross-service parent-child pair once. Duration stays `Span.Duration()`.
2. **Store**: keep `TraceSpans`. Add owner-scoped search and a bounded scan of spans in a window. Reads filter attributes to the allowlist used for enrichment. No schema change.
3. **Query**: search, hierarchical detail and map share the existing APM slot, 5 s deadline and owner checks.
4. **HTTP**: keep `GET /apm/traces` as the service sample list. Add `GET /apm/trace-search` and `GET /apm/service-map`. Extend `GET /apm/traces/{traceId}` with optional fields and an optional cursor. `GET /telemetry/traces/{traceId}` stays unchanged.
5. **Console**: search and waterfall on the APM pages; map at `/apm/map`; links from a service and from the map back to APM.
6. **Lab**: the Java `/pay` handler calls the Go `/ok` handler on loopback inside the shared network namespace. The existing traffic loop stays within one request per second.

### Why there is no migration

`TraceSpans` already returns parent id, kind, status, start, end and service identity for one owner and trace. Search and the map need the same columns plus a time window, which the table already stores. `peer.service` and `server.address` already live in `attributes` when a producer sends them, after the existing redaction. Promoting them to columns would not create a missing relationship: an edge still requires two stored spans. Historical rows are not rewritten. Rollback is to run the previous binary; the unused new routes simply disappear.

### Affected files

The exact list per Work Unit is in [work-units.json](work-units.json).

| Area | Main files | Requirements |
|---|---|---|
| Domain | `backend/internal/domain/apm/trace.go`, `topology.go` and tests | FR-003 to FR-007 |
| Application | `ports/apm.go`, `usecases/apm_query.go` | FR-001, FR-002, FR-005, NFR-002, NFR-003 |
| Adapters | memory and ClickHouse APM stores, `repocontract/apm_store.go`, `http/apm.go`, `server.go`, `cmd/heimdall/main.go` | FR-001, FR-002, FR-005, FR-010, NFR-005 |
| Console | `frontend/src/api/`, `frontend/src/features/apm/`, `frontend/app/(console)/apm/` | FR-008 |
| Lab | `infrastructure/local/telemetry/apm-java/`, `infrastructure/local/demo/lab_check.py`, `frontend/e2e/unified-lab.spec.ts` | FR-009 |
| Docs | `docs/api/openapi.yaml`, `docs/adr/0017-distributed-tracing.md`, handbook, roadmap, backlog, known limitations | FR-010, NFR-008 |

### Contracts and data

[data-model.md](data-model.md), [contracts/trace-api.md](contracts/trace-api.md), [contracts/service-map.md](contracts/service-map.md), [research.md](research.md).

## Decisions

| Decision | Reason | Alternatives rejected |
|---|---|---|
| No new column | Required fields are already stored | Additive `peer.service` column: not required to draw an observed edge |
| New search route | `GET /apm/traces` currently requires a service and returns 20 samples; making `service` optional would change that contract | Overloading the sample route |
| Additive detail fields and an optional cursor | Existing clients keep the first 1,000 spans and `truncated` | Replacing the detail response |
| Edge only from stored parent and child spans | Matches the approved rule | Edge from `peer.service` alone |
| One count for a paired client and server span | The issue asks for one dependency observation | Counting both spans |
| Coverage `unknown` | Ingest does not store a producer sample rate | Inferring coverage from span counts |
| Query ClickHouse directly | ADR-0015 already aggregates in the domain; no measurement yet justifies a second store | A topology table or materialized view |
| Java `/pay` calls Go `/ok` | Reuses the current traffic loop and authenticated OTLP | A new producer or a published port |
| `@xyflow/react` for the map | The issue names React Flow | Hand-drawn SVG, unless the bundle check fails, which would return to this plan |

## Budgets

Inherited from the accepted APM envelope in ADR-0015. ClickHouse was not reachable at `127.0.0.1:18199` or `18123` during planning, so these numbers are proposed limits, not a measured latency.

| Limit | Value |
|---|---|
| Window | 1 minute to 24 hours |
| Trace detail page | 1,000 spans |
| Search page | 50 traces |
| Map | 200 nodes, 500 edges |
| Scan | 500,000 span rows, then 422 |
| Deadline | 5 s |
| In flight | 4 per owner, shared with APM |
| Ordering | start time, then span id or trace id |

WU-001 measures search and detail. WU-002 measures the map scan. If a query at the proposed bound misses the 5 s deadline, that Work Unit lowers the limit and records the measurement before it is done.

## Failure Modes

- **Authorization**: a foreign trace id and a missing trace id return the same 404. A cursor of another owner is refused.
- **Partial trace**: a missing parent stays an orphan. The waterfall still renders.
- **Clock skew**: the child keeps its own timestamps and duration. The offset is labelled.
- **Duplicates**: one span id yields one span; conflicting copies mark the trace partial.
- **Cycles**: the walk stops, the spans stay listed, the cycle is labelled.
- **Out of order**: arrival order does not change the parent link.
- **Truncation**: the page flag and cursor are explicit.
- **Too broad**: 422, no partial numbers.
- **Busy or cancelled**: 429 or a failed query; the slot is released.
- **Invented topology**: a peer name without a matching child span adds no edge.
- **Compatibility**: sample listing, T013 trace retrieval, RED and infrastructure queries keep their current responses.
- **Rollback**: previous binary; no data deletion.

## Test Strategy

| Level | Proves | Requirements |
|---|---|---|
| Domain unit, test-first | Hierarchy, duplicates, cycles, skew, edge deduplication, peer attributes ignored | FR-003 to FR-007 |
| Adapter contract on memory and ClickHouse | Owner filter, paging, scan bound, cancellation | FR-001, FR-002, FR-005, NFR-002, NFR-005 |
| OTLP to query API | A known multi-service trace survives ingest | FR-003, FR-009 |
| HTTP | Auth, roles, validation, 404 equivalence, 422, 429 | FR-010, NFR-003, NFR-004, NFR-005 |
| Vitest and Playwright | Search, waterfall, map, stale owner switch, text escaping | FR-008 |
| Unified Lab | Java-to-Go trace and edge, owner-b isolation, focused demos still green | FR-009, FR-010 |

The adversarial matrix in the issue is covered by the domain, HTTP and lab tests named in [tasks.md](tasks.md). Positive, negative, concurrency, limits, partial traces, clock skew, duplicates, cycles and security each have a named case before implementation starts.

## Security

Owner identity comes only from authentication. Every read includes that owner. Parameters are bounded. ClickHouse values stay bound parameters. Trace detail still returns no raw attribute map. Enrichment reads only `peer.service`, `server.address` and the service identity keys, and those values are not used to create edges. Span names are escaped in the console. Ingest credentials cannot read traces. Viewer read stays allowed; writes are unchanged.

## Risks and Rollback

- Sampled traces under-represent traffic. The API says coverage is unknown.
- A 24 h map scan can be expensive. The scan limit and the measurement gate bound it.
- Local containers can have little clock skew. Skew cases use fixtures.
- React Flow is a new console dependency. It is added only in WU-002, with a pinned version.
- Rollback: deploy the previous binary. No column is removed because none is added. Revert the Work Unit commits. Restore the previous Java producer. No DynamoDB change.
