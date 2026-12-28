# DynamoDB access patterns

**Status:** Monitors table (T003) plus due GSI and checks table (T006) are implemented against DynamoDB Local; T007 adds history/summary range queries on the checks table. T008 implements incidents + alert outbox tables (atomic transition + delivery GSI). T009 adds sparse owner GSIs on incidents for console reads. T013 adds an additive ingest-credential table. Existing control-plane tables are not migrated. Telemetry records live in ClickHouse, not DynamoDB ([ADR-0014](../adr/0014-telemetry-storage.md)).

Avoid porting SQL tables blindly: DynamoDB keys must be selected from known read/write patterns.

## Access patterns

| Access | Proposed operation |
| --- | --- |
| Fetch a monitor | `GetItem` by `monitorId` (**strongly consistent**) |
| List monitors for an owner | Query `ownerId-createdAt-index` (GSI), paginated (eventually consistent) |
| List recent checks for one monitor | Query by `monitorId`, sort key `scheduledAt#checkId` descending, limit 50 (max 100) |
| Query checks in a time window | Same monitor partition with sort key `BETWEEN` (T007 history + summary) |
| Read incident history for a monitor | Query incident partition by monitor ID, descending timestamp |
| Find notifications eligible for retry | Query `deliveryState-nextAttemptAt-index` (sparse GSI), bounded page |
| Find due monitors | Query a dedicated due bucket index or future schedule queue; **do not scan all monitors every second** |

## Implemented table (T003): `heimdall-monitors`

| Key / index | Definition |
| --- | --- |
| Table PK | `monitorId` (S) |
| GSI `ownerId-createdAt-index` | PK `ownerId` (S), SK `ownerCreatedSk` (S) = `{createdAt}#{monitorId}` |

**Attributes persisted today:** `monitorId`, `ownerId`, `name`, `url`, `intervalSeconds`, `timeoutSeconds`, `enabled`, `version`, `createdAt`, `updatedAt`, `ownerCreatedSk`, plus sparse schedule attrs when enabled: `nextCheckAt`, `dueBucket` (`"due"`), `dueSk` (`{nextCheckAt}#{monitorId}`).

**GSI `due-nextCheckAt-index` (T006):** HASH `dueBucket`, RANGE `dueSk` — query due monitors without table scans. Disabled monitors omit sparse keys.

**Health status (T007):** derived at read time from check history; nothing is stored on the monitor row. See "History and summary queries" below.

## Implemented table (T006): `heimdall-checks`

| Key / index | Definition |
| --- | --- |
| Table PK | `monitorId` (S) |
| Table SK | `checkSk` (S) = `{scheduledAt}#{checkId}` |

**Attributes:** `checkId` (stable `{monitorId}:{scheduledAt}`), `scheduledAt`, `outcome`, `statusCode`, `durationMs`, `failureReason`, `checkedAt` (informational), `expiresAt` (epoch seconds, DynamoDB TTL).

**History ordering:** queries return items by **ScheduledAt** descending (not CheckedAt). Replaying the same scheduled attempt with a different `checkedAt` is idempotent (one item).

**Deleted monitors:** check history is retained until TTL/eviction; T007+ APIs should treat missing monitors as empty/not found without requiring cascade deletes.

### History and summary queries (T007)

- **History page** (`GET /monitors/{id}/checks`): `Query` on the monitor partition with `checkSk BETWEEN :from AND :to#~`, `ScanIndexForward=false`. Order is ScheduledAt descending, ties by check ID descending (sort-key order). Logically expired items (TTL not yet applied) are skipped and the page refilled within a bounded number of reads (5 × 100 items), so a page can be **empty yet carry a cursor**; clients and use cases keep following it. `from`/`to` default to the retention window ending now.
- **Cursor codec** (`internal/application/checkcursor`, shared by the memory and DynamoDB adapters): base64url of JSON `{v, m, f, t, k}` = version (1), monitor ID, original `from`/`to`, last consumed `checkSk`. Max 1024 chars. Decoding validates size, strict JSON, version, timestamps, `from ≤ to`, that `k` is a stable check ID of `m`, and that `k` lies in `[f, t]`. Adapters reject a cursor whose monitor or exact `from`/`to` differ from the query. On follow-up requests omitted `from`/`to` are restored from the cursor, so pagination is stable while the clock advances. **Base64 is encoding, not integrity**: cursors are not signed and can be forged; this only lets a caller choose a resume position inside a monitor they already own, because ownership is checked before the cursor is interpreted.
- **Current status:** newest-first `Query` over `[now − retention, now]` with `ConsistentRead=true` (a check written just before the request is visible), continuing across canceled checks and empty pages until the first eligible check. Budget: 20 pages, 2,000 items read, 2 s. `statusResolution` is `resolved`, `no_eligible_checks` (whole retention searched → `pending`) or `incomplete` (budget hit → `unknown`). Pending is never reported just because the budget ran out.
- **Summary** (`GET /monitors/{id}/summary?window=1h|24h|7d`): reads `[max(now − window, now − retention), now]` newest first (eventually consistent) under independent budgets: 25,000 samples (`MaxSummarySamples`), 400 pages, 40,000 items read, 5 s deadline. Every repository call counts toward the page budget, empty pages included; record budgets are checked between pages, so a single page may overshoot by at most one page of reads. Continuation cursors must strictly advance; a repeated or backwards cursor stops the read (`non_progressing_cursor`). Parent-context cancellation is returned as an error, not as a partial summary. No table scans.
- **Coverage:** every summary returns `coverage {from, to, complete, retentionLimited, truncatedReason, pagesRead, recordsRead}`. When a budget is hit, `truncated=true`, `truncatedReason` names it and `coverage.from` moves to the oldest consumed position; counts, uptime and latency describe `coverage` only, never the full requested window. `retentionLimited=true` when the window starts before the retention horizon. `complete` is true only when neither applies.
- **Semantics:** UTC throughout. `status` is `paused` (monitor disabled), `pending` (complete search, no eligible check), `unknown` (incomplete search), or the newest eligible check's outcome. Eligible samples exclude `canceled` checks (shutdown, not target health). Uptime = healthy / eligible; `null` when there are no eligible samples (never 100% by default). Paused or missing intervals produce no samples and are **not** in the denominator: there is no pause audit trail, so gaps are reported as uncounted rather than estimated. Latency (min/avg/p50/p95/p99/max) uses healthy samples only with the nearest-rank method (rank = ⌈p/100 · n⌉, always an observed sample). Durations stay `time.Duration` until HTTP conversion to decimal milliseconds; DynamoDB stores `durationMs` as whole milliseconds, so values read from DynamoDB carry millisecond precision. Responses include `calculatedAt` and `retentionDays`.
- **Cost note:** a 7-day window at the 30 s minimum interval reads ~20k items per request (≈200 queries). **Future scalability work (not implemented):** pre-aggregated per-monitor buckets (for example hourly counts and latency sketches) written alongside checks would make summaries O(buckets) instead of O(checks). Out of scope for T007.
- **Deleted monitors:** owner check fails first, so history of a deleted monitor returns 404 even before TTL removes it.

**Due GSI capacity:** the schedule index uses a single `dueBucket="due"` partition for the single-instance MVP. Before multi-tenant or high-cardinality scale-out, shard buckets (for example by hash of `monitorId` or time window) and document lease ownership.

**Migration (pre-T006 monitors):** enabled rows missing `nextCheckAt` are backfilled by `ReconcileMissingSchedules` at scheduler start (bounded Scan). Existing Local tables without the due GSI can receive it via `EnsureDueIndex` (UpdateTable) without recreating data. Production should prefer Terraform for indexes.

### Consistency choices

- `Create` uses `PutItem` with `attribute_not_exists(monitorId)`.
- `GetByID` uses strongly consistent `GetItem`.
- `Update` conditions on `version = :expected` plus immutable `ownerId` and `createdAt`. Only mutable fields (`name`, `url`, intervals, `enabled`, `version`, `updatedAt`) are written. `ownerCreatedSk` is derived from immutable attributes and is not rewritten on update. Conflicts map to `ports.ErrConflict`; missing items map to `ports.ErrNotFound` using conditional-check failure metadata (no extra read on the hot path).
- Owner lists query the GSI (eventually consistent). Callers must not assume a Create is immediately visible via `ListByOwner`.
- List pagination uses an opaque cursor derived from `LastEvaluatedKey` / `ownerCreatedSk`. Page size defaults to 50 and is capped at 100.

### Cost / retention assumptions (MVP draft)

- Monitors are low-cardinality configuration rows; on-demand or small provisioned capacity is expected for Local and early hosted pilots.
- Check-result history (future table) should use TTL for retention; monitor definitions are not TTL-expired by default.
- Do not infer production latency or throughput from DynamoDB Local.

## Implemented tables (T008): incidents and alert outbox

### `heimdall-incidents`

| Key | Definition |
| --- | --- |
| PK | `monitorId` |
| SK | `incidentSk` = `{openedAt}#{incidentId}` for history rows; literal `OPEN` for the current open pointer; literal `TRACKER` for the evaluation checkpoint |

Attributes: `incidentId` (stable `{monitorId}:{openedAt}`), `openedAt`, `resolvedAt`, `state` (`open`\|`resolved`), `version`.

**Evaluation checkpoint (`TRACKER`):** `lastCheckSk`, `lastCheckAt`, `failures`, `successes`, `version`. Every transition writes it in the same `TransactWriteItems` as the incident change, conditioned on `attribute_not_exists` (first write) or `version = :expected`. Evaluation reads it with a consistent `GetItem`, then replays checks strictly after `lastCheckAt` **oldest-first** (`ScanIndexForward=true`, consistent reads, following cursors), evaluating at each eligible check. A failed evaluation leaves the checkpoint unchanged, so the next one reprocesses the same checks and no outage is lost. Reads per evaluation are bounded (default 10 pages / 1,000 checks); a larger backlog is consumed across subsequent evaluations, so thresholds up to the configured max of 1,000 stay reachable.

**Cursor correctness / incomplete evaluation:** a repeated cursor, or a page returning a check at or before the checkpoint (or out of chronological order), fails the evaluation with `ErrEvaluationCursor`. Transitions already committed in that run stand (each commit carries its checkpoint); checks folded after the last commit are **not** persisted, so the checkpoint stays at the last successful commit and the next run replays them. A run that stops at its read budget reports `Complete=false`; the remainder is handled by the next run.

**Independent reconciliation:** evaluation does not depend on new checks. An in-process reconciler (started with the scheduler) runs one full sweep at startup (bounded to 100 batches) and then one batch every `HEIMDALL_INCIDENT_RECONCILE_INTERVAL` (default `1m`, 1s–1h). Each batch reads one page of monitor IDs (`HEIMDALL_INCIDENT_RECONCILE_BATCH`, default 100, max 1,000) from the monitors table — a projection-only, `Limit`-bounded `Scan` page, resumable by cursor, never a full-table read in one call — and runs one bounded evaluation per monitor, **including paused monitors**. This recovers checks persisted before a crash, after a failed inline evaluation, or before a monitor was paused. Inline and reconciler evaluations of the same monitor are serialized in-process; across processes the versioned checkpoint makes them safe. Cost is O(monitors) reads per sweep; a pending-evaluation index is the documented next step if sweeps become expensive. Checks of deleted monitors are not swept.

**Retention gap:** evaluation only reads checks within check retention (`HEIMDALL_CHECK_RETENTION_DAYS`). If a monitor is not evaluated for longer than retention (e.g. the process is down), expired checks are never evaluated: the run starts at `now − retention`, reports `RetentionGap=true` (logged by the reconciler) and continues the stored streak counts across the gap. An outage or recovery that occurred entirely within expired checks is not reconstructed.

**Known limitation:** the checkpoint assumes a monitor's checks are persisted in `scheduledAt` order. `ClaimDue` advances one slot at a time and monitor validation requires `timeout <= interval`, so overlap is rare. It is still possible when the timeout is close to the interval and persistence is slow: a check persisted after a later one has already been folded is skipped by the streak (it is still stored and visible in history).

Open/resolve + optional outbox put use `TransactWriteItems`. Opening requires `attribute_not_exists` on both the history row and the `OPEN` pointer. Resolving conditions on `state=open` + expected version and deletes the `OPEN` pointer when it still points at that incident.

**Transaction error classification:** a `TransactionCanceledException` maps to a conflict only when every failing item reports `ConditionalCheckFailed` (stale checkpoint, already open/resolved, duplicate event). `TransactionConflict`, throttling, capacity and validation reasons are returned as infrastructure errors and the checkpoint is not advanced.

### `heimdall-alert-events`

| Key / index | Definition |
| --- | --- |
| PK | `eventId` = `{incidentId}#opened` or `#resolved` (one event per transition) |
| GSI `deliveryDue-index` | PK `dueBucket="due"`, SK `dueSk={nextAttemptAt}#{eventId}` — **sparse**: only `pending` items carry these attributes |

Attributes: `monitorId`, `incidentId`, `type`, `state` (`pending`\|`delivered`\|`dead_lettered`), `attempts`, `nextAttemptAt`, JSON `payload` (includes `eventId` for consumer dedupe), `lastError`, timestamps.

**Delivery semantics (AC-05):** webhook delivery is **at-least-once**. A crash between HTTP 200 and `MarkDelivered` can redeliver; consumers must dedupe on `eventId` / `Idempotency-Key`. Process-wide `HEIMDALL_WEBHOOK_URL`; empty URL still opens/resolves incidents but does not enqueue events. Retries are env-bounded (`HEIMDALL_WEBHOOK_MAX_ATTEMPTS`, backoff base/max) then `dead_lettered`.

**Delivery consistency:** `deliveryDue-index` is eventually consistent and may return a stale copy of an event that was already delivered, dead-lettered or rescheduled. The poller only uses it as a candidate list: each event is re-read with a consistent `GetItem` and skipped unless it is still `pending` with `nextAttemptAt <= now`. `MarkDelivered` / `MarkAttempt` are conditioned on `state = pending AND attempts = :expected`, so a stale worker cannot overwrite newer progress or exceed the attempt limit. The next attempt is scheduled from the time the attempt **finished** (`finishedAt + backoff`). An attempt interrupted by shutdown is not counted. Failures to read or record delivery state do not stop the batch; they are joined and returned to the poller, which logs them.

**Destination identity:** each event stores `destination` = `whd1_` + the first 128 bits of SHA-256 over a domain-separated copy of the configured webhook URL. The URL itself (which may carry tokens) is never persisted. Before sending, the poller compares the event's destination with the current configuration; on mismatch (URL changed while the event was pending, or an event with no destination) the event is **not sent**, is moved to `dead_lettered` with `lastError=destination_mismatch` without counting an attempt, and `ErrDestinationMismatch` (with both non-secret identities) is returned to the poller and logged. The current identity is logged at startup as `webhookDestination`. Re-driving such events to the new destination is an explicit operator decision, not automatic.

**Webhook transport:** production clients have no transport/resolver/TLS/allowlist overrides (fixtures exist only in `export_test.go`). DNS answers are policy-validated and the connection is pinned to the first validated IP (empty answers are rejected before dialing); no proxy; TLS ≥ 1.2 with certificate verification against system roots; redirects are rejected (`redirect_denied`) unless explicitly enabled, and every enabled hop is re-validated; header and body reads are bounded, and a failed body read is a delivery failure (`response_read`).

**`lastError` sanitization:** only a classified reason is stored (`timeout`, `dns`, `connect`, `tls`, `policy_denied`, `redirect_denied`, `http_status <code>`, `response_read`, `request_invalid`, `transport`, `destination_mismatch`, or `delivery_failed` for unclassified errors). Raw transport errors are never persisted or logged because they can embed the webhook URL and any token in its path or query.

**Streaks:** consecutive **eligible** checks only (T007: canceled ignored; they advance the checkpoint without touching the streak). Thresholds: `HEIMDALL_INCIDENT_OPEN_AFTER` / `HEIMDALL_INCIDENT_RESOLVE_AFTER` (default 2, max 1,000). Incident `openedAt` / `resolvedAt` are the `scheduledAt` of the check that crossed the threshold, so replays produce the same stable IDs.

### Owner read indexes (T009)

Two sparse GSIs on `heimdall-incidents`, both with range key `incidentSk` (`{openedAt}#{incidentId}`) and `ALL` projection, serve the console's owner-scoped reads ([ADR-0004](../adr/0004-console-read-models.md)):

| GSI | Hash key | Present on | Used for |
| --- | --- | --- | --- |
| `ownerOpenedAt-index` | `ownerId` | every incident history row written since T009 | `GET /incidents` (`all`, `resolved` with a bounded filter: at most 4 query rounds per page, short page + cursor otherwise) |
| `ownerOpen-index` | `openOwnerId` | history rows while `state=open` (removed on resolve) | `GET /incidents?status=open`, overview open counts |

`OPEN` pointer and `TRACKER` rows carry neither attribute, so they never appear in owner lists. Queries are newest-first, eventually consistent, and use opaque cursors bound to owner and filter (a cursor reused with another owner or filter is rejected). `GET /incidents/{id}` and `/monitors/{id}/incidents` verify monitor ownership first and then read the monitor's partition of the base table. Monitor incident history (`ListByMonitor`) uses a DynamoDB page size independent of the caller item limit and treats a non-empty `LastEvaluatedKey` as incomplete (follow pages or return `complete=false` with a cursor on the last consumed sort key) — a short page is never assumed finished. `EnsureIncidentOwnerIndexes` adds both indexes to a pre-T009 Local table one `UpdateTable` at a time; production should create them with IaC. Rows written before T009 have no owner attributes and stay out of the indexes until the [owner migration](./incident-owner-migration.md) (Local startup reconciler today; production gate in T010).

### T008 follow-ups (documented, not changed in T009)

- **Reconciliation scan cost:** each sweep is O(monitors) projection-only `Scan` pages over the monitors table, bounded per tick. Fine for the single-instance MVP; at larger scale add a pending-evaluation index (monitors with checks after their checkpoint) so sweeps read only work.
- **Retention-gap streak semantics:** after a gap longer than check retention, evaluation restarts at `now − retention` and carries the stored failure/success streak across the gap (`RetentionGap=true` is logged). An outage that began and ended inside expired checks is lost, and a carried streak can combine checks separated by the gap. A future option is resetting streaks on a gap; that changes incident semantics and needs its own decision.
- **Lock cancellation:** inline and reconciler evaluations of one monitor serialize on an in-process striped `sync.Mutex` (64 stripes). A waiter cannot abandon the wait when its context is canceled; it is bounded only by the holder finishing under its own context deadline, and unrelated monitors sharing a stripe also wait. A context-aware lock (for example a channel semaphore per stripe) is the follow-up. Cross-process safety relies on the versioned checkpoint, not this lock.
- **Destination fingerprint:** `destination` is `whd1_` + 128 bits of SHA-256 over the domain-separated webhook URL. It is unsalted, so a party that can already guess the full URL (including any token) can confirm it; it is never shown in the console (incident detail lists delivery state, attempts and the sanitized error class only). Mismatched events are dead-lettered and re-driving them still has no tooling.

## Implemented table (T010): `heimdall-memberships`

Subject→owner grants for OIDC (ADR-0006). The API reads this table; it does not write it in hosted mode.

| Key | Definition |
| --- | --- |
| PK `pk` | `SUB#<subject>` |
| SK `sk` | `OWN#<ownerId>` |

Attribute: `role` (`viewer`, `operator`, or `admin`). `ListBySubject` is a consistent query on `pk` with `sk` beginning `OWN#`. `Get` is a consistent `GetItem`. Unknown subjects return no rows and the API denies them. `EnsureMembershipsTable` creates the table for DynamoDB Local only.

## Planned tables (later tasks)

- (none for core MVP beyond T008; revisit single-table vs multiple tables after load benchmarks)

DynamoDB has no SQL-style foreign keys, so use application invariants.

## Critical correctness rules

1. Make check writes idempotent using a stable logical check ID and conditional `PutItem`.
2. Use optimistic concurrency via monitor `version` conditions for configuration updates and later scheduler/incident transitions.
3. Use `TransactWriteItems` when incident transitions and outbox event creation must succeed/fail together. Check transactional limitations, contention and retry semantics before implementation.
4. Avoid claiming exactly-once external webhook delivery: implement **at-least-once** attempts and include event IDs for consumer deduplication.
5. Use paginated query APIs, explicit history retention and aggregate snapshots when calculation from raw checks becomes costly.
6. TTL is asynchronous: exclude logically expired results from queries and do not depend on precise expiry.
7. Document the schedule acquisition algorithm before deploying more than one scheduler task.

## Local development and tests

```bash
docker compose -f infrastructure/local/docker-compose.yml up -d
```

### Store selection

`HEIMDALL_MONITOR_STORE` chooses the adapter:

| Value | Behavior |
| --- | --- |
| unset / `memory` | In-memory repository (default for local development) |
| `dynamodb` | DynamoDB outbound adapter |

`HEIMDALL_DYNAMODB_LOCAL` and `HEIMDALL_DYNAMODB_ENDPOINT` configure DynamoDB client behavior; they **do not** select the store. Combining `MONITOR_STORE=memory` with local mode, a custom endpoint, or static DynamoDB credentials is rejected. Invalid store values and malformed booleans are rejected.

**Backward compatibility:** previously, setting only `HEIMDALL_DYNAMODB_LOCAL` or `HEIMDALL_DYNAMODB_ENDPOINT` implicitly selected DynamoDB. That silent selection is removed; set `HEIMDALL_MONITOR_STORE=dynamodb` explicitly.

### DynamoDB Local

```bash
export HEIMDALL_MONITOR_STORE=dynamodb
export HEIMDALL_DYNAMODB_LOCAL=true
export HEIMDALL_DYNAMODB_ENDPOINT=http://127.0.0.1:8000
export HEIMDALL_DYNAMODB_REGION=us-east-1
export HEIMDALL_DYNAMODB_MONITORS_TABLE=heimdall-monitors
# Optional static credentials for Local (both must be set together when used).
# When unset in local mode, the process uses dummy local/local credentials.
# export HEIMDALL_DYNAMODB_ACCESS_KEY_ID=local
# export HEIMDALL_DYNAMODB_SECRET_ACCESS_KEY=local
```

`HEIMDALL_DYNAMODB_LOCAL=true` (with `MONITOR_STORE=dynamodb`) allows the composition root to create the monitors table against DynamoDB Local at startup. **Production tables are provisioned externally** (planned: Terraform under `infrastructure/aws/`); the application must not call `CreateTable` outside explicit local development.

### Hosted DynamoDB

```bash
export HEIMDALL_MONITOR_STORE=dynamodb
export HEIMDALL_DYNAMODB_REGION=us-east-1
export HEIMDALL_DYNAMODB_MONITORS_TABLE=heimdall-monitors
# No endpoint / local mode → AWS default credential provider chain.
```

A custom `HEIMDALL_DYNAMODB_ENDPOINT` without local mode can target other endpoints (for example VPC endpoints) while still using the default credential chain when static keys are omitted.

### Integration tests

Tests under `backend/internal/adapters/outbound/dynamodb` start DynamoDB Local with Testcontainers v0.45.x (Docker required; Go 1.26+ toolchain). Shared contracts live in `internal/adapters/outbound/repocontract`. Set `HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1` (CI default) so container startup failures fail the suite instead of skipping. No real AWS account is used.

## T011 — Private agents and remote jobs (`heimdall-agents`)

Single-table design for agent registration, hashed enrollment grants and remote jobs. Live sessions stay in-process (not durable).

| Access | Operation |
| --- | --- |
| Get agent | `GetItem` PK=`AGENT#owner`, SK=`META#agentId` (consistent) |
| List agents by owner | Query PK=`AGENT#owner`, SK begins_with `META#`, paginated |
| Put/consume enrollment | Put/Delete PK=`GRANT#hash`, SK=`GRANT` with expiry attribute |
| Get job | `GetItem` PK=`JOB#jobId`, SK=`JOB` |
| Pending jobs for agent | Query GSI `agent-job-index` PK=`owner#agentId`, SK=`pending#scheduledAt#jobId` |
| Expired leases | Query GSI `job-deadline-index` on leased items with `deadline <= now` |
| Dispatch private | TransactWrite: conditional monitor ClaimDue + Put pending job |
| Lease | Conditional update job `status=pending` → `leased` + fence (never re-lease) |
| Commit result | TransactWrite: job → `completed` + check Put (idempotent on check ID); conditions bind `ownerId`/`agentId`/fence |
| Expire lease/pending | TransactWrite: job → terminal (`expired`) + OutcomeUnknown check Put when no observation exists; same owner/agent binding |
| Count outstanding | Query/count pending+leased per `owner#agentId` against durable `MaxJobs` quota |

**Atomic remote result persistence (PR #36 review):** `Commit` and `Expire` always use `TransactWriteItems` so the check record and job terminal transition succeed or fail together. Concurrent commit-versus-expire, interrupted writes, and ACK replay must not produce duplicate or conflicting observations. Pending jobs participate in the same deadline GSI as leased jobs so disconnected agents cannot starve dispatch.

**Monitor attributes (T011):** optional `execution` (`public_http` default when absent), `agentId`, `alias`. Private rows omit `url`. No rewrite of pre-T011 monitors is required.

**TTL:** terminal jobs (`completed`/`expired`/`canceled`) and consumed grant tombstones set `expiresAt` ≈ now + `TerminalJobTTL` (7d) for eventual cleanup; TTL is never authorization.

**Rollback:** stop private dispatch, drain/revoke agents, delete private monitors through quota-aware paths, then retire the agents table. Do not start a pre-T011 scheduler against private monitor rows.

## T013 — Ingest credentials (`heimdall-ingest-credentials`)

Additive table for hashed owner ingest credentials ([ADR-0013](../adr/0013-telemetry-ingestion.md)). Existing monitor, check, incident, membership, agent and secret tables stay unchanged. Default table name: `heimdall-ingest-credentials`. Override with `HEIMDALL_DYNAMODB_INGEST_CREDENTIALS_TABLE`. `EnsureIngestCredentialsTable` creates the table for DynamoDB Local and tests only. Production tables stay provisioned externally.

| Key / index | Definition |
| --- | --- |
| Table PK | `ownerId` (S) |
| Table SK | `credentialId` (S) |
| GSI `SecretHashIndex` | PK `secretHash` (S) |
| GSI `PreviousSecretHashIndex` | PK `previousSecretHash` (S) |

**Attributes:** `ownerId`, `credentialId`, `name`, `secretHash`, optional `previousSecretHash` and `previousUntil`, `createdAt`, optional `rotatedAt` and `revokedAt`, `scopes`. Plaintext tokens are never stored.

| Access | Operation |
| --- | --- |
| Get one credential | Consistent `GetItem` by `ownerId` + `credentialId` |
| List credentials for an owner | Consistent `Query` on `ownerId` |
| Authenticate ingest | `Query` `SecretHashIndex`, then overlapping `PreviousSecretHashIndex`, then consistent `GetItem` of the current stored credential |
| Create, rotate or revoke | Conditional `PutItem` of the hashed record |

Authentication locates a credential by secret hash, then reads the current stored item and verifies the presented hash, overlap window and revocation. Hash indexes may be eventually consistent and are not the source of revocation truth. Query authorization does not use this table. A missing, unknown or revoked ingest credential stores nothing.
