# ADR-0013: Telemetry ingestion trust model

**Status:** Implemented on `feat/t013-otlp`, 2026-12-26, pending T013 acceptance. [Issue](https://github.com/joseernestoRH/heimdall/issues/26)

## Context

T013 adds tenant-safe ingest and query for metrics, traces and logs. Tenant is the existing Heimdall `ownerId` ([ADR-0006](0006-rbac-tenant-isolation.md)). [ADR-0009](0009-opentelemetry.md) covers Heimdall's own process telemetry and is a separate path from producer ingest. Storage selection is [ADR-0014](0014-telemetry-storage.md). DynamoDB remains the control plane. Existing monitor, check, incident, agent and secret tables are not migrated. Ingest-credential hashes live in an additive `heimdall-ingest-credentials` table.

## Decision

Heimdall is the ingest trust boundary. Producers send OTLP to authenticated Heimdall listeners. The server derives `ownerId` from a revocable ingest credential, rejects spoofed tenant fields, applies budgets, redacts sensitive attributes and writes through the telemetry store port. Query uses the existing console/API owner identity. An ingest credential cannot read telemetry.

```text
Java agent / SDK
    |  OTLP HTTP 4318 or OTLP gRPC 4317, Authorization: Bearer <ingest token>
    v
Heimdall OTLP gateway
    apply transport receive-size limits
    authenticate credential before decode on HTTP, and before transforming gRPC records
    reserve admission before expensive decode or record expansion
    accept HTTP gzip after authentication and bound decompressed size
    derive ownerId
    reject spoofed tenant attributes/headers
    enforce payload, normalized batch, rate, in-flight, queue and label-aware cardinality budgets
    validate the complete batch, reserve new series, then commit after successful persistence or roll back on failure
    keep metric datapoint values, timestamps and redacted labels
    redact sensitive attributes
    persist one ingest request atomically with a stable batch identity
    retry store writes inside one elapsed deadline and reconcile ambiguous outcomes
    keep the OTLP HTTP write timeout at least the configured retry elapsed budget
    v
TelemetryStore port
    every write and read includes ownerId
    ClickHouse when HEIMDALL_CLICKHOUSE_ENDPOINT is set; otherwise memory
    v
Heimdall query API
    existing OIDC or loopback owner auth
    GET /api/v1/telemetry/traces/{traceId}
    GET /api/v1/telemetry/traces/{traceId}/signals, including metric value, timestamp, labels and trace correlation
```

The OpenTelemetry Collector in `infrastructure/local/telemetry/collector.yaml` is an internal Compose pipeline with `memory_limiter` first, a 512 MiB lab cap, batching, a 1000-item sending queue and a 15s retry budget. It publishes no host ports. The authenticated runtime path is the Heimdall gateway writing to `TelemetryStore`. The comparison collector used for AC-06 remains lab evidence and is not the public ingest face.

### Transport

Local development listeners bind loopback only:

- OTLP/HTTP `127.0.0.1:4318` with `/v1/traces`, `/v1/metrics` and `/v1/logs`
- OTLP/gRPC `127.0.0.1:4317`

Config rejects a non-loopback ingest bind. Java agent 2.34.0 uses HTTP/protobuf by default; gRPC remains available for SDK producers. HTTP authenticates before reading the body, then reserves admission before decode. After authentication, OTLP/HTTP accepts `Content-Encoding` absent or `gzip` and rejects unsupported encodings. Compressed and decompressed HTTP bodies must both stay within the 4 MiB payload budget. gRPC `MaxRecvMsgSize` is 4 MiB and may reject an oversized message before authentication. After that transport limit, gRPC authenticates the ingest credential and reserves admission before transforming the request into application records. Unauthenticated gRPC ingest stores nothing and does not change a tenant quota. Admission reservations are released on every path. Normalized batches stay within 4 MiB after resource-attribute expansion.

### Credentials

Owner operators and admins manage credentials on the existing `/api/v1` identity:

- `POST /api/v1/telemetry/credentials` creates metadata plus one-time plaintext
- `GET /api/v1/telemetry/credentials` lists metadata
- `POST /api/v1/telemetry/credentials/{id}/rotate` issues a new secret; the previous secret stays valid for 5 minutes
- `POST /api/v1/telemetry/credentials/{id}/revoke` fails closed immediately

Tokens are 32 random bytes, stored as SHA-256. Viewers may query. Viewers may not manage credentials. Cross-owner credential access returns not found. Missing, unknown or revoked ingest credentials store nothing. Hash-index lookup locates the credential; authentication then reads the current stored item and verifies the presented hash, overlap and revocation. Rotate and revoke are conditional so a concurrent rotate cannot resurrect a revoked credential.

### Tenant binding

`BindOwner` takes the credential owner. Resource attributes `heimdall.owner_id`, `tenant.id`, `ownerId` and `owner_id`, and the ingest header `X-Heimdall-Owner-Id`, cannot select another tenant. A mismatch is rejected. Two owners may emit the same `service.name`. Each query returns only that owner's records. A foreign `traceId` returns not found.

### Query

Query authorization is independent of ingest credentials. The existing OIDC membership or loopback owner stub authorizes `ActionRead`. An ingest credential presented as the query Bearer token is unauthorized. Viewers of that `ownerId` may query traces and signals. Trace retrieval returns at most 1,000 spans, including when the serialized ClickHouse response exceeds the 4 MiB ingest payload budget. Owner `GET /signals` returns stored metric datapoint values, timestamps, redacted labels and trace correlation. Responses use redacted attributes only. T013 does not add an APM UI.

### Budgets

These are the implemented local defaults. They are proposed lab limits, not measured production capacity.

| Budget | Default |
| --- | --- |
| Max ingest payload | 4 MiB compressed and decompressed |
| Max decoded records per request | 10,000 |
| Max normalized batch bytes | 4 MiB |
| Per-owner ingest rate | 50 requests/s, burst 100 |
| In-flight ingest requests per owner | 32 |
| Export/ingest queue | 1,000 |
| Retry budget | 3 attempts, 15s elapsed |
| Active metric series per owner | 10,000 |
| Trace retrieval span cap | 1,000 |
| Retention | 7 days default, max 30 days |
| Collector memory | `memory_limiter` 512 MiB, `check_interval` 1s |

Overload records accepted, rejected, retried and dropped counts. Cancellation releases the in-flight slot. One ingest request is persisted with a single `WriteBatch` and a stable batch identity. Store retries share one elapsed deadline; no attempt starts after that deadline. The OTLP HTTP listener write timeout is at least that configured retry elapsed budget and remains finite; the default is 15s. An ambiguous store outcome is reconciled by batch identity before another write. If reconciliation confirms the batch is stored, ingest succeeds without duplicating rows. A failed request that the store confirms is absent stores none of that request. If the store cannot be reached for reconciliation, ingest fails closed and does not claim that nothing was stored. Forbidden metric labels include user identifiers, raw URLs and owner IDs. Series identity is a SHA-256 digest of length-prefixed service, metric name and sorted label key/value pairs, so distinct label sets cannot share a budget key. ClickHouse `WriteBatch` sends `insert_deduplication_token` from `ownerId` and the batch identity, and the table keeps `non_replicated_deduplication_window = 1000`. After the complete batch is validated, ingest reserves new series so committed plus reserved series cannot exceed `MaxSeries`. The reservation is committed only after successful persistence. Validation failure, storage failure, exhausted retries or cancellation roll the reservation back. Rollback never removes a previously committed series. Repeating an already committed series does not consume additional capacity. Concurrent requests cannot exceed `MaxSeries`.

### Redaction

`telemetry.Redact` drops configured sensitive attributes before persistence, including `authorization`, `cookie`, `set-cookie`, `password`, `secret`, `token` and API-key keys. Ingest logs record path and status only. Error responses stay generic and omit payloads and credentials.

### Retention

A retention poller deletes telemetry older than the configured window. In-window records stay queryable. Control-plane monitors, checks and incidents stay in DynamoDB. ClickHouse `Expire` uses a bounded `ALTER DELETE`.

## Rejected alternatives

- Public unauthenticated collector ports as the ingest face.
- Trusting OTLP resource attributes or `X-Heimdall-Owner-Id` as tenant identity.
- Reusing console OIDC tokens or T011 agent mTLS as the first ingest credential.
- Storing telemetry in DynamoDB.
- Shipping a T014 APM UI in this task.

## Consequences

- Ingest identity and query identity stay separate.
- Local ingest ports stay on loopback.
- Credential hashes are additive DynamoDB records; existing tables stay unchanged.
- The comparison collector on host `4317`/`4318` conflicts with a host-run Heimdall ingest listener on the same ports. The Demo Lab API publishes `8080` and does not publish ingest ports.
- Rollback: revoke ingest credentials, stop the `telemetry` Compose profile, delete local ClickHouse volumes and additive credential records, revert T013 commits. Monitors, checks, incidents, agents and secrets remain.

## Out of scope

T014 APM UI, service maps, production telemetry, AWS deploy, customer producers and a DynamoDB control-plane schema migration.
