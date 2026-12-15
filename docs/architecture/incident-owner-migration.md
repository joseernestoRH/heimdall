# Pre-T010 incident owner attribute migration

**Status:** Procedure documented for T010; do not run against production until T010 is authorized.  
**Related:** [ADR-0004](../adr/0004-console-read-models.md), [DynamoDB data model](./dynamodb-data-model.md), issue [#11](https://github.com/joseernestoRH/heimdall/issues/11) (T010).

Owner-scoped incident GSIs (`ownerOpenedAt-index`, `ownerOpen-index`) only project rows that carry `ownerId` / `openOwnerId`. Incidents written before T009 lack those attributes and are invisible to `GET /incidents` and overview open counts until backfilled.

Local development already runs a bounded, idempotent `ReconcileMissingOwnerAttributes` Scan on DynamoDB Local startup (`HEIMDALL_DYNAMODB_LOCAL`). Production must run an **explicit, gated** migration before relying on those indexes.

## What the reconciler does

1. `Scan` the incidents table in pages (`Limit` ≤ 200).
2. Skip `OPEN` / `TRACKER` rows and any history row that already has `ownerId`.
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
2. Run the reconciler in a one-shot job (same code path as Local: loop `ReconcileMissingOwnerAttributes` with page size 100) under an explicit deadline (recommend ≥ 30 minutes for large tables; resume from `NextCursor` if the job is killed).
3. Persist logs: `updated`, `unattributable`, `conflicts`, final cursor (empty when done).
4. **Fail closed** if the job returns unresolved conflicts or exits on deadline with a non-empty cursor — do not mark the gate green.

Example operator loop (replace endpoint/credentials with the approved T010 runtime; never embed secrets):

```bash
# Pseudocode — wire to the approved T010 migration entrypoint, not ad-hoc scripts.
# Export AWS region/table via environment already used by heimdall.
heimdall migrate-incident-owners \
  --page-size 100 \
  --deadline 30m \
  --resume-cursor "$CURSOR"
# Expect exit 0, log line conflicts=0, nextCursor empty.
```

Until a dedicated `migrate-incident-owners` command ships in T010, the authorized alternative is the same in-process reconciler used for DynamoDB Local, invoked from a one-shot task with the production table names and **without** serving public traffic.

### Verification gate (must all pass)

| Check | Pass criteria |
| --- | --- |
| Scan completeness | Final migration log shows empty `NextCursor` and `conflicts=0` within the deadline |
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
