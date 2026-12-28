# Contracts: T013 telemetry ingest and query

**Feature**: 013-start-discovery-planning-heimdall | **Date**: 2026-12-26

These contracts are implemented. Credential and query routes are published in `docs/api/openapi.yaml`. OTLP ingest stays on the authenticated loopback listeners described below.

## Ingest

Local development listeners, loopback only:

- OTLP/HTTP `127.0.0.1:4318` with `/v1/traces`, `/v1/metrics`, `/v1/logs`
- OTLP/gRPC `127.0.0.1:4317`

Authentication: ingest credential in `Authorization: Bearer <token>`. Missing, unknown or revoked credentials return unauthorized and store nothing. Hash lookup locates the credential; authentication then uses the current stored credential state, including revocation. HTTP ingest authenticates the credential before decode and reserves admission before expensive decode. OTLP/gRPC keeps transport receive-size limits, then authenticates the credential before transforming the request into application records and before application limits such as decoded record count, rate, in-flight work and cardinality. Unauthenticated gRPC ingest stores nothing and does not change a tenant quota. Rotate and revoke cannot resurrect a revoked credential.

OTLP/HTTP accepts `Content-Encoding` absent or `gzip`. Gzip is decompressed only after authentication. Compressed and decompressed bodies must both stay within the payload budget. Unsupported content encodings are rejected.

Comparison ingest used by AC-06 is not a published host face. Candidate stores receive comparison traffic on the Compose network.

Tenant binding: server derives `ownerId` from the credential. Resource attributes such as `heimdall.owner_id`, `tenant.id` or `ownerId` cannot change the tenant. A mismatch is rejected.

Limits: payload, decoded size, normalized batch size, rate, in-flight work and cardinality budgets from the plan. Series identity is an unambiguous digest of service, metric name and canonical labels. Cardinality counts unique series. The complete batch is validated before the committed series budget changes. New series are reserved concurrently. Reservations are committed only after successful persistence and released on validation failure, storage failure, exhausted retries or cancellation. Rollback never removes a previously committed series. Repeating an already committed series does not consume additional capacity. Concurrent requests cannot exceed `MaxSeries`. Over-limit requests are rejected or dropped with counters. Admission reservations are released on every path. The OTLP HTTP listener write timeout is at least the configured retry elapsed budget and remains finite.

Success: accepted records become queryable only for the bound owner. Metric records keep datapoint values, timestamps and redacted labels.

One ingest request is persisted atomically under a stable batch identity. Retries of that request are idempotent. Store retries share one elapsed deadline. An ambiguous store outcome is reconciled by batch identity before another write. If reconciliation confirms the batch is stored, ingest succeeds without duplicating rows. A failed request that the store confirms is absent stores none of that request. If the store cannot be reached for reconciliation, ingest fails closed and does not claim that nothing was stored. Authentication and tenant-binding failures are non-retryable.

## Credential management

Owner-authenticated API, same membership model as monitors:

- `POST /api/v1/telemetry/credentials` create → metadata plus one-time plaintext
- `GET /api/v1/telemetry/credentials` list metadata, never plaintext
- `POST /api/v1/telemetry/credentials/{id}/rotate` → new one-time plaintext; previous secret remains valid for 5 minutes
- `POST /api/v1/telemetry/credentials/{id}/revoke` → subsequent ingest fails closed immediately, including when a hash index is still stale

Only the owning operator/admin may manage that owner's credentials. Cross-owner access returns not found. Viewer may query telemetry. Viewer may not create, list, rotate or revoke credentials. These rules are proved with the OIDC membership flow.

## Query

Owner-authenticated API:

- `GET /api/v1/telemetry/traces/{traceId}` retrieve one trace
- `GET /api/v1/telemetry/traces/{traceId}/signals` correlated metrics and logs for that trace when present

Rules:

- authorization is independent of the ingest credential
- an ingest credential presented as the OIDC query Bearer token is unauthorized
- foreign `traceId` returns not found for both the trace and the signals read
- responses contain redacted attributes only
- owner `GET /signals` returns metric datapoint value, timestamp, redacted labels and trace correlation
- two distinct metric datapoints ingested over authenticated OTLP/HTTP with the same trace identity are returned to the owning operator through `GET /signals`
- retrieval returns stored spans up to the span cap and is not truncated at the ingest payload size
- no final APM UI is required

## Compatibility

Existing `/api/v1` monitor, check, incident, agent and secret contracts stay unchanged. Telemetry paths are additive.
