# ADR-0009: OpenTelemetry for Heimdall internal telemetry

- **Status:** Accepted (T010)
- **Date:** 2026-12-15

## Context
Operators need RED metrics, request correlation and scheduler/outbox health without high-cardinality or secret labels. This is telemetry *of* Heimdall, not customer metric ingestion (post-MVP).

## Decision
1. Instrument with **OpenTelemetry** Go/JS SDKs exporting OTLP (collector optional).
2. Metrics: request duration/count by route template + status class; scheduler lag; check duration; outbox backlog; reconcile/migration health.
3. **Forbidden as metric labels:** owner IDs, raw URLs, tokens.
4. Bounded export queue; on saturation or exporter failure drop the incoming batch, count it, and log a warning — never block the request path.
5. Readiness reports dependency/migration state; liveness is process-only.
6. CloudWatch dashboards/alarms defined as IaC/docs; live apply gated.

## Alternatives
Direct CloudWatch EMF — simpler on AWS, less portable. Rejected as primary.

## Consequences
Analogous to Micrometer + Spring Actuator. Local tests simulate exporter outage.

## Implementation
`HEIMDALL_OTEL_ENDPOINT` empty: `Setup` installs nothing and returns a no-op shutdown. An http(s) URL or `host:port` (`host:port` is plaintext HTTP, for a local collector) installs a TracerProvider and a MeterProvider with OTLP HTTP exporters, retries disabled, and a non-blocking batch span processor (queue 64, batch 32, export timeout 5s). `https://` stays TLS. Userinfo and query strings are rejected. An unparseable endpoint logs a warning and returns a no-op shutdown; the process still starts.

Export RPCs that fail, or that find the `ExportQueue` full, are counted and discarded. The SDK is told the export succeeded so it does not retry on the request path.

HTTP spans and metrics use the ServeMux route template plus status class (`2xx`…) and method. Owner IDs and raw URLs are not attributes. Scheduler polls record `heimdall.scheduler.lag` (oldest due monitor, seconds) and `heimdall.scheduler.ticks`. The outbox poll records `heimdall.outbox.due_batch`, which is the last due page and is capped by the delivery batch limit.

Not in this change: check-duration histogram, reconcile/migration gauges, the console JavaScript SDK, and any live CloudWatch dashboard. Those stay follow-ups. Readiness and liveness are unchanged.
