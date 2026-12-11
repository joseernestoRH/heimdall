# Feature 001 — HTTP(S) Monitoring MVP

**Status:** Draft  
**Priority:** P0  
**Product:** Heimdall

## User stories

### US-001 — Register a monitor
As an operator, I want to register an HTTP(S) endpoint with an interval and timeout so that Heimdall can check its availability.

**Acceptance criteria**
- Given a valid HTTP(S) URL, a display name, a permitted interval, and timeout, creating a monitor returns a stable ID and a persisted configuration.
- Invalid schemes, missing hosts, and timeouts longer than the interval are rejected with a structured validation response.
- New monitors start in an enabled state unless explicitly paused.

### US-002 — Execute health checks
As an operator, I want Heimdall to execute scheduled checks so that I can see when my endpoints become unavailable.

**Acceptance criteria**
- Each completed check records UTC timestamp, observed HTTP status (when available), duration, result, and failure category.
- HTTP 2xx is healthy by default; the acceptable status policy is configurable later.
- DNS failure, connection refusal, TLS error, timeout, and unexpected HTTP status are distinguishable.
- Work is bounded by a configurable global concurrency limit.
- Requests cannot follow redirects to disallowed targets or access forbidden/private destinations in hosted mode. SSRF restrictions and deployment trust model must be reviewed before public exposure.

### US-003 — Review status history
As an operator, I want a dashboard that shows current health, uptime percentage, and latency history.

**Acceptance criteria**
- Status distinguishes healthy, unhealthy, pending, and paused.
- A monitor detail view shows the last 50 results and a time-ordered latency chart.
- Uptime percent is computed from completed eligible checks; missing or paused intervals are excluded and explicitly explained.
- An API response includes a timestamp indicating when the data was calculated.

### US-004 — Manage incidents and alerts
As an operator, I want to receive an alert when a monitor changes state.

**Acceptance criteria**
- An incident opens after 2 consecutive failed checks and resolves after 2 consecutive successful checks (initial defaults).
- One state transition produces one durable alert event; worker retries do not multiply incident events.
- A configured webhook receives an event payload that includes monitor ID, incident ID, transition, and timestamp.
- Webhook delivery failures can be retried with bounded exponential backoff without blocking monitoring workers.
- Webhook destinations follow the same outbound request restrictions and timeouts as monitors.

## Non-functional requirements
- Backend: Go with explicit cancellation via context.Context and graceful shutdown.
- Frontend: React and TypeScript, accessible navigation and loading/error states.
- Storage: PostgreSQL for monitors, check results, incidents, and delivery attempts.
- Redis is optional for later scheduler coordination; do not require it to complete the first single-node MVP.
- Security: never log secrets, limit outbound HTTP, validate URL destinations, use least-privilege DB credentials.
- Testability: deterministic clock/scheduler interfaces, httptest servers, integration tests for persistence.

## Definition of done
- Acceptance tests pass in CI.
- Docker Compose can run the app and PostgreSQL locally.
- Documented installation, configuration, architecture decisions, and operational limitations.
- At least one reproducible load/benchmark scenario, with results disclosed separately from targets.
