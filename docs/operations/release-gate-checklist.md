# T010 release gate checklist

**Staging acceptance is unverified without separate authorization.** AC-16 of [T010](https://github.com/joseernestoRH/heimdall/issues/11) remains blocked pending approved staging evidence.

| Gate | What is true in this change | Staging |
| --- | --- | --- |
| Terraform authored, no secrets in state | Modules, fmt, and validate only. Secret resources have no versions | Live plan after authorization |
| OIDC | Keycloak Demo Lab + PKCE console; ECS sets `HEIMDALL_AUTH_MODE=oidc` and `HEIMDALL_OIDC_JWKS_URL` (plan-only) | Login smoke after apply |
| Scheduler singleton | API `desired_count` is 1, min healthy 0, max 100, deployment circuit breaker | Restart drill after apply |
| DynamoDB shape | Table and GSI names match the adapter, with PITR | Not created |
| Migration readiness | [Both versioned dataset proofs](runbooks.md) required before protected API or workers | Validate legacy-writer exclusion, recovery and both jobs in separately approved staging |
| Images | Dockerfiles only. Images were not published | — |
| Private API listener | HTTP on port 8080, security group limited to console tasks | Confirm before any exposure |
| Alarms | Placeholders with empty actions | Wire notifications before paging |
| Image, SBOM, secret, manifest, UID, k6 jobs | Defined in `.github/workflows/t010-release.yml`. Results exist only as artifacts for a SHA that ran. k6 numbers are that run's artifact, not a capacity claim. Manual `workflow_dispatch` prints a plan-only notice and does not apply | Not a staging pass |
| Terraform plan (OIDC) | [Protected manual workflow](terraform-plan.md); sanitized evidence only. No binary or raw plan upload. Never apply | Environment, trust, backend and live plan unverified |
| Staging end-to-end | **Unverified** | Blocked without apply authorization |

Production exposure stays blocked until that staging evidence exists. DynamoDB Local in Compose is development-only and is not a substitute for the staging gate.
