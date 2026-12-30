# Heimdall

**The guardian that never sleeps.**

> **Status: local MVP (T001–T008 merged; T009 console in review).** Monitor CRUD, hardened probe, single-instance scheduler, history/uptime, incidents with a durable webhook outbox, and a React operations console. The API runs behind the development owner stub (`HEIMDALL_DEV_OWNER_AUTH=true`, header `X-Heimdall-Owner-Id`); **production exposure is blocked until T010** (authentication, authorization, deployment). Multi-scheduler coordination is not implemented.

Heimdall is an open-source, infrastructure-agnostic monitoring and observability platform named after the guardian of the Bifröst in Norse mythology. Its first release will check HTTP(S) endpoints, track latency and availability, detect incidents, and deliver webhook notifications.

## Unified local Demo Lab

One command runs every module delivered through T015 (monitors, incidents, private agents, synthetic checks, APM and infrastructure) in one console, with Keycloak sign-in, DynamoDB Local and ClickHouse.

Prerequisites: Docker with Compose v2 and cgroup v2, `python3` 3.9 or later, and free loopback ports 3000, 8000, 8080, 8081, 18123, 19000, 19090 and 19091.

```bash
./infrastructure/local/demo/lab.sh start        # safe to repeat
./infrastructure/local/demo/lab.sh status
./infrastructure/local/demo/lab.sh stop         # keeps stored data
./infrastructure/local/demo/lab.sh reset --yes  # deletes stored lab data
```

Open http://localhost:3000. Local fixture users: `alice` / `alice-demo-pass` (owner-a admin), `carol` / `carol-demo-pass` (owner-a viewer) and `bob` / `bob-demo-pass` (owner-b admin).

Probes, the agent, the host and the `burner` workload produce measured local data. APM traffic and the Kubernetes cluster are synthetic and travel through the real producers and collector. The [lab guide](docs/operations/demo-lab.md#unified-lab) details each source and [how T016 and later modules attach](docs/operations/demo-lab.md#extending-the-lab-with-t016-and-later).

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

**Telemetry ingest (T013, pending acceptance):** authenticated OTLP listens on loopback `127.0.0.1:4318` (HTTP) and `127.0.0.1:4317` (gRPC). Override with `HEIMDALL_OTLP_HTTP_ADDR` and `HEIMDALL_OTLP_GRPC_ADDR`. Config rejects a non-loopback ingest bind. Producers send `Authorization: Bearer <ingest token>`. Query and credential management stay on `/api/v1/telemetry/*` with the existing owner identity. ClickHouse is used when `HEIMDALL_CLICKHOUSE_ENDPOINT` is set; otherwise the process uses the in-memory telemetry store. Local comparison stores start with `docker compose -f infrastructure/local/docker-compose.yml --profile telemetry up -d`. ClickHouse query is published on `127.0.0.1:18123`. Unauthenticated comparison ingest ports stay unpublished. See [ADR-0013](docs/adr/0013-telemetry-ingestion.md), [ADR-0014](docs/adr/0014-telemetry-storage.md) and [T013 evidence](docs/operations/t013-ac-evidence.md).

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

## Operations console (T009)

The React/TypeScript console lives in `frontend/` (Next.js App Router, TanStack Query, Tailwind CSS, shadcn/ui, Recharts; Node 22+). It shows fleet health, per-monitor latency/uptime/coverage, check history and incidents from the real API, in light and dark themes, on desktop and mobile. Server Components handle the shell; Client Components handle charts, forms and TanStack Query. The Go API remains the only business-logic layer — Next.js only provides a thin same-origin `/api/v1` proxy.

![Overview, dark theme](docs/screenshots/t009/overview-desktop-dark.png)

Run it against a local backend with **synthetic** dev fixtures (no outbound probes, `.invalid` hosts only):

```bash
# terminal 1: API on loopback with dev fixtures and the scheduler off
cd backend
HEIMDALL_DEV_OWNER_AUTH=true HEIMDALL_HTTP_ADDR=127.0.0.1:8080 \
HEIMDALL_SCHEDULER_ENABLED=false HEIMDALL_DEV_FIXTURES=mixed go run ./cmd/heimdall

# terminal 2: console on http://127.0.0.1:5173 (Next.js proxies /api/v1 to :8080)
cd frontend
npm ci
HEIMDALL_API_PROXY=http://127.0.0.1:8080 npm run dev
```

`HEIMDALL_DEV_FIXTURES` (`mixed` or `empty`) is accepted only with the dev owner stub on loopback and is refused when hosted; it loads into the in-memory stores and logs a warning. Fixture owners are `dev-owner` and `dev-owner-b`; switch identity under **Settings** (development only — an httpOnly cookie; the Next.js proxy injects `X-Heimdall-Owner-Id`). Set `HEIMDALL_API_PROXY` to point the proxy at another loopback backend.

```bash
cd frontend
npm run lint && npm run typecheck && npm test   # ESLint, tsc, Vitest + Testing Library + MSW
npm run build && npm run check:bundle           # next build; fails if client bundle embeds dev identity/secrets
npx playwright install chromium                 # once
npm run e2e                                     # Playwright against its own fixture stack (ports 18080/15173)
npm run screenshots                             # regenerates docs/screenshots/t009
```

Production builds deliberately render a "blocked" screen and the API proxy refuses traffic: there is no authentication until T010. Do not put secrets in `NEXT_PUBLIC_*` (banned by lint). T010 must choose a Node/OCI runtime for Next.js (not a static S3 export). Read models and their limits are described in [ADR-0004](docs/adr/0004-console-read-models.md); API routes in [`docs/api/openapi.yaml`](docs/api/openapi.yaml).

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
- [ADR-0004: console read models](docs/adr/0004-console-read-models.md)
- [ADR-0013: telemetry ingestion](docs/adr/0013-telemetry-ingestion.md)
- [ADR-0014: telemetry storage](docs/adr/0014-telemetry-storage.md)
- [T013 acceptance evidence](docs/operations/t013-ac-evidence.md)
- [OpenAPI specification](docs/api/openapi.yaml)
- [Console screenshots (T009)](docs/screenshots/t009/)
- [Engineering constitution](.specify/constitution.md)
- [Roadmap](docs/roadmap.md)
- [Contributing](CONTRIBUTING.md)

## Security

Untrusted monitor URLs and webhook destinations create SSRF risks. Hosted operation **must not** become an unrestricted URL-fetch proxy. Restrict egress, DNS/IP resolution, redirects, timeouts, payload sizes, and per-account usage before exposure. Integrating customer services requires their explicit authorization; no customer endpoints, secrets or code belong in this public repository.

No cloud resources or customer environment have been provisioned. CI runs Go build/vet/tests (with mandatory DynamoDB Local integration and the race detector) and the frontend lint/typecheck/test/build/bundle checks plus Playwright against local synthetic fixtures.

## License

[Apache 2.0](LICENSE).

Maintained by [José Rodríguez](https://github.com/joseernestoRH).
