# Heimdall operations runbooks (T010)

## Release gate

See [release-gate-checklist.md](./release-gate-checklist.md). Staging smoke/restore/rollback remain **unverified** until José authorizes `terraform apply` and staging access (AC-16).

## Scheduler singleton

ECS service `heimdall-api` must keep `desired_count = 1` and deployment `minimumHealthyPercent=0` / `maximumPercent=100` so two schedulers do not overlap (ADR-0008). Alarm if desired/running count ≠ 1.

The Kubernetes API Deployment uses `strategy: Recreate`, `replicas: 1`, a 5s `preStop` sleep, and `terminationGracePeriodSeconds: 35` (5s sleep plus the 30s process drain). See `infrastructure/k8s/README.md`.

## Telemetry

Set `HEIMDALL_OTEL_ENDPOINT` to an OTLP HTTP URL (`http://collector:4318` or `https://…`). Leave it unset to disable export. Metric attributes are route template, status class, and method. Do not add owner IDs or raw URLs. Export drops are warnings (`opentelemetry export dropped`); they do not fail the request. `/health/live` is process-only. `/health/ready` is the dependency/migration signal.

## Local load smoke

`.github/workflows/t010-release.yml` job `k6-smoke` runs `loadtests/api-smoke.js` against a loopback API with `HEIMDALL_DEV_OWNER_AUTH=true` (memory store, scheduler on, authenticated list/create/get plus `/health/live`). `loadtests/sample-resources.sh` samples CPU/RSS for the API PID into `resource-sample.json`. Artifacts: `k6-summary` and `resource-sample`. Numbers are that SHA's measurement only — not a staging capacity claim.

## API 5xx / dependency failure

1. Check `/health/live` vs `/health/ready` (ready includes migration/dependency flags when wired).
2. CloudWatch log group `/heimdall/<env>/api` — filter `level=ERROR` without dumping secrets.
3. DynamoDB throttling: check consumed capacity alarms.
4. Rollback: redeploy previous immutable ECR digest (see CI promote workflow).

## Identity / 401 storms

Confirm OIDC issuer/JWKS reachable; never enable `HEIMDALL_DEV_OWNER_AUTH` outside loopback.

## Incident owner migration

The API image contains `/heimdall-migrate-incident-owners`. Do not `terraform apply` as part of this job. Run it as a one-shot task with the API task role (Scan, conditional UpdateItem, GetItem, PutItem on the checkpoint item, DescribeTable) and **without** serving traffic from that task.

`/health/live` stays up while the gate is closed. `/health/ready` is 503 when `HEIMDALL_MIGRATION_REQUIRED=true` until any one of these is true:

- `HEIMDALL_MIGRATION_COMPLETED=true`
- `HEIMDALL_MIGRATION_MARKER_PATH` exists and contains `true`, `completed`, or JSON `{"completed":true}` (not a dry-run checkpoint)
- the checkpoint file (`HEIMDALL_MIGRATE_CHECKPOINT_URI=file://...`) has `"completed":true`
- a DynamoDB marker item exists: `monitorId=MIGRATION#incident-owners`, `incidentSk=MARKER`, `status=completed`

The process polls the file and DynamoDB marker about every 5 seconds and then calls `SetReady(true)`. On a read-only root filesystem put the marker file on a writable mount such as `/tmp`.

```bash
# Same image as the API. Override the entrypoint; do not apply Terraform.
docker run --rm --entrypoint /heimdall-migrate-incident-owners \
  -e HEIMDALL_MONITOR_STORE=dynamodb \
  -e HEIMDALL_DYNAMODB_REGION=us-east-1 \
  -e HEIMDALL_DYNAMODB_INCIDENTS_TABLE=heimdall-incidents \
  -e HEIMDALL_DYNAMODB_MONITORS_TABLE=heimdall-monitors \
  -e HEIMDALL_DYNAMODB_ALERT_EVENTS_TABLE=heimdall-alert-events \
  -e HEIMDALL_MIGRATE_CHECKPOINT_URI=heimdall-incidents \
  heimdall-api:local --dry-run --deadline 30m

docker run --rm --entrypoint /heimdall-migrate-incident-owners \
  -e HEIMDALL_MONITOR_STORE=dynamodb \
  -e HEIMDALL_DYNAMODB_REGION=us-east-1 \
  -e HEIMDALL_DYNAMODB_INCIDENTS_TABLE=heimdall-incidents \
  -e HEIMDALL_DYNAMODB_MONITORS_TABLE=heimdall-monitors \
  -e HEIMDALL_DYNAMODB_ALERT_EVENTS_TABLE=heimdall-alert-events \
  -e HEIMDALL_MIGRATE_CHECKPOINT_URI=file:///tmp/heimdall-owner-checkpoint.json \
  -e HEIMDALL_MIGRATION_MARKER_PATH=/tmp/heimdall-migration-complete \
  -v heimdall-migrate:/tmp \
  heimdall-api:local --deadline 30m
```

`HEIMDALL_MIGRATE_CHECKPOINT_URI` is required. Use `file://` plus an absolute path, or a DynamoDB table name with the incidents key schema (`monitorId`, `incidentSk`). The job refuses to start unless `ownerOpenedAt-index` and `ownerOpen-index` are `ACTIVE`. After each successful page it writes the cursor plus examined, updated, unattributable, and conflicts counts. A killed job resumes from that checkpoint. `--resume-cursor` overrides the stored cursor. The final log line `migration summary` includes unattributable, conflicts, and approximate `DescribeTable` item counts.

A finished non-dry-run with `conflicts=0` writes the marker item (and the marker file when `HEIMDALL_MIGRATION_MARKER_PATH` is set). Leave `HEIMDALL_MIGRATION_REQUIRED=true` on the API until that marker exists. Exit 1 if conflicts remain or the deadline fires with a non-empty cursor.

Build the one-shot image explicitly with `docker build --target migrate` when the entrypoint should be the migration binary. The default image target stays the API and still contains `/heimdall-migrate-incident-owners`.

Procedure: [incident-owner-migration.md](../architecture/incident-owner-migration.md).

## Monitor quota counter reconcile

Pre-T010 monitors created with plain `Create` do not reserve `QUOTA#ownerId`. Before relying on hosted caps, run the one-shot job (API create path stays `CreateUnderQuota` only):

```bash
docker run --rm --entrypoint /heimdall-reconcile-monitor-quota \
  -e HEIMDALL_MONITOR_STORE=dynamodb \
  -e HEIMDALL_DYNAMODB_REGION=us-east-1 \
  -e HEIMDALL_DYNAMODB_MONITORS_TABLE=heimdall-monitors \
  heimdall-api:local --dry-run

docker run --rm --entrypoint /heimdall-reconcile-monitor-quota \
  -e HEIMDALL_MONITOR_STORE=dynamodb \
  -e HEIMDALL_DYNAMODB_REGION=us-east-1 \
  -e HEIMDALL_DYNAMODB_MONITORS_TABLE=heimdall-monitors \
  heimdall-api:local
```

The job Scans real monitor rows (skips `QUOTA#`), upserts each owner counter to the observed total, and sets `quotaCounted=true` so deletes decrement. Prefer `docker build --target reconcile-quota` when the entrypoint should be that binary.

## Cost alarms

NAT Gateway + ALB dominate baseline cost. See [aws-cost-assumptions.md](./aws-cost-assumptions.md).
