# Architecture — Initial Decision

## Strategy
Start with a **modular monolith** (Go API + scheduler + workers), React web UI, and PostgreSQL. Extracting distributed agents and event-driven communication is deferred until a measured scaling requirement exists.

```mermaid
flowchart TD
    UI[React + TypeScript UI] --> API[Go HTTP API]
    API --> DB[(PostgreSQL)]
    SCHED[Go Scheduler] --> WORK[Bounded Worker Pool]
    WORK --> TARGET[Allowed HTTP(S) endpoints]
    WORK --> DB
    WORK --> INCIDENT[Incident State Machine]
    INCIDENT --> DB
    INCIDENT --> OUTBOX[Durable Alert Queue]
    OUTBOX --> WEBHOOK[Webhook Delivery Worker]
    API --> UI
```

## Modules
- `backend/internal/monitor`: endpoint configuration and validation.
- `backend/internal/check`: HTTP probe execution, timeout, status evaluation.
- `backend/internal/scheduler`: due-check selection and bounded dispatch.
- `backend/internal/incident`: consecutive-result counters and state transitions.
- `backend/internal/notification`: durable webhook events and retry.
- `backend/internal/storage`: PostgreSQL implementations.
- `frontend/`: monitor list, detail view, incident history, settings.
- `infrastructure/`: container, migrations, environment templates.

## Data sketch
- `monitors`: id, name, url, interval_seconds, timeout_seconds, enabled, created_at, updated_at.
- `check_results`: id, monitor_id, checked_at, duration_ms, status_code nullable, outcome, failure_reason nullable.
- `incidents`: id, monitor_id, opened_at, resolved_at nullable, failure_count, recovery_count.
- `notification_events`: id, incident_id, event_type, created_at, unique event key.
- `delivery_attempts`: id, notification_event_id, attempted_at, result, next_retry_at.

## Key constraints
- A URL may point at a private service. Public/multi-user operation requires SSRF defenses: DNS and resolved-IP checks on every connection, redirect protection, and egress controls.
- Alerts/webhook URLs are untrusted outbound destinations too.
- Never allow an unbounded number of simultaneous checks.
- Percentiles require an explicit time window and sample count.
- The MVP does not claim HA, distributed scheduling, or production-ready security until tested.

See [ADR 0001](../adr/0001-modular-monolith.md).
