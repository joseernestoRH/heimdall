# Contracts: T013 telemetry ingest and query

**Feature**: 013-start-discovery-planning-heimdall | **Date**: 2026-12-26

These contracts are implemented. Credential and query routes are published in `docs/api/openapi.yaml`. OTLP ingest stays on the authenticated loopback listeners described below.

## Ingest

Local development listeners, loopback only:

- OTLP/HTTP `127.0.0.1:4318` with `/v1/traces`, `/v1/metrics`, `/v1/logs`
- OTLP/gRPC `127.0.0.1:4317`

Authentication: ingest credential in `Authorization: Bearer <token>`. Missing, unknown or revoked credentials return unauthorized and store nothing. HTTP ingest authenticates the credential before decode. OTLP/gRPC keeps transport receive-size limits, then authenticates the credential before application limits such as decoded record count, rate, in-flight work and cardinality. Unauthenticated gRPC ingest stores nothing and does not change a tenant quota.

OTLP/HTTP accepts `Content-Encoding` absent or `gzip`. Gzip is decompressed only after authentication. Compressed and decompressed bodies must both stay within the payload budget. Unsupported content encodings are rejected.

Comparison ingest used by AC-06 is not a published host face. Candidate stores receive comparison traffic on the Compose network.

Tenant binding: server derives `ownerId` from the credential. Resource attributes such as `heimdall.owner_id`, `tenant.id` or `ownerId` cannot change the tenant. A mismatch is rejected.

Limits: payload, decoded size, rate, in-flight work and cardinality budgets from the plan. Over-limit requests are rejected or dropped with counters.

Success: accepted records become queryable only for the bound owner.

One ingest request is persisted atomically. A failed request stores none of that request. Authentication and tenant-binding failures are non-retryable.

## Credential management

Owner-authenticated API, same membership model as monitors:

- `POST /api/v1/telemetry/credentials` create → metadata plus one-time plaintext
- `GET /api/v1/telemetry/credentials` list metadata, never plaintext
- `POST /api/v1/telemetry/credentials/{id}/rotate` → new one-time plaintext; previous secret remains valid for 5 minutes
- `POST /api/v1/telemetry/credentials/{id}/revoke` → subsequent ingest fails closed immediately

Only the owning operator/admin may manage that owner's credentials. Cross-owner access returns not found. Viewer may not manage credentials.

## Query

Owner-authenticated API:

- `GET /api/v1/telemetry/traces/{traceId}` retrieve one trace
- `GET /api/v1/telemetry/traces/{traceId}/signals` correlated metrics and logs for that trace when present

Rules:

- authorization is independent of the ingest credential
- foreign `traceId` returns not found for both the trace and the signals read
- responses contain redacted attributes only
- retrieval returns stored spans up to the span cap and is not truncated at the ingest payload size
- no final APM UI is required

## Compatibility

Existing `/api/v1` monitor, check, incident, agent and secret contracts stay unchanged. Telemetry paths are additive.
