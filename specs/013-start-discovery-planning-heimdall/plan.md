# Implementation Plan: T013 OpenTelemetry Ingestion Platform

**Feature**: 013-start-discovery-planning-heimdall | **Date**: 2026-12-26 | **Spec**: [spec.md](spec.md)

Issue: [#26](https://github.com/joseernestoRH/heimdall/issues/26) · Branch: `feat/t013-otlp` · Base: `main` after PR #39.

This plan is planning-only. No T013 code, Compose services, AWS resources or extra issues are authorized until the plan is approved. Implementation started from `main` after [PR #39](https://github.com/joseernestoRH/heimdall/pull/39). The 2026-12-27 review found the working tree on `main`; the correction restores `feat/t013-otlp` and does not commit on `main`.

Approved architecture kept in this plan:

- Tenant is the existing `ownerId`.
- Ingest and query identity are derived by the server.
- Isolation between tenants is strict.
- Existing DynamoDB control-plane tables are not migrated.

## Summary

T013 adds a tenant-safe OpenTelemetry ingest and query foundation for metrics, traces and logs. Producers send OTLP to an authenticated Heimdall gateway. The gateway derives `ownerId` from a revocable ingest credential, rejects spoofed tenant fields, redacts sensitive attributes, applies bounded budgets and writes accepted records to a telemetry store isolated behind ports. Query uses the existing owner membership model and returns one stored trace plus correlated signals. DynamoDB remains the control plane. The telemetry store is selected only after the AC-06 local comparison and ADR. Review corrections keep this implemented gateway-to-store path and unpublish unauthenticated comparison ingest. The 2026-12-27 amendment adds OTLP/HTTP gzip after authentication, stored-trace retrieval up to the span cap, atomic persistence of one ingest request, and exclusion of unrelated dirty files from delivery. The later 2026-12-27 correction restores `feat/t013-otlp`, isolates unrelated dirty files without deleting them, and authenticates OTLP/gRPC before application limits.

## Technical Context

**Language and version**: Go 1.26 backend (`backend/go.mod`). Frontend stays on the existing Next.js toolchain and is unchanged except for remaining green.
**Main dependencies**: existing Go modules, including `go.opentelemetry.io/otel` v1.48.0 OTLP HTTP exporters and `google.golang.org/grpc` v1.85.0. New collector, store and Java-agent images are pinned during implementation after verifying official tags. No version is invented here.
**Storage**: DynamoDB for control-plane metadata, including additive ingest-credential hashes. Telemetry plane is a candidate store behind ports. DynamoDB is not the telemetry hot path.
**Testing**: hybrid. Domain/application fakes for binding, redaction, quotas and fail-closed auth. Adapter and local Compose tests against real collector and candidate stores. Java agent fixture for AC-04. Separate measured comparison for AC-06. Existing Go, frontend, DynamoDB and Demo Lab checks remain regression gates. T013 does not add an APM UI. Playwright and Demo Lab remain regression gates for this correction.
**Constraints**: hexagonal architecture; no customer telemetry; loopback local ports; no merge, AWS deploy or T014; handbook updated only with implemented facts; start from `main` after PR #39.

## Constitution Check

| Principle | Complies | Notes |
|---|---|---|
| Specification-first | yes | Spec, this plan, research, data model and contracts exist before code. |
| Hexagonal architecture | yes | Tenant binding, redaction and quotas live in domain/application. Collector, OTLP and store clients are adapters. |
| NoSQL access-pattern discipline | yes | Existing DynamoDB tables stay. Credential reads are owner-scoped. Telemetry is not stored in DynamoDB. |
| Cloud security by design | yes | Authenticated ingest, server-derived tenant, bounded budgets, redaction, loopback local ports, no AWS. |
| Operational truthfulness | yes | Budgets are labeled proposed. AC-06 records only measured results. Handbook keeps T013 planned until implementation evidence exists. |
| Reliability semantics | yes | Finite retries, bounded queues, explicit accept/reject/retry/drop accounting, cancellation releases in-flight work. |
| Deterministic tests | yes | Fakes for policy; real local dependencies for adapter/integration; race detector remains a backend gate. |
| Small reviewable changes | yes | One feature and issue. Work Units will split comparison, gateway, isolation, query, retention and docs after plan approval. |
| Modularity before distribution | yes | Collector and store are local Compose services. No new cloud deployable. |

## Design

Heimdall is the only public ingest and query face. The Compose collector remains lab evidence for bounded pipeline mechanics and AC-06 comparison. It never decides tenant identity and is not the live export path.

```text
Java agent / SDK
    |  OTLP HTTP :4318 or OTLP gRPC :4317, ingest credential
    v
Heimdall OTLP gateway
    apply transport receive-size limits
    authenticate credential before decode on HTTP, and before application limits on gRPC
    accept HTTP gzip after authentication and bound decompressed size
    derive ownerId
    reject spoofed tenant attributes/headers
    enforce configured payload, rate, in-flight and cardinality budgets
    redact sensitive attributes
    persist one ingest request atomically
    v
Telemetry store port
    every write and read includes ownerId
    retrieve a stored trace up to the span cap without truncating at the ingest payload size
    v
Heimdall query API
    existing OIDC or loopback owner auth
    GET one trace and correlated metrics/logs
```

Control-plane credential management stays on the existing `/api/v1` owner-authenticated API.

### Affected files

Paths below are the planned implementation surface after the plan is approved. Implementation confirms them against `main`.

| File | Action | Purpose | Requirements |
|---|---|---|---|
| `backend/internal/domain/telemetry/` | create | Tenant binding, redaction policy, cardinality and retention rules | FR-002, FR-003, FR-007, FR-009, FR-011 |
| `backend/internal/domain/ingestcred/` | create | Credential identity, hash, rotate/revoke state | FR-001, FR-006 |
| `backend/internal/application/ports/telemetry.go` | modify | Add atomic batch write for one ingest request | FR-004, FR-005, FR-010, FR-017, NFR-001 |
| `backend/internal/application/usecases/telemetry_ingest.go` | modify | Authenticated ingest use case and atomic request persistence | FR-001–FR-004, FR-007–FR-009, FR-017 |
| `backend/internal/application/usecases/telemetry_query.go` | create | Owner-scoped query and trace retrieval | FR-005, FR-010, FR-013 |
| `backend/internal/application/usecases/ingest_credentials.go` | create | Create, list, rotate, revoke | FR-006 |
| `backend/internal/adapters/inbound/otlp/` | modify | OTLP HTTP and gRPC ingest adapters, including HTTP gzip and gRPC authentication before application limits | FR-001, FR-004, FR-007, FR-016, FR-018, NFR-003 |
| `backend/internal/adapters/inbound/http/telemetry.go` | create | Credential and query HTTP API | FR-005, FR-006, FR-010, FR-013 |
| `backend/internal/adapters/inbound/http/server.go` | modify | Register telemetry query/credential routes | FR-005, FR-013, NFR-005 |
| `backend/internal/adapters/outbound/memory/` | modify | In-memory credential and telemetry fakes, including atomic batch write | FR-017, NFR-001 |
| `backend/internal/adapters/outbound/dynamodb/ingest_credential_repository.go` | create | Additive credential hash persistence | FR-006, FR-012 |
| `backend/internal/adapters/outbound/telemetry/` | modify | Store adapters selected after AC-06, full retrieval up to the span cap, atomic batch write | FR-003, FR-010, FR-011, FR-014, FR-017 |
| `backend/internal/platform/config/config.go` | modify | Telemetry budgets, bind addresses, store endpoints | FR-007, NFR-003 |
| `backend/cmd/heimdall/main.go` | modify | Wire gateway, query API, configured budgets, retention and store | FR-001–FR-013 |
| `backend/go.mod` | modify | Add only verified OTLP receive/store client modules if the existing module set is insufficient | FR-004, NFR-001 |
| `docs/api/openapi.yaml` | modify | Additive credential and query contracts | FR-013, NFR-005 |
| `infrastructure/local/docker-compose.yml` | modify | `telemetry` profile, unpublished comparison ingest, collector and candidate stores | FR-004, FR-014, NFR-003 |
| `infrastructure/local/telemetry/` | create | Collector config, comparison workload, Java producer fixture | FR-008, FR-014, SC-005, SC-007 |
| `.github/workflows/go.yml` | modify | Local telemetry integration gate, without skipping existing DynamoDB checks | NFR-005, NFR-006 |
| `docs/adr/0013-telemetry-ingestion.md` | create | Trust model, transport, credentials, budgets | FR-001–FR-009 |
| `docs/adr/0014-telemetry-storage.md` | create | Measured AC-06 selection and rollback | FR-014, SC-007 |
| `docs/operations/t013-ac-evidence.md` | create | Measured AC evidence only | NFR-006 |
| `docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md` | modify | T013 modules after implementation, labeled truthfully | FR-015 |
| `docs/governance/ordered-backlog.md` | modify | Record T013 delivery state during implementation | FR-015 |
| `docs/roadmap.md` | modify | Keep T014 blocked until T013 accepted | FR-015 |
| `docs/architecture/overview.md` | modify | Show ingest/query ports without changing control-plane stores | FR-012, NFR-001 |

Frontend files are out of scope unless a later review finds a contract break. Existing frontend CI remains a regression gate.

### Contracts and data

See [data-model.md](data-model.md) and [contracts/telemetry.md](contracts/telemetry.md). Query contracts are additive. Existing monitor, check, incident, agent and secret contracts stay compatible.

## Decisions

Approved:

| Decision | Reason | Alternatives rejected |
|---|---|---|
| Tenant = existing `ownerId` | User approval 2026-12-26; ADR-0006 already isolates by owner | New organization/tenant table |
| Server-derived ingest and query identity | Issue #26 and spoofing AC-01 | Trust resource attributes or `X-Heimdall-Owner-Id` on ingest |
| Strict tenant isolation, including identical service names | AC-01 | Shared global telemetry namespace |
| No migration of existing DynamoDB control-plane tables | User approval 2026-12-26; ADR-0002 | Rewrite monitors/checks/incidents for telemetry |

Recommended, pending plan approval:

| Decision | Reason | Alternatives rejected |
|---|---|---|
| Heimdall gateway writes to `TelemetryStore` | Review correction 2026-12-26; Heimdall owns authn, tenant bind, budgets and persistence | Public unauthenticated collector; collector as the live export path |
| Comparison ingest unpublished | NFR-003; AC-06 ingest runs on the Compose network | Published unauthenticated comparison OTLP ports |
| Accept OTLP/HTTP 4318 and OTLP/gRPC 4317 | Java agent 2.x defaults to HTTP; Java SDK still defaults to gRPC; OTLP defines both | HTTP-only or gRPC-only |
| Owner-scoped hashed ingest tokens | Matches T011 `HashGrant`; revocable; query stays on existing membership | Console cookies, T011 mTLS, static shared secret |
| Additive ingest-credential table, existing tables unchanged | Revocation needs durable hashes; this is not a control-plane schema rewrite | Store hashes in the secrets table; memory-only credentials |
| Keep storage undecided until AC-06 | Issue forbids choosing storage without evidence | Freeze ClickHouse or Prometheus/Tempo/Loki in this plan |
| DynamoDB rejected as telemetry store | Access-pattern and hot-path mismatch | Reuse checks-style TTL items for traces/logs/metrics |
| Prefer ClickHouse only if AC-06 is close | Apache-2.0 and one store for three signals; Tempo/Loki are AGPL-3.0-only | Treat license preference as a measured winner |
| Proposed local budgets in research.md | Issue requires quantitative limits in the plan | Leave numbers to implementation |
| OTLP/HTTP gzip after authentication | OTLP requires server support for `none` and `gzip`; FR-016 | Reject gzip; decompress before authentication |
| Bound gzip by decompressed size | FR-007 compressed and decompressed 4 MiB budget | Bound only the compressed body |
| Retrieve stored traces up to the span cap | FR-010; ingest 4 MiB is not a query-response cap | Keep a silent 4 MiB ClickHouse read limit |
| Persist one ingest request atomically | FR-017; a failed request must store nothing from that request | Sequential writes plus producer retry |
| Keep unrelated dirty files out of T013 | Scope of this feature | Include T011 screenshots, `frontend/AGENTS.md`, T012 leftovers or Sindri workflow files |
| Authenticate OTLP/gRPC before application limits | FR-018; unauthenticated oversize batches must not count as tenant rejections | Apply decoded record limits before credential validation |
| Restore `feat/t013-otlp` from `main` | Review 2026-12-27; work must not be committed on `main` | Continue implementation on `main` |

Open decisions that the approval of this plan should close:

1. Storage process: compare both candidates first; do not freeze the adapter in this plan.
2. Transport: both HTTP and gRPC, authenticated, loopback in local.
3. Credentials: hashed revocable ingest tokens with 5-minute rotate overlap.
4. Budgets: the proposed table in [research.md](research.md).

## Test Strategy

- Domain/application unit tests: tenant bind, spoof rejection, redaction, credential revoke/rotate, quota decisions, fail-closed auth. TDD for isolation and redaction. Covers FR-001–FR-003, FR-006, FR-009, NFR-002.
- Adapter tests: OTLP HTTP and gRPC ingest; oversized payload; missing, invalid or revoked credential; cancellation; authenticated HTTP gzip; decompressed gzip above the payload budget; unauthenticated gRPC oversize batches; authenticated gRPC over-limit requests; unauthenticated gRPC must not persist telemetry or change a tenant quota. Covers FR-001, FR-004, FR-007, FR-016, FR-018, NFR-004, SC-011.
- Regression after this correction: backend and frontend gates, Playwright and Demo Lab. Covers NFR-005.
- Store tests: retrieve a stored owner trace whose serialized ClickHouse response exceeds 4 MiB, up to the span cap. Covers FR-010, SC-009.
- Ingest tests: a later store failure leaves none of that request stored. Covers FR-017, SC-010.
- Local integration: two owners, identical `service.name`, spoofed attributes/headers, overload counters, retention expiry, trace retrieval. Authenticated OTLP isolation against the selected store. Covers AC-01, AC-02, AC-03, AC-05, SC-001–SC-004, SC-006.
- Java agent fixture: correlated metrics, spans and logs; owning operator retrieves one trace plus the related metric and log; foreign owner gets not found. Covers AC-04, SC-005.
- AC-06 harness: same synthetic workload against both candidate stacks on the Compose network; record ingest rate/latency, query latency, disk, CPU/memory, retention behavior, license and operational cost. Covers FR-014, SC-007.
- Negative security tests: foreign credential, foreign query, ingest credential used as query auth, payload/secret logging. Covers FR-005, FR-009, NFR-002.
- Regression: `go test ./...`, `go test -race ./...`, DynamoDB integration, frontend lint/typecheck/unit/e2e, Demo Lab. Covers NFR-005.
- Evidence records only commands that ran. Covers NFR-006.

## Security

See [security.md](security.md).

- Ingest input is untrusted OTLP. Validate size before unbounded decode. Authenticate the ingest credential before decode on HTTP. On gRPC, keep transport receive-size limits, then authenticate before application limits and rejection accounting. After authentication, accept HTTP gzip and reject a decompressed body above the payload budget.
- Authenticate every ingest request. Derive tenant from the credential hash lookup.
- Query uses existing membership. Ingest credentials cannot read telemetry.
- Admin/operator of the owning `ownerId` manages credentials. Viewer can query. Cross-owner access returns not found.
- Hash credentials at rest. Show plaintext once. Never log tokens, payloads or raw personal data.
- Redact configured sensitive attributes before persistence.
- Bind local ingest ports to loopback. Do not publish unauthenticated telemetry ports, including comparison ingest.
- Bound rate, payload, decode, in-flight work, queues, retries, cardinality and retention.
- Persist one ingest request atomically. Query reads are not truncated at the ingest payload size.

## Risks and Rollback

- Risk: AC-06 measurements may select the less preferred store. The ports keep that swap local to adapters.
- Risk: AGPL Tempo/Loki may be operationally stronger and still undesirable for distribution. The ADR must record license as a decision input, not hide it.
- Risk: 4 MiB payload cap is tighter than Collector HTTP default 20 MiB and the OTLP 64 MiB recommendation. Producers with larger batches will be rejected until budgets are deliberately raised.
- Risk: gzip decompression can expand a small body past the payload budget. The gateway must bound decompressed size after authentication and before decode.
- Risk: a ClickHouse read capped at the ingest payload size can hide a stored trace. Retrieval stays bounded by the span cap.
- Risk: adding an ingest-credential table could be read as a control-plane migration. Existing tables stay unchanged; rollback deletes only the additive credential records and local telemetry volumes.
- Risk: collector retry default of 300s would hide overload. T013 sets a finite 15s elapsed retry budget.
- Risk: the T013 working tree was found on `main`. The correction restores `feat/t013-otlp` and does not commit on `main`.
- Rollback: stop the `telemetry` Compose profile, delete local telemetry volumes and additive credential records, revert T013 commits. Monitors, checks, incidents, agents and secrets remain.
- No AWS deploy, merge or T014 work is part of rollback or delivery.

## Complexity Tracking

No constitution violation is proposed. The collector and telemetry store are local adapters behind ports, which is consistent with modularity before distribution.
