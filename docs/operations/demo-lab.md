# Heimdall Demo Lab (T010 Module H)

Reproducible local laboratory with **real HTTP probes**, fault injection, webhook deliveries, Keycloak users, and the production scheduler/incident/outbox path. No fabricated check history.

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

The script needs Docker and `python3`. It creates a short-lived ingest token that it neither prints nor writes to a file. The services share the API network namespace, so OTLP stays on loopback and no ingest port is published. The only published port is `127.0.0.1:18090`, which forwards to the query API and accepts the development owner header: use it only on a developer machine. The demo sends no logs.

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
