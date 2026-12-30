# Heimdall Demo Lab (T010 Module H)

Reproducible local laboratory with **real HTTP probes**, fault injection, webhook deliveries, Keycloak users, and the production scheduler/incident/outbox path. No fabricated check history.

## Unified lab

[Issue #43](https://github.com/joseernestoRH/heimdall/issues/43). One command starts every module delivered through T016, plus the T017 log explorer, behind one console, one API and one Keycloak sign-in. `infrastructure/local/docker-compose.unified.yml` extends the Demo Lab described below with ClickHouse, an enrolled agent and the producers of the focused demos. The other sections of this guide still apply. T016 was accepted via PR #45. T017 is not accepted.

### Prerequisites

- Docker with Compose v2 and cgroup v2. The running lab used about 2.5 GiB on a Docker host with 8 GB, and its images take about 5 GB before build cache.
- `python3` 3.9 or later. No Go, Node or Java toolchain is needed.
- Network access for the first build, which downloads base images and Go, npm and Maven dependencies.
- Free loopback ports 3000, 8000, 8080, 8081, 18123, 19000, 19090 and 19091.

### Commands

```bash
./infrastructure/local/demo/lab.sh start        # build, start, seed and wait for data
./infrastructure/local/demo/lab.sh status       # services and whether each module has data
./infrastructure/local/demo/lab.sh stop         # stop everything and keep stored data
./infrastructure/local/demo/lab.sh reset --yes  # stop and delete the stored lab data
```

Open http://localhost:3000 and sign in as `alice` / `alice-demo-pass` (admin of owner-a). `carol` / `carol-demo-pass` is a viewer of owner-a and `bob` / `bob-demo-pass` is the admin of owner-b. These are local fixtures; see [Local-only credentials](#local-only-credentials).

`start` returns once every module has data, or fails naming the busy port, service or missing data. A failed start leaves its containers for inspection; run `start` again or `stop`.

For APM, traces and infrastructure, `start` and `status` require every producer to be running and count only telemetry of the current producer run from the last 3 minutes. A ready lab has one stored trace whose Java span is the parent of a Go span, and the map shows the `apm-java` → `apm-go` edge.

### Where the data comes from

All examples belong to owner-a. owner-b keeps only `Demo: Owner-B Only`.

| Area | Example | Origin |
| --- | --- | --- |
| Monitors | `Demo: Payment` and the other seeded monitors | Measured: the real scheduler probes the local fixture. |
| Incidents | `Lab: Failing service` | Measured: the target path does not exist on the fixture, so real failed checks open an incident. The outbox delivers a webhook, which the receiver keeps in memory until it stops. |
| Synthetic checks | `Lab: Synthetic inventory` | Measured: a real `http_assert` check on the fixture's JSON. |
| Private agents | `lab-agent`, `Lab: Private service` | Measured: an enrolled agent probes a private echo service over the real mTLS channel. |
| APM | `apm-java`, `apm-go` | Measured from synthetic traffic: the real Java and Go producers receive at most one request per second in total, their failures are simulated, and Java `/pay` calls Go `/ok` on loopback so the Java agent sends W3C trace context and the Go producer extracts it. |
| Logs | `java pay completed`, `go ok served` | Measured: the same producers post synthetic OTLP logs on that Java-to-Go trace, plus one uncorrelated log each. |
| Infrastructure host | `demo-host` | Measured by the real collector on the Docker host. |
| Infrastructure cluster | `web`, `db`, `cache`, `legacy` | Synthetic cluster data served by the fixture and collected by the real collector. |
| Constrained workload | `burner` | Measured cgroup usage of the fixture container, limited to 0.5 CPU and 128 MiB. |

### Restart, stop and reset

- **Repeated start** on a healthy running lab changes nothing, so stop the lab first to apply code changes. After a stop, `start` reuses the stored monitors, history, agent and certificates.
- **Stop** removes the producers, revokes the ingest credential and removes the containers. Monitors, checks, incidents, agents and telemetry stay in their volumes. If the API cannot be reached, the credential is revoked by the next `start`.
- **Recovery.** The agent certificate lasts 24 hours. When it has expired or no longer works, `start` enrolls the same agent again. When the agent was revoked, `start` creates a new one and moves the private monitor to it. The local certificate authority is replaced after 29 days, also when the lab is running: `start` then restarts the API, the agent and the producers and enrolls the agent again.
- **Reset** requires `--yes` and deletes only the volumes `demo-dynamodb-data`, `telemetry-clickhouse-data`, `lab-keys`, `lab-trust` and `lab-agent-identity` of the `heimdall` project. The next `start` begins empty.

The unified lab and the original Demo Lab share ports and the DynamoDB volume, so run one at a time. If containers of another profile, such as `agents`, are still running, `start` refuses to continue; stop them with `docker compose -f infrastructure/local/docker-compose.yml --profile '*' down`. Reset also clears data created by the original lab. To go back, run `lab.sh stop` and then the original command. The focused APM and infrastructure demos are unchanged.

### Security boundaries

Every published port binds to `127.0.0.1`. Producers share the API network namespace, so OTLP stays on loopback and neither ingest nor the agent channel is published. The SSRF allowlist keeps its two entries. Each run gets a new ingest credential through the authorized API. It is passed in the environment and is never printed or written to a file, but anyone with access to the local Docker daemon can read it from the container environment. No container is privileged. `dynamodb-local` and the short-lived `lab-init` container run as root.

### Tests

```bash
(cd backend && go test ./internal/infraprofile -run TestUnifiedLab)
python3 -B infrastructure/local/demo/lab_check.py              # data and isolation
python3 -B infrastructure/local/demo/lab_check.py --lifecycle  # also restarts the lab and replaces its agent
python3 -B infrastructure/local/demo/lab_check.py --reset      # also deletes all lab data
(cd frontend && npm run e2e:unified)
```

`.github/workflows/unified-lab.yml` runs these checks. Results are in [unified-lab-ac-evidence.md](unified-lab-ac-evidence.md).

### Extending the lab with T016 and later

Each later module adds its example to this same lab:

1. Put any new backend setting on `heimdall-api-demo` in `docker-compose.unified.yml`. The console needs no change.
2. Reuse the existing producers when they already emit the signal. Otherwise add a `lab-` service that uses the `x-producer` anchor, has a memory limit and reads `HEIMDALL_LAB_INGEST_TOKEN`, and list it in `PRODUCERS` in `lab.py` and in `labProducers` in `unified_lab_test.go`.
3. Create configuration through the public API in `lab.py`, matched by name so that a repeated start is safe.
4. Add a bounded wait in `start`, a row in `status`, a check in `lab_check.py` for owner-a and owner-b, and a step in `frontend/e2e/unified-lab.spec.ts`.
5. Record the origin of the data in the table above.

T016 reused the existing producers: Java `/pay` calls Go `/ok` on loopback and the traffic loop is unchanged. T017 reuses those producers to emit correlated Java and Go logs on that trace, plus one uncorrelated log, over loopback OTLP. The Java agent log exporter stays off; the producers post the synthetic log records themselves. Likely later attachment points: T018 can seed objectives over the existing monitors and services; T019 needs the ingestion path that task approves, because OTLP stays private; T020 can build on the open incident; T021 can extend the owner-a and owner-b fixtures.

## Start

Stop any local process already bound to ports `3000`/`8080`/`8081` (a host `heimdall` binary will otherwise shadow the Compose API).

```bash
cd infrastructure/local
docker compose --profile demo up -d --build
```

Wait until `heimdall-api` is healthy, then confirm seed completed:

```bash
docker logs heimdall-demo-seed
```

Every published host port is bound to `127.0.0.1` only: DynamoDB `8000`, API `8080`, Keycloak `8081`, console `3000`, fixture control `19090`, webhook control `19091`.

Console: http://localhost:3000 (OIDC redirect host; it resolves to that loopback bind)  
Keycloak: http://localhost:8081 (admin / `admin-demo-pass`)  
API: http://127.0.0.1:8080  
DynamoDB Local: http://127.0.0.1:8000  
Fixture control: http://127.0.0.1:19090  
Webhook control: http://127.0.0.1:19091  

## Local-only credentials

| User  | Password         | Owners                         | Role     |
| ----- | ---------------- | ------------------------------ | -------- |
| alice | alice-demo-pass  | owner-a                       | admin    |
| bob   | bob-demo-pass    | owner-b                        | admin    |
| carol | carol-demo-pass  | owner-a                       | viewer   |
| dave  | dave-demo-pass   | owner-a                       | operator |

These are Compose fixtures. Never reuse in production.

## Fixture services

One Go process (documented simplification of the multi-language sketch) serves:

| Path                         | Demo monitor name      |
| ---------------------------- | ---------------------- |
| `/payment/health`            | Demo: Payment          |
| `/customer/health`           | Demo: Customer         |
| `/inventory/health`          | Demo: Inventory        |
| `/notification/health`       | Demo: Notification     |
| `/reporting/health`          | Demo: Reporting        |

Fixed demo network addresses (exact SSRF allowlist):

- fixtures `172.28.0.10:80`
- webhook receiver `172.28.0.20:80`

Production images are built **without** the `demolab` build tag and cannot activate fixture exceptions. Hosted profile rejects `HEIMDALL_DEMO_LAB=true`.

## Fault injection

```bash
# Modes: healthy | slow | unavailable | timeout | intermittent
curl -s -X PUT http://127.0.0.1:19090/v1/services/payment \
  -H 'content-type: application/json' \
  -d '{"mode":"unavailable"}'

curl -s -X PUT http://127.0.0.1:19090/v1/services/payment \
  -H 'content-type: application/json' \
  -d '{"mode":"slow","slowMs":2500}'

curl -s -X PUT http://127.0.0.1:19090/v1/services/payment \
  -H 'content-type: application/json' \
  -d '{"mode":"healthy"}'

curl -s -X POST http://127.0.0.1:19090/v1/reset
```

### Expected timing (defaults)

- Monitor interval 30s (domain minimum), timeout 5s
- Incident open after **2** consecutive eligible failures
- Incident resolve after **2** consecutive successes
- Scheduler tick 2s

Slow-200 responses increase measured latency but remain **healthy** unless they exceed the monitor timeout (timeout → failed check).

## Webhook receiver

```bash
curl -s http://127.0.0.1:19091/v1/deliveries | head
curl -s -X POST http://127.0.0.1:19091/v1/fail -H 'content-type: application/json' -d '{"mode":"fail_n","n":2}'
curl -s -X POST http://127.0.0.1:19091/v1/fail -H 'content-type: application/json' -d '{"mode":"ok"}'
curl -s -X POST http://127.0.0.1:19091/v1/reset
```

Deliveries are produced by the real outbox poller after incident open/resolve.

## Idempotent seed

Seed creates monitors only when missing (by name) via the API and a Keycloak token. Re-running the seed container is safe.

## Persistence

DynamoDB Local is file-backed. The Compose service uses `-dbPath /data` on the named volume `demo-dynamodb-data`. It does not use `-inMemory`.

Subject→owner memberships use `HEIMDALL_MEMBERSHIP_STORE=dynamodb` (`heimdall-memberships`). On demo boot the API seeds that table from `HEIMDALL_MEMBERSHIPS`; session owners come from `GET /api/v1/me`, not a UI map.

Monitors, checks, incidents, and memberships survive:

- `docker restart heimdall-api`
- recreating the `dynamodb-local` container while the named volume is kept

`docker compose --profile demo down` stops the stack and keeps `demo-dynamodb-data`.

## Reset

Reset deletes the DynamoDB volume and all demo history:

```bash
docker compose --profile demo down -v
```

That command removes containers, the demo network, and the `demo-dynamodb-data` volume. The next `up` starts empty and seed creates monitors again. Omit `-v` when you only want to stop the stack.

## Teardown

Stop without deleting stored checks:

```bash
docker compose --profile demo down
```

Delete stored checks as well: use the reset command above (`down -v`).

## Security notes

- Isolated `heimdall-demo` network with fixed IPs.
- Exact IP:port allowlist only; no CIDR/private-range bypass; no user-controlled allowlist API.
- Fixture HTTP (not TLS) is a **local lab exception**; production retains TLS verification.
- Every published host port is bound to `127.0.0.1` (8000, 8080, 8081, 3000, 19090, 19091).
- Console OIDC client is confidential (`client_secret_post`); the Keycloak secret and `HEIMDALL_OIDC_CLIENT_SECRET` are local fixtures only.
- AWS plan-only and OpenShift cluster smoke remain separately authorized.

## Browser E2E

Playwright project `demo-lab` signs in through the console’s Authorization Code + PKCE redirect (Keycloak username/password form). It does not use the token password grant. Gate: `HEIMDALL_E2E_DEMO=1` with this Compose profile already running. CI runs that project from `.github/workflows/demo-lab.yml`.

## APM demo (T014)

A separate Compose project, independent of the Demo Lab profile: one API with in-memory stores, a Spring Boot service and a Go service, all with synthetic data.

```bash
./infrastructure/local/demo/apm-demo.sh        # build, send traffic, check, leave running
./infrastructure/local/demo/apm-demo.sh down
cd frontend && HEIMDALL_API_PROXY=http://127.0.0.1:18090 npm run dev
```

The script needs Docker and `python3`. It creates a short-lived ingest token that it neither prints nor writes to a file. The services share the API network namespace, so OTLP stays on loopback and no ingest port is published. The only published port is `127.0.0.1:18090`, which forwards to the query API and accepts the development owner header: use it only on a developer machine. The focused APM demo still leaves the Java log exporter off. The unified lab producers emit synthetic OTLP logs.

## Infrastructure demo (T015)

Another separate Compose project: one API with in-memory stores, the real `otelcol-contrib` 0.167.0 and a Go fixture. It uses the same port as the APM demo, so stop that one first.

```bash
./infrastructure/local/demo/infra-demo.sh        # build, collect for 60 s, check, leave running
cd frontend && HEIMDALL_API_PROXY=http://127.0.0.1:18090 npm run dev   # then open /infrastructure
./infrastructure/local/demo/infra-demo.sh down
```

The script needs Docker with cgroup v2 and `python3`. Each run starts from an empty store. Token handling, the shared network namespace and the single published port `127.0.0.1:18090` follow the APM demo.

- The host is real: the collector reports the Docker host's CPU and memory and the container's root filesystem.
- The cluster `demo` is synthetic. The fixture serves a kubelet summary and kube-state-metrics data. Thirty seconds after the first scrape, `db-0` restarts, one `web` pod is replaced, the `cache` pod is recreated with a new uid and `legacy` stops. `cache` has no limits.
- `burner` is the fixture container itself, limited to 0.5 CPU and 128 MiB. It keeps a core busy and reports its own cgroup usage and limits. No container is privileged or mounts the Docker socket. Stop the demo when you are done, because it keeps using that CPU.
- `telemetry/collector-infra-demo.yaml` reuses the processors of the shipped profiles, which `demo_test.go` checks. It samples every 5 s, reads the fixture without authentication and exports over plain HTTP on loopback. A demo-only processor dates `legacy` 6 minutes back so that it is stale at once.

Screenshots: [inventory](../screenshots/t015/inventory.png), [workload](../screenshots/t015/workload.png), [stale resource](../screenshots/t015/stale.png).

## Learning exercise (Module H)

1. Set payment to `unavailable`; wait until an open incident appears and a webhook delivery is recorded.
2. Restore `healthy`; wait until the incident resolves and a resolve delivery is recorded.
3. Repeat with `slow` below the timeout; confirm checks stay healthy with higher latency.
4. Correlate check timestamps in the console with controller mode changes and webhook delivery IDs.
