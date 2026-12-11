# Architecture — Hexagonal Go application

**Decision:** Ports & Adapters (hexagonal), a modular monolith at first, DynamoDB for durable state, and AWS as the production deployment target. Design only; implementation has not begun.

## Dependency rule

**Dependencies point inward.** Domain entities and application use cases never import Gin, AWS SDKs, DynamoDB attribute definitions, or HTTP transport DTOs. Adapters implement interfaces defined by the application/domain boundary.

```mermaid
flowchart TD
  WEB[React + TypeScript] --> REST[Inbound adapter: HTTP REST]
  TICK[Inbound adapter: scheduler] --> UC[Application use cases]
  REST --> UC
  UC --> DOM[Domain: Monitor / Check / Incident]
  UC --> PORTS[Outbound ports: MonitorRepository / CheckRepository / IncidentRepository / AlertPublisher / ProbeClient / Clock]
  PORTS --> DDB[Outbound adapter: DynamoDB]
  PORTS --> PROBE[Outbound adapter: safe HTTP probe]
  PORTS --> HOOK[Outbound adapter: webhook delivery]
  DDB --> DB[(Amazon DynamoDB)]
  PROBE --> TARGET[Approved HTTP(S) endpoints]
```

## Suggested Go structure

```text
backend/
  cmd/heimdall/main.go             # composition root
  internal/
    domain/
      monitor/                     # entities, invariants, state
      incident/
      check/
    application/
      ports/                       # interfaces, no AWS imports
      usecases/                    # create monitor, run check, transition incident
    adapters/
      inbound/http/                # REST handlers and DTOs
      inbound/scheduler/           # tick dispatch, worker pool
      outbound/dynamodb/           # repository implementations and key mapping
      outbound/httpprobe/          # hardened HTTP client
      outbound/webhook/            # delivery adapter
    platform/config/               # environment/config validation
frontend/
infrastructure/
  aws/                             # future Terraform/IaC modules
docs/
```

### Application contracts

- `MonitorRepository`: create/update/get/list by owner; conditional version update.
- `CheckRepository`: append one outcome idempotently and query recent history by monitor and time.
- `IncidentRepository`: atomically transition monitor health and record event with a uniqueness key.
- `ProbeClient`: execute bounded, cancellable HTTP checks.
- `NotificationPort`: publish or deliver retriable incident notifications.
- `Clock` and `IDGenerator`: injectable for deterministic testing.

Go interfaces should be small and located near their consumers. The AWS SDK remains inside DynamoDB adapters.

## Runtime / scaling

For the first single-instance MVP, a Go process hosts the REST API, scheduler and bounded workers; coordination between multiple scheduler instances is **not supported**. In AWS, start with **one replica** until a distributed scheduling design is implemented. Later split API and workers and use DynamoDB conditional leases and SQS for reliable dispatch.

## Consistency

DynamoDB does not provide relational joins. Data is modeled around explicit access patterns. Use conditional writes and `TransactWriteItems` for related incident state and outbox events where atomicity is necessary; enforce idempotency via stable event/check keys. TTL on historical results is eventual cleanup, not an exact deletion schedule. See [data model](dynamodb-data-model.md).

## Production safety

- Harden DNS resolution, redirect handling and egress policies for monitor and webhook traffic; private network access must be an explicit deployment choice.
- Bounded concurrency, connection pools, deadlines, shutdown and job recovery.
- Least-privilege IAM and no static AWS credentials in Git.
- Explicit retention/cost budgets, DynamoDB capacity mode decision and CloudWatch alerts.

Deployment topology: [AWS blueprint](aws-deployment.md). ADRs: [0001](../adr/0001-modular-monolith.md), [0002](../adr/0002-dynamodb-primary-store.md), [0003](../adr/0003-aws-deployment.md).
