# T011 — Private agent engineering lab

These are design limits and exercises, **not measurements**. Run only in the isolated synthetic lab. The MVP was accepted locally and the documentation sync was merged in [PR #35](https://github.com/joseernestoRH/heimdall/pull/35). No cloud or customer use is authorized.

## Operational budgets

- Enrollment: 1 use, 10 min. Agent leaf: 24 h, renew at 66%, at most 5 min overlap. One effective stream per agent, 100 streams per server. Heartbeat every 15 s; degraded at 30 s, offline at 60 s. Backoff from 1 to 30 s with jitter. gRPC message limit 64 KiB.
- 10 agents/owner, existing shared monitor quota, 100 local aliases/agent, 64 characters/alias. Four concurrent checks, 32 pending jobs and 32 unacknowledged results per agent. One live job per monitor, zero HTTP retries after handoff. Interval ≥30 s, timeout 1–60 s ≤ interval, lease timeout + 15 s. At most 256 KiB read, zero redirects. Terminal jobs retained for 7 days with eventual TTL cleanup.
- Agent container request 50m CPU/64 MiB, limit 250m/128 MiB, shutdown ≤30 s. Nominal goal: 10 agents/100 monitors over 15 min, p95 ACK <500 ms, recovery p95 <35 s after connectivity returns. Exercise 100 sessions, 50 reconnects, overflow and 1,000 replays. Require zero duplicate durable results, tenant leaks or denied dials. Record hardware, build, commands, sample count, RSS and CPU. Do not extrapolate to staging.

## 1. Hexagonal boundaries

The scheduler decides *when*, a domain rule decides *who*, and an adapter decides *how*. As with a Spring constructor-injected interface, inject a clock and an issuer. Replace both in a unit test; no domain test should start TLS or DynamoDB. A single combined handler would couple all three decisions. [Go interfaces](https://go.dev/tour/methods/9)

## 2. Protocol

Compare periodic polling with an outbound bidirectional gRPC stream. A stream avoids inbound agent ports but is not a durable queue. Keep generated messages at the edge, like grpc-java stubs. Disconnect after commit but before ACK, reconnect and repeat just the result. Verify one history row. [gRPC Go](https://grpc.io/docs/languages/go/)

## 3. Identity

TLS authenticates the enrollment server. A one-use authorization binds a locally generated key to an agent. Later mTLS authenticates both peers, analogous to JSSE SSLContext with a client key. Unlike a permanent bearer credential, the leaf expires; revocation must also stop a live stream. Rotate during a job and revoke before a second job. [Go TLS](https://pkg.go.dev/crypto/tls)

## 4. Liveness

Like ScheduledExecutorService, a Go ticker schedules work but does not prove progress. Use server receipt time, not agent time. Advance a fake clock through 15, 30 and 60 seconds. Contrast a stale heartbeat with a real HTTP failure: only the latter should change service health. [Go time](https://pkg.go.dev/time)

## 5. Leases

A deadline limits authority in time; a fencing token distinguishes assignments. Compare a conditional transaction to JPA optimistic locking: a stale writer cannot win by arriving last. Commit the job and observation together. Race expiry against a result and check there is one terminal outcome. Do not repeat an HTTP request to recover an ACK. [DynamoDB transactions](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/transactions.html)

## 6. Local policy

A local alias is a capability, not an arbitrary server-provided URL. Unlike a global network exception, it limits each check to an operator-approved endpoint. Think of an immutable Spring configuration bean and a constrained HTTP transport. Use a counting fake dialer to verify rejection before connect, and ensure a redirect cannot cause a second request. [Go HTTP](https://pkg.go.dev/net/http)

## 7. Console

Scope caches to the verified owner and enforce permissions on the server, as with Spring Security method authorization. Hidden buttons alone are not access control. Change owners, then attempt an administrative mutation as operator. Verify no stale data and no mutation. Never record enrollment material in screenshots. [Next.js authentication](https://nextjs.org/docs/app/guides/authentication)

## 8. OCI portability

Externalize configuration and state as for a containerized Spring Boot service. Test an arbitrary non-root UID with a read-only root, local writable identity volume and no exposed ports. Restart to check identity continuity. No cluster SDK or privileged host access is needed. [Security context](https://kubernetes.io/docs/tasks/configure-pod-container/security-context/)

## 9. Backpressure

Bound queues and workers as with a ThreadPoolExecutor backed by an ArrayBlockingQueue. Saturate one agent while another remains responsive. Record peak depth, goroutines, RSS and p95; an unbounded queue masks overload until memory runs out. [Go pipelines](https://go.dev/blog/pipelines)

## 10. Integration evidence

Combine deterministic clocks with local gRPC, DynamoDB Local and browser tests, analogous to JUnit + Testcontainers. Verify independent owners, rotation, restart, missing observations and replay. Compare stored observations with the console instead of seeding fabricated results. [Testcontainers](https://golang.testcontainers.org/) · [Playwright](https://playwright.dev/docs/intro)
