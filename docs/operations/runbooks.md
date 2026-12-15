# Heimdall operations runbooks (T010)

## Release gate

See [release-gate-checklist.md](./release-gate-checklist.md). Staging smoke/restore/rollback remain **unverified** until José authorizes `terraform apply` and staging access (AC-16).

## Scheduler singleton

ECS service `heimdall-api` must keep `desired_count = 1` and deployment `minimumHealthyPercent=0` / `maximumPercent=100` so two schedulers do not overlap (ADR-0008). Alarm if desired/running count ≠ 1.

## API 5xx / dependency failure

1. Check `/health/live` vs `/health/ready` (ready includes migration/dependency flags when wired).
2. CloudWatch log group `/heimdall/<env>/api` — filter `level=ERROR` without dumping secrets.
3. DynamoDB throttling: check consumed capacity alarms.
4. Rollback: redeploy previous immutable ECR digest (see CI promote workflow).

## Identity / 401 storms

Confirm OIDC issuer/JWKS reachable; never enable `HEIMDALL_DEV_OWNER_AUTH` outside loopback.

## Incident owner migration

```bash
heimdall-migrate-incident-owners --dry-run --deadline 30m
heimdall-migrate-incident-owners --deadline 30m --resume-cursor "$CURSOR"
```

Fail readiness if conflicts remain. Procedure: [incident-owner-migration.md](../architecture/incident-owner-migration.md).

## Cost alarms

NAT Gateway + ALB dominate baseline cost. See [aws-cost-assumptions.md](./aws-cost-assumptions.md).
