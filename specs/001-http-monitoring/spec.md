# Feature 001 — HTTP(S) Monitoring MVP

**Status:** Draft | **Priority:** P0 | **Product:** Heimdall

## User stories and acceptance criteria

### US-001 — Create and manage monitors
- Given valid HTTP(S) URL, name, interval and timeout, create a monitor with stable ID and persisted configuration.
- Reject invalid protocols/hosts, unsafe target destinations and timeouts exceeding intervals.
- Support list, get, update, pause and delete; prevent unauthorized cross-owner access.
- A monitor is persisted through the **MonitorRepository port**, not an AWS SDK call in the use case.

### US-002 — Run checks
- A due monitor triggers a cancellable check through **ProbeClient**; a global semaphore/worker limit bounds concurrency.
- Record UTC timestamp, status where applicable, duration, outcome and classified failure reason.
- Distinguish DNS, connect, TLS, timeout and rejected HTTP responses.
- Apply DNS/IP/redirect/egress SSRF restrictions before hosted deployment. No access to metadata or private destinations by default.

### US-003 — Review monitoring history
- Show healthy/unhealthy/pending/paused status, last 50 checks and latency chart.
- Uptime derives only from eligible completed checks; paused/missing samples are explained.
- Paginated, monitor-scoped time-range queries use a DynamoDB adapter; no table-wide scans for every monitor.
- Provide a calculation timestamp and explicit retention window.

### US-004 — Detect and notify incidents
- Open after 2 consecutive failed checks; resolve after 2 consecutive successful checks by default.
- Atomic conditional state update and durable outbox event on transition; stable event IDs suppress duplicates.
- Deliver webhook notifications asynchronously with bounded retry/backoff; external delivery may be at least once.
- Webhook targets obey SSRF rules, deadlines and outbound limits.

## Non-functional requirements
- **Architecture:** hexagonal/Ports & Adapters; Go domain and use cases have no HTTP framework/AWS SDK/DynamoDB imports.
- **Persistence:** Amazon DynamoDB (NoSQL) via outbound adapter; local development with DynamoDB Local; model access patterns, pagination, conditional writes and TTL.
- **Deployment target:** AWS ECS Fargate + ECR + ALB for backend, S3/CloudFront for frontend, CloudWatch telemetry; provision through reviewed IaC.
- **Frontend:** React + TypeScript with accessible states and explicit error handling.
- **Runtime:** context cancellation, graceful shutdown and bounded workers; one scheduler instance until coordination is implemented.
- **Security:** outbound URL checks, auth/RBAC before public multi-user access, least-privilege IAM, no stored AWS credentials, rate/quota limits.
- **Tests:** pure use case mocks/fakes, Go httptest, DynamoDB Local integration tests including conflicts and pagination, worker race detection.
- **Cost:** define history retention, DynamoDB read/write capacity plan, alarms and estimated AWS spend before deployment.

## Definition of done
- Behavioral and integration tests passing in CI.
- Docker Compose runs app plus DynamoDB Local.
- API documented with OpenAPI.
- Security review, retention plan, AWS deployment plan and known limitations published.
- Benchmarks are reproducible and labeled as measurements (not assumed targets).

Reference: [architecture](../../docs/architecture/overview.md), [DynamoDB model](../../docs/architecture/dynamodb-data-model.md), [AWS plan](../../docs/architecture/aws-deployment.md).
