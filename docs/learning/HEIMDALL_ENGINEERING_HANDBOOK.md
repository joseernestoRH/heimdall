# Heimdall Engineering Handbook

Navigable index of engineering lessons from T001–T011 (accepted or in review) and **planned** topics for T012–T021. Prefer linking existing tutorials over copying them. No customer/cloud deployment content.

## Index (T001–T011)

| Task | Theme | Primary material |
| --- | --- | --- |
| T001 | Hexagonal Go foundation | Issue [#2](https://github.com/joseernestoRH/heimdall/issues/2); ports in `backend/internal/application/ports` |
| T002 | SSRF / probe security | [`docs/security/ssrf-threat-model.md`](../security/ssrf-threat-model.md); `specs/002-probe-security/` |
| T003 | DynamoDB monitor adapter | ADR/data model [`docs/architecture/dynamodb-data-model.md`](../architecture/dynamodb-data-model.md) |
| T004 | Monitor CRUD REST | OpenAPI [`docs/api/openapi.yaml`](../api/openapi.yaml) |
| T005 | Hardened HTTP probe | T002 + `internal/adapters/outbound/httpprobe` |
| T006 | Scheduler / workers | `internal/adapters/inbound/scheduler` |
| T007 | Status / history | `domain/check`, check cursors |
| T008 | Incidents / webhooks | incident state machine + outbox |
| T009 | Operations console | Next.js console features |
| T010 | Production readiness | [`docs/operations/t010-learning-modules.md`](../operations/t010-learning-modules.md) |
| T011 | Private monitoring agents | [`docs/operations/t011-learning-modules.md`](../operations/t011-learning-modules.md); ADR-0011 |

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

**Problem:** Single HTTP GET cannot express TCP/DNS/TLS expiry, assertions, or bounded multi-step API flows, and multi-location results must stay independent.

**Decisions (ADR-0012):** Versioned probe types on the public worker; private agents stay HTTP-alias only for T012; jobs snapshot binding; secrets are owner-scoped sealed ciphertext with opaque IDs; `locations[]` 1–5 with check IDs that include location (public keeps legacy ID form).

**Capacity carryover:** Agent `advertisedFree` transfers queued→busy by incrementing busy before decrementing queued so heartbeats never briefly undercount in-flight work.

**Exercise:** `synthprobe` package tests; `TestCommitSucceedsAfterMonitorRebindSnapshot`; `TestQueuedBusyTransferNeverUnderCountsInFlight`.

## Planned topics (T013–T021) — not implemented

| Task | Planned theme (mark as planned until authorized) |
| --- | --- |
| T013 | OpenTelemetry ingestion platform — **planned** |
| T014 | APM — **planned** |
| T015 | Infrastructure / Kubernetes monitoring — **planned** |
| T016 | Distributed tracing / service maps — **planned** |
| T017 | Centralized log management — **planned** |
| T018 | SLO / SLA / error budgets — **planned** |
| T019 | Browser / RUM — **planned** |
| T020 | (see roadmap) — **planned** |
| T021 | (see roadmap) — **planned** |

See [`docs/roadmap.md`](../roadmap.md) and [`docs/governance/ordered-backlog.md`](../governance/ordered-backlog.md). Do not implement later tasks in a T012 PR.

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
