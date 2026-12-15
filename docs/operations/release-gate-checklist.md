# T010 release gate checklist

| Gate | Local evidence | Staging (requires apply auth) |
| --- | --- | --- |
| AC-01 Terraform plan reviewed, no secrets | `terraform fmt/validate` | live `plan` in account |
| AC-06/07 OIDC + RBAC | unit/IT | login smoke |
| AC-08 quotas/SSRF | unit + SSRF suite | — |
| AC-09 migration | dry-run/resume tests | live migrate |
| AC-10 Compose/images | local build/e2e | — |
| AC-11 scheduler singleton | TF validation + unit | restart drill |
| AC-12 architecture | TF + ADR-0008 | — |
| AC-13 telemetry | OTel setup tests | CW alarms |
| AC-14 CI SHA | GHA | — |
| AC-15 load test | k6 local report | — |
| AC-16 staging E2E | **BLOCKED** | when authorized |
| AC-17 limitations | this PR | — |

**Status:** Production release **blocked** until staging authorization and AC-16 evidence.
