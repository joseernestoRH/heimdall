# Pre-T010 incident owner attribute migration

**Status:** Command and readiness gate are in the API image. Do not run against production until José authorizes the migration. This procedure does not apply Terraform.  
**Related:** [ADR-0004](../adr/0004-console-read-models.md), [DynamoDB data model](./dynamodb-data-model.md), [runbooks](../operations/runbooks.md), issue [#11](https://github.com/joseernestoRH/heimdall/issues/11) (T010).

Owner-scoped incident GSIs (`ownerOpenedAt-index`, `ownerOpen-index`) only project rows that carry `ownerId` / `openOwnerId`. Incidents written before T009 lack those attributes and are invisible to `GET /incidents` and overview open counts until backfilled.

Local development already runs a bounded, idempotent `ReconcileMissingOwnerAttributes` Scan on DynamoDB Local startup (`HEIMDALL_DYNAMODB_LOCAL`). Production must run an **explicit, gated** migration before relying on those indexes.

## What the reconciler does

1. Strongly consistent `Scan` of the incidents table in pages (`Limit` ≤ 200).
2. Skip `OPEN` / `TRACKER` rows, `MIGRATION#` checkpoint and marker items, and any history row that already has `ownerId`.
3. Read the monitor consistently. If gone, report legacy rows without an owner as **unattributable** and leave them out of the indexes. Preserve any previously recorded historical ownership.
4. Conditional `UpdateItem` only if the incident still exists, its state is unchanged and neither owner attribute is present. Set `ownerId` and (while open) `openOwnerId`.
5. On conditional conflict: consistent `GetItem`; accept an identical owner or a vanished row, otherwise retry once if still missing. A conflicting owner or unresolved retry fails the hosted job without advancing past that page.
6. Overall execution is bounded by a wall-clock deadline (2 minutes for in-process Local startup). Production runs should use a longer operator-chosen deadline and a resumable cursor.

## Production procedure (T010 gate — executable checklist)

Both fresh installations (including empty tables) and upgrades require verification. A restored or recreated table pair requires a new verification even when table names are reused.

### Preconditions

- [ ] Owner GSIs exist on the production incidents table (IaC / `UpdateTable`), `ACTIVE`, with `ALL` projection.
- [ ] Application build includes T009 write path (open/resolve always stamps `ownerId`).
- [ ] Use a dedicated migration role. Stop all writers including old API and scheduler processes and run one migration job at a time. Strong reads are not a snapshot of a changing table.
- [ ] Backup / PITR confirmed for the incidents table.

### Execution

1. Record `startedAt` (UTC) and the table name/region.
2. Keep hosted traffic and workers blocked until **both** this and the monitor quota migration have verified the same physical tables. Liveness is not a migration check.
3. Confirm both owner GSIs are `ACTIVE` (`DescribeTable`). The migration binary does this before the first page and exits 1 otherwise.
4. Set `HEIMDALL_MIGRATE_CHECKPOINT_URI` to the **incidents table name**. Run with `--dry-run` to inventory from the beginning without changing any item, checkpoint or marker. Then run the write job below within the maintenance window.
5. The write job replaces the previous marker with `running` and a fresh attempt ID. It persists a `CHECKPOINT` after each resolved page. Both items live under `monitorId=MIGRATION#incident-owners`, bound to `incident-owners/v1` and a hash of both table names, ARNs and physical IDs. `--resume-cursor` can only confirm a matching pending checkpoint; it cannot skip pages.
6. The final checkpoint means **scan finished**, not verified. The job strongly re-reads all history from the beginning and compares owners with existing monitors, checks open/resolved sparse attributes and reconciles the deleted-monitor count. It then scans both GSIs with `Select=COUNT`, compares totals to the verified base rows, rechecks `ACTIVE` and confirms the physical dataset is unchanged. GSI reads are eventually consistent; lag or any mismatch fails verification. `DescribeTable.ItemCount` is informational only.
7. Only that attempt may conditionally replace `incidentSk=MARKER` with `status=verified`, `completed=true`, no cursor, `dryRun=false`, zero conflicts and verified counts. Hosted readiness strongly reads this marker. An old `completed` marker, environment flag, file, or checkpoint cannot substitute. File checkpoints and `HEIMDALL_MIGRATION_MARKER_PATH` are for DynamoDB Local only and never produce hosted evidence.

```bash
# Build context is backend/. Default target is the API.
# --target migrate only changes the entrypoint.
docker build -f backend/Dockerfile -t heimdall-api:local backend
docker build --target migrate -f backend/Dockerfile -t heimdall-migrate:local backend

docker run --rm --entrypoint /heimdall-migrate-incident-owners \
  -e HEIMDALL_MONITOR_STORE=dynamodb \
  -e HEIMDALL_DYNAMODB_REGION=us-east-1 \
  -e HEIMDALL_DYNAMODB_INCIDENTS_TABLE=heimdall-incidents \
  -e HEIMDALL_DYNAMODB_MONITORS_TABLE=heimdall-monitors \
  -e HEIMDALL_DYNAMODB_ALERT_EVENTS_TABLE=heimdall-alert-events \
  -e HEIMDALL_MIGRATE_CHECKPOINT_URI=heimdall-incidents \
  heimdall-api:local --deadline 30m --page-size 100
# Expect exit 0, conflicts=0, hasCursor=false, completed=true and verified=true.
```

Use the task role, never command-line credentials. IAM needs `DescribeTable` and `GetItem` on both tables, `Scan` on incidents and both owner GSIs, conditional `UpdateItem` on incidents and `PutItem` on the checkpoint and marker keys. Reserve evidence writes for the job. Budget for two table scans, per-history monitor reads and two GSI scans. Allow the verification pass to fit within the deadline.

### Verification gate (must all pass)

| Check | Pass criteria |
| --- | --- |
| Scan completeness | Final `migration summary` shows `hasCursor=false`, `conflicts=0`, `verified=true` with expected `verifiedOwners` and `verifiedOpen` within the deadline |
| Spot sample | Consistent `GetItem` on ≥ 20 pre-T009 incident keys (from pre-migration inventory) shows `ownerId` present **or** monitor deleted (documented unattributable) |
| Index visibility | `Query` on `ownerOpenedAt-index` for a known owner returns those backfilled incidents (allow brief GSI lag; re-check once `ACTIVE`) |
| Open sparse index | Open incidents carry `openOwnerId`; resolved incidents do not |
| Unattributable count | Matches deleted-monitor inventory (±0); unexplained skips are a gate failure |
| Idempotency | Re-run migration → `updated=0`, `conflicts=0`, empty cursor |

### Rollback / pause

- Stop the previous job first, then rerun with the same settings and no cursor argument. The job resumes a compatible unfinished write scan. After a completed scan, verification failure or GSI lag, rerun from the beginning. An interrupted verification never resumes halfway through the verification scan.
- A foreign or obsolete pending checkpoint blocks resume. Under maintenance, archive it for review and remove only that `CHECKPOINT` item before a full restart. Never edit a marker to force readiness.
- Do **not** delete GSIs or strip `ownerId` to “undo”; leave attributes in place.
- If verification fails, keep production auth/console exposure blocked (T010 release gate) until a clean re-run passes.

## Out of scope here

- Creating AWS accounts, Terraform apply, ALB/auth, or any production deploy (T010 only, with José’s explicit approval).
- Changing incident evaluation or webhook delivery semantics.
