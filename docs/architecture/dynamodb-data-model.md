# DynamoDB access patterns — draft

**Status:** design proposal, subject to testing with representative traffic and cost estimates. No tables are provisioned.

Avoid porting SQL tables blindly: DynamoDB keys must be selected from known read/write patterns.

## Access patterns

| Access | Proposed operation |
| --- | --- |
| Fetch a monitor | `GetItem` by `monitorId` |
| List monitors for an owner | Query `ownerId-createdAt-index` (GSI), paginated |
| List recent checks for one monitor | Query by `monitorId`, sort key `checkedAt#checkId` descending, limit 50 |
| Query checks in a time window | Same monitor partition with sort key `BETWEEN` |
| Read incident history for a monitor | Query incident partition by monitor ID, descending timestamp |
| Find notifications eligible for retry | Query `deliveryState-nextAttemptAt-index` (sparse GSI), bounded page |
| Find due monitors | Query a dedicated due bucket index or future schedule queue; **do not scan all monitors every second** |

## Proposed tables for MVP

- `heimdall-monitors`: PK `monitorId`. Attributes `ownerId`, `name`, `url`, `intervalSeconds`, `timeoutSeconds`, `enabled`, `nextCheckAt`, `health`, `version`, timestamps. GSI `ownerId-createdAt-index` for listing; due-check indexing requires additional validated access-pattern design.
- `heimdall-checks`: PK `monitorId`, SK `checkedAt#checkId` using fixed-width UTC/ISO-8601 times and a stable ID. Attributes `outcome`, `statusCode`, `durationMs`, `failureReason`, optional `expiresAt` (TTL epoch seconds). Query by monitor/time; no global scan for history.
- `heimdall-incidents`: PK `monitorId`, SK `openedAt#incidentId`. Attributes `state`, `resolvedAt`, counters and timestamps.
- `heimdall-alert-events`: PK `eventId` derived from incident and transition; attributes `state`, `nextAttemptAt`, `attempts`, `payload`, `lastError`. Retry index for pending events.

These are **initial logical tables** chosen for readability; revisit single-table vs multiple tables after query/load benchmarks. DynamoDB has no SQL-style foreign keys, so use application invariants.

## Critical correctness rules

1. Make check writes idempotent using a stable logical check ID and conditional `PutItem`.
2. Use optimistic concurrency via monitor `version` conditions for scheduler state/incident transitions.
3. Use `TransactWriteItems` when incident transitions and outbox event creation must succeed/fail together. Check transactional limitations, contention and retry semantics before implementation.
4. Avoid claiming exactly-once external webhook delivery: implement **at-least-once** attempts and include event IDs for consumer deduplication.
5. Use paginated query APIs, explicit history retention and aggregate snapshots when calculation from raw checks becomes costly.
6. TTL is asynchronous: exclude logically expired results from queries and do not depend on precise expiry.
7. Document the schedule acquisition algorithm before deploying more than one scheduler task.

## Local tests

Use DynamoDB Local via Docker Compose. Integration tests should create isolated tables and assert key queries, conditional write conflicts, retries and pagination. Do not infer production latency or throughput from DynamoDB Local.
