# Feature Specification: T014 Application Performance Monitoring

**Feature**: 014-t014-application-performance-monitoring
**Created**: 2026-12-28
**Updated**: 2026-12-28
**Status**: AMENDED, pending Work Unit approval. T014 is not accepted.
**Issue**: [#27](https://github.com/joseernestoRH/heimdall/issues/27)
**Input**: Explain application latency and errors for owner-scoped services, on top of the accepted T013 ingest, in three vertical increments. No deployment.

## Scope

**In scope**:

- Increment 1: service identity, RED metrics with correct histogram and counter semantics, service and endpoint queries, owner isolation and sanitizing of database statements before storage.
- Increment 2: APM pages for the service inventory, service and endpoint RED, and correlated sample traces with a basic span list.
- Increment 3: runtime, exception and database views, plus local instrumented Java and Go demos.

**Out of scope**: proprietary language agents, profiling, advanced trace graph or waterfall, service maps (T016), log management (T017), alerting and SLOs (T018), cloud deployment, customer data or probes, and changes to DynamoDB control-plane tables.

**Modules**: backend, frontend

## User Scenarios & Testing

### User Story 1 - RED metrics for my services (Priority: P1)

An operator lists the services that send telemetry for their owner and sees request rate, error ratio and latency per service and endpoint for a time window.

**Why this priority**: It is the foundation of every later view, and wrong aggregation would make every later view wrong.

**Independent test**: Send known traffic over authenticated OTLP and compare the query response with values computed by hand.

**Acceptance scenarios**:

1. **Given** 300 requests with 15 errors spread over two instances in a 60 s window, **When** the operator queries the service, **Then** the rate is 5 requests/s, the error ratio is 0.05 and p50, p95 and p99 equal the hand-computed estimates.
2. **Given** two instances whose average p95 differs from the p95 of their combined distribution, **When** the operator queries p95, **Then** the value is the one of the combined distribution.
3. **Given** histograms of one endpoint with different bucket boundaries, **When** they are aggregated, **Then** latency is unknown with a reason and rate stays available.
4. **Given** a window without telemetry, **When** it is queried, **Then** rate, error ratio and latency are unknown, never zero.
5. **Given** a series that reports no new requests in the window, **When** it is queried, **Then** the rate is 0 and error ratio and latency are unknown.
6. **Given** a cumulative series that resets inside the window, **When** it is queried, **Then** the reset adds no negative or duplicated requests.
7. **Given** a producer that sends the same data points twice, **When** they are queried, **Then** each point counts once.
8. **Given** a histogram whose counts do not match its boundaries or total, **When** it is queried, **Then** the affected value is unknown or partial with a reason, and the ingest request is not rejected for that reason alone.
9. **Given** telemetry stored before this feature, **When** it is queried, **Then** APM values are unknown and the existing telemetry queries return the same results as before.
10. **Given** two owners with a service of the same name, **When** one queries the other's service, **Then** the response is the same as for a service that does not exist.
11. **Given** a database statement with literals or secrets, **When** it is ingested, **Then** neither the stored record nor any query response contains them.
12. **Given** an owner at the series limit whose series received no data for 1 hour, **When** a new instance sends metrics, **Then** they are accepted; series with data in the last hour still count and a series beyond the limit is rejected.
13. **Given** an instrumented service that reports the same requests under the old and the stable duration metric names, **When** RED is queried, **Then** each request counts once.
14. **Given** resource attributes with a process command line, **When** they are ingested, **Then** the stored record does not contain it.
15. **Given** two instances without an instance identifier that report cumulative counts under the same labels and the same start time, **When** a later point is lower than the previous point, **Then** that interval adds no requests and is unknown with `ambiguous_series`, later increases of the same start time count from the lower value, and the result is partial when any request was counted.
16. **Given** stored telemetry of this owner in the inventory window `[from, to]` whose `service.name` is empty, **When** the operator lists services, **Then** those records are not listed as a service, `unidentifiedRecords` equals the number of those stored records, and the RED values of every identified service stay the same as when those records are absent.
17. **Given** a cumulative stream, **When** it has a new start time, a lower count with the same start time, a lower count that ends at or before `from`, or a later increase after that lower count, **Then** the new start time is a restart that adds no negative or duplicated requests, the lower count with the same start time follows scenario 15, a lower count that ends at or before `from` does not change the window result, and the later increase counts from the lower value.

### User Story 2 - Dashboard and trace correlation (Priority: P2)

An operator opens the APM pages, picks a service and an endpoint, and opens a sample trace that explains slow or failed requests.

**Why this priority**: It makes the backend values usable and links a trend to a request.

**Independent test**: Browser tests against the local stack with synthetic telemetry.

**Acceptance scenarios**:

1. **Given** services with telemetry, **When** the operator opens the inventory, **Then** each shows its RED values or an explicit unknown state.
2. **Given** an endpoint with sampled traces, **When** the operator selects one, **Then** its spans show name, duration and status.
3. **Given** an endpoint with metrics but no stored trace, **When** the operator asks for samples, **Then** the page says no sample is available and keeps the RED values.
4. **Given** a slow response for a previous window or owner, **When** the operator has already changed the selection, **Then** the old data is not shown.
5. **Given** a failed or rejected query, **When** the page loads, **Then** it shows the failure and not zeros.
6. **Given** `unidentifiedRecords` greater than zero, **When** the operator opens the inventory, **Then** the page shows that count, and an empty service list does not say that no service sent telemetry.

### User Story 3 - Runtime and diagnostic views (Priority: P3)

An operator sees runtime metrics, exceptions and database performance of a service, using local Java and Go demos.

**Why this priority**: It explains causes once the RED foundation is correct.

**Independent test**: Inject a slow database call in the local Java demo, find the endpoint and inspect the correlated trace.

**Acceptance scenarios**:

1. **Given** the Java and Go demos, **When** they receive traffic, **Then** their services, RED values and runtime metrics appear for their owner only.
2. **Given** a request that raises an exception, **When** the operator opens exceptions, **Then** its type, sanitized message and bounded stack trace appear with a trace link.
3. **Given** an injected slow database call, **When** the operator opens the database view, **Then** the sanitized statement and its duration appear.
4. **Given** a service without runtime metrics, **When** the runtime view opens, **Then** it shows unknown.

### Edge Cases

- Exponential histograms and summaries: latency is unknown with an unsupported reason.
- Latency in the overflow bucket: reported as at or above the last boundary, not as an exact value.
- A metric named like a duration but sent as a counter or gauge is not used as latency.
- Unsupported or missing duration unit: latency is unknown.
- First cumulative point without a usable start time or earlier point: excluded and the result is partial.
- Late, out-of-order and overlapping delta points.
- Missing service name: not listed as a service. The count unit is one stored telemetry record. A stored span, metric or log record of this owner counts when its `service.name` is empty. A rejected ingest request does not count. A name longer than 255 bytes is attributable and is not part of this count. The count is not added to any identified service.
- A cumulative count that falls with the same start time is not a restart. The interval that ends at the lower point adds no requests and is unknown. A new start time is a restart.
- A lower cumulative bucket count with the same boundaries and a total that does not fall keeps the request increase and makes latency of that interval unknown.
- A query over the scan limit is refused, never truncated.
- Cancelled queries and ingest running during a query.

## Requirements

### Functional Requirements

- **FR-001**: The system MUST identify a service within one owner, with the owner taken only from authentication. A service is identified by `service.namespace`, `service.name` and `deployment.environment.name`. An absent namespace or environment is its own empty value, and instances are aggregated.
- **FR-002**: The system MUST keep, for metrics, the type, temporality, monotonicity, unit, start time, time, count, sum, bucket boundaries and bucket counts.
- **FR-003**: The system MUST compute request rate and error ratio over one window with the same eligible requests. A server request is an error when its HTTP status is 5xx, or its gRPC status is UNKNOWN, DEADLINE_EXCEEDED, UNIMPLEMENTED, INTERNAL, UNAVAILABLE or DATA_LOSS. Other outcomes, including HTTP 4xx, are eligible requests and not errors.
- **FR-004**: The system MUST estimate percentiles only from combined compatible bucket counts, and MUST NOT derive them from sums or average percentiles.
- **FR-005**: The system MUST report every value as ok, partial or unknown, with a reason when it is not ok.
- **FR-006**: The system MUST handle counter resets, duplicate points and late points deterministically. A new start time is a restart. A lower cumulative count with the same start time is not a restart: that interval MUST add no requests, MUST be unknown, and the lower value MUST become the baseline for later points of the same start time. A lower count that ends at or before the window start MUST NOT change the window result. The system MUST NOT report a negative rate.
- **FR-007**: The system MUST list services and endpoints for a window, identifying endpoints by route template or RPC method, never by raw URL.
- **FR-008**: The system MUST sanitize database statements before storage, and discard a statement it cannot sanitize.
- **FR-009**: The system MUST offer sample traces for a service and endpoint, with span duration, kind, status and parent.
- **FR-010**: The system MUST show service inventory, RED, endpoint and trace views with loading, unknown, partial and failure states. The inventory MUST show the unidentified record count.
- **FR-011**: The system MUST show runtime, exception and database views with sanitized text.
- **FR-012**: The system MUST provide local Java and Go demos with synthetic traffic that reach ingest without exposing it beyond loopback.
- **FR-013**: The system MUST keep existing telemetry contracts and stored records readable, with additive changes only.
- **FR-015**: The system MUST discard process command lines and arguments before storage.
- **FR-014**: The system MUST release a committed metric series that received no data for 1 hour, so it no longer counts against the limit of 10,000 active series per owner. A series reserved by an ingest in progress MUST NOT be released.
- **FR-016**: The system MUST count stored telemetry records of the authenticated owner in the inventory window `[from, to]` whose `service.name` is empty, MUST return that count separately from identified services, and MUST NOT add those records to the RED values of an identified service. Another owner MUST NOT receive that count.

### Non-Functional Requirements

- **NFR-001**: A query window MUST be between 1 minute and 24 hours, with a step of at least 15 s and at most 120 points per series.
- **NFR-002**: A query MUST process at most 500,000 metric points without holding all of them in memory, and MUST refuse a larger query.
- **NFR-003**: A histogram point MUST be used only with at most 160 boundaries.
- **NFR-004**: Lists MUST return at most 100 services per page, 100 endpoints and 20 sample traces.
- **NFR-005**: A query MUST stop after 5 s and an owner MUST have at most 4 queries in flight.
- **NFR-006**: Stored text MUST be bounded: statement 2 KiB, exception message 1 KiB, stack trace 8 KiB, 16 events per span.
- **NFR-007**: T013 ingest budgets, atomic batch persistence and retry idempotency MUST NOT weaken.
- **NFR-008**: Rolling back to the T013 binary MUST keep ingest and telemetry queries working.
- **NFR-009**: Domain and application code MUST NOT depend on storage or cloud libraries.

### Key Entities

- **Service**: an owner-scoped identity of namespace, name and environment that aggregates its instances.
- **Unidentified record**: a stored telemetry record of one owner whose `service.name` is empty. The count is the number of those records.
- **Endpoint**: a route template or RPC method of a service.
- **Metric point**: one typed observation of a series over a time interval.
- **RED result**: rate, error ratio and latency percentiles for a window, each with its status.
- **Sample trace**: a stored trace linked to a service and endpoint.

## Testing Strategy

Hybrid. Aggregation, reset, histogram and sanitizing rules are written test-first, because a wrong result looks plausible. Storage adapters share one contract suite, run against memory and a real local ClickHouse. OTLP HTTP and gRPC are tested through to the query API, with race detection. Changed pages get browser tests. Exact-head CI includes the existing mandatory DynamoDB, ClickHouse and Demo Lab checks.

## Success Criteria

- **SC-001**: For the known-traffic fixtures, counts and sums match exactly and rates, ratios and percentile estimates match within 1e-9.
- **SC-002**: No test fixture literal or secret appears in stored records or responses.
- **SC-003**: No query returns another owner's data.
- **SC-004**: An operator can go from a slow endpoint to a correlated trace in three selections or fewer.

## Assumptions

- Acceptance criteria AC-01 to AC-05 of issue #27 map to scenarios US1.1 (AC-01), US1.2 (AC-02), US1.4 (AC-03), US1.11 (AC-04) and US1.10 (AC-05).
- RED comes from metrics, because traces may be sampled.
- Database sanitizing moves to increment 1, ahead of the issue order, so that trace views never expose literals. Approved in chat on 2026-12-28.
- Telemetry stays in ClickHouse, or in memory for local runs. DynamoDB stays the control plane.
- Query bounds are proposed local limits, not measured production capacity. At a 60 s export interval, 24 h is 1,440 points per series.
- The unidentified count uses the inventory window `[from, to]`, the same window that lists services. RED keeps the window `(from, to]`.
- APM pages open on a 1 h window.
- APM offers windows up to 24 h. The console 7 d selection shows an explicit unsupported state on APM pages.
- An increase between two cumulative points is attributed to the time of the later point, so live values can differ by up to one export interval at the window edges. Each response reports the time of the latest sample.
- Trace sample availability depends on producer sampling and retention.

## Clarifications

<!-- /sindri.clarify records the answers here. -->

### 2026-12-28

- Q: Which attributes identify a service besides `ownerId`? → A: `service.namespace`, `service.name` and `deployment.environment.name`.
- Q: Which HTTP and gRPC outcomes are errors? → A: the OpenTelemetry server convention: HTTP 5xx, and gRPC UNKNOWN, DEADLINE_EXCEEDED, UNIMPLEMENTED, INTERNAL, UNAVAILABLE and DATA_LOSS.
- Q: Is expiring idle series part of this feature? → A: yes, in increment 1: release after 1 hour without data and keep the limit of 10,000.

### Amendment 2026-12-28

- Q: What is the unidentified count? → A: one stored telemetry record of this owner, in the inventory window, with an empty `service.name`. The response field is `unidentifiedRecords`.
- Q: What happens when a cumulative count falls without a new start time? → A: that interval is unknown and adds no requests. Later increases of the same start time count from the lower value. The result is partial when any request was counted. US1.15 now states this rule.
- Q: Which project documents may record the real T014 state? → A: only `docs/roadmap.md` and `docs/governance/ordered-backlog.md`. T014 stays not accepted.
