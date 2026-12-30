# Feature Specification: T016 Distributed Tracing and Service Maps

**Feature**: 017-t016-distributed-tracing-service
**Created**: 2026-12-29
**Updated**: 2026-12-29
**Status**: DRAFT, pending plan and Work Unit approval. T016 is not accepted.
**Issue**: [#29](https://github.com/joseernestoRH/heimdall/issues/29)
**Input**: Trace search, detail and waterfall; service maps derived from observed spans; incremental integration with the Unified Demo Lab.

The folder number 017 is a specification sequence. The task is T016. The unified lab already occupies `specs/016-unified-demo-lab-issue`.

## Scope

**In scope**:

- Increment 1: owner-scoped trace search, hierarchical trace detail, explicit partial and truncated results, and a console waterfall with selection and truthful timing.
- Increment 2: a directed service map built only from observed parent-child span relationships, with declared coverage and bounded graph size, plus console navigation from APM.
- Increment 3: a real Java-to-Go request with W3C trace context inside the existing Unified Demo Lab, end-to-end evidence, and the handbook, OpenAPI, roadmap and backlog updates.

**Out of scope**: T017 logs, T018 objectives, tail sampling, a second telemetry store, a new demo, published ingest ports, guaranteed root cause, unsampled completeness, causal links from traces to incidents, cloud deployment, and changes to DynamoDB control-plane tables.

**Modules**: backend, frontend

## User Scenarios & Testing

### User Story 1 - Investigate one request path (Priority: P1)

An operator searches the traces of their owner, opens one trace and sees the parent-child waterfall, including incomplete evidence.

**Why this priority**: Without a correct hierarchy, the map and the lab proof have nothing reliable to show.

**Independent test**: Ingest a known multi-service trace and compare the search, detail and waterfall with the ingested spans.

**Acceptance scenarios**:

1. **Given** a stored trace whose spans form one parent-child tree across two services, **When** the operator opens that trace, **Then** every returned span shows its parent, depth and duration, and the roots are the spans with no stored parent.
2. **Given** a span whose parent id is absent from the stored trace, **When** the trace is opened, **Then** that span is listed as an orphan, its duration is the span's own duration, and no parent is invented.
3. **Given** a child whose start is earlier than its parent's start, **When** the trace is opened, **Then** the child is labelled with clock skew, both durations stay non-negative, and neither timestamp is rewritten.
4. **Given** two stored rows with the same span id, **When** the trace is opened, **Then** one span is returned, the result is partial, and the kept row follows the documented duplicate rule.
5. **Given** a self-parent or a cycle, **When** the trace is opened, **Then** every stored span remains listed, the cycle is labelled, and the walk does not loop.
6. **Given** more spans than the page limit, **When** the first page is read, **Then** the response says it is truncated and offers the next page; an existing client that ignores the new fields still receives the first page and `truncated`.
7. **Given** the same trace id stored for owner-a and owner-b, **When** owner-a opens it, **Then** only owner-a's spans are returned, and a foreign or missing trace is the same 404.
8. **Given** a search window, optional service, status and minimum duration, **When** the operator searches, **Then** at most one page of matching traces is returned in a stable order, with a cursor only when more remain.
9. **Given** a viewer of the owner, **When** the viewer searches or opens a trace, **Then** the read succeeds; an ingest credential is refused.

### User Story 2 - See observed service dependencies (Priority: P1)

An operator opens the service map for a window and sees only dependencies that stored spans actually show.

**Why this priority**: A map that invents edges from names alone would misstate the system.

**Independent test**: Ingest a paired client and server span across two services and compare the map with that observation.

**Acceptance scenarios**:

1. **Given** a client span of service A whose child is a server span of service B in the same trace, **When** the map is queried, **Then** the graph contains one directed edge A→B and the observation count is 1, not 2.
2. **Given** a client span that names `peer.service` or `server.address` and has no matching child span of another observed service, **When** the map is queried, **Then** no edge and no extra node are created from those attributes.
3. **Given** only spans of one service, **When** the map is queried, **Then** that service appears as a node and the edge list is empty.
4. **Given** sampled or incomplete traces, **When** the map is queried, **When** the producer sampling rate is unknown, **Then** coverage is `unknown` and the response does not claim that the graph is the full traffic.
5. **Given** more nodes or edges than the graph limit, **When** the map is queried, **Then** the response is truncated and says so; it does not silently drop the flag.
6. **Given** the same service names for owner-a and owner-b, **When** owner-a queries the map, **Then** owner-b's edges are absent.
7. **Given** the console map, **When** the operator selects a service, **Then** the console opens that service's APM view. An incidents link is labelled as navigation; it does not claim that a trace caused an incident.

### User Story 3 - Prove the path in the Unified Demo Lab (Priority: P2)

A developer starts the existing unified lab and sees the same Java-to-Go trace and the same service edge in the API and the console.

**Why this priority**: The issue requires real producer evidence, not only store fixtures.

**Independent test**: Start the lab, find the cross-service trace, and confirm owner isolation.

**Acceptance scenarios**:

1. **Given** a started unified lab, **When** owner-a searches traces, **Then** at least one trace contains spans of `apm-java` and `apm-go` with a shared trace id and a parent-child link.
2. **Given** that trace, **When** the console opens it, **Then** the waterfall shows both services.
3. **Given** the lab window, **When** owner-a queries the map, **Then** the edge from the Java service to the Go service is present.
4. **Given** owner-b, **When** owner-b queries that trace id and the map, **Then** owner-a's spans and edge are not returned.
5. **Given** the focused APM and infrastructure demos, **When** their existing checks run, **Then** they still pass.

### Edge Cases

- Missing root, orphan parent, duplicate span ids with the same or different content, self-parent, longer cycles, out-of-order arrival, and a child that starts before its parent.
- A span with no end time, or an end before its start: duration is unknown, never negative.
- A span stored before sanitizing: the name stays hidden, as in T014.
- Search and map windows outside 1 minute to 24 hours, malformed cursors, and cursors issued to another owner.
- A scan that exceeds the point limit: 422 `query_too_broad`.
- Four queries already in flight for the owner: 429. A cancelled or expired query releases the slot and returns no partial graph.
- Tied start times: order by start time, then span id, then trace id.
- Untrusted span names rendered as text, never as HTML.
- `peer.service` and `server.address` may be shown on the span detail only when already stored and not sensitive; they never create a node or an edge by themselves.

## Requirements

### Functional Requirements

- **FR-001**: The system MUST search traces of the authenticated owner inside a bounded window, with optional service identity, status, minimum duration and trace id, and MUST page the result in a stable order.
- **FR-002**: The system MUST extend `GET /api/v1/apm/traces/{traceId}` additively with hierarchy, parent status, completeness and paging, and MUST keep the current fields and the first-page behavior of clients that do not send the new parameters.
- **FR-003**: The system MUST reconstruct parent-child links only from stored parent span ids of the same owner and trace, and MUST label missing parents, duplicate ids, cycles, several roots and clock skew without inventing a parent or a duration.
- **FR-004**: The duration of a span MUST be that span's own end minus start. A missing or earlier end MUST be unknown. Clock skew MUST NOT produce a negative duration.
- **FR-005**: The system MUST return a directed service map whose nodes are observed service identities and whose edges come only from a stored parent span and a stored child span of different services in the same owner and trace. A paired client and server observation of the same call MUST count once.
- **FR-006**: `peer.service` and `server.address` MUST NOT create a node or an edge. They MAY enrich a span that is already stored.
- **FR-007**: The map and the trace detail MUST report coverage as `unknown` unless a stored sampling decision makes it known. They MUST NOT present observed counts as total traffic.
- **FR-008**: The console MUST search traces, render a waterfall with selection and detail, and render the service map. Text from producers MUST be shown as text. APM navigation MUST reach the map. Incident links, if shown, MUST be labelled as navigation.
- **FR-009**: The Unified Demo Lab MUST produce at least one Java-to-Go trace that carries W3C context, export it through authenticated loopback OTLP, and show that trace and the Java-to-Go edge to the owning user only.
- **FR-010**: `GET /api/v1/apm/traces` sample listing, `GET /api/v1/telemetry/traces/{traceId}`, T014 RED, T015 infrastructure queries and the focused demos MUST keep their current contracts.
- **FR-011**: The system MUST NOT add a storage engine, a table, or a column unless a later approved plan change shows that the existing columns cannot support FR-003 or FR-005. The approved plan uses the existing columns.

### Non-Functional Requirements

- **NFR-001**: Search and map windows MUST be between 1 minute and 24 hours. A trace detail page MUST return at most 1,000 spans. A search page MUST return at most 50 traces. A map MUST return at most 200 nodes and 500 edges.
- **NFR-002**: A search or map query MUST scan at most 500,000 span rows and MUST refuse a larger query with 422. A trace detail read stays bounded by the existing 1,000-span page.
- **NFR-003**: A query MUST stop after 5 s, and an owner MUST have at most 4 APM queries in flight, counting search, detail and map together with the existing APM queries.
- **NFR-004**: Query parameters MUST be bounded to 255 characters without control characters. Cursors MUST be bound to the issuing owner.
- **NFR-005**: Every store read MUST filter by the authenticated owner. A foreign trace id MUST return the same 404 as a missing one.
- **NFR-006**: Domain and application code MUST NOT depend on storage, HTTP framework or cloud libraries.
- **NFR-007**: Ingest budgets, redaction, retention and loopback-only OTLP MUST NOT weaken. T013, T014 and T015 behavior MUST remain compatible.
- **NFR-008**: Rolling back the T016 binary MUST leave T013–T015 reads and writes working. No historical row is rewritten.

### Key Entities

- **Trace**: the stored spans of one owner and one trace id.
- **Span link**: a parent id that either resolves inside that trace or is reported missing.
- **Service node**: one observed `service.namespace`, `service.name` and `deployment.environment.name`.
- **Service edge**: one directed dependency counted from stored parent-child spans of two nodes.
- **Coverage**: whether the producer sampling rate of the result is known.

## Testing Strategy

Hybrid. Hierarchy, duplicate, cycle, clock-skew and edge-deduplication rules are written test-first. Memory and ClickHouse share one adapter contract. Ingest-to-query tests use authenticated local OTLP. The console has component tests and Playwright. The unified lab proves the Java-to-Go path. Exact-head CI keeps the existing DynamoDB, ClickHouse, Demo Lab and Unified Lab checks.

## Success Criteria

- **SC-001**: For the known multi-service fixture, the reconstructed parent of every span matches the ingested parent id or is explicitly missing.
- **SC-002**: No returned duration is negative, and no map edge lacks a stored parent-child pair.
- **SC-003**: No query returns another owner's spans, nodes or edges.
- **SC-004**: An operator can go from trace search to the waterfall, and from the map to the APM service view.

## Assumptions

- Issue AC-01 maps to US1.1 and US3.1. AC-02 maps to US1.2 and US1.3. AC-03 maps to US2.4. AC-04 maps to US1.6, US2.5 and NFR-001. AC-05 maps to US1.7 and US2.6.
- Existing columns already store trace id, span id, parent span id, kind, status, start, end, service identity and the redacted attribute map. A schema change is not required for this plan.
- Query limits are proposed local limits inherited from the accepted APM envelope. ClickHouse was not running during planning, so no new latency is claimed. Each Work Unit measures its new queries and lowers a limit if the 5 s deadline cannot be met.
- The console currently rebuilds a span tree in the browser and does not label orphans, cycles or clock skew. T016 moves those rules to the domain and the API.
- Incidents do not store a trace id, so a map or trace can only offer labelled navigation to the incident list.
- React Flow is the map named by the issue. The waterfall uses the existing console styles and needs no graph library.

## Clarifications

### 2026-12-29

- Q: May ClickHouse gain columns for T016? → A: Prefer the existing schema and stored data. Additive columns only if the plan proves they are strictly necessary. Do not drop columns, rewrite historical data, break contracts, weaken tenant isolation, redaction or retention, or add another store. This plan does not add a column.
- Q: May `peer.service` or `server.address` create a dependency? → A: No. The map uses observed span relationships. Those attributes may enrich a stored span and must not invent an edge.
- Q: How many Work Units and pull requests? → A: One feature, three vertical Work Units, one pull request, reuse the unified lab.
