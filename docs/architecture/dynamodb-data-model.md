# DynamoDB access patterns

**Status:** Monitors table (T003) plus due GSI and checks table (T006) are implemented against DynamoDB Local; T007 adds history/summary range queries on the checks table. Incident/alert tables remain design-only until later tasks.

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

- **History page** (`GET /monitors/{id}/checks`): `Query` on the monitor partition with `checkSk BETWEEN :from AND :to#~`, `ScanIndexForward=false`. Order is ScheduledAt descending, ties by check ID descending (sort-key order). The opaque cursor encodes the last consumed `checkSk`; a cursor outside the requested range is rejected. Logically expired items (TTL not yet applied) are skipped and the page refilled within a bounded number of reads. `from`/`to` default to the retention window ending now.
- **Summary** (`GET /monitors/{id}/summary?window=1h|24h|7d`): reads the window's pages (cap 25,000 samples, `truncated=true` beyond that) plus the newest 100 checks for current status. No table scans.
- **Semantics:** UTC throughout. `status` is `paused` (monitor disabled), `pending` (no eligible check), or the newest eligible check's outcome. Eligible samples exclude `canceled` checks (shutdown, not target health). Uptime = healthy / eligible; `null` when there are no eligible samples (never 100% by default). Paused or missing intervals produce no samples and are **not** in the denominator — there is no pause audit trail, so gaps are reported as uncounted rather than estimated. Latency (min/avg/p50/p95/max, nearest-rank) uses healthy samples only. Responses include `calculatedAt` and `retentionDays`.
- **Cost note:** a 7-day window at the 30 s minimum interval reads ~20k items per request. Pre-aggregated snapshots are the follow-up if summary reads become costly.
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

## Planned tables (later tasks)

- `heimdall-checks`: PK `monitorId`, SK `checkedAt#checkId` using fixed-width UTC/ISO-8601 times and a stable ID. Attributes `outcome`, `statusCode`, `durationMs`, `failureReason`, optional `expiresAt` (TTL epoch seconds).
- `heimdall-incidents`: PK `monitorId`, SK `openedAt#incidentId`. Attributes `state`, `resolvedAt`, counters and timestamps.
- `heimdall-alert-events`: PK `eventId` derived from incident and transition; attributes `state`, `nextAttemptAt`, `attempts`, `payload`, `lastError`. Retry index for pending events.

These remain **logical** tables for readability; revisit single-table vs multiple tables after query/load benchmarks. DynamoDB has no SQL-style foreign keys, so use application invariants.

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
