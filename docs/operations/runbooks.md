# Heimdall operations runbooks (T010)

## Release gate

See [release-gate-checklist.md](./release-gate-checklist.md). Staging smoke/restore/rollback remain **unverified** until José authorizes `terraform apply` and staging access (AC-16).

## Scheduler singleton

ECS service `heimdall-api` must keep `desired_count = 1` and deployment `minimumHealthyPercent=0` / `maximumPercent=100` so two schedulers do not overlap (ADR-0008). Alarm if desired/running count ≠ 1.

The Kubernetes API Deployment uses `strategy: Recreate`, `replicas: 1`, a 5s `preStop` sleep, and `terminationGracePeriodSeconds: 35` (5s sleep plus the 30s process drain). See `infrastructure/k8s/README.md`.

## Telemetry

Set `HEIMDALL_OTEL_ENDPOINT` to an OTLP HTTP URL (`http://collector:4318` or `https://…`). Leave it unset to disable export. Metric attributes are route template, status class, and method. Do not add owner IDs or raw URLs. Export drops are warnings (`opentelemetry export dropped`); they do not fail the request. `/health/live` is process-only. `/health/ready` is the dependency/migration signal.

## Local load smoke

`.github/workflows/t010-release.yml` job `k6-smoke` runs `loadtests/api-smoke.js` against a loopback API with `HEIMDALL_DEV_OWNER_AUTH=true` (memory store, scheduler on, authenticated list/create/get plus `/health/live`). `loadtests/sample-resources.sh` samples CPU/RSS for the API PID into `resource-sample.json`. The `k6-smoke` artifact includes that file, `k6-summary.json` and `k6-console.txt`. Numbers are that SHA's measurement only — not a staging capacity claim.

## API 5xx / dependency failure

1. Check `/health/live` vs `/health/ready` (ready includes migration/dependency flags when wired).
2. CloudWatch log group `/heimdall/<env>/api` — filter `level=ERROR` without dumping secrets.
3. DynamoDB throttling: check consumed capacity alarms.
4. Rollback: redeploy previous immutable ECR digest (see CI promote workflow).

## Identity / 401 storms

Confirm OIDC issuer/JWKS reachable; never enable `HEIMDALL_DEV_OWNER_AUTH` outside loopback.

## Migration gate (fresh tables, upgrades and restores)

Hosted and external DynamoDB require **both** verified records, even if
`HEIMDALL_MIGRATION_REQUIRED=false`. Neither environment completion flags,
local files, old markers nor a finished scan open this gate. The API strongly
reads the proofs at startup and about every five seconds, checking versions,
totals and hashes of physical table names, ARNs and IDs. A replaced table
invalidates its proof. Missing or invalid evidence keeps `/health/ready` and
protected routes at 503. `/health/live` stays available. The scheduler, outbox
and reconciler wait; loss after opening triggers shutdown and drain.

These are procedures for a separately approved maintenance window. Use the
same immutable API image, region and table settings for both offline commands.
Use dedicated job identities, **never** the API role. No infrastructure change
or live command is authorized by this runbook.

1. Verify backup and restore plans. Freeze membership provisioning, incident
   writers and monitor writers. Follow [exclusive maintenance](maintenance-policy.md)
   including independent revocation, draining and testing old writer denials.
2. Run `/heimdall-migrate-incident-owners` per the [incident checklist](../architecture/incident-owner-migration.md).
   Check `incident-owners/v1` in the incidents table against monitors + incidents,
   both owner indexes and deleted-monitor inventory. Keep maintenance active.
3. Run quota reconciliation below. Confirm both proofs before retiring the
   fence and starting only the quota-aware release. Do not roll back to a writer
   that ignores the fence. Never fix readiness by editing proof rows.

## Monitor quota counter reconcile

Set `HEIMDALL_MONITOR_STORE=dynamodb`, `HEIMDALL_DYNAMODB_REGION`,
`HEIMDALL_DYNAMODB_MONITORS_TABLE`, `HEIMDALL_DYNAMODB_MEMBERSHIPS_TABLE`
and `HEIMDALL_QUOTA_MIGRATION_ROLE_ARN` (the dedicated role in the deny policy).
Grant DescribeTable and Scan on both tables, GetResourcePolicy, GetItem and
transactional PutItem/UpdateItem on monitors. Keep policy administration separate.

```sh
/heimdall-reconcile-monitor-quota --dry-run --deadline 15m
/heimdall-reconcile-monitor-quota --page-size 25 --max-pages 1000 --deadline 15m
# Only after stopping the prior worker and confirming uninterrupted exclusion:
/heimdall-reconcile-monitor-quota --resume --deadline 15m
```

Dry-run inventories without writes or completion evidence. Write mode pins
the policy revision and monitors + memberships fingerprint. Each strong-read
page (1–40 rows) commits mutations and the next `MIGRATION#monitor-quota`
checkpoint together. Grants, existing registry rows and stale counters seed
zero owners. The count pass marks legacy records only if identity and version
still match. Publication replaces counters, then a separate strong recount
checks every monitor flag and a final pass compares owner totals, registry
and counter pairs. Require `verified=true`, `monitor-quota/v2`, no cursor,
matching monitor/recount/sum and owner/registry/counter totals.

Budget exhaustion or error exits nonzero; the fence does not expire.
`--resume` rotates the worker token without resetting the run. On malformed
data, investigate the reported phase and key digest under restricted access.
After repairs, interrupted exclusivity or a changed policy, re-establish
maintenance and use `--restart` for a full new generation. Never resume across
changes or clear partial rows by hand.

For a genuinely new owner, provision once with
`/heimdall-reconcile-monitor-quota --init-owner OWNER_ID` before enabling access.
This separate operator path checks for existing monitors and atomically creates
both absent records under the verified generation (requires ConditionCheckItem
and scoped PutItem). Create/delete never scan or repair counters. Missing or
disagreeing accounting requires investigation and offline reconciliation.

## Cost alarms

NAT Gateway + ALB dominate baseline cost. See [aws-cost-assumptions.md](./aws-cost-assumptions.md).

## Infrastructure collection (T015)

See `infrastructure/collector/README.md` and `infrastructure/k8s/collector/README.md`.

- **Exposure.** Reading pods reveals pod specifications, including literal environment values. `nodes/stats` reveals usage of every pod on a node. Prefer the namespace set.
- **No data or stale values.** Check the collector log for 401/403 from the exporter, certificate errors and refused batches. Values turn stale after 5 minutes.
- **Partial usage (`missing_members`).** A pod or container has state but no recent usage. Check the per-node collector of that node and whether fewer pods than desired report.
- **Refused batches.** An owner may have 5,000 infrastructure series, 1,000 resources and 32 values per dimension. Narrow namespaces or exclude devices. Idle entries expire after an hour.
- **Query too broad.** Shorten the window.
- **Leaked ingest token.** Revoke the credential, issue a new one, replace the `heimdall-ingest` Secret and restart the collector.
- **Removal.** Delete the collector objects and revoke the credential. Stored data expires with telemetry retention.
