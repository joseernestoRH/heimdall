# Implementation Plan: T014 Application Performance Monitoring

**Feature**: 014-t014-application-performance-monitoring | **Date**: 2026-12-28 | **Spec**: [spec.md](spec.md)

## Summary

Keep the typed OTLP data that T013 drops, compute RED in a pure domain package behind a new query port, and expose it through additive owner-scoped APIs and console pages. Three Work Units delivered the original increments. WU-004 applies the 2026-12-28 amendment: unidentified record count, the cumulative drop rule, and the two authorized status documents. T014 is not accepted.

## Technical Context

**Language and version**: Go 1.26, TypeScript 6 strict, Next.js 16.5, React 19.
**Main dependencies**: no new backend or console dependency. The demos add Spring Boot, the OpenTelemetry Java agent and `otelhttp` in their own modules; exact versions are pinned from official sources in WU-003 and are not verified yet.
**Storage**: ClickHouse 26.8.77.10 table `heimdall.telemetry_records`, or the in-memory adapter. DynamoDB is unchanged.
**Testing**: Go tests with `-race`, a shared adapter contract suite, real ClickHouse, Vitest, Playwright, Demo Lab, exact-head CI.
**Constraints**: loopback-only ingest, owner from authentication, additive contracts, no deployment.

## Constitution Check

| Principle | Complies | Notes |
|---|---|---|
| Hexagonal boundaries | yes | `domain/apm` has no I/O; storage is behind `ports.APMStore`. |
| Deployment portability | yes | No cloud service added. |
| Owner isolation | yes | Every port method requires `ownerId`. |
| Untrusted input | yes | Parameterized queries, bounded parameters, bounded stored text. |
| Evidence only from commands that ran | yes | `docs/operations/t014-ac-evidence.md`. |

## Design

1. **Ingest** (`otlp/decode.go`): keep metric type, temporality, monotonicity, unit, start time, flags, count, sum, bounds and bucket counts. Compute `series_id` from resource attributes and point attributes encoded separately, and take namespace and environment from the resource before attributes are merged. Keep span end, kind, status and parent (WU-002) and exception events (WU-003). JSON and protobuf, over HTTP and gRPC, produce the same record for every attribute value kind and enum form. Today an OTLP/JSON `intValue` is stored as `map[intValue:500]`; WU-001 fixes it. Non-finite numbers are cleared and the point is marked invalid.
2. **Policy** (`telemetry_ingest.go`, `domain/telemetry`): sanitize database statements and database span names before the store sees them. Drop process command lines and truncate bounded text before the batch budget is charged. If exception data would push a batch over the budget, drop it instead of rejecting the batch. Expire idle series: a reservation holds a reference to every series it names, committed or not, a referenced series never expires and commit refreshes its last-seen time.
3. **Storage**: additive columns in the existing table, so one insert keeps T013 atomicity and batch deduplication. New columns have defaults. Store `series_id` and use epoch 0 for a missing start time. Exception events are columns of the span row, not new records. Add skip indexes for time and metric name, and measure before claiming any latency.
4. **Query** (`apm_query.go`): 4 queries in flight per owner and a 5 s deadline, also sent to ClickHouse as `max_execution_time`. The adapter scans only duration histograms (runtime metrics in the runtime view), streams narrow rows ordered by `series_id`, start time and time, and reads labels once per series. The memory adapter copies matching rows and releases its lock before streaming. `/services` lists a page of services first and then computes them; a service that does not fit the scan limit is unknown with `query_too_broad`. The same response carries `unidentifiedRecords`: the number of this owner's stored span, metric and log records in `[from, to]` whose `service.name` is empty. The count is the same on every page of that window. It is computed even when the page has no service. Those records are not added to any identified service. Spans are deduplicated by trace and span id at query time, so producer retries do not inflate counts.
5. **HTTP and console**: see [contracts/apm-api.md](contracts/apm-api.md).

### RED rules

- **Source**: server duration histograms: `http.server.request.duration` (s), `http.server.duration` (ms) and the gRPC server duration metric in its old and stable names, verified against the pinned semantic conventions. The stable name wins per service, instance and protocol family, so a rolling upgrade keeps instances that still report the old name. An explicit table maps old attribute keys (`http.method`, `http.status_code`, gRPC status as number or text) to the stable ones.
- **Eligible requests**: histogram `count`. A metric of another type is ignored, whatever its name.
- **Window**: `(from, to]`. Rate is requests divided by the window length.
- **Delta**: a point counts when its time is in the window. Overlapping intervals make the result partial.
- **Cumulative**: add differences between consecutive points of one stream (series and start time). The baseline is the last point at or before `from`, looked up to 5 minutes back. Without a baseline, the first point counts only if its start time is at or after `from`; otherwise the result is partial. A new start time is a restart: the previous stream closes, and the new stream adds its new value only under the baseline rules above. A lower count with the same start time is not a restart. The interval that ends at the lower point adds no requests and is unknown with `ambiguous_series`. The lower point becomes the baseline. Later increases of the same start time count from that baseline. A lower count whose later point is at or before `from` does not change the window result. A lower bucket count with the same boundaries and a total that does not fall keeps the request increase and makes latency of that interval unknown. The window summary is partial with `ambiguous_series` when any request was counted and any in-window interval was unknown; it is unknown with `ambiguous_series` when no request could be counted. A chart step is unknown when it contains an unknown interval and counted no requests, and partial when it also counted requests. No rate is negative.
- **Duplicates**: same series, start time and time count once. When their values differ, the higher count wins and the result is partial.
- **Percentiles**: add bucket counts of identical bounds, then interpolate linearly inside the bucket. The first bucket starts at 0 when its bound is positive. The overflow bucket reports `atLeast` the last bound. Different bounds give unknown.
- **Errors**: the rule in FR-003. A point without a status code counts as a request and makes the error ratio partial.

### Affected files

The exact list per Work Unit is in `work-units.json`.

| Area | Main files | Requirements |
|---|---|---|
| Domain | `backend/internal/domain/apm/`, `domain/telemetry/{sanitize,cardinality}.go` | FR-003 to FR-006, FR-008, FR-014, FR-015 |
| Application | `ports/{telemetry,apm}.go`, `usecases/{telemetry_ingest,apm_query}.go` | FR-001, FR-002, FR-007, FR-009 |
| Adapters | `inbound/otlp/decode.go`, `inbound/http/apm.go`, `outbound/{telemetry,memory,repocontract}` | FR-002, FR-007, FR-013 |
| Console | `frontend/app/(console)/apm/`, `frontend/src/features/apm/` | FR-010, FR-011 |
| Demos | `infrastructure/local/docker-compose.apm.yml`, `telemetry/apm-java`, `telemetry/apm-go` | FR-012 |
| Amendment | `domain/apm/accumulator.go`, both APM stores, `apm_query.go`, `inbound/http/apm.go`, `docs/api/openapi.yaml`, `frontend/src/features/apm/ApmPage.tsx`, `docs/adr/0015-apm-read-model.md`, `docs/roadmap.md`, `docs/governance/ordered-backlog.md` | FR-006, FR-010, FR-016 |

### Contracts and data

[data-model.md](data-model.md) and [contracts/apm-api.md](contracts/apm-api.md).

## Decisions

| Decision | Reason | Alternatives rejected |
|---|---|---|
| Columns in the existing table | One insert stays atomic and deduplicated | A metrics table: no multi-table atomicity |
| Aggregate in the domain | Both adapters give the same result and fixtures test it | SQL aggregation: two implementations of the rules |
| Unusable histograms are stored and marked | Payloads accepted today stay accepted | Rejecting the batch |
| RED from metrics | Traces can be sampled | Trace-derived RED |
| Different bounds give unknown | No invented distribution | Re-bucketing |
| Demos share the API network namespace | The loopback guard stays unchanged | Allowing a non-loopback ingest bind |
| Demos run locally, with recorded evidence | No change to CI workflows | Adding Maven builds to Demo Lab CI |
| Query parameters for service identity | Names can contain `/` | Path segments |
| Unidentified count is stored records with an empty service name | The approved edge case asks for a count, and an empty name cannot join an identified service | Counting series or requests: a record is what ingest stored |
| A same-start drop makes that interval unknown and later increases recover from the lower value | A new start time is the verifiable restart. Discarding the whole stream hides valid intervals. Approved 2026-12-28 | Keeping the lower value as a silent baseline with no unknown interval |

## Failure Modes

- **Authorization**: US1.10. **Given** a cursor issued to one owner, **When** another owner uses it, **Then** it is refused. **Given** unidentified records of one owner, **When** another owner lists services, **Then** `unidentifiedRecords` does not include them.
- **Cumulative drop**: US1.15 and US1.17. **Given** a lower count before `from`, **When** the window is queried, **Then** in-window increases still count. **Given** a lower count inside the window, **When** a later point increases, **Then** that later increase counts from the lower value and the result is partial.
- **Stale state**: US2.4. An identity switch also discards responses of the previous owner.
- **Series expiry**: **Given** an ingest holding a committed series, **When** expiry runs and another request takes the last slot, **Then** the limit is never exceeded.
- **Concurrency**: **Given** ingest running, **When** a query runs, **Then** it returns a consistent result with `lastSampleAt`. **Given** 4 queries in flight, **When** a fifth arrives, **Then** it gets 429. 
- **Timeouts and cancellation**: **Given** a slow store, **When** 5 s pass or the caller cancels, **Then** the store call is cancelled and the slot is released.
- **Partial failure**: **Given** a store error during a stream, **When** the query ends, **Then** it fails and returns no partial numbers.
- **Lost acknowledgement**: US1.7 covers producer retries. T013 batch deduplication stays.
- **Precision**: counts stay integers until the final division. Non-finite values make the point unusable.
- **Malformed input**: US1.8, plus negative, non-increasing or more than 160 bounds.
- **Resource limits**: **Given** more than 500,000 points, **When** queried, **Then** 422 `query_too_broad`.
- **Compatibility**: **Given** a batch near 4 MiB, **When** typed fields are added to its normalized size, **Then** the limit still holds; the batch may now be refused. This is recorded as a known limitation.
- **Rollback**: **Given** the new schema, **When** the T013 binary writes and reads, including the signals query, **Then** both work and no exception data is returned.
- **Legacy literals**: **Given** statements stored before this feature, **When** APM views are queried, **Then** they are not shown. The existing trace query can still return them until retention removes them.

## Test Strategy

| Level | Proves | Requirements |
|---|---|---|
| Domain unit, test-first | RED, resets, histogram merge and quantiles, sanitizer corpus, series expiry with a fake clock, and the amended drop and recovery cases | FR-003 to FR-006, FR-008, FR-014 |
| Adapter contract on memory and ClickHouse | Same results, owner filter, scan limit, cancellation, unidentified record count | FR-007, FR-009, FR-016, NFR-002 |
| OTLP HTTP and gRPC to query API | Typed fields survive JSON and protobuf | FR-002, FR-013 |
| HTTP | Auth, roles, validation, 404 equivalence, 422, 429 | FR-001, NFR-001, NFR-004, NFR-005 |
| Rollback | Old column set reads and writes | NFR-008 |
| Vitest and Playwright | States, isolation on owner switch, trace navigation, unidentified count | FR-010, FR-011, FR-016 |
| Local demos, gated | Java and Go instrumentation end to end | FR-012 |

## Security

Owner identity comes only from authentication. Query parameters are bounded to 255 characters without control characters. All ClickHouse values are bound parameters. The sanitizer handles known SQL systems only and discards statements of any other system, including Redis and document databases. It replaces string, numeric, hexadecimal and dollar-quoted literals, removes comments, drops bound parameter attributes and discards unterminated statements or ambiguous escapes; double-quoted text is treated as a literal. A database span name is rebuilt from operation and collection. Exception messages get the same literal rules plus token, URL credential and key-value secret rules, and are omitted when they cannot be cleaned; stack traces keep class names and frame lines without cause messages. This is best effort and documented as such. It is not a general personal-data scanner: log bodies and other free text are not covered, and this is documented. Errors are generic.

## Risks and Rollback

- Console and API cannot recover data that T013 already reduced. It shows unknown.
- Series budget is per process and in memory; a restart still resets it.
- Java agent resource attributes are copied onto every record and count against the 4 MiB budget. WU-003 measures the demo payload.
- Exemplars keep one trace per point, so samples come from stored spans.
- Rollback: run the T013 binary. New columns stay unused. Revert the Work Unit commits. Remove the demo overlay. No data deletion and no DynamoDB change.
