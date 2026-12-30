# Architecture — Hexagonal Go application

**Decision:** Ports & Adapters (hexagonal), modular monolith at first, DynamoDB as the first production persistence adapter, AWS as the first hosted target, and platform-independent domain/application code. T013 adds authenticated telemetry ingest and owner-scoped query behind ports. ClickHouse is the local telemetry store; DynamoDB remains the control plane.

## Dependency rule

**Dependencies point inward.** Domain and application never import HTTP frameworks, AWS SDKs, Kubernetes/OpenShift SDKs, database driver types or deployment manifests.

```mermaid
flowchart TD
  WEB[React + TypeScript] --> REST[Inbound REST adapter]
  AGENT[heimdall-agent] --> GRPC[Inbound gRPC agent adapter]
  PRODUCER[OTLP producer] --> OTLP[Inbound OTLP adapter]
  SCHED[Inbound scheduler] --> UC[Application use cases]
  REST --> UC
  GRPC --> UC
  OTLP --> UC
  UC --> DOM[Domain: Monitors / Checks / Incidents / Agents / Telemetry]
  UC --> PORTS[Outbound ports]
  PORTS --> DDB[NoSQL adapter: DynamoDB]
  PORTS --> TEL[Telemetry store adapter]
  PORTS --> PROBE[HTTP probe adapter]
  PORTS --> ALERT[Webhook adapter]
  PORTS --> PKI[Certificate issuer]
  DDB --> DB[(DynamoDB)]
  TEL --> CH[(ClickHouse or memory)]
  PROBE --> TARGET[Authorized public targets]
  AGENT --> PRIVATE[Local private destinations]
```

## Suggested package structure

```text
backend/
  cmd/heimdall/main.go                  # composition root
  cmd/heimdall-agent/main.go            # outbound private agent (T011)
  internal/
    domain/{monitor,incident,check,agent,ingestcred,telemetry}/
    application/{ports,usecases}/
    adapters/
      inbound/{http,scheduler,grpcagent,otlp}/
      outbound/{dynamodb,httpprobe,webhook,agentpki,memory,telemetry}/
    agent/{identity,policy,probe}/
    gen/agent/v1/                       # generated protobuf
    platform/config/
frontend/
infrastructure/
  aws/                                  # AWS IaC adapter (planned)
  k8s/agent/                            # portable agent manifests (T011)
docs/
```

## Application contracts

- `MonitorRepository`: create/update/get/list by owner; conditional version update.
- `CheckRepository`: append idempotent outcomes, paginated recent history.
- `IncidentRepository`: conditional incident transition and notification event atomicity.
- `ProbeClient`: bounded checks against explicitly authorized targets.
- `NotificationPort`: retriable outbound notifications.
- `AgentRepository` / enrollment / remote jobs / session registry (T011).
- `CertificateIssuer`: short-lived agent leaf certificates (Demo Lab or external).
- `IngestCredentialRepository`: owner-scoped hashed ingest credentials (T013, additive DynamoDB table).
- `TelemetryStore`: owner-scoped telemetry write, trace retrieval, signal list and expiry (T013).
- `Clock`, `IDGenerator`: deterministic testing.

Keep ports narrow and document consistency guarantees, rather than pretending all NoSQL providers are interchangeable.

## Runtime and deployment boundaries

The first AWS deployment can host API, scheduler and workers within one Go task on ECS Fargate; run **one scheduler** until distributed coordination is designed. The same core could run as an OCI container elsewhere when compatible production storage and networking are provided.

The current customer's services are hosted on **OpenShift**, but Heimdall **does not depend on OpenShift**. Public endpoints can be monitored remotely if authorized and reachable; private endpoints use an outbound agent with a local destination policy ([ADR-0011](../adr/0011-private-monitoring-agents.md)). Do not expose internal services solely to enable monitoring.

See [deployment portability](deployment-portability.md) and [AWS blueprint](aws-deployment.md).

## Consistency

The DynamoDB adapter uses access-pattern-specific keys, conditional updates and `TransactWriteItems` for linked state/outbox transitions. TTL is eventual cleanup. Alternative NoSQL adapters require equivalent contract testing and explicit tradeoff documentation.

## Security/operations

- Treat monitor and webhook URLs as untrusted; validate DNS/IP/redirects and enforce egress boundaries.
- Use least-privilege, credentials isolation, resource budgets and audited customer approvals.
- Bound worker concurrency, propagate context deadlines and support graceful shutdown.
- Document storage retention, operational alerting and cloud costs.

T013 ingest authenticates a revocable credential, derives `ownerId` on the server and keeps query on existing membership. Local OTLP listeners bind loopback. Existing DynamoDB monitor, check, incident, agent and secret tables stay unchanged.

T015 classifies infrastructure metrics during the same ingest. `domain/infra` computes usage from points read through `ports.InfraStore`. External OpenTelemetry collectors gather host and cluster data; the backend has no Kubernetes dependency ([ADR-0016](../adr/0016-infrastructure-monitoring.md)).

T017 keeps the T013 ingest path, stores log severity on additive columns, redacts approved secret fixtures before persistence, and searches one owner window on `GET /api/v1/logs`. Correlation uses a stored trace id of the same owner ([ADR-0018](../adr/0018-centralized-logs.md)). T017 is not accepted.

Related ADRs: [0001](../adr/0001-modular-monolith.md), [0002](../adr/0002-dynamodb-primary-store.md), [0003](../adr/0003-aws-deployment.md), [0013](../adr/0013-telemetry-ingestion.md), [0014](../adr/0014-telemetry-storage.md), [0018](../adr/0018-centralized-logs.md).
