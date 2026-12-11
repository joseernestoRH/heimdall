# Heimdall — Product Vision

## Purpose
Heimdall is an open-source monitoring and observability platform that helps teams identify HTTP service outages and degraded performance early.

**Tagline:** The guardian that never sleeps.

## Primary users
- Individual developers operating a small number of services.
- Small engineering teams responsible for APIs and internal services.
- Platform engineers who need lightweight, self-hosted uptime monitoring.

## Primary outcome
A user registers an HTTP(S) endpoint, configures a polling interval, sees recent check results and uptime history, and receives a notification when an incident is detected.

## MVP in scope
1. Create, list, update, pause, and delete monitors for HTTP(S) endpoints.
2. Run scheduled health checks with bounded concurrency, request deadlines, and explicit failure reasons.
3. Store timestamps, response status, latency, and check outcome.
4. Present operational state, recent checks, latency trends, and uptime over a selectable window.
5. Open and resolve incidents based on configurable consecutive failure/recovery thresholds.
6. Deliver webhook alerts asynchronously with retry and deduplication.
7. Provide local development through Docker Compose and basic CI.

## MVP out of scope
- Geographically distributed agents.
- Full distributed tracing, log ingestion, or an OpenTelemetry collector.
- Multi-tenant billing, public status pages, SSO, and mobile applications.
- Kubernetes deployment, high availability, ML anomaly detection.
- p95/p99 guarantees on sparse measurements; percentile views require adequate sample sizes.

## Success criteria (initial targets, subject to measurement)
- A local user can configure and monitor at least 20 test endpoints.
- A failed monitor is reflected in the dashboard after the next completed scheduled check.
- A durable alert event is recorded once per incident state change.
- Restarting a worker does not permanently lose a scheduled monitor.
- CI runs automated backend and frontend tests.

## Naming
The project is named for Heimdall, guardian of the Bifröst in Norse mythology. Mythology-themed module names are optional; the product remains understandable without knowing them.
