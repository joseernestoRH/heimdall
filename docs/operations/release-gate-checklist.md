# T010 release gate checklist

**Staging acceptance is unverified without apply authorization.** Nothing in this repository has been applied. Do not mark a staging acceptance criterion passed — including the staging end-to-end gate referred to as AC-16 in other T010 notes — until José authorizes `terraform apply` and a staging run records evidence. GitHub issue #11 was not re-fetched while this file was written (API forbidden), so this list is not a copy of that issue.

| Gate | What is true in this change | Staging |
| --- | --- | --- |
| Terraform authored, no secrets in state | Modules, fmt, and validate only. Secret resources have no versions | Live plan after authorization |
| OIDC | Keycloak Demo Lab + PKCE console; ECS sets `HEIMDALL_AUTH_MODE=oidc` and `HEIMDALL_OIDC_JWKS_URL` (plan-only) | Login smoke after apply |
| Scheduler singleton | API `desired_count` is 1, min healthy 0, max 100, deployment circuit breaker | Restart drill after apply |
| DynamoDB shape | Table and GSI names match the adapter, with PITR | Not created |
| Incident owner migration | Procedure stays in the architecture doc | Do not run against production |
| Images | Dockerfiles only. Images were not published | — |
| Private API listener | HTTP on port 8080, security group limited to console tasks | Confirm before any exposure |
| Alarms | Placeholders with empty actions | Wire notifications before paging |
| Image, SBOM, secret, manifest, UID, k6 jobs | Defined in `.github/workflows/t010-release.yml`. Results exist only as artifacts for a SHA that ran. k6 numbers are that run's artifact, not a capacity claim. Manual `workflow_dispatch` prints a plan-only notice and does not apply | Not a staging pass |
| Terraform plan (OIDC) | `.github/workflows/terraform-plan.yml` (`workflow_dispatch`, confirm=`plan-only`). Requires secret `AWS_PLAN_ROLE_ARN` (scoped IAM role trusted by GitHub OIDC) and optional `TF_BACKEND_CONFIG` / var `AWS_REGION`. Uploads `tfplan` + `tfplan.txt`. **Never** runs `terraform apply` | Plan evidence when secrets exist |
| Staging end-to-end | **Unverified** | Blocked without apply authorization |

Production exposure stays blocked until that staging evidence exists. DynamoDB Local in Compose is development-only and is not a substitute for the staging gate.
