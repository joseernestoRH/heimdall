# Data model: T013 OpenTelemetry Ingestion Platform

**Feature**: 013-start-discovery-planning-heimdall | **Date**: 2026-12-26

Existing DynamoDB control-plane tables are not redesigned. New records are additive.

## Tenant

- Identity: existing `ownerId`
- Source of truth: verified ingest credential or existing API membership
- Forbidden sources: resource attributes, client headers that name another owner, query parameters

## Ingest credential

| Field | Rule |
|---|---|
| `id` | Opaque identifier |
| `ownerId` | Bound at creation; immutable |
| `name` | Operator label |
| `secretHash` | SHA-256 of a 32-byte random token; plaintext is not stored |
| `createdAt` / `rotatedAt` / `revokedAt` | Revoked credentials fail closed |
| `previousSecretHash` / `previousUntil` | Optional 5-minute rotate overlap |
| `scopes` | Ingest metrics, traces, logs |

Plaintext is returned only on create or rotate. Persistence is an additive control-plane table or the in-memory adapter. Existing monitor, check, incident, agent and secret tables stay unchanged.

Authentication locates a credential by secret hash, then reads the current stored item and verifies the presented hash, overlap window and revocation. Hash indexes may be eventually consistent and are not the source of revocation truth. Rotate and revoke are conditional so a revoked credential cannot be resurrected.

## Telemetry record

Common fields after policy:

- `ownerId` (server-derived)
- signal: metric, span or log
- `serviceName`
- timestamps
- redacted attributes
- optional `traceId` / `spanId`; a metric keeps the producer trace identity when the payload supplies one
- metric datapoint value, datapoint timestamp and redacted label set
- owner `GET /signals` returns those metric fields and the correlated trace identity
- two distinct metric datapoints ingested over authenticated OTLP keep their values, timestamps, labels and shared trace identity on that owner query

A client-supplied tenant attribute is rejected; it never replaces `ownerId`. Series identity is the canonical combination of service, metric name and labels.

The complete ingest batch is validated before the committed series budget changes. New series are reserved concurrently so committed plus reserved series cannot exceed `MaxSeries`. Reservations are committed only after successful batch persistence and released on validation failure, storage failure, exhausted retries or cancellation. Rollback never removes a previously committed series. Repeating an already committed series does not consume additional capacity.

One ingest request is the persistence unit. Every accepted record of that request is stored together under a stable batch identity. Retries of that request are idempotent. A failed request that the store confirms is absent leaves none of its records stored.

## Trace

- Identity: `traceId` scoped by `ownerId`
- Read: owning tenant only; foreign lookup of the trace or its signals returns not found
- Cap: 1,000 spans per retrieval in T013
- Retrieval is bounded by that span cap. The ingest payload budget does not truncate a stored-trace read.

## Retention

- Default window: 7 days
- Expiry deletes or hides records older than the window
- Control-plane monitors, checks and incidents are out of this lifecycle

## Overload accounting

Per owner and globally:

- accepted
- rejected
- retried
- dropped

Unauthenticated ingest, including an OTLP/gRPC batch above the decoded record limit, stores nothing and does not change a tenant quota.

## Storage split

| Plane | Store | Notes |
|---|---|---|
| Control plane | Existing DynamoDB tables plus additive ingest-credential records | No rewrite of current tables |
| Telemetry plane | Candidate store selected by AC-06 | Must filter every read and write by `ownerId` |

Rollback removes the telemetry plane and credential metadata introduced by T013. It does not rewrite existing control-plane rows.
