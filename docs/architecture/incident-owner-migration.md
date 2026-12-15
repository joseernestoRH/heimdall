# Pre-T010 incident owner attribute migration

**Status:** Command and readiness gate are in the API image. Do not run against production until José authorizes the migration. This procedure does not apply Terraform.  
**Related:** [ADR-0004](../adr/0004-console-read-models.md), [DynamoDB data model](./dynamodb-data-model.md), [runbooks](../operations/runbooks.md), issue [#11](https://github.com/joseernestoRH/heimdall/issues/11) (T010).

Owner-scoped incident GSIs (`ownerOpenedAt-index`, `ownerOpen-index`) only project rows that carry `ownerId` / `openOwnerId`. Incidents written before T009 lack those attributes and are invisible to `GET /incidents` and overview open counts until backfilled.

Local development already runs a bounded, idempotent `ReconcileMissingOwnerAttributes` Scan on DynamoDB Local startup (`HEIMDALL_DYNAMODB_LOCAL`). Production must run an **explicit, gated** migration before relying on those indexes.

## What the reconciler does

1. `Scan` the incidents table in pages (`Limit` ≤ 200).
2. Skip `OPEN` / `TRACKER` rows, `MIGRATION#` checkpoint and marker items, and any history row that already has `ownerId`.
3. Resolve owner from the monitor row when it still exists; deleted monitors are counted as **unattributable** and skipped (they remain absent from owner indexes).
4. Conditional `UpdateItem`: `attribute_exists(incidentSk) AND attribute_not_exists(ownerId)`, setting `ownerId` and (while open) `openOwnerId`.
5. On conditional conflict: consistent `GetItem`; if `ownerId` is present or the row is gone, treat as resolved; otherwise **retry the update once**. Unresolved conflicts fail the migration.
6. Overall execution is bounded by a wall-clock deadline (2 minutes for in-process Local startup). Production runs should use a longer operator-chosen deadline and a resumable cursor.

## Production procedure (T010 gate — executable checklist)

Do **not** apply this during T009. When T010 begins and José authorizes production work:

### Preconditions

- [ ] Owner GSIs exist on the production incidents table (IaC / `UpdateTable`), `ACTIVE`, with `ALL` projection.
- [ ] Application build includes T009 write path (open/resolve always stamps `ownerId`).
- [ ] Read-only IAM (or break-glass role) available for verification queries; migration role may `Scan` + conditional `UpdateItem` on incidents and `GetItem` on monitors.
- [ ] Maintenance window agreed; console/API may show incomplete owner lists until the gate passes.
- [ ] Backup / PITR confirmed for the incidents table.

### Execution

1. Record `startedAt` (UTC) and the table name/region.
2. Set `HEIMDALL_MIGRATION_REQUIRED=true` on the API so `/health/ready` stays 503 until the marker below exists. `/health/live` stays 200. The container healthcheck probes live, not ready.
3. Confirm both owner GSIs are `ACTIVE` (`DescribeTable`). The migration binary does this before the first page and exits 1 otherwise.
4. Run `/heimdall-migrate-incident-owners` as a one-shot job (page size 100, deadline ≥ 30 minutes). Set `HEIMDALL_MIGRATE_CHECKPOINT_URI` to `file:///absolute/path.json` or to a table name that uses the incidents key schema. After every successful page the job writes the cursor and the cumulative examined / updated / unattributable / conflicts counts. A later process resumes from that item or file. `--resume-cursor` overrides the stored cursor.
5. Read the final `migration summary` log: `unattributable`, `conflicts`, cursor, and approximate `DescribeTable` item counts.
6. **Fail closed** if the job returns unresolved conflicts or exits on deadline with a non-empty cursor — the completion marker is not written.

On success (`conflicts=0`, empty cursor, not a dry-run) the job writes a marker item:

| Attribute | Value |
| --- | --- |
| `monitorId` | `MIGRATION#incident-owners` |
| `incidentSk` | `MARKER` |
| `status` | `completed` |
| `completed` | `true` |

The same partition holds `incidentSk=CHECKPOINT` while the job runs. Owner backfill skips `MIGRATION#` items. When `HEIMDALL_MIGRATION_MARKER_PATH` is set, the job also writes that file. The API treats `HEIMDALL_MIGRATION_COMPLETED=true`, that file, a completed checkpoint file, or the DynamoDB marker as the readiness signal and then calls `SetReady(true)`.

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
# Expect exit 0 and migration summary conflicts=0, cursor empty, completed=true.
```

Do not put static credentials in the command line or the shell history. Use the task role. IAM needs `DescribeTable`, `Scan`, conditional `UpdateItem`, and `GetItem` on incidents, `GetItem` on monitors, and `GetItem`/`PutItem` for the checkpoint and marker keys. A file checkpoint needs a writable volume (the API Deployment root filesystem is read-only; `/tmp` is an emptyDir).

### Verification gate (must all pass)

| Check | Pass criteria |
| --- | --- |
| Scan completeness | Final `migration summary` shows empty `cursor`, `conflicts=0`, and `completed=true` within the deadline |
| Spot sample | Consistent `GetItem` on ≥ 20 pre-T009 incident keys (from pre-migration inventory) shows `ownerId` present **or** monitor deleted (documented unattributable) |
| Index visibility | `Query` on `ownerOpenedAt-index` for a known owner returns those backfilled incidents (allow brief GSI lag; re-check once `ACTIVE`) |
| Open sparse index | Open incidents carry `openOwnerId`; resolved incidents do not |
| Unattributable count | Matches deleted-monitor inventory (±0); unexplained skips are a gate failure |
| Idempotency | Re-run migration → `updated=0`, `conflicts=0`, empty cursor |

### Rollback / pause

- Safe to stop mid-cursor: resume with the last `NextCursor`. Partial backfill only under-reports owner lists; it does not corrupt write path.
- Do **not** delete GSIs or strip `ownerId` to “undo”; leave attributes in place.
- If verification fails, keep production auth/console exposure blocked (T010 release gate) until a clean re-run passes.

## Out of scope here

- Creating AWS accounts, Terraform apply, ALB/auth, or any production deploy (T010 only, with José’s explicit approval).
- Changing incident evaluation or webhook delivery semantics.
