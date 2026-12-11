# Architecture — Hexagonal Go application

**Decision:** Ports & Adapters (hexagonal), modular monolith at first, DynamoDB as the first production persistence adapter, AWS as the first hosted target, and platform-independent domain/application code. Design only; implementation has not begun.

## Dependency rule

**Dependencies point inward.** Domain and application never import HTTP frameworks, AWS SDKs, Kubernetes/OpenShift SDKs, database driver types or deployment manifests.

```mermaid
flowchart TD
  WEB[React + TypeScript] --> REST[Inbound REST adapter]
  SCHED[Inbound scheduler] --> UC[Application use cases]
  REST --> UC
  UC --> DOM[Domain: Monitors / Checks / Incidents]
  UC --> PORTS[Outbound ports]
  PORTS --> DDB[NoSQL adapter: DynamoDB]
  PORTS --> PROBE[HTTP probe adapter]
  PORTS --> ALERT[Webhook adapter]
  DDB --> DB[(DynamoDB)]
  PROBE --> TARGET[Authorized targets: AWS, OpenShift or elsewhere]
```

## Suggested package structure

```text
backend/
  cmd/heimdall/main.go                  # composition root
  internal/
    domain/{monitor,incident,check}/
    application/{ports,usecases}/
    adapters/
      inbound/{http,scheduler}/
      outbound/{dynamodb,httpprobe,webhook}/
    platform/config/
frontend/
infrastructure/
  aws/                                  # AWS IaC adapter (planned)
  kubernetes/                           # optional packaging, not an MVP dependency
docs/
```

## Application contracts

- `MonitorRepository`: create/update/get/list by owner; conditional version update.
- `CheckRepository`: append idempotent outcomes, paginated recent history.
- `IncidentRepository`: conditional incident transition and notification event atomicity.
- `ProbeClient`: bounded checks against explicitly authorized targets.
- `NotificationPort`: retriable outbound notifications.
- `Clock`, `IDGenerator`: deterministic testing.

Keep ports narrow and document consistency guarantees, rather than pretending all NoSQL providers are interchangeable.

## Runtime and deployment boundaries

The first AWS deployment can host API, scheduler and workers within one Go task on ECS Fargate; run **one scheduler** until distributed coordination is designed. The same core could run as an OCI container elsewhere when compatible production storage and networking are provided.

The current customer's services are hosted on **OpenShift**, but Heimdall **does not depend on OpenShift**. Public endpoints can be monitored remotely if authorized and reachable; internal endpoints require customer-approved network connectivity or a future probe agent running inside the trusted environment. Do not expose internal services solely to enable monitoring.

See [deployment portability](deployment-portability.md) and [AWS blueprint](aws-deployment.md).

## Consistency

The DynamoDB adapter uses access-pattern-specific keys, conditional updates and `TransactWriteItems` for linked state/outbox transitions. TTL is eventual cleanup. Alternative NoSQL adapters require equivalent contract testing and explicit tradeoff documentation.

## Security/operations

- Treat monitor and webhook URLs as untrusted; validate DNS/IP/redirects and enforce egress boundaries.
- Use least-privilege, credentials isolation, resource budgets and audited customer approvals.
- Bound worker concurrency, propagate context deadlines and support graceful shutdown.
- Document storage retention, operational alerting and cloud costs.

Related ADRs: [0001](../adr/0001-modular-monolith.md), [0002](../adr/0002-dynamodb-primary-store.md), [0003](../adr/0003-aws-deployment.md).
