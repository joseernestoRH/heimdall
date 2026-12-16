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

### Backpressure

**Problem:** Full unacked-result buffers could block reconnect forever.

**Fix:** `Pending.Add` times out with `ErrPendingFull`; `TryAdd` for reconnect paths. Outbound probe timeout is `min(configured, remaining lease)`.

**Refs:** [gRPC Go](https://grpc.io/docs/languages/go/), [Go context](https://pkg.go.dev/context)

### Demo Lab without mandatory PKI

**Problem:** Base `--profile demo` required agent CA material.

**Fix:** Agent gRPC env lives in `docker-compose.agents.yml` + `env/demo-api-agents.env`. Base demo starts without PKI; `./agent/setup-lab.sh` prepares the overlay.

## Interview prompts

1. Why is a lease + fencing token stronger than “delete the message from the queue”?
2. How do you prove at-most-once durable observations under crash between Put and Update?
3. Why must destination policy live on the agent, not only on the server?
4. Compare mTLS leaf rotation with OIDC access-token refresh (T010 vs T011).
5. How would you port the agents table to a non-AWS store without leaking DynamoDB types into the domain?

## Planned topics (T012–T021) — not implemented

| Task | Planned theme (mark as planned until authorized) |
| --- | --- |
| T012 | Advanced synthetic monitoring (multi-step, assertions) — **planned** |
| T013 | OpenTelemetry ingestion platform — **planned** |
| T014 | APM — **planned** |
| T015 | Infrastructure / Kubernetes monitoring — **planned** |
| T016 | Distributed tracing / service maps — **planned** |
| T017 | Centralized log management — **planned** |
| T018 | SLO / SLA / error budgets — **planned** |
| T019 | Browser / RUM — **planned** |
| T020 | (see roadmap) — **planned** |
| T021 | (see roadmap) — **planned** |

See [`docs/roadmap.md`](../roadmap.md) and [`docs/governance/ordered-backlog.md`](../governance/ordered-backlog.md). Do not implement these in T011 PRs.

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
