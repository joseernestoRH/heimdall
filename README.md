# Heimdall

**The guardian that never sleeps.**

> **Status: Monitor CRUD REST + hardened probe + single-instance scheduler.** Local/dev process exposes `/api/v1/monitors` behind `HEIMDALL_DEV_OWNER_AUTH=true` and header `X-Heimdall-Owner-Id`. A SSRF-aware `ProbeClient` and bounded scheduler persist check results. Dashboard and multi-scheduler coordination are not implemented yet.

Heimdall is an open-source, infrastructure-agnostic monitoring and observability platform named after the guardian of the Bifröst in Norse mythology. Its first release will check HTTP(S) endpoints, track latency and availability, detect incidents, and deliver webhook notifications.

## Architectural decisions

- **Hexagonal architecture (Ports & Adapters)**: domain logic and use cases stay independent of HTTP, AWS SDKs, NoSQL driver details, and orchestration platforms.
- **NoSQL**: Amazon DynamoDB is the first production data adapter, with DynamoDB Local for development and integration tests. Other production NoSQL adapters may be added where required, but require separate consistency/contract validation.
- **AWS as first hosting target, not a requirement**: Go on ECS Fargate, frontend on S3/CloudFront, with portable OCI images and environment-independent core.
- **OpenShift compatibility**: Heimdall should monitor services hosted on OpenShift without depending on OpenShift; optional private probe agents or cluster packaging can be added after an authorized customer pilot.
- **Modular monolith first**: Go API, scheduler, and workers can initially share one deployable; ports/adapters isolate integrations.

## Planned MVP

- Register, update, pause and remove HTTP(S) monitors.
- Run bounded-concurrency scheduled probes with timeouts and SSRF defenses.
- Save check history, calculate uptime and show latency trends.
- Detect incidents on consecutive failures/recoveries.
- Send durable, deduplicated webhook alerts with retries.
- Display history and incidents in a React/TypeScript dashboard.

## Planned technology stack

| Layer | Technology |
| --- | --- |
| Core | Go, domain entities and application use cases |
| Inbound adapters | HTTP/REST API, internal scheduler |
| Outbound adapters | DynamoDB, safe HTTP probe, webhook sender |
| First data backend | Amazon DynamoDB / DynamoDB Local (dev only) |
| Web | React + TypeScript |
| Local development | Docker Compose + DynamoDB Local |
| First hosted target | AWS ECS Fargate, ECR, ALB, S3, CloudFront, IAM, CloudWatch |
| Packaging | OCI container; optional Kubernetes/OpenShift deployment manifests later |
| CI/CD | GitHub Actions; AWS OIDC role assumption for AWS deployment |
| Later | Private probe agent, SQS, distributed coordination, additional NoSQL adapter, WebSockets |

## Local backend commands

The Go module lives in `backend/`. These commands compile and test the T001 skeleton; they do not start probes or talk to customer endpoints.

```bash
cd backend
go build ./...
go vet ./...
go test ./...
go test -race ./...
go run ./cmd/heimdall   # health endpoints only
```

The process listens on `:8080` by default. Override with `HEIMDALL_HTTP_ADDR`. Log level is `HEIMDALL_LOG_LEVEL` (`debug`, `info`, `warn`, `error`). Graceful shutdown timeout is `HEIMDALL_SHUTDOWN_TIMEOUT` (default `10s`).

Without `HEIMDALL_DEV_OWNER_AUTH`, only `/health/*` is served (monitor routes are not registered).

**Dev owner stub (local monitor API):** set `HEIMDALL_DEV_OWNER_AUTH=true` **and** bind to loopback, e.g. `HEIMDALL_HTTP_ADDR=127.0.0.1:8080`. Non-loopback binds are rejected when the stub is enabled. Every `/api/v1/*` request must send `X-Heimdall-Owner-Id`. Never enable in hosted production. See [`docs/api/openapi.yaml`](docs/api/openapi.yaml).

**Probe + scheduler (T005/T006):** optional **single-instance** scheduler (not multi-replica safe). Enable with `HEIMDALL_SCHEDULER_ENABLED` (default **on** for non-hosted; default **off** when `HEIMDALL_HOSTED=true`). Catch-up: at most one overdue check, then `nextCheckAt = now + interval`. Workers: `HEIMDALL_SCHEDULER_WORKERS` (default `32`; sole concurrency bound — also used as probe semaphore; do not set a conflicting `HEIMDALL_PROBE_MAX_CONCURRENT`). Tick: `HEIMDALL_SCHEDULER_TICK` (default `1s`). Check TTL: `HEIMDALL_CHECK_RETENTION_DAYS` (default `7`). Checks table: `HEIMDALL_DYNAMODB_CHECKS_TABLE`. Claim advances schedule before persistence (at-most-once under crash). No public run-check HTTP API.

Monitor persistence is selected with `HEIMDALL_MONITOR_STORE` (`memory` default, or `dynamodb`). Local/endpoint flags no longer switch the store implicitly.

DynamoDB Local:

```bash
docker compose -f infrastructure/local/docker-compose.yml up -d
export HEIMDALL_MONITOR_STORE=dynamodb
export HEIMDALL_DYNAMODB_LOCAL=true
export HEIMDALL_DYNAMODB_ENDPOINT=http://127.0.0.1:8000
```

Hosted DynamoDB (default AWS credential chain; tables provisioned externally, e.g. Terraform):

```bash
export HEIMDALL_MONITOR_STORE=dynamodb
export HEIMDALL_DYNAMODB_REGION=us-east-1
export HEIMDALL_DYNAMODB_MONITORS_TABLE=heimdall-monitors
```

Optional: `HEIMDALL_DYNAMODB_ACCESS_KEY_ID` / `HEIMDALL_DYNAMODB_SECRET_ACCESS_KEY` (both required when set). In local mode, unset keys default to dummy `local`/`local`. Malformed booleans and contradictory store settings are rejected. See [DynamoDB access patterns](docs/architecture/dynamodb-data-model.md).

**Backward compatibility:** older flows that set only `HEIMDALL_DYNAMODB_LOCAL` or `HEIMDALL_DYNAMODB_ENDPOINT` must now also set `HEIMDALL_MONITOR_STORE=dynamodb`.

DynamoDB adapter integration tests use Testcontainers (`github.com/testcontainers/testcontainers-go` v0.45.x). That dependency (and current AWS SDK for Go v2 modules) require **Go 1.26+** in `backend/go.mod`; GitHub Actions uses `go-version: "1.26"` and sets `HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1` so Docker/Testcontainers failures fail CI instead of skipping.

```bash
curl -sS http://127.0.0.1:8080/health/live
curl -sS http://127.0.0.1:8080/health/ready
```

Send `SIGTERM` or `SIGINT` to stop accepting new work and shut down.

## Documentation

- [Product vision](docs/product/vision.md)
- [Monitoring specification](specs/001-http-monitoring/spec.md)
- [Probe / SSRF security specification (T002)](specs/002-probe-security/spec.md)
- [SSRF threat model (T002)](docs/security/ssrf-threat-model.md)
- [Hexagonal architecture](docs/architecture/overview.md)
- [Deployment portability and OpenShift integration](docs/architecture/deployment-portability.md)
- [DynamoDB access patterns](docs/architecture/dynamodb-data-model.md)
- [AWS deployment blueprint](docs/architecture/aws-deployment.md)
- [ADR-0001: modular monolith](docs/adr/0001-modular-monolith.md)
- [ADR-0002: DynamoDB](docs/adr/0002-dynamodb-primary-store.md)
- [ADR-0003: AWS ECS Fargate](docs/adr/0003-aws-deployment.md)
- [Draft OpenAPI specification](docs/api/openapi.yaml)
- [Engineering constitution](.specify/constitution.md)
- [Roadmap](docs/roadmap.md)
- [Contributing](CONTRIBUTING.md)

## Security

Untrusted monitor URLs and webhook destinations create SSRF risks. Hosted operation **must not** become an unrestricted URL-fetch proxy. Restrict egress, DNS/IP resolution, redirects, timeouts, payload sizes, and per-account usage before exposure. Integrating customer services requires their explicit authorization; no customer endpoints, secrets or code belong in this public repository.

No cloud resources or customer environment have been provisioned. The T001 skeleton includes unit tests for domain validation, the CreateMonitor use case, the in-memory repository, and health/shutdown behavior.

## License

[Apache 2.0](LICENSE).

Maintained by [José Rodríguez](https://github.com/joseernestoRH).
