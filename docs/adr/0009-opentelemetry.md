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
