# T013 — OpenTelemetry Ingestion Platform

**Feature**: 013-start-discovery-planning-heimdall
**Created**: 2026-12-26
**Updated**: 2026-12-27
**Status**: AMENDING
**Input**: Issue #26. Tenant is the existing `ownerId`. Ingest and query identity are derived on the server. No DynamoDB control-plane schema migration. Implementation branch `feat/t013-otlp` starts from `main` @ `ee426bb` after PR #39. No AWS deploy. No extra issues.

[Issue](https://github.com/joseernestoRH/heimdall/issues/26) · [ADR-0006](../../docs/adr/0006-rbac-tenant-isolation.md) · [ADR-0009](../../docs/adr/0009-opentelemetry.md)

## Scope

**In scope**: Authenticated telemetry ingest for metrics, traces and logs; OTLP/HTTP `none` and `gzip` encodings; OTLP/gRPC authentication before application limits; server-derived tenant binding; rejection of spoofed tenant identity; quotas, bounded batching, redaction, retention and backpressure; atomic persistence of one ingest request; owner-scoped query contracts and basic trace retrieval up to the span cap; a reproducible local storage comparison and ADR; handbook updates in the canonical file.

**Out of scope**: Custom storage engine, unlimited queues, production telemetry, final APM UI, service maps, T014–T021, AWS provisioning, extra GitHub issues, DynamoDB control-plane schema migration, unrelated T011 screenshots, `frontend/AGENTS.md`, leftover T012 artifacts and Sindri workflow files.

**Modules**: backend. Local Compose and CI fixtures are supporting infrastructure. The console is unchanged except for remaining green.

## User Scenarios & Testing

### User Story 1 - Ingest telemetry without crossing tenants (Priority: P1)

An operator sends metrics, traces and logs for one owner. Another owner can use the same service name. Neither owner can read or write the other's telemetry, even if the payload claims a different tenant.

**Why this priority**: AC-01 is the security foundation for every later telemetry feature.

**Independent test**: Ingest identical service names for two owners, then query each owner and attempt spoofed tenant attributes or headers.

**Acceptance scenarios**:

1. **Given** two owners with valid ingest credentials, **When** both send telemetry for service `checkout`, **Then** each query returns only that owner's records.
2. **Given** a valid credential for owner A, **When** the payload or headers name owner B, **Then** ingest is rejected or rewritten to owner A and owner B never sees the data.
3. **Given** a missing, revoked or foreign credential, **When** ingest is attempted, **Then** the request is rejected and nothing is stored.
4. **Given** an authenticated console or API user, **When** they query telemetry, **Then** the read is authorized independently of ingest credentials and remains owner-scoped.
5. **Given** an unauthenticated OTLP/gRPC request, including one that exceeds the decoded record limit, **When** ingest is attempted, **Then** the request is rejected as unauthorized, nothing is stored, and no tenant quota is changed.

### User Story 2 - Stay bounded under overload (Priority: P1)

An operator or a noisy producer exceeds ingest capacity. Memory stays bounded. The platform records accepted, rejected, retried and dropped telemetry instead of growing without limit.

**Why this priority**: AC-02. Unbounded queues would take down the control plane.

**Independent test**: Drive ingest above the configured budget and read the overload counters.

**Acceptance scenarios**:

1. **Given** ingest above the accepted rate or queue capacity, **When** more telemetry arrives, **Then** memory stays within the configured limit and excess work is retried or dropped with explicit accounting.
2. **Given** a canceled or expired ingest request, **When** the producer disconnects, **Then** in-flight work stops and the slot is released.
3. **Given** a payload larger than the configured maximum, **When** it is submitted, **Then** it is rejected before unbounded decode or storage.
4. **Given** a gzip-compressed OTLP/HTTP payload whose compressed size is within the budget, **When** an authenticated producer submits it, **Then** the gateway decompresses it, rejects it if the decompressed size exceeds the budget, and otherwise accepts the telemetry.
5. **Given** an ingest request whose later record fails after earlier records were accepted by policy, **When** persistence fails, **Then** none of that request remains stored.
6. **Given** an authenticated OTLP/gRPC request that exceeds a configured application limit, **When** ingest is attempted, **Then** the request is rejected after credential validation and the rejection is counted.

### User Story 3 - Keep secrets and personal data out of storage (Priority: P1)

Telemetry can contain tokens, cookies or personal attributes. Those values are redacted before persistence. Query results and logs do not reintroduce them.

**Why this priority**: AC-03. Telemetry is untrusted input.

**Independent test**: Ingest records with forbidden attributes and confirm stored and returned data no longer contain the raw values.

**Acceptance scenarios**:

1. **Given** a span, metric or log with a forbidden sensitive attribute, **When** it is ingested, **Then** the stored record is redacted before persistence.
2. **Given** a successful or failed ingest, **When** operators inspect logs or error responses, **Then** payloads, credentials and raw secrets are absent.

### User Story 4 - Retrieve a correlated trace from a local Java producer (Priority: P1)

A local Java service emits correlated metrics, spans and logs. An authorized operator retrieves the trace by identity and sees the related signals for that owner only.

**Why this priority**: AC-04 is the T014 hand-off. T013 needs basic retrieval, not an APM UI.

**Independent test**: Run a local Java producer with synthetic traffic, ingest the three signals, then retrieve one trace.

**Acceptance scenarios**:

1. **Given** a local Java producer configured with owner ingest credentials, **When** it emits correlated metrics, spans and logs, **Then** all three signals are accepted for that owner and the metric and log for that trace identity are retrievable with the trace.
2. **Given** a stored trace identity, **When** the owning operator retrieves it, **Then** the trace is returned with its spans up to the retrieval cap, including when the serialized store response is larger than the ingest payload budget.
3. **Given** the same trace identity, **When** another owner retrieves it, **Then** the result is not found.

### User Story 5 - Expire retained telemetry (Priority: P2)

Telemetry older than the retention window is deleted. Current data remains queryable. Control-plane monitors, checks and incidents are unchanged.

**Why this priority**: AC-05. Retention is required, after isolation and retrieval.

**Independent test**: Store records on both sides of the retention boundary and run expiry.

**Acceptance scenarios**:

1. **Given** telemetry older than the retention window, **When** expiry runs, **Then** those records are no longer returned.
2. **Given** telemetry inside the retention window, **When** expiry runs, **Then** those records remain queryable by the owning tenant.

### User Story 6 - Choose storage with measured evidence (Priority: P1)

The team compares candidate telemetry stores on a reproducible local workload and records the choice, alternatives, license and operational cost before production coding of the selected adapter.

**Why this priority**: AC-06. Storage must not be chosen without evidence.

**Independent test**: Run the documented comparison workload against the candidate stores and publish the measured table and ADR.

**Acceptance scenarios**:

1. **Given** the documented local workload, **When** each candidate store is measured, **Then** ingest rate, ingest latency, query latency, disk, resource use, retention behavior, license and operational cost are recorded.
2. **Given** those measurements, **When** the ADR is written, **Then** it names the selected store, rejected alternatives and rollback, and does not claim unmeasured results.

## Edge Cases

- Two owners emit the same service name, trace identity shape or metric labels.
- Client sends tenant, owner or organization attributes that disagree with the credential.
- Credential rotated while producers still use the previous secret.
- Empty batch, oversized batch, truncated payload, unsupported content type, gzip body, unsupported content encoding.
- Unauthenticated OTLP/gRPC ingest, including a batch above the decoded record limit.
- Gzip decompression that would exceed the configured payload budget.
- A stored trace whose serialized retrieval is larger than the ingest payload budget.
- A later record in one ingest request failing after earlier records passed policy.
- One signal arrives without the others; trace retrieval still works for stored spans.
- Queue full, exporter down, process restart during ingest.
- Query with missing, foreign or malformed trace identity.
- Retention job overlapping ingest or query.
- High-cardinality labels such as user identifiers or raw URLs.
- Local Java producer using the default HTTP ingest path and an optional alternate transport.

## Requirements

### Functional Requirements

- **FR-001**: The system MUST authenticate every telemetry ingest request and MUST derive the tenant from the verified credential.
- **FR-002**: The system MUST treat the tenant as the existing `ownerId`. Client-supplied tenant, owner or organization fields MUST NOT select or change the tenant.
- **FR-003**: The system MUST isolate ingest and query so one owner cannot read or write another owner's telemetry, including when service names are identical.
- **FR-004**: The system MUST accept metrics, traces and logs from authenticated producers.
- **FR-005**: The system MUST authorize every telemetry query independently of ingest credentials, using the existing owner membership model.
- **FR-006**: The system MUST issue ingest credentials that can be rotated and revoked. A revoked credential MUST fail closed.
- **FR-007**: The system MUST enforce bounded request size, decoded size, rate, in-flight work, queue capacity, retries, cardinality and retention. Compressed and decompressed ingest bodies MUST both stay within the configured payload budget.
- **FR-008**: Under overload the system MUST keep memory bounded and MUST count accepted, rejected, retried and dropped telemetry.
- **FR-009**: The system MUST redact configured sensitive attributes before persistence and MUST NOT log telemetry payloads or credentials.
- **FR-010**: The system MUST retrieve a stored trace by identity for the owning tenant only. Retrieval MUST succeed up to the span cap even when the serialized store response exceeds the ingest payload budget.
- **FR-011**: The system MUST delete telemetry that exceeds the retention window and MUST leave in-window data queryable.
- **FR-012**: The system MUST keep DynamoDB as the control-plane store and MUST NOT migrate existing monitor, check, incident, agent or secret tables for this feature.
- **FR-013**: The published query contract MUST remain owner-scoped and MUST NOT require a final APM UI.
- **FR-014**: The storage ADR MUST compare the issue candidates with measured local evidence before the selected adapter is treated as decided.
- **FR-015**: The canonical engineering handbook, backlog and roadmap MUST be updated in the same delivery, with no extra issues.
- **FR-016**: The OTLP/HTTP ingest listener MUST accept `Content-Encoding: gzip` after authentication and MUST reject unsupported content encodings.
- **FR-017**: The system MUST persist every accepted record of one ingest request together. A failed ingest request MUST leave none of that request stored.
- **FR-018**: The OTLP/gRPC ingest listener MUST authenticate the ingest credential before applying application limits or counting a rejection. Transport receive-size limits MAY apply before authentication. Unauthenticated gRPC ingest MUST NOT persist telemetry or change a tenant quota.

### Non-Functional Requirements

- **NFR-001**: Domain and application telemetry logic MUST stay independent of HTTP frameworks, collector SDKs, database drivers and cloud providers.
- **NFR-002**: Ingest and query MUST fail closed on authentication, authorization or tenant-binding errors.
- **NFR-003**: The local pipeline MUST bind published ingest ports to loopback in development and MUST NOT expose unauthenticated telemetry ports.
- **NFR-004**: Cancellation and process shutdown MUST release in-flight ingest work.
- **NFR-005**: Existing monitor, check, incident and agent contracts MUST remain compatible.
- **NFR-006**: Evidence MUST record only commands and measurements that were actually run.

### Key Entities

- **Tenant**: existing Heimdall `ownerId`.
- **Ingest credential**: revocable secret bound to one owner; plaintext is shown only at creation.
- **Telemetry record**: one metric point, span or log record after tenant binding and redaction.
- **Trace**: a set of spans that share a trace identity inside one tenant.
- **Retention window**: maximum age of queryable telemetry.
- **Overload counters**: accepted, rejected, retried and dropped counts.

## Testing Strategy

Hybrid. Domain and application tests prove tenant binding, redaction policy, quota decisions and fail-closed authorization with fakes. Adapter and local integration tests prove authenticated ingest, spoof rejection, overload accounting, retention and trace retrieval against real local dependencies. A local Java producer proves AC-04. A separate measured comparison proves AC-06. Existing backend, frontend, DynamoDB and Demo Lab checks remain regression gates. TDD is used for tenant-binding and redaction rules: write the failing isolation or redaction test first.

## Success Criteria

- **SC-001**: Two owners with the same service name cannot read or write each other's telemetry.
- **SC-002**: Spoofed tenant attributes or headers never change the stored tenant.
- **SC-003**: Overload keeps memory bounded and reports accepted, rejected, retried and dropped counts.
- **SC-004**: Sensitive attributes are absent from storage, query results and logs.
- **SC-005**: A local Java producer can ingest correlated metrics, spans and logs, the owning operator can retrieve one trace, and the related metric and log for that trace identity are returned for that owner only.
- **SC-006**: Records older than the retention window are not returned after expiry.
- **SC-007**: The storage ADR cites measured ingest, query, disk, resource, retention, license and operational-cost results.
- **SC-008**: An authenticated gzip OTLP/HTTP request is accepted when compressed and decompressed sizes stay within budget, and a decompressed body above the budget is rejected.
- **SC-009**: An owning operator can retrieve a stored trace up to the span cap when the serialized store response exceeds 4 MiB.
- **SC-010**: A failed ingest request leaves none of that request stored.
- **SC-011**: An unauthenticated OTLP/gRPC request, including one above the decoded record limit, is rejected as unauthorized, stores nothing, and does not change a tenant quota. An authenticated gRPC request that exceeds an application limit is rejected after credential validation.

## Assumptions

- Tenant means the existing Heimdall `ownerId` (approved 2026-12-26).
- No DynamoDB control-plane schema migration; telemetry storage is additive and rollback removes that local store only (approved 2026-12-26).
- Query users continue to authenticate with the existing console/API identity. Ingest uses a separate revocable credential.
- T013 delivers query contracts and basic trace retrieval, not the T014 APM UI.
- Initial numeric budgets in the plan are proposed defaults for local proof, not measured production capacity.
- Final storage selection waits for the AC-06 comparison, even if the plan recommends a candidate for the local lab.
- Implementation started from `main` @ `ee426bb` after PR #39, on `feat/t013-otlp`.
- No merge, AWS deploy or T014 work is authorized by this plan.
- Review corrections keep the implemented path: authenticated Heimdall gateway writes to `TelemetryStore`. The collector is lab pipeline evidence, not the live export path (approved 2026-12-26).
- Comparison ingest ports stay unpublished. AC-06 ingest runs on the Compose network (approved 2026-12-26).
- The 2026-12-27 amendment adds OTLP/HTTP gzip, full stored-trace retrieval up to the span cap, atomic ingest persistence, and exclusion of unrelated dirty files from the T013 delivery.
- The later 2026-12-27 correction restores `feat/t013-otlp`, keeps unrelated dirty files out of delivery, and authenticates OTLP/gRPC before application limits. Transport receive-size limits stay in front of authentication.

## Clarifications

### 2026-12-26

- Q: Does T013 migrate the DynamoDB control-plane schema? → A: No. Add a local telemetry store behind ports, with its own retention and deletion policy. Rollback removes that local store and does not rewrite monitors, checks or incidents.
- Q: Is the T013 tenant the existing Heimdall `ownerId`? → A: Yes. Ingest and query identity are derived on the server from credentials bound to that `ownerId`. Client-supplied attributes or headers cannot switch tenant.
- Q: After the rejected review, does live ingest export through the collector? → A: No. The authenticated Heimdall gateway writes accepted records to `TelemetryStore`. ADR-0014 and the plan record that implemented path.
- Q: How does AC-06 satisfy NFR-003? → A: Unpublish unauthenticated comparison ingest ports. The comparison harness ingests on the Compose network.
- Q: What does AC-04 correlated retrieval require? → A: The Java producer metric and log for the retrieved trace identity must both be returned to the owning operator.

### 2026-12-27

- Q: Which rejected-review findings does this amendment cover? → A: OTLP/HTTP gzip ingest, ClickHouse retrieval of a stored trace whose response exceeds 4 MiB, atomic persistence of one ingest request, and keeping unrelated dirty files out of the T013 delivery.
- Q: How should a failed ingest request be corrected? → A: Persist the accepted records of one request together. Idempotent retry alone is not the chosen correction.
- Q: Does the ingest 4 MiB payload budget also cap query responses? → A: No. Query retrieval stays bounded by the span cap. The store adapter must not silently truncate a retrieval at the ingest payload size.
- Q: Which 2026-12-27 review findings does this later correction cover? → A: Restore `feat/t013-otlp` without committing on `main`, keep unrelated dirty files out of the T013 delivery without deleting local changes, and authenticate OTLP/gRPC before application limits and rejection accounting.
- Q: May any gRPC limit run before authentication? → A: Transport receive-size limits may. Application limits such as decoded record count, rate, in-flight work and cardinality run only after the ingest credential is validated.
