# Research: T016

## Existing contracts

- `GET /api/v1/telemetry/traces/{traceId}` returns up to 1,000 owner spans. It stays unchanged.
- `GET /api/v1/apm/traces` requires `from`, `to` and `service` and returns at most 20 sample traces.
- `GET /api/v1/apm/traces/{traceId}` returns at most 1,000 spans with parent, kind, status and duration, and no attributes. The console builds the tree in the browser and does not label orphans, cycles or clock skew.
- ClickHouse `TraceSpans` already selects `parent_span_id`, `span_kind`, `status_code`, `ts` and `end_ts`, filters by owner and trace, and keeps one row per span id.
- `Span.Duration()` is already unknown when the end is missing or earlier than the start.
- Ingest redacts sensitive attribute keys and stores the remaining map. Database statements are sanitized before storage.

## Producers

The unified lab runs `apm-java` on `127.0.0.1:8181` and `apm-go` on `127.0.0.1:8182`. Traffic calls each service separately. Neither calls the other, so no cross-service trace exists today. `apm-go` already uses `otelhttp`. The Java process runs with the OpenTelemetry agent, which propagates W3C context on an instrumented HTTP client.

## Measurement

On 2026-12-29, ClickHouse was not listening on `127.0.0.1:18199` or `127.0.0.1:18123`. No new query latency was measured. The proposed limits reuse the accepted APM envelope. WU-001 and WU-002 must measure before those limits are treated as evidenced.

## Schema decision

The stored columns are sufficient to resolve parents, pair services and read enrichment attributes. A new column is not strictly necessary. This plan therefore adds none.
