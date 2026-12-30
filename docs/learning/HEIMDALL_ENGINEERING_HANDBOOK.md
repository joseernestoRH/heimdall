# Heimdall Engineering Handbook

Canonical tutorials for every implemented Heimdall module (T001–T017) live in this file. T013, T014, T015 and T016 are accepted. T016 was merged via PR #45 (`85a21b8`) and issue #29 is closed. T017 is in progress on `feat/t017-logs` and is not accepted. Planned T018–T021 stay unimplemented. No customer/cloud deployment content. Do not create separate tutorial files for new modules.

## Index (T001–T017)

| Task | Theme | Primary material |
| --- | --- | --- |
| T001 | Hexagonal Go foundation | This handbook, T001 module |
| T002 | SSRF / probe security | This handbook, T002 module |
| T003 | DynamoDB monitor adapter | This handbook, T003 module |
| T004 | Monitor CRUD REST | This handbook, T004 module |
| T005 | Hardened HTTP probe | This handbook, T005 module |
| T006 | Scheduler / workers | This handbook, T006 module |
| T007 | Status / history | This handbook, T007 module |
| T008 | Incidents / webhooks | This handbook, T008 module |
| T009 | Operations console | This handbook, T009 module |
| T010 | Production readiness | This handbook, T010 module |
| T011 | Private monitoring agents | This handbook, T011 modules; ADR-0011 |
| T012 | Advanced synthetics | This handbook, T012 modules; ADR-0012 |
| T013 | OpenTelemetry ingestion | This handbook, T013 modules; ADR-0013; ADR-0014 |
| T014 | Application performance monitoring | This handbook, T014 modules; ADR-0015 |
| T015 | Infrastructure monitoring | This handbook, T015 modules; ADR-0016 |
| T016 | Distributed tracing and service maps | This handbook, T016 modules; ADR-0017 |
| T017 | Centralized log management | This handbook, T017 modules; ADR-0018 |

## T001 — Hexagonal Go foundation

**Problem.** A monitoring API that mixes HTTP handlers, DynamoDB SDK types and probe dials in one package cannot be tested without infrastructure and cannot later swap stores.

**Decision.** Domain and application packages depend only on ports. Adapters implement those ports. `cmd/heimdall` is the composition root. Tests inject fakes for clock, ID generator and repositories.

**Java/Spring equivalent.** Constructor-injected interfaces, not `new DynamoDbClient()` inside a `@RestController`.

```java
public interface MonitorRepository { Optional<Monitor> find(String id); }
@Service
class GetMonitor {
  private final MonitorRepository repo;
  Monitor execute(String owner, String id) { /* tenant check */ }
}
```

**Alternatives.** A layered MVC package is faster to start and leaks SDKs into use cases. Microservices were rejected until a modular monolith is proven.

**Code.** `backend/internal/application/ports`, `backend/cmd/heimdall/main.go`.

**Solved exercise.** Replace the monitor repository with an in-memory fake and assert `GetMonitor` returns not-found for another owner without starting HTTP. That is the same isolation Spring `@WebMvcTest` provides when the service is mocked.

**Interview.** EN: Why must domain packages avoid AWS SDK types? So persistence can change without rewriting monitor rules. ES: ¿Por qué el dominio no debe importar tipos del SDK de AWS? Para poder cambiar el almacenamiento sin reescribir las reglas del monitor.

**Refs.** [Go interfaces](https://go.dev/tour/methods/9), constitution hexagonal rule.

## T002 — SSRF and probe security

**Problem.** Monitor URLs are untrusted. A user can point a probe at loopback, link-local metadata or a DNS name that later rebinds to a private address. A first-hop public URL can also redirect to `169.254.169.254`. Treating the configured hostname as the destination is the usual SSRF bug.

**Decision.** Validate scheme, host, resolved IPs and redirects before every dial. Deny private, loopback, link-local, unique-local and metadata ranges. Pin the dial to the resolved address that passed policy so a second lookup cannot rebind. Demo Lab allows only an exact fixture IP:port list in demolab-tagged binaries. Production builds have no global allowlist.

**Java/Spring equivalent.** A custom `HttpClient` redirect handler plus a DNS resolver that rejects RFC1918 after lookup, similar to a Spring `ClientHttpRequestInterceptor` that never trusts the original URL alone.

```java
for (InetAddress addr : InetAddress.getAllByName(host)) {
  if (isDenied(addr)) throw new PolicyDenied(host);
}
```

**Alternatives.** Allowlisting hostnames without resolving them is bypassed by DNS rebinding. Disabling TLS verification to “make the lab work” is rejected. A proxy that operators trust still needs the same destination policy on CONNECT targets.

**Code.** `backend/internal/platform/netpolicy`, `docs/security/ssrf-threat-model.md`. Policy runs in the HTTP probe, TCP/TLS runners and multi-step hops.

**Solved exercise.** Given `http://127.0.0.1/` and `http://169.254.169.254/`, policy returns denied and a counting dialer records zero connects (`TestTCPDeniedDestinationNeverDials` uses the same idea). Repeat with a public URL whose `Location` header points at metadata and confirm the second hop is denied before dial.

**Interview.** EN: Why resolve DNS before dialing? The hostname is not the destination; the IP is. ES: ¿Por qué hay que resolver DNS antes de conectar? El nombre no es el destino; la IP sí lo es. EN: Why pin the dial to the checked IP? A second lookup can return a different, private address. ES: ¿Por qué fijar el dial a la IP ya validada? Una segunda resolución puede devolver otra dirección privada.

**Refs.** [net](https://pkg.go.dev/net), T002 threat model.

## T003 — DynamoDB monitor adapter

**Problem.** Monitor CRUD needs tenant-scoped reads without table scans, optimistic versions, due-work claims for the scheduler, and local tests that match production access patterns. A scan filtered in application code can leak another owner's rows if a predicate is forgotten.

**Decision.** Partition by owner (`pk=OWNER#id`). Conditional writes enforce version. List-due uses a dedicated access pattern rather than scanning every monitor. DynamoDB Local is for tests, not production self-host. Domain types never contain attribute maps; adapters marshal at the edge.

**Java/Spring equivalent.** A Spring Data repository whose query methods encode the access pattern, plus `@Version` optimistic locking.

```java
@DynamoDbBean
class MonitorItem { String pk; String sk; int version; }
```

**Alternatives.** A relational schema is simpler for ad-hoc queries and was not the chosen store. Scanning all monitors per request does not scale and leaks tenants if filtered late. Single-table design is possible later; T003 keeps the monitor table query-shaped.

**Code.** `backend/internal/adapters/outbound/dynamodb`, `docs/architecture/dynamodb-data-model.md`. Integration tests require DynamoDB Local and fail in CI if the container cannot start (`HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1`).

**Solved exercise.** `TestMonitorRepositoryIntegrationContract` creates, lists and updates with DynamoDB Local. A stale version returns conflict rather than last-write-wins. Delete with a stale version is rejected. Owner ID and created-at stay immutable.

**Interview.** EN: Why model DynamoDB around queries first? The table cannot cheaply answer a query it was not keyed for. ES: ¿Por qué modelar DynamoDB según las consultas? La tabla no puede responder barato una consulta para la que no tiene clave. EN: Why fail CI when DynamoDB Local is missing? A skipped adapter test hides production persistence bugs. ES: ¿Por qué fallar CI si falta DynamoDB Local? Un test omitido oculta errores del adaptador real.

**Refs.** [DynamoDB best practices](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/best-practices.html).

## T004 — Monitor CRUD REST

**Problem.** Operators need create/read/update/pause with validation errors that name fields, tenant isolation, and a documented contract. Decode errors that silently drop unknown fields hide client bugs and can skip security checks.

**Decision.** `/api/v1/monitors` with OpenAPI. Owner comes from auth context, never from a client-supplied owner field. PATCH uses `If-Match` versions. The decoder rejects undeclared properties. Interval and timeout are whole seconds with timeout ≤ interval.

**Java/Spring equivalent.** `@RestController` + Bean Validation + `@PreAuthorize` on owner membership. `If-Match` is the HTTP form of `@Version`.

```java
@PatchMapping("/monitors/{id}")
Monitor patch(@RequestHeader("If-Match") int version, @Valid @RequestBody Patch body) { ... }
```

**Alternatives.** GraphQL would add a query surface without a product need. Trusting a JSON `ownerId` is a tenant bypass. Last-write-wins PATCH is simpler and loses concurrent edits.

**Code.** `backend/internal/adapters/inbound/http/monitors.go`, `docs/api/openapi.yaml`. T012 extends the same handlers with typed `probe` payloads rather than a second API.

**Solved exercise.** Create as owner A, GET as owner B, expect 404. PATCH with a stale `If-Match` expects conflict. Contract tests reject undeclared JSON properties. Pause clears `nextCheckAt`; re-enable makes the monitor due immediately.

**Interview.** EN: Why hide cross-tenant IDs as not-found? 403 would confirm the monitor exists. ES: ¿Por qué un monitor de otro tenant responde no encontrado? Un 403 confirmaría que existe. EN: Why require If-Match? Two operators editing the same monitor must not silently overwrite each other. ES: ¿Por qué exigir If-Match? Dos operadores no deben pisarse el cambio en silencio.

**Refs.** OpenAPI spec in `docs/api/openapi.yaml`.

## T005 — Hardened HTTP probe

**Problem.** A default HTTP client follows redirects, has no size cap, and will dial whatever DNS returns. Probe evidence must not store raw bodies or credentials.

**Decision.** Bounded timeout, redirect limit, 256 KiB body cap, policy check on every hop, TLS verification on. Outcomes classify transport failures separately from HTTP 4xx/5xx. Check records persist status, duration and a typed failure reason, not the response body.

**Java/Spring equivalent.** `HttpClient` with `Redirect.NEVER` plus manual, policy-checked hops; `Duration` timeouts on connect and request.

```java
HttpRequest req = HttpRequest.newBuilder(uri).timeout(Duration.ofSeconds(5)).GET().build();
HttpResponse<InputStream> res = client.send(req, BodyHandlers.ofInputStream());
```

**Alternatives.** `RestTemplate` defaults are convenient and unsafe. Retrying probes on failure can amplify load against a dying target; T005 does not retry. Storing full bodies would leak secrets and blow retention.

**Code.** `backend/internal/adapters/outbound/httpprobe`. T012 HTTP assert and multi-step reuse this hardened doer rather than a second client.

**Solved exercise.** A fixture that redirects to a denied host must not dial the second hop. A body larger than the cap is `response_too_large`. A TLS hostname mismatch is `tls`, not `http_5xx`. Timeout is `timeout`.

**Interview.** EN: Why re-validate redirects? The first URL can be public while `Location` points at metadata. ES: ¿Por qué revalidar redirects? La URL inicial puede ser pública y `Location` apuntar a metadata. EN: Why not retry a failed probe immediately? A down target would receive a burst from every worker. ES: ¿Por qué no reintentar el probe al instante? Un destino caído recibiría una ráfaga de cada worker.

**Refs.** [net/http](https://pkg.go.dev/net/http).

## T006 — Scheduler and workers

**Problem.** Checks must run on an interval without unbounded goroutines or duplicate claims. A crash between claim and persist must not invent a second observation for the same schedule.

**Decision.** Single scheduler claims due monitors, a bounded worker pool executes probes, results persist with idempotent check IDs (`monitor:scheduledAt` for the legacy public location). Interval ≥ 30s. Claim-before-probe is at-most-once under crash: a claimed slot is not reissued even if the process dies before Put.

**Java/Spring equivalent.** `@Scheduled` plus a `ThreadPoolExecutor` with a bounded queue.

```java
executor.execute(() -> probe.run(spec));
```

**Alternatives.** One goroutine per monitor is simple and unbounded. Distributed leases are deferred; the API replica count stays 1. At-least-once probe retries were rejected because duplicate HTTP calls are side effects.

**Code.** `backend/internal/adapters/inbound/scheduler`, `usecases/run_due_check.go`. T012 fans out claimed monitors to each location after the same claim.

**Solved exercise.** With two workers and a slow fixture, extra due monitors wait rather than spawning unbounded work. Duplicate claim of the same schedule does not write two history rows. Cancel the context during a probe and confirm the worker returns without persisting a fabricated healthy result.

**Interview.** EN: Why bound the worker pool? Probe fanout is a denial-of-service against yourself and the target. ES: ¿Por qué limitar el pool de workers? El fanout de probes puede saturar el propio proceso y el destino. EN: Why is the scheduler single-instance? Two schedulers without leases would double-probe every monitor. ES: ¿Por qué el scheduler es de una sola instancia? Dos schedulers sin leases duplicarían cada probe.

**Refs.** [Go context](https://pkg.go.dev/context).

## T007 — History, latency and uptime

**Problem.** Operators need recent checks, latency and uptime without loading unbounded history. A 7-day window can contain tens of thousands of rows per monitor.

**Decision.** Cursor pagination bound to monitor, window and direction. Windowed summaries compute eligible, healthy and unhealthy counts plus latency min/avg/p50/p95/p99/max. Incomplete reads set a truncated reason (`sample_limit`, `page_limit`, `deadline`, …). Uptime uses eligible checks only; unknown outcomes do not invent health.

**Java/Spring equivalent.** A read model query with a keyset cursor, not `findAll()` or offset `Pageable`.

```java
record CheckCursor(Instant scheduledAt, String id) {}
```

**Alternatives.** Computing uptime from the last N in-memory probes is lost on restart. Averaging percentiles across incomplete windows is misleading. Offset pages skip rows when new checks arrive.

**Code.** `domain/check`, `application/checkcursor`, summary APIs. T012 extends summaries with independent `locations[]` rather than averaging them.

**Solved exercise.** After several healthy checks and one 503, 1h uptime drops and the latest outcome is unhealthy. A truncated page sets a truncated reason instead of pretending completeness. Repeat the first page with the same cursor and confirm the items are stable.

**Interview.** EN: Why paginate checks with a cursor? Offset pagination skips or repeats rows when new checks arrive. ES: ¿Por qué paginar checks con cursor? El offset salta o repite filas cuando llegan checks nuevos. EN: Why mark truncation instead of returning a partial uptime as complete? Operators would trust a number computed from an unfinished scan. ES: ¿Por qué marcar truncado en vez de devolver un uptime parcial como completo? El operador confiaría en un número de un scan incompleto.

**Refs.** T007 history APIs.

## T008 — Incidents and durable outbox

**Problem.** Opening an incident and sending a webhook in one request loses the alert if the process crashes after the incident write. Flapping 503/200 must not open and resolve on every check.

**Decision.** Incident state machine with open-after and resolve-after streaks (default 2). The incident transition and outbox row commit together. Delivery retries with backoff up to a max attempt count. Duplicate events stay idempotent. T012 scopes incidents by location so one location's failure does not close another location's incident.

**Java/Spring equivalent.** `@Transactional` write of aggregate + outbox row, then a poller like Spring Integration.

```java
@Transactional
void open(Incident i, AlertEvent e) { incidents.save(i); outbox.save(e); }
```

**Alternatives.** Fire-and-forget HTTP after save is simpler and loses alerts. A message broker was deferred. Opening on the first failure is noisy.

**Code.** `domain/incident`, incident/outbox adapters, webhook adapter. Demo Lab webhook receiver records deliveries for e2e.

**Solved exercise.** Inject consecutive 503s until the incident opens, restore 200 until it resolves, and confirm webhook deliveries. Crash after outbox insert still delivers after restart. A single 503 followed by 200 must not open an incident when open-after is 2.

**Interview.** EN: Why is an outbox stronger than “send then save”? Save-then-send can persist an incident with no notification; send-then-save can notify with no incident. ES: ¿Por qué un outbox es más seguro que enviar y luego guardar? Cada orden pierde o duplica el efecto durable. EN: Why require consecutive failures? One timeout is not yet an incident. ES: ¿Por qué exigir fallos consecutivos? Un timeout aislado todavía no es un incidente.

**Refs.** T008 incident docs.

## T009 — Operations console

**Problem.** Operators need a typed console for monitors, checks and incidents without embedding secrets or a development identity in the production bundle. Stale React Query caches after an owner switch are a tenant leak in the UI even if the API is correct.

**Decision.** Next.js App Router, Zod schemas at the API boundary, React Query keys that include `ownerId`. Hidden buttons are not authorization; the API still returns 403. T012 adds discriminated probe forms, a bounded multi-step editor, a secrets panel that never redisplays plaintext, and per-location detail panels.

**Java/Spring equivalent.** A BFF or SPA that still relies on server-side `@PreAuthorize`.

```ts
queryKey: queryKeys.monitors(ownerId)
```

**Alternatives.** Server-rendered HTML only would work and was not the chosen console. Trusting client role flags is a bypass. Caching by monitor ID alone mixes tenants after a membership change.

**Code.** `frontend/src/features/*`, `frontend/src/api/schemas.ts`, `frontend/scripts/check-bundle.mjs`.

**Solved exercise.** Viewer cannot create a monitor. Switching owner clears cached lists. Bundle scan finds no development identity. Create a TCP monitor from the typed form and confirm the API roundtrips `probeType=tcp`. Edit a multi-step monitor with the step editor and reject a URL containing `{{token}}`.

**Interview.** EN: Why validate API JSON with Zod in the console? A contract drift should fail closed, not render a wrong chart. ES: ¿Por qué validar el JSON con Zod? Un desvío de contrato debe fallar cerrado. EN: Why include owner in cache keys? Otherwise owner B can briefly see owner A's list. ES: ¿Por qué incluir el owner en la clave de caché? Si no, el owner B puede ver por un momento la lista del owner A.

**Refs.** [Next.js](https://nextjs.org/docs).

## T010 — Production readiness

**Problem.** Local MVP is not a hosted release. Auth, quotas, migrations, images, Terraform and Demo Lab must be explicit, and apply remains blocked. A green local compose stack is not production evidence.

**Decision.** OIDC Authorization Code + PKCE at the console, JWT validation via JWKS in the API, membership RBAC (`admin`/`operator`/`viewer`), per-owner quotas, non-root images, plan-only Terraform, Demo Lab fixtures with an exact SSRF allowlist. Migrations are operator jobs, not silent startup mutations. No AWS apply in this repository without José’s authorization.

**Java/Spring equivalent.** `oauth2ResourceServer`, Actuator `/health/live` and `/health/ready`, container security context, Terraform as the deployment plan.

```java
http.oauth2ResourceServer(oauth -> oauth.jwt(jwt -> jwt.jwkSetUri(jwks)));
```

**Alternatives.** Long-lived access keys were rejected. DynamoDB Local is not a production self-hosted database. Dev owner headers stay gated and must not appear in the console bundle.

**Code.** `authn`, `infrastructure/aws/terraform`, `infrastructure/local`, T010 release workflow. Demo Lab e2e uses real Keycloak login, not mocked sessions.

**Solved exercise.** Wrong JWT audience is 401. Viewer POST is 403. Terraform validate passes; no apply is run. Demo Lab injects 503 until an incident opens, then restores 200 until resolve. Confirm `/health/ready` fails closed when DynamoDB is unreachable.

**Interview.** EN: Why is plan-only Terraform not a deployment? Validate proves syntax, not live IAM, networking or cost. ES: ¿Por qué un plan de Terraform no es un despliegue? Validar demuestra sintaxis, no IAM, red ni costo reales. EN: Why keep Demo Lab separate from unit fixtures? Unit fixtures skip real probes and Keycloak; Demo Lab measures the composed system. ES: ¿Por qué separar Demo Lab de los fixtures unitarios? Los fixtures unitarios no ejecutan probes reales ni Keycloak.

**Refs.** T010 learning notes remain as operational checklists; tutorials live here.

## T011 — Private monitoring agents

**Problem.** Private services must not be opened to the internet just to be monitored. An agent on the customer network must enroll, heartbeat, execute allowlisted aliases, and refuse work after revoke.

**Decision.** Outbound mTLS gRPC stream, one-use enrollment, 24h leaves, local alias allowlist, leased jobs with fencing, atomic check+job commit. Sessions are process-local; `lastBeat` is persisted so GET status can report `online`. Demo Lab overlay is optional; base demo starts without PKI.

**Java/Spring equivalent.** grpc-java bidirectional stream, JSSE client certificates, `@Scheduled` heartbeat, JPA optimistic lease versions.

```java
if (!job.boundTo(principal) || principal.revoked()) throw denied();
```

**Alternatives.** Inbound agent ports require exposing the customer network. Polling HTTPS works and was not chosen for the v1 stream. Memory-only LastBeat left enrolled Demo Lab agents `offline` while the stream was live; T012 persists heartbeats without bumping revision.

**Code.** `internal/agent/*`, `grpcagent`, `docker-compose.agents.yml`, `e2e/agent-lifecycle.spec.ts`.

**Solved exercise.** Enroll, wait until status is `online` with `lastHeartbeatAt`, run alias `private-health`, restart the container and reconnect, observe certificate expiry change under `HEIMDALL_AGENT_RENEW_THRESHOLD=0.001`, revoke, restart, and confirm the agent stays revoked. Enrollment tokens never appear in logs or screenshots.

**Interview.** EN: Why is a stale heartbeat not a service outage? Agent liveness and target health are different signals. ES: ¿Por qué un heartbeat vencido no es una caída del servicio? La vida del agente y la salud del destino son señales distintas. EN: Why persist LastBeat separately from session maps? GET handlers read DynamoDB; a process-local map cannot update that row. ES: ¿Por qué persistir LastBeat aparte del mapa de sesiones? El GET lee DynamoDB; un mapa local no actualiza esa fila.

**Refs.** [gRPC Go](https://grpc.io/docs/languages/go/), ADR-0011.

## T011 review lessons (PR #36)

### Atomic terminal writes

**Problem:** Putting a check then updating the job (or the reverse) left windows for duplicate or missing observations when commit raced expiry.

**Fix:** DynamoDB `TransactWriteItems` for check Put + job terminal transition (+ agent open/leased counters). Memory holds one mutex across Put and status change. Expire pending **and** leased jobs the same way.

**Spring analogy:** `@Transactional` spanning two repositories, or a single aggregate root update.

**Exercise:** `TestConcurrentCommitVersusExpire`, `TestAckReplayAfterCommit`.

**Refs:** [DynamoDB transactions](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/transactions.html)

### Outstanding quota and pending expiry

**Problem:** Only leased jobs expired; overdue pending jobs blocked the MaxJobs=32 quota and starved new work after long disconnects.

**Fix:** Index pending+leased on `deadlineBucket=active`. Expire both. Track durable `openCount` / `leasedCount` on the agent item; decrement on terminal states. ListDeliverable skips past-deadline pending.

**Spring analogy:** bounded `BlockingQueue` + scheduled reclaim of abandoned work.

### Owner + agent binding

**Problem:** Jobs omitted `AgentID` in the domain mapping; commit/replay could be owner-only.

**Fix:** Persist `AgentID` on `agent.Job` / job items. `RemoteJob.BoundTo(principal)` on lease, accept, and ACK replay. Lease transacts against non-revoked agent + capacity.

**Exercise:** `TestSameOwnerTwoAgentsIsolationAndRevoke`.

### Backpressure (runtime)

**Problem:** Full unacked-result buffers could block reconnect forever; capacity ignored queued/running work.

**Fix:** `Pending.TryReserve` before accepting a job; heartbeat free slots = workers − busy − queued − pending occupancy. Saturation refuses work without tearing the session. Probe timeout is `min(configured, remaining lease)` on both server outbound frames and agent `executeJob`. Unacked results stay in `Pending` and are replayed on reconnect.

**Exercise:** `TestSessionSaturatedRefusesWithoutTearDown`, `TestExecuteJobHonorsMinTimeoutAndDeadline`.

**Refs:** [gRPC Go](https://grpc.io/docs/languages/go/), [Go context](https://pkg.go.dev/context)

### Never complete without the observation

**Problem:** A `transactComplete(..., withCheck=false)` fallback could mark a job completed after a canceled transaction without proving the check row existed.

**Fix:** Always Put the check and transition the job in one `TransactWriteItems`. On `TransactionCanceledException`, ACK only after consistent read shows terminal status **and** the check item exists. Bounded conflict retries; never treat every cancellation as “check already written.”

**Spring analogy:** refuse to commit the aggregate unless the event store insert and status transition share one transaction; on retry, load both before ACK.

### Transactional certificate authorization

**Problem:** Use-case `Allows` then a later Commit/Lease without fingerprint conditions left a revoke/expiry window.

**Fix:** Pass `agent.Principal` into `LeaseJob` / `Commit`. DynamoDB conditions require matching `currentFp` or unexpired `previousFp`, `revoked=false`, `certExpires`/`previousUntil`, owner/agent, deadline, and monitor version in the same transaction.

**Exercise:** `TestCommitDeniedAfterRevokeAndExpiredCert`, `TestAgentJobIntegration_RevokeBetweenLeaseAndCommit`.

### Counter CAS and underflow

**Problem:** Expire with `(pending OR leased)` plus unconditional `ADD -1` raced with lease and could leak or underflow `leasedCount`/`openCount`.

**Fix:** Expire CAS against the exact observed status (and fence when leased). Decrement only when `openCount >= 1` (and `leasedCount >= 1` if leased). Bounded retries. Integration: `TestAgentJobIntegration_PendingExpireDoesNotLeakLeasedCount`.

### Demo Lab without mandatory PKI

**Problem:** Base `--profile demo` required agent CA material.

**Fix:** Agent gRPC env lives in `docker-compose.agents.yml` + `env/demo-api-agents.env`. Base demo starts without PKI; `./agent/setup-lab.sh` prepares the overlay.

## Interview prompts

1. Why is a lease + fencing token stronger than “delete the message from the queue”?
2. How do you prove at-most-once durable observations under crash between Put and Update?
3. Why must destination policy live on the agent, not only on the server?
4. Compare mTLS leaf rotation with OIDC access-token refresh (T010 vs T011).
5. How would you port the agents table to a non-AWS store without leaking DynamoDB types into the domain?

## T012 — Advanced synthetics (typed probes, locations, sealed secrets)

T012 adds protocol and semantic checks on top of the T011 agent runtime. Private agents remain HTTP-alias executors. TCP, DNS, TLS expiry, HTTP assertions and bounded multi-step checks run on the public worker. The modules below match the implemented increment on `feat/t012-synthetics` and keep one canonical tutorial file.

### Module 1 — Typed strategies and protocol semantics

**Problem.** Operators need more than “did GET return 2xx?”. A refused TCP handshake, an NXDOMAIN, an expired leaf certificate, and an HTTP 503 are different failures. If the scheduler grows a giant `switch` over protocols, claim/lease code starts depending on dial details. If the API accepts a generic `map[string]any`, invalid fields pass silently and agents later execute nonsense.

**Decision.** `probe.Spec` is a versioned discriminated union: `http`, `tcp`, `dns`, `tls_expiry`, `http_assert`, `multi_step`. Unknown types fail `Validate`. `synthprobe.Registry` is a strategy table; each family implements `Runner`. The public worker calls `RunForOwner` so later secret resolution has owner context. Legacy monitors without a probe type still behave as HTTP GET, which keeps T005/T006 behavior for existing rows. Domain and application packages never import `net` dialers or TLS stacks; those stay in adapters.

**Java/Spring equivalent.** This is the Strategy pattern: one Spring bean per probe type, collected into a registry.

```java
public interface ProbeRunner {
  ProbeType type();
  CheckResult run(ProbeSpec spec, Duration timeout);
}

@Service
class ProbeRegistry {
  private final Map<ProbeType, ProbeRunner> runners;
  CheckResult run(ProbeSpec spec) {
    ProbeRunner runner = runners.get(spec.type());
    if (runner == null) throw new InvalidSpec("unknown type");
    return runner.run(spec, spec.timeout());
  }
}
```

A `@ConditionalOnProperty` bean is the Go `Runner`. Keep Bean Validation on the spec DTO, not inside each adapter, the same way `Spec.Validate` sits in front of `Registry.Run`.

**Alternatives.** A closed `switch` is shorter for six types, but every new protocol edits the scheduler. A plugin `map[string]any` is flexible and unsafe. Central validation plus contract tests is the chosen trade-off. Running TCP/DNS/TLS on private agents was rejected for T012 so agent protocol v1 stays HTTP-alias only (ADR-0012).

**Code.**

```go
func (r *Registry) RunForOwner(ctx context.Context, ownerID string, spec probe.Spec) (check.Result, error) {
    return r.Run(WithOwner(ctx, ownerID), spec)
}
```

TCP success means a socket accepted a handshake. It does not mean the process speaks HTTP or returned a healthy body. DNS answers describe resolution, not application availability. TLS expiry inspection must keep trust and hostname verification enabled; disabling verification to “just read NotAfter” would hide a MITM.

**Solved exercise.** Start a local TCP listener that returns HTTP 503. The TCP probe is healthy because the handshake succeeded. HTTP GET of the same port is unhealthy (`http_5xx`). DNS `A` for a name that resolves while the HTTP port is closed is still a DNS success. `TestTCPRunnerRefusedAndPolicy` covers open, refused, and policy-denied TCP. `TestHTTPAssertAndMultiStep` covers semantic HTTP. Measured result in unit tests: policy-denied loopback TCP never calls the counting dialer (`TestTCPDeniedDestinationNeverDials`).

**Interview.** EN: Why is TCP reachability not application health? Because a handshake only proves the port accepted a connection; the app can still return 503 or a business error. ES: ¿Por qué un handshake TCP no demuestra salud de aplicación? Porque solo demuestra que el puerto aceptó la conexión. EN: When would a registry beat a switch? When adapters must stay isolated from scheduling and new types should not edit claim/lease code. ES: ¿Cuándo un registro de estrategias es mejor que un switch? Cuando los adaptadores deben permanecer aislados del scheduler.

**Refs.** [net](https://pkg.go.dev/net), [crypto/tls](https://pkg.go.dev/crypto/tls), [ADR-0012](../adr/0012-advanced-synthetics.md).

### Module 2 — Semantic checks, bounded multi-step, sealed secrets

**Problem.** HTTP 200 can carry `{"status":"FAILED"}`. Multi-step login flows need sequential state without becoming a script engine. Extracted tokens are secrets-adjacent: putting them into the next URL turns user-controlled data into an SSRF destination. Secrets must never appear in jobs, logs, history, or UI.

**Decision.** HTTP assert checks status, one header equality, and a bounded JSON path. There is no unbounded regex and no executable expression. Multi-step is a state machine: max 5 steps, total deadline `min(60s, monitor timeout)`, per-step timeout capped by remaining budget, 256 KiB body, 4 KiB per extract, 16 KiB total variables. Nested timeouts are `1s .. min(monitor timeout, 60s)`; omitted nested timeouts inherit the monitor timeout. Negative or overflowing `timeoutSeconds` are rejected before duration conversion. Create and PATCH reject a nested timeout above the monitor budget. Persisted over-budget values are capped at execution so a typed probe cannot pin a scheduler worker. Cancellation and deadline expiry stop the probe and release the worker. Step URLs are static; `{{` / `}}` in a destination is rejected at domain validation and again before dial. Extracted values stay named variables for later assertions. Secret headers bind to one HTTPS origin; credential-bearing redirects and origin-changing redirects are denied. Secrets are owner-scoped AES-GCM ciphertext. APIs return opaque IDs only (`POST/GET /api/v1/secrets`). Execution fails closed if the seal, store, or owner context is missing.

**Java/Spring equivalent.** A small workflow executor with `Duration` and cancellation, not Spring Batch or a script engine:

```java
Instant deadline = start.plus(Duration.ofSeconds(60));
String secretOrigin = null;
for (Step step : spec.steps()) {
  URI dest = URI.create(step.url()); // static; reject templates
  if (step.secretId() != null) {
    String origin = httpsOrigin(dest);
    if (secretOrigin != null && !secretOrigin.equals(origin)) throw denied();
    headers.setBearer(secrets.open(owner, step.secretId()));
  }
  Response r = http.exchange(dest, min(step.timeout(), remaining(deadline)));
  assertBounded(r);
  extractAllowlisted(r);
}
```

**Alternatives.** Interpolating extracted tokens into the next URL is convenient and was the P0 bug this increment closed. Parallel steps improve throughput and change semantics; T012 keeps sequential execution so step 2 can depend on step 1. A KMS envelope is the hosted future; Demo Lab uses a local file key that is never committed.

**Code.**

```go
if strings.Contains(rawURL, "{{") || strings.Contains(rawURL, "}}") {
    return check.Result{}, probe.ErrInvalidSpec
}
origin, err := httpsOrigin(rawURL) // secrets only on one HTTPS origin
```

**Solved exercise.** Fixture `/ok` returns `{"status":"up","token":"abc"}`. Step 2 uses the static URL `/step2` and asserts JSON `ok=true`. A second case with `/step2?t={{token}}` is rejected before dial (`TestTypedProbeRejectsInterpolatedStepURL` and `TestHTTPAssertAndMultiStep`). Semantic failure: HTTP 200 with the wrong JSON field is `assert_failed` / `step_failed`, not transport success. Secret create returns metadata only; list never includes `value` (`TestSecretsAPINeverReturnsPlaintext`). Cross-owner list does not reveal another owner's secret ID.

**Interview.** EN: Why must extracted values stay out of destinations? Because an extracted string can be an attacker-controlled URL and bypass the approved destination set. ES: ¿Por qué los valores extraídos no pueden convertirse en URLs? Porque un valor extraído puede ser un destino no autorizado. EN: Transport success vs semantic success? Transport success is “the HTTP conversation completed”; semantic success is “the body/header matched the contract”. ES: ¿Cuál es la diferencia entre éxito de transporte y éxito semántico? El transporte puede devolver 200 mientras el cuerpo indica un error de negocio.

**Refs.** [context](https://pkg.go.dev/context), [net/http](https://pkg.go.dev/net/http), `specs/012-advanced-synthetics/security.md`.

### Module 3 — Locations, independent results, T011 carryovers

**Problem.** One monitor at two locations produces two observations. Averaging uptime or percentiles fabricates a fleet signal and can hide an outage in one place. Agent jobs must still snapshot binding, account queued/busy atomically, and refuse revoked commits. An unknown or offline agent is not a service failure.

**Decision.** `locations[]` is 1–5 entries: `{type:public}` and/or `{type:agent, agentId, alias}`. Duplicate location IDs are rejected. Public HTTP may mix with agent locations; non-HTTP probes stay public-only. Check IDs include location except the legacy public form `monitor:time`. Incidents use location-scoped `OPEN`/`TRACKER` keys. Summary returns `locations[]` with independent uptime and latency. When locations disagree, top-level status is `unknown` and aggregate uptime is omitted (`TestSummaryIndependentLocationsNoAverage`). Current status is resolved per currently configured location and does not depend on the selected statistics window. After reducing to one location or rebinding an agent, current status, uptime, percentiles, overview and charts ignore retained checks from locations that are no longer configured (`TestGetMonitorSummary_ReduceToOneLocationIgnoresRemoved`, `TestSummaryReduceToOneLocationIgnoresRemoved`). History may still list those labeled rows. Charts request each current location separately so samples from different locations are never joined. Incident reads include `locationId` (empty means `public`); each location chart overlays only that location’s incidents. Overview queries open incidents for currently configured locations only and, if more than one is open, returns the oldest in the existing single `openIncident` field. An incomplete location incident read stays unknown. The scheduler claims mixed monitors, runs public locations, and enqueues each agent location. Checks/day ≈ monitors × locations × 86400 / intervalSeconds.

T011 carryovers remain merge gates: remote commit authorizes against the job snapshot, not a later rebind; agent `advertisedFree` increments busy before decrementing queued; Demo Lab measures enroll, private check, reconnect, renew, revoke, and restart (`e2e/agent-lifecycle.spec.ts`). Demo Lab sets `HEIMDALL_AGENT_RENEW_THRESHOLD=0.001` so renew is observable inside CI without waiting 16 hours of a 24-hour leaf.

**Java/Spring equivalent.** Location ID is a Kafka partition key or a JPA composite identity. A `@Scheduled` worker that averaged two regions would hide an outage in one of them.

```java
record CheckId(String monitorId, String locationId, Instant scheduledAt) {}
// never: fleetUptime = average(locationUptimes)
```

**Alternatives.** A single “worst of” status is still an aggregate policy; T012 exposes each location and only collapses the badge to unknown when they disagree. Public regional probe POPs are out of scope. Mixing non-HTTP probes onto agents is out of scope.

**Code.**

```go
rec, err := check.NewRecordAt(m.ID, loc.ID(), scheduledAt, res, retention)
// Summary.Locations[i] is computed from that location's records only.
```

**Solved exercise.** 100 monitors × 3 locations × 30s interval = 864,000 checks/day. Storage and quota scale with locations; do not average p99 across locations. A public healthy check plus an agent timeout yields two independent location rows and a top-level `unknown` with null aggregate uptime. If the agent location is later removed, the remaining public summary stays healthy and the old agent rows remain in labeled history. A healthy public location plus an open agent incident must mark only the agent chart and must still appear on overview.

**Interview.** EN: Why is location part of check identity? Without it, two locations scheduled at the same instant would collide on one idempotent ID and overwrite each other. ES: ¿Por qué la ubicación forma parte de la identidad del check? Sin ella, dos ubicaciones en el mismo instante colisionarían. EN: Why must outstanding agent work use one invariant? Independent queued and busy reads can briefly undercount in-flight work and over-admit leases. ES: ¿Por qué la capacidad pendiente del agente debe ser un solo invariante? Lecturas separadas de cola y trabajo en curso pueden admitir más leases de los permitidos.

**Refs.** [sync/atomic](https://pkg.go.dev/sync/atomic), [ADR-0011](../adr/0011-private-monitoring-agents.md), [ADR-0012](../adr/0012-advanced-synthetics.md).

**Capacity carryover:** Agent `advertisedFree` transfers queued→busy by incrementing busy before decrementing queued so heartbeats never briefly undercount in-flight work.

## T013 — OpenTelemetry ingestion platform

T013 was accepted on 2026-12-28. ADR-0009 remains Heimdall's own process telemetry. Producer ingest is a separate authenticated path.

### Module 1 — OTLP gateway and collector pipeline

**Problem.** A collector listening on `4317`/`4318` without authentication would accept telemetry from anyone who can reach the port and would treat resource attributes as tenant identity. Heimdall needs a policy owner in front of storage.

**Decision.** Heimdall authenticates OTLP HTTP on loopback `127.0.0.1:4318` (`/v1/traces`, `/v1/metrics`, `/v1/logs`) and OTLP gRPC on `127.0.0.1:4317`. Config rejects a non-loopback ingest bind. HTTP authenticates the ingest credential before decode and reserves admission before expensive decode. gRPC keeps `MaxRecvMsgSize` as a transport limit, then authenticates the ingest credential and reserves admission before transforming records or applying decoded record count and other application limits. Unauthenticated gRPC ingest stores nothing and does not change a tenant quota. After authentication, OTLP/HTTP accepts `Content-Encoding` absent or `gzip`. Compressed and decompressed bodies must both stay within the payload budget. Unsupported encodings are rejected. After tenant bind, configured budgets and redaction, records go to the `TelemetryStore` port as one atomic batch with a stable batch identity. ClickHouse is used when `HEIMDALL_CLICKHOUSE_ENDPOINT` is set; otherwise the process uses the in-memory store. The Compose collector in `infrastructure/local/telemetry/collector.yaml` keeps `memory_limiter` first, a 512 MiB lab cap, batching, a 1000-item queue and a 15s retry budget, and publishes no host ports. The AC-06 comparison stack is lab evidence: unauthenticated comparison ingest stays on the Compose network and is not published on the host.

**Java/Spring equivalent.** A servlet filter that authenticates a machine token before a controller, similar to a Spring Security `OncePerRequestFilter` that never trusts a request attribute as the tenant.

```java
if (token == null || credentials.authenticate(token).isEmpty()) {
  response.sendError(401);
  return;
}
```

**Alternatives.** An unauthenticated collector is simpler and fails the trust model. HTTP-only ingest would miss SDK producers that still default to gRPC. Publishing collector host ports would create a second public face.

**Code.**

```go
ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{
    MaxPayloadBytes: cfg.TelemetryMaxPayloadBytes,
    MaxRecords:      cfg.TelemetryMaxRecords,
    RateRPS:         cfg.TelemetryRateRPS,
    Burst:           cfg.TelemetryRateBurst,
    InFlight:        cfg.TelemetryInFlight,
    Queue:           cfg.TelemetryQueue,
    Retries:         cfg.TelemetryRetries,
    RetryElapsed:    cfg.TelemetryRetryElapsed,
    MaxSeries:       cfg.TelemetryMaxSeries,
})
otlpSrv := otlpingest.NewServer(cfg.OTLPHTTPAddr, cfg.OTLPGRPCAddr, ingest)
```

**Solved exercise.** POST an OTLP JSON trace to `/v1/traces` with no `Authorization` header. `TestOTLPHTTPRejectsMissingCredentialAndStoresNothing` expects rejection and an empty store. Repeat with a valid ingest token (`TestOTLPHTTPAcceptsAuthenticatedTrace`). Send the same trace gzip-compressed with a valid token (`TestOTLPHTTPAcceptsAuthenticatedGzipTrace`). Unauthenticated gzip still returns unauthorized. gRPC coverage includes `TestOTLPGRPCAcceptsAuthenticatedTraceAndRejectsMissingCredential`, `TestOTLPGRPCRejectsMissingInvalidAndRevokedCredentialsAndStoresNothing`, `TestOTLPGRPCUnauthenticatedRecordOverflowReturnsUnauthorizedAndLeavesQuota` and `TestOTLPGRPCTwoOwnersWithCheckoutStayIsolated`. An unauthenticated gRPC export above the decoded record limit returns unauthorized, not a record-limit error.

**Interview.** EN: Why is Heimdall the ingest face instead of the collector? The collector can batch and export; it does not own credential authentication or tenant binding. ES: ¿Por qué Heimdall es la cara de ingesta y no el collector? El collector puede agrupar y exportar; no autentica credenciales ni fija el tenant.

**Refs.** [OTLP](https://opentelemetry.io/docs/specs/otlp/), [Collector architecture](https://opentelemetry.io/docs/collector/architecture/), [ADR-0013](../adr/0013-telemetry-ingestion.md).

### Module 2 — Tenant boundaries and credential lifecycle

**Problem.** Two owners can emit `service.name=checkout`. A payload or header that names another owner must not move the record. Query must stay independent of the ingest token.

**Decision.** Tenant is the existing `ownerId`. Ingest tokens are 32 random bytes, stored as SHA-256, shown once, rotatable with a 5-minute overlap, and revocable immediately. `BindOwner` derives the tenant from the credential. Spoofed `heimdall.owner_id`, `tenant.id`, `ownerId` or `X-Heimdall-Owner-Id` is rejected. Query uses OIDC membership or the loopback owner stub. An ingest Bearer token cannot query. Operators and admins manage credentials; viewers may query. Cross-owner reads return not found.

**Java/Spring equivalent.** Machine credentials in a dedicated table, hashed like a password encoder, plus `@PreAuthorize` on the query API that uses the user session rather than the producer token.

```java
String owner = credentials.authenticate(bearer).ownerId();
if (claimedOwner != null && !claimedOwner.equals(owner)) throw denied();
```

**Alternatives.** Reusing console JWTs for a Java agent mixes browser lifetime with producer lifetime. Trusting resource attributes is the AC-01 spoof. T011 mTLS identifies agents, not arbitrary application producers.

**Code.**

```go
owner, err := telemetry.BindOwner(cred.OwnerID, rec.Attributes)
rec.OwnerID = owner
```

**Solved exercise.** Issue credentials for `owner-a` and `owner-b`, ingest `checkout` spans for both, then query each owner. `TestTwoOwnersWithCheckoutStayIsolated` also posts a spoofed owner attribute and a spoofed `X-Heimdall-Owner-Id` header and expects 403 with nothing stored for the other owner. `TestTelemetryQueryRejectsIngestCredentialAndForeignOwner` proves the ingest token cannot read a trace in loopback mode and that `owner-b` receives not found. `TestTelemetryQueryOIDCRejectsIngestCredentialAndAllowsMember` presents the ingest token as the OIDC query Bearer and expects unauthorized, then queries with a valid member token. `TestTelemetryOIDCViewerCanQueryAndCannotManageCredentials` lets an OIDC viewer read that owner's trace and signals, and forbids credential create, list, rotate and revoke.

**Interview.** EN: Why hash ingest tokens? A stolen database row must not yield a usable producer secret. ES: ¿Por qué se hashean los tokens de ingesta? Una fila robada no debe entregar un secreto usable. EN: Why keep query on membership? A leaked ingest token must not become a read credential. ES: ¿Por qué la consulta sigue en membership? Un token de ingesta filtrado no debe convertirse en credencial de lectura.

**Refs.** [ADR-0006](../adr/0006-rbac-tenant-isolation.md), [ADR-0013](../adr/0013-telemetry-ingestion.md).

### Module 3 — Cardinality, batching and backpressure

**Problem.** Telemetry can exhaust memory with large bodies, high series counts or unbounded retries. User IDs and raw URLs explode metric cardinality.

**Decision.** Local defaults: 4 MiB payload compressed and decompressed, 10,000 decoded records, 50 rps / burst 100, 32 in-flight requests, queue 1000, 3 retries / 15s, 10,000 series per owner, span retrieval cap 1,000. `main` loads those budgets from configuration and applies them to the ingest use case and OTLP adapters. HTTP authenticates before decode, reserves admission, then rejects an oversized or gzip-expanded body. gRPC keeps the transport receive-size limit, then authenticates and reserves admission before transforming records or applying the decoded record limit. An authenticated gRPC request that exceeds that limit is rejected and counted. Store-write retries share one elapsed deadline, and no attempt starts after that deadline. Cancellation and the deadline reach the store call. One ingest request is written with `WriteBatch` under a stable batch identity; retries of that request are idempotent. After an ambiguous store outcome, ingest reconciles by batch identity before another write. If reconciliation confirms the batch is stored, ingest succeeds without duplicating rows. A failed request that the store confirms is absent stores none of that request. If the store cannot be reached for reconciliation, ingest fails closed and does not claim that nothing was stored. Forbidden metric labels include `user_id`, `url` and owner IDs. Series identity is a SHA-256 digest of length-prefixed service, metric name and sorted label key/value pairs, so distinct label sets cannot share a budget key. ClickHouse writes send an insert deduplication token from `ownerId` and the batch identity. After the complete batch is validated, ingest reserves new series so committed plus reserved series cannot exceed `MaxSeries`. The reservation is committed only after successful persistence. Validation failure, storage failure, exhausted retries or cancellation roll the reservation back. Rollback never removes a previously committed series. Repeating an already committed series does not consume additional capacity. Concurrent requests cannot exceed `MaxSeries`. Metric records keep datapoint values, timestamps and redacted labels. The OTLP HTTP write timeout is at least the configured retry elapsed budget and remains finite. Overload counters record accepted, rejected, retried and dropped work. Cancellation releases the in-flight slot. T013 stores accepted records after policy; it does not sample. These numbers are lab defaults, not measured production capacity. AC-01 through AC-06 remain mandatory.

**Java/Spring equivalent.** A bounded `ThreadPoolExecutor` plus a Resilience4j rate limiter. An unbounded `LinkedBlockingQueue` is the failure mode this module avoids.

```java
if (payload.length > 4 * 1024 * 1024) throw new PayloadTooLarge();
if (!rateLimiter.tryAcquire(owner)) throw new Denied();
```

**Alternatives.** Collector HTTP default 20 MiB is larger than the 4 MiB lab cap. Collector retry default 300s would hide overload; T013 keeps 15s. Unlimited queues are out of scope.

**Code.**

```go
if len(records) > uc.limits.MaxRecords {
    uc.addRejected()
    return telemetry.ErrInvalid
}
```

**Solved exercise.** POST invalid JSON with no credential and confirm `TestOTLPHTTPUnauthenticatedInvalidJSONReturnsUnauthorized`. Submit a body larger than 4 MiB and confirm `TestOTLPHTTPRejectsOversizedPayloadBeforeStorage`. Submit authenticated gzip whose decompressed size exceeds the budget and confirm `TestOTLPHTTPRejectsGzipDecompressedOversizeBeforeStorage`. Lower the configured payload or record limit and confirm `TestOTLPHTTPEnforcesConfiguredPayloadAndRecordLimits`. Export an unauthenticated gRPC batch above the record limit and confirm `TestOTLPGRPCUnauthenticatedRecordOverflowReturnsUnauthorizedAndLeavesQuota`. Export an authenticated gRPC batch above the record limit and confirm `TestOTLPGRPCAuthenticatedRecordOverflowRejectedAfterCredentialCheck`. Drive a burst-1 limiter and a flaky store; `TestTelemetryIngestAccountsOverloadAndRetries` expects accepted, rejected and retried counts. Fail a later record of one request; `TestTelemetryIngestFailedLaterRecordStoresNothing` expects an empty store. Fill the in-flight slot; `TestTelemetryIngestOverloadIncrementsDropped` expects a non-zero dropped counter. Cancel an in-flight write; `TestTelemetryIngestCancellationReleasesInFlight` expects the next ingest to succeed. `TestOTLPHTTPWriteTimeoutMatchesRetryElapsedBudget` expects the OTLP HTTP write timeout to be at least the configured retry elapsed budget and finite. Submit a mixed batch with one valid series and a forbidden label; `TestTelemetryIngestRejectedMixedBatchDoesNotConsumeSeriesBudget` expects the rejected request not to consume `MaxSeries`. Fail persistence after a reservation; `TestTelemetryIngestFailedPersistenceReleasesReservedSeries` expects a later distinct series to succeed. Drive two concurrent distinct series with `MaxSeries=1`; `TestTelemetryIngestConcurrentRequestsCannotExceedMaxSeries` expects exactly one stored series. Repeat a committed series; `TestTelemetryIngestRepeatedExistingSeriesDoNotConsumeCapacity` expects the repeat to succeed without freeing capacity for a new series.

**Interview.** EN: Why reject oversized payloads before decode? Decode is the expensive step that an attacker can force with a large body. ES: ¿Por qué rechazar payloads grandes antes de decodificar? Decodificar es el paso caro que un cuerpo grande puede forzar. EN: Why cap series per owner? One tenant must not exhaust memory with high-cardinality labels. ES: ¿Por qué limitar series por owner? Un tenant no debe agotar memoria con etiquetas de alta cardinalidad.

**Refs.** [ADR-0009](../adr/0009-opentelemetry.md) forbidden labels, [ADR-0013](../adr/0013-telemetry-ingestion.md).

### Module 4 — Storage design and retention

**Problem.** Metrics, traces and logs need owner-scoped reads and a deletion policy. DynamoDB remains the control plane and is the wrong hot path for telemetry.

**Decision.** ADR-0014 selects ClickHouse behind `TelemetryStore`. The live write path is the Heimdall gateway, not the collector. Every write and read includes `ownerId`. One ingest request is stored with `WriteBatch`. The additive table is `heimdall.telemetry_records`. Trace retrieval streams the ClickHouse response up to the 1,000-span cap; the 4 MiB ingest payload budget is not a query-response cap. Retention defaults to 7 days and is capped at 30. ClickHouse TTL follows the configured window, including values above 7 days. The retention poller starts even when the check scheduler is disabled. In-window records stay queryable. Control-plane monitors, checks and incidents stay in DynamoDB. Sensitive attributes are removed before persistence.

**Java/Spring equivalent.** A repository method that always takes `ownerId`, like a Spring Data query `findByOwnerIdAndTraceId`. A scheduled expiry job is `@Scheduled` plus a retention window, not a table scan in the controller.

```java
traceRepository.findByOwnerIdAndTraceId(ownerId, traceId);
```

**Alternatives.** Prometheus + Tempo + Loki was measured and rejected as the T013 store because it needs three services and Tempo/Loki are AGPL-3.0-only. DynamoDB telemetry items were rejected for access-pattern mismatch.

**Code.**

```go
got, err := store.GetTrace(ctx, ownerID, traceID, spanLimit)
removed, err := store.Expire(ctx, ownerID, cutoff)
```

**Solved exercise.** Write records on both sides of a 2-second fixture window. `TestClickHouseExpireRemovesOldRecordsAndKeepsInWindow` expects the old trace to disappear and the in-window trace to remain. Set retention to 14 days and confirm `TestClickHouseTTLMatchesConfiguredRetentionWindow`. Store a trace whose serialized ClickHouse response exceeds 4 MiB; `TestClickHouseGetTraceReturnsSpansWhenSerializedResponseExceedsIngestBudget` expects the owning operator to retrieve the spans up to the cap, and a foreign owner to receive not found. Ingest a span with `password` and `authorization` attributes; `TestTelemetryIngestRedactsSensitiveAttributesBeforeStore` expects those keys absent from storage. Owner `GET /signals` returns metric datapoint values `1.5` and `9.25`, timestamps, `http.route` labels and the same `traceId`. A foreign owner listing signals for another owner's trace receives not found (`TestTelemetryQueryReturnsOwnerTraceAndCorrelatedSignals`).

**Interview.** EN: Why keep DynamoDB off the telemetry hot path? Control-plane items and high-volume spans have different access patterns. ES: ¿Por qué DynamoDB no es el hot path de telemetría? Los ítems de control y los spans de alto volumen tienen patrones de acceso distintos. EN: Why redact before persistence? Query and logs must not reintroduce a secret that already landed in storage. ES: ¿Por qué redactar antes de persistir? La consulta y los logs no deben reintroducir un secreto que ya se guardó.

**Refs.** [ADR-0014](../adr/0014-telemetry-storage.md), [t013-ac-evidence.md](../operations/t013-ac-evidence.md).

### Module 5 — Operational benchmarks and Java producer proof

**Problem.** Storage must be chosen with measured local evidence, and T014 needs a basic owner-scoped trace retrieval path rather than an APM UI.

**Decision.** AC-06 ran the same 240-record synthetic workload against ClickHouse and Prometheus+Tempo+Loki. ClickHouse ingested faster on the original selection run; the Prometheus stack queried faster and used less disk. Licenses and the one-store footprint selected ClickHouse. Later AC-06 re-runs keep ingest on the Compose network after comparison ports were unpublished. AC-04 runs a local Java agent 2.34.0 producer that emits correlated metrics, spans and logs. The owning operator retrieves the trace, then `GET /signals` returns `http.server.duration` with its value, timestamp and `http.route` label together with `checkout ok`; another owner receives not found on the trace and signals queries.

**Java/Spring equivalent.** `-javaagent:opentelemetry-javaagent.jar` plus `OTEL_EXPORTER_OTLP_ENDPOINT` and `OTEL_EXPORTER_OTLP_HEADERS=Authorization=Bearer …`. The producer uses `GlobalOpenTelemetry` from the agent.

```java
Span span = GlobalOpenTelemetry.getTracer("heimdall.demo").spanBuilder("GET /checkout").startSpan();
```

**Alternatives.** Choosing ClickHouse without the comparison would violate AC-06. A final APM UI is T014.

**Code.**

```text
HEIMDALL_RUN_JAVA_PRODUCER=1 go test ./internal/adapters/inbound/http -count=1 -run TestJavaProducerTraceRetrieval -v
HEIMDALL_RUN_TELEMETRY_COMPARE=1 go test ./internal/telemetrycompare -count=1 -v
```

**Solved exercise.** Run the Java producer fixture with ClickHouse on `127.0.0.1:18123`. `TestJavaProducerTraceRetrieval` expects owner query 200, foreign owner 404, and owner `GET /signals` to return the metric `http.server.duration` with value, timestamp and `http.route=/checkout` plus the log `checkout ok`. A foreign owner `GET /signals` receives not found. Re-run the comparison harness only with `HEIMDALL_RUN_TELEMETRY_COMPARE=1`. The harness posts to Compose-network ingest endpoints and asserts that host ports `4317`, `4318`, `14317`, `14318`, `19092` and `13100` refuse unauthenticated comparison ingest. Record the printed ingest, query, disk and memory lines.

**Interview.** EN: Why measure both stores before freezing the adapter? License preference is not a substitute for ingest, query, disk and retention evidence. ES: ¿Por qué medir ambos almacenes antes de fijar el adaptador? La preferencia de licencia no sustituye la evidencia de ingesta, consulta, disco y retención.

**Refs.** [Issue #26](https://github.com/joseernestoRH/heimdall/issues/26), [research.md](../../specs/013-start-discovery-planning-heimdall/research.md), [ADR-0014](../adr/0014-telemetry-storage.md).

## T014 — Application Performance Monitoring

T014 was accepted and merged via [PR #41](https://github.com/joseernestoRH/heimdall/pull/41) on 2026-12-29. Decisions are in [ADR-0015](../adr/0015-apm-read-model.md), evidence in [t014-ac-evidence.md](../operations/t014-ac-evidence.md).

### Module 1 — RED from histograms

**Problem.** Traces can be sampled, so counting spans gives wrong rates. Percentiles cannot be recovered from a sum, and averaging percentiles of instances is wrong.

**Decision.** Request rate, error ratio and percentiles come from server duration histograms. Compatible bucket counts are added first and the percentile is interpolated once. Cumulative streams are turned into increments, and any doubt lowers the figure or marks it unknown.

**Java/Spring equivalent.** Micrometer's `publishPercentileHistogram` plus `histogram_quantile(0.95, sum by (le) (...))` in Prometheus.

**Interview.** EN: Why can you add buckets but not percentiles? Buckets are counts, which are additive; a percentile is a position in one distribution. ES: ¿Por qué se pueden sumar buckets y no percentiles? Los buckets son conteos y se pueden sumar; un percentil es una posición dentro de una sola distribución.

### Module 2 — Exceptions, databases and runtime

**Problem.** Exception messages and SQL often carry passwords and personal data, and a runtime metric means little without knowing whether it is a total or an interval.

**Decision.** Ingest sanitizes before storage: statements lose literals, messages keep one redacted line or nothing, and stacks keep only frame lines. It is best effort and says so. Views group stored spans by type and message or by statement. Runtime values are shown as reported and labelled.

**Alternatives.** Sanitizing at query time would keep secrets on disk. Storing raw stacks would keep cause messages.

**Solved exercise.** Run `./infrastructure/local/demo/apm-demo.sh`. The Java service throws `synthetic card 4111111111111111 declined for 'synthetic-customer'`; Heimdall shows `synthetic card ? declined for ?`, the stack frames and the trace.

**Interview.** EN: Why is a sanitizer an allowlist for stacks? Unknown lines can hold anything, so only recognized frames are kept. ES: ¿Por qué el saneado de pilas es una lista permitida? Una línea desconocida puede contener cualquier dato, así que solo se conservan los frames reconocidos.

## T015 — Infrastructure and Kubernetes Monitoring

T015 was accepted and merged via [PR #42](https://github.com/joseernestoRH/heimdall/pull/42) on 2026-12-29. Decisions are in [ADR-0016](../adr/0016-infrastructure-monitoring.md), evidence in [t015-ac-evidence.md](../operations/t015-ac-evidence.md).

### Module 1 — Identity and rates

**Problem.** Pods are replaced and containers restart. A counter that starts again from zero looks like a huge negative rate, and an identity tied to one incarnation loses the history.

**Decision.** A pod is identified by cluster, namespace and name; its uid marks an instance. CPU usage is the rate of a counter. A new start time is a restart, and a drop without one is an unknown interval. Each increase is shared among chart steps in proportion to overlap. A value older than 5 minutes is stale, and a missing limit is unknown.

**Java/Spring equivalent.** `rate(container_cpu_usage_seconds_total[5m])` in Prometheus, with `kube_pod_owner` joining pods to workloads.

**Interview.** EN: Why is a group limit unknown when one container has none? Summing the others would understate the limit and overstate utilization. ES: ¿Por qué el límite de un grupo es desconocido si un contenedor no tiene? Sumar los demás subestimaría el límite y exageraría la utilización.

### Module 2 — Collection and the console

**Problem.** Cluster metrics are usually gathered with broad permissions, and a dashboard that draws missing data as 0 hides outages.

**Decision.** External OpenTelemetry collectors do the collection and normalize kube-state-metrics into one catalog. The default manifest reads the workloads of one namespace; per-node usage is optional. The console validates every response, names unknown and stale values with their reason and age, breaks chart lines at gaps and marks restarts and instance changes. Each query is cached per owner, filter and window.

**Alternatives.** A Kubernetes client inside Heimdall would make the cluster a dependency. The `docker_stats` receiver would need the Docker socket in the demo.

**Solved exercise.** Run `./infrastructure/local/demo/infra-demo.sh` and open `/infrastructure`. `burner` uses about 0.5 of its 0.5 cores, `cache` shows usage with an unknown limit, `db-0` has a restart marker and `legacy` is stale with its last value and age.

**Interview.** EN: Why not interpolate across a gap in a chart? The line would claim measurements that were never received. ES: ¿Por qué no interpolar un hueco en una gráfica? La línea afirmaría mediciones que nunca se recibieron.

## T016 — Distributed tracing and service maps

T016 was accepted and merged via [PR #45](https://github.com/joseernestoRH/heimdall/pull/45) (`85a21b8`). [Issue #29](https://github.com/joseernestoRH/heimdall/issues/29) is closed. Decisions are in [ADR-0017](../adr/0017-distributed-tracing.md). Evidence is in [t016-ac-evidence.md](../operations/t016-ac-evidence.md).

### Module 1 — Hierarchy from stored parents

**Problem.** A trace is a set of spans. Drawing every span at depth 0, or inventing a parent from a name, hides missing data and clock skew.

**Decision.** Parents resolve only inside the same owner and trace id. Missing parents, duplicate ids, cycles, several roots and clock skew are labelled. Duration stays the span's own end minus start and is never negative. Search lists at most 50 traces. Detail keeps the existing first 1,000 spans and adds hierarchy fields.

**Java/Spring equivalent.** `traceparent` on an outbound `HttpClient` call, then rebuilding the tree from stored `parentSpanId` values rather than from log lines.

**Solved exercise.** Start the unified lab. Search traces, open one result that lists two services, and confirm the waterfall names both `apm-java` and `apm-go` with a parent-child link. The Go producer registers the W3C propagator; without it the inbound `traceparent` is ignored.

**Interview.** EN: Why not invent a parent from `peer.service`? That name can be absent or wrong, and a missing parent is evidence. ES: ¿Por qué no inventar un padre a partir de `peer.service`? Ese nombre puede faltar o ser incorrecto, y un padre ausente es evidencia.

### Module 2 — Map from observed calls

**Problem.** A service map drawn from hostnames or peer attributes shows dependencies that no stored span recorded.

**Decision.** A node is an observed service identity. An edge exists only when a stored child names a stored parent of another service in the same trace. A paired client and server span counts once. Coverage stays `unknown`. The console map is at `/apm/map`. An incidents link is labelled as navigation.

**Interview.** EN: Why can a paired client and server span count as one edge? Both spans describe the same call. ES: ¿Por qué un span cliente y uno servidor emparejados cuentan como una sola arista? Ambos describen la misma llamada.

## Unified local Demo Lab (cross-cutting)

[Issue #43](https://github.com/joseernestoRH/heimdall/issues/43) has no T-number. Commands are in the [lab guide](../operations/demo-lab.md#unified-lab) and evidence in [unified-lab-ac-evidence.md](../operations/unified-lab-ac-evidence.md).

**Problem.** Each module had its own demo, with its own API, sign-in and data. Faults in shared sign-in, startup order or persistence stayed hidden.

**Decision.** One Compose overlay and one launcher add ClickHouse, an agent and the existing producers to the Demo Lab. The launcher waits for application readiness: a healthy API is not enough until the seed has finished and every module returns data. Producers use a revocable ingest credential and people use OIDC; the server binds both to an owner.

**Java/Spring equivalent.** A Spring profile that composes existing beans. Testcontainers tests stay for components, and a shared stack covers integration.

**Exercise.** Run `lab.sh reset --yes` and `lab.sh start`. Sign in as alice, set `payment` to `unavailable` with the fault injection command, and inspect APM and infrastructure. Sign in as bob and confirm that none of it is visible. Run `lab.sh stop` and `lab.sh start`: history is still there. `lab.sh reset --yes` removes it.

**Interview.** EN: Why keep the focused demos? They start faster and isolate one component, while the shared lab finds integration faults. ES: ¿Por qué conservar las demos independientes? Arrancan más rápido y aíslan un componente, mientras que el laboratorio compartido encuentra fallos de integración.

## T017 — Centralized log management

T017 is in progress on `feat/t017-logs` and is **not accepted**. Decisions are in [ADR-0018](../adr/0018-centralized-logs.md). Evidence is in [t017-ac-evidence.md](../operations/t017-ac-evidence.md).

### Module 1 — Redact, then store severity

**Problem.** Logs often carry credentials. A query-time redaction already persisted the secret. Severity cannot be invented from body text.

**Decision.** Keep T013 OTLP ingest. Copy severity onto additive columns. Drop the existing sensitive attribute keys. Replace approved body and attribute-value fixtures with `[redacted]` before the store write. Historical rows stay readable and are not rewritten.

**Java/Spring equivalent.** An OTLP log record with `severityText` and a body that never prints a password.

**Solved exercise.** Send a log whose body contains `password=hunter2` over `/v1/logs`. The stored body is `password=[redacted]`.

**Interview.** EN: Why redact before persistence? A later query cannot unwrite a stored secret. ES: ¿Por qué redactar antes de persistir? Una consulta posterior no puede deshacer un secreto ya guardado.

### Module 2 — Bounded search and evidence-based correlation

**Problem.** An unbounded log search or a guessed incident cause is not evidence.

**Decision.** `GET /api/v1/logs` searches one owner window with optional service, environment, severity, trace, span and a substring. Pages hold at most 50 logs. A scan over 500,000 log rows is refused. A foreign trace id is the same 404 as a missing one. A shared service name does not correlate a log to an incident. The console keeps the issued `from`/`to` while paging, and it starts on the first page again when the window or the owner changes, because the cursor is bound to that owner, window and filters. A later correlated logs URL applies that URL as the search, including empty leftover service, environment, severity and text filters.

**Solved exercise.** Open Logs, find a Java-to-Go log, open its trace, then open the logs of that trace. Confirm owner-b cannot read those logs.

**Interview.** EN: Why is the text filter a substring? The issue forbids an arbitrary query language. ES: ¿Por qué el filtro de texto es una subcadena? El issue prohíbe un lenguaje de consulta arbitrario.

## Planned topics (T018–T021) — not implemented

| Task | Planned theme (mark as planned until authorized) |
| --- | --- |
| T018 | SLO / SLA / error budgets — **planned** |
| T019 | Browser / RUM — **planned** |
| T020 | (see roadmap) — **planned** |
| T021 | (see roadmap) — **planned** |

See [`docs/roadmap.md`](../roadmap.md) and [`docs/governance/ordered-backlog.md`](../governance/ordered-backlog.md). Do not implement later tasks in a T017 branch.

## Code examples (T011)

```go
// Bound lease/commit to owner+agent (domain).
if !job.BoundTo(principal) {
    return agent.ErrDenied
}

// Probe timeout cannot exceed remaining lease.
timeout := min(job.Timeout, time.Until(job.Deadline))
```

```text
# Demo without agents
docker compose --profile demo up -d --build

# Agents overlay (after setup-lab.sh)
docker compose -f docker-compose.yml -f docker-compose.agents.yml \
  --profile demo --profile agents up -d --build
```
