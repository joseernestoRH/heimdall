# Feature Specification: T017 Centralized Log Management

**Feature**: 018-t017-centralized-log-management
**Created**: 2026-12-30
**Updated**: 2026-12-30
**Status**: DRAFT, plan approved, Work Units pending recorded approval. T017 is not accepted.
**Issue**: [#30](https://github.com/joseernestoRH/heimdall/issues/30)
**Input**: Bounded structured log search, ingest redaction, trace and incident correlation, a Log Explorer, Unified Lab logs, and a documentary sync of T016 acceptance.

The folder number 018 is a specification sequence. The task is T017. T016 already occupies `specs/017-t016-distributed-tracing-service`.

## Scope

**In scope**:

- Increment 1: persist OTLP log severity on additive columns, redact sensitive log bodies and attributes before storage, and keep the T013 retention window.
- Increment 2: owner-scoped log search with time, service, environment, severity and bounded text filters; deterministic paging on a fixed window; correlation to traces and spans; incident correlation only when a stored identifier proves the relation.
- Increment 3: Log Explorer in the existing console, bidirectional navigation with T016 traces, correlated Java and Go logs in the Unified Lab, and the handbook, OpenAPI, roadmap and backlog updates, including T016 acceptance.

**Out of scope**: T018–T021, Elasticsearch, Loki or another store, a separate demo, an arbitrary query language, session replay, customer log ingestion, destructive migrations, rewriting historical rows, cloud deployment, and changes to DynamoDB control-plane tables.

**Modules**: backend, frontend

## User Scenarios & Testing

### User Story 1 - Search structured logs (Priority: P1)

An operator searches the logs of their owner inside a fixed window, filters them, and pages the result without duplicates.

**Why this priority**: Without a correct, bounded search, the explorer and the lab proof have nothing reliable to show.

**Independent test**: Ingest a known set of structured logs and compare the search pages with that set.

**Acceptance scenarios**:

1. **Given** known structured logs, **When** the operator filters by time, service, environment, severity and text, **Then** only matching logs of that owner are returned.
2. **Given** a fixed window and more matching logs than one page, **When** the operator pages with the returned cursor, **Then** every matching log appears once and the order stays the same if the query is repeated.
3. **Given** two logs with the same timestamp, **When** they are listed, **Then** the order is timestamp, then the stable log identity.
4. **Given** a late log whose timestamp belongs to the window, **When** the operator repeats the same window without a cursor, **Then** that log appears. A page already issued does not rewrite its earlier items.
5. **Given** an invalid cursor, a cursor of another owner, or a cursor of another window, **When** the search runs, **Then** the query is refused and no page is returned.
6. **Given** a window that would scan more rows than the limit, **When** the search runs, **Then** the query is refused as too broad, or the page is returned with explicit truncation when the approved plan records that rule. The response never looks complete when it is not.
7. **Given** a viewer of the owner, **When** the viewer searches, **Then** the read succeeds. An ingest credential is refused.

### User Story 2 - Redact secrets before storage (Priority: P1)

A producer sends a log whose body or attributes contain a secret fixture. Heimdall stores the redacted form.

**Why this priority**: Logs often carry credentials. Redaction after a read would already have persisted the secret.

**Independent test**: Ingest a fixture whose body and attributes contain known secret values and read the stored record.

**Acceptance scenarios**:

1. **Given** a log body or attribute that contains a secret fixture covered by the approved redaction policy, **When** the log is ingested over OTLP HTTP or gRPC, **Then** the stored body and attributes do not contain that secret.
2. **Given** a sensitive attribute key such as `authorization`, `cookie`, `password`, `secret` or `token`, **When** the log is ingested, **Then** that attribute is absent from storage and from every later query.
3. **Given** a log stored before this policy, **When** it is queried, **Then** the historical row is not rewritten. Retention later removes it.
4. **Given** ingest logs of Heimdall itself, **When** a log is accepted or refused, **Then** those process logs record path and status only.

### User Story 3 - Correlate logs, traces and incidents (Priority: P1)

An operator opens a log that carries a trace id and moves to that trace, then returns from the trace or span to the matching logs. An incident appears only when a stored identifier proves the relation.

**Why this priority**: Correlation is useful only when it is evidence, not a guess from a shared service name.

**Independent test**: Ingest one correlated log and one uncorrelated log, then open the trace and the incident list.

**Acceptance scenarios**:

1. **Given** a stored log with a trace id of the same owner, **When** the operator opens the log, **Then** the console offers the T016 trace detail for that trace id.
2. **Given** a stored log with a trace id and a span id, **When** the operator opens the T016 trace, **Then** the console can list the logs of that trace, and of that span when the span id is present.
3. **Given** a log with no trace id, **When** it is listed, **Then** it remains searchable and offers no trace link.
4. **Given** a trace id that belongs to another owner, **When** the operator follows a log link or requests that trace, **Then** the response is the same 404 as a missing trace, and the other owner's logs are absent.
5. **Given** an incident that stores a monitor id and no trace id or log id, **When** a log of the same service is shown, **Then** the console does not claim that the log caused the incident. A labelled navigation to the incident list MAY remain.
6. **Given** a stored identifier that already ties a log or a trace to one incident of the same owner, **When** that evidence is present, **Then** the console MAY open that incident. Without that identifier, no incident correlation is shown.

### User Story 4 - Read logs as text in the console (Priority: P1)

An operator opens the Log Explorer and reads producer text as text.

**Why this priority**: Log bodies are untrusted. Rendering them as HTML would be XSS.

**Independent test**: Ingest a log whose body contains HTML and script text, then open the explorer.

**Acceptance scenarios**:

1. **Given** a log body or attribute that contains HTML or script text, **When** the explorer renders it, **Then** the text is shown as text and is not executed.
2. **Given** the existing console, **When** the operator opens Logs, **Then** the explorer uses the same owner session, time window and navigation shell.
3. **Given** a 7-day window, **When** the explorer opens, **Then** it reports that logs cover at most 24 hours, matching the APM window rule unless the plan records a different measured limit.

### User Story 5 - Prove correlated logs in the Unified Lab (Priority: P2)

A developer starts the existing unified lab and sees Java and Go logs that share the Java-to-Go trace, plus at least one uncorrelated log.

**Why this priority**: The issue requires real producer evidence, not only store fixtures.

**Independent test**: Start the lab, find the correlated logs, and confirm owner isolation.

**Acceptance scenarios**:

1. **Given** a started unified lab, **When** owner-a searches logs, **Then** at least one Java log and one Go log share the stored Java-to-Go trace id.
2. **Given** that correlated log, **When** the console opens it, **Then** the operator can open the matching T016 trace.
3. **Given** owner-b, **When** owner-b searches logs or opens that trace id, **Then** owner-a's logs and trace are not returned.
4. **Given** the focused APM, telemetry and infrastructure demos, **When** their existing checks run, **Then** they still pass.

## Edge Cases

- Missing severity, unknown severity text, and a severity number outside the OTLP range: the log is stored, severity is `unknown`, and a severity filter does not invent a level.
- Empty body, non-string OTLP body, and a body larger than the stored bound: the stored body is the bounded string form, and truncation is explicit when the plan sets a byte limit.
- Duplicate ingest of the same batch: existing T013 batch identity still prevents a second write of that batch. Two distinct records with the same timestamp remain two logs unless they share the documented identity.
- Equal timestamps: stable identity breaks the tie.
- Logs that arrive after a page was read: they appear on a new search of the same window.
- Window outside 1 minute to 24 hours, control characters in filters, and text longer than the bound.
- Four log queries already in flight for the owner, cancellation, and timeout: the slot is released and no partial page is returned as success.
- A log whose `traceId` is present and whose span is absent: the trace link remains, and the span link is omitted.
- Historical logs without severity columns: they remain readable with empty severity.

## Requirements

### Functional Requirements

- **FR-001**: The system MUST accept structured logs on the existing authenticated OTLP HTTP `/v1/logs` and OTLP gRPC logs service, bind `ownerId` on the server, and persist them through the telemetry store port.
- **FR-002**: The system MUST store log severity from the OTLP record on additive columns or fields, and MUST leave historical rows readable when those fields are empty.
- **FR-003**: The system MUST redact sensitive log attributes with the existing key policy and MUST redact secret fixtures in log bodies before persistence, according to the approved body policy. Redaction MUST happen before the store write.
- **FR-004**: The system MUST search logs of the authenticated owner inside a bounded window, with optional service, environment, severity, trace id, span id and bounded text, and MUST page the result in a stable order without duplicates.
- **FR-005**: The system MUST expose that search on a new owner-scoped route `GET /api/v1/logs`. `GET /api/v1/telemetry/traces/{traceId}/signals` MUST keep its current contract.
- **FR-006**: The system MUST correlate a log to a trace or span only from stored `traceId` and `spanId` of the same owner. A foreign trace id MUST return the same 404 as a missing one.
- **FR-007**: The system MUST correlate a log to an incident only when a stored identifier proves that relation. A shared service name MUST NOT create that relation.
- **FR-008**: The console MUST provide a Log Explorer that filters, pages, shows log text as text, and navigates to a correlated T016 trace. A T016 trace or span MUST be able to open the matching logs.
- **FR-009**: Telemetry retention MUST keep the T013 configurable window. In-window logs stay queryable. Expired logs MUST NOT be returned.
- **FR-010**: The Unified Demo Lab MUST emit correlated Java and Go logs on the existing Java-to-Go trace, plus at least one uncorrelated log, through authenticated loopback OTLP.
- **FR-011**: `GET /api/v1/apm/traces`, `GET /api/v1/apm/trace-search`, `GET /api/v1/apm/service-map`, T013 trace retrieval, T014 RED and T015 infrastructure queries MUST keep their current contracts.
- **FR-012**: The roadmap and ordered backlog MUST record that T016 was accepted and merged via PR #45, and that issue #29 is closed. That documentary change is part of this feature and is reviewed before implementation.

### Non-Functional Requirements

- **NFR-001**: Log search windows MUST be between 1 minute and 24 hours. A search page MUST return at most 50 logs unless a later measured plan lowers that page size.
- **NFR-002**: A log search MUST scan at most 500,000 log rows and MUST refuse a larger query with 422, unless a measured Work Unit records a lower scan cap.
- **NFR-003**: A query MUST stop after 5 s, and an owner MUST have at most 4 log queries in flight. Whether that slot is shared with APM is recorded in the plan; the default proposal is a shared telemetry-query slot so ClickHouse stays bounded.
- **NFR-004**: Query parameters MUST be bounded to 255 characters without control characters. The text filter MUST be a bounded substring, not a query language. Cursors MUST be bound to the issuing owner and window.
- **NFR-005**: Every store read and write MUST filter by the authenticated owner. Client tenant identifiers MUST NOT select another owner.
- **NFR-006**: Domain and application code MUST NOT depend on storage, HTTP framework or cloud libraries.
- **NFR-007**: Ingest budgets, authentication, loopback-only OTLP, T013 retention and existing redaction of attributes MUST NOT weaken.
- **NFR-008**: Schema change MUST be additive. No column is dropped. No historical row is rewritten. Rollback is the previous binary; unused new routes disappear; additive columns may remain unread.
- **NFR-009**: Memory and ClickHouse adapters MUST share one log-search contract.

### Key Entities

- **Log record**: one stored OTLP log of one owner, with timestamp, service identity, environment, severity, redacted body, redacted attributes, and optional trace and span ids.
- **Log identity**: the stable key that orders and deduplicates logs that share a timestamp.
- **Log cursor**: an opaque page token bound to one owner and one fixed window.
- **Trace correlation**: a stored trace id, and optionally a span id, of the same owner.
- **Incident correlation**: a stored identifier that already ties a log or trace to one incident. Service name alone is not that identifier.

## Testing Strategy

Hybrid. Redaction, identity, cursor and correlation rules are written test-first. Memory and ClickHouse share one adapter contract. Ingest-to-query tests use authenticated local OTLP HTTP and gRPC. The console has component tests and Playwright. The unified lab proves the Java and Go logs. Exact-head CI keeps the existing DynamoDB, ClickHouse, Demo Lab and Unified Lab checks.

The planned matrix covers:

- OTLP HTTP and gRPC log ingest
- secrets in bodies and attributes
- malicious HTML and XSS
- tenant isolation and OIDC RBAC
- ingest-credential refusal on query
- correlated and uncorrelated logs
- equal timestamps and duplicate records
- paging, invalid cursors and late arrivals
- query limits and scan volume
- cancellation, timeout and concurrency
- retention and expiry
- memory and ClickHouse adapter contracts
- end-to-end path from ingest to the Log Explorer

## Success Criteria

- **SC-001**: For the known log fixture, filter and paging return each matching log once, in a stable order, inside the fixed window.
- **SC-002**: A stored secret fixture is absent from the persisted body and attributes.
- **SC-003**: No query or console view returns another owner's logs, traces or incident correlation.
- **SC-004**: An operator can go from a correlated log to its trace, and from that trace back to its logs.
- **SC-005**: A broad query stops at the approved limit and says so.

## Assumptions

- Issue AC-01 maps to US1.1, US1.2 and US1.3. AC-02 maps to US2.1 and US2.2. AC-03 maps to US4.1. AC-04 maps to US3.4. AC-05 maps to US1.6, NFR-001 and NFR-002.
- T013 already ingests logs and stores body, attributes, trace id and span id. Severity is not copied today. `Record` has no severity field. A severity filter therefore needs additive persistence.
- Current redaction drops sensitive attribute keys and does not scan log bodies. T014 known limitations record that gap.
- Incidents store `ownerId` and `monitorId`. They do not store a trace id or a log id. T016 already treats an incidents link as navigation.
- Query limits inherit the accepted APM envelope and remain proposed until a Work Unit measures them.
- `specs/018-t017-centralized-log-management` is the T017 specification folder.

## Clarifications

### 2026-12-30

- Q: How is severity stored? → A: Persist OTLP severity text and number on additive fields. Historical rows stay readable with empty severity. Do not drop columns or rewrite old rows.
- Q: How are log bodies redacted? → A: Redact secret fixtures and the approved sensitive patterns in bodies and attributes before persistence. Attribute-key redaction stays. Historical rows are not rewritten. Detection is best effort and does not claim to find every secret.
- Q: Which query route is added? → A: Add `GET /api/v1/logs`. Keep `GET /api/v1/telemetry/traces/{traceId}/signals` unchanged.
- Q: When is an incident correlated? → A: Only when a stored identifier proves the relation. A shared service name is not enough. With the current incident model, the console may offer labelled navigation and must not claim that a log caused an incident.
- Q: What text search is allowed? → A: A bounded substring on the redacted body and attributes. No arbitrary query language.
- Q: Which specification folder? → A: `specs/018-t017-centralized-log-management`.
- Q: How many Work Units? → A: Three proposed units: ingest, redaction and storage; queries, security and correlation; frontend, lab and documentation. A person still approves the Work Units after the plan.
