# T010 acceptance matrix (paste into PR #23)

Source: GitHub issue [#11](https://github.com/joseernestoRH/heimdall/issues/11). Staging rows stay blocked. No `terraform apply`, paid resource, or OpenShift deploy was run. Demo Lab IdP is **Keycloak** (not Dex).

Local evidence (branch `feat/t010-production-readiness`):

- `cd backend && go test ./... -count=1` — all packages ok (including `monitorquota`, `otel`, `httpprobe`, `cmd/heimdall`)
- `cd frontend && npx tsc --noEmit` — exit 0
- `cd frontend && npx vitest run` — 20 files, 105 tests passed
- Workflows: `.github/workflows/t010-release.yml` (SBOM/Trivy via `aquasec/trivy:0.58.2` OCI/kubeconform/UID API+web/k6 api-smoke + resource-sample), `.github/workflows/terraform-plan.yml` (OIDC plan-only), `.github/workflows/demo-lab.yml` (Keycloak PKCE E2E + screenshots artifact)
- Evidence SHA: update after the CI-green push. DynamoDB Local compose healthcheck gates API start.

| ID | Criterion | Status | Evidence |
| --- | --- | --- | --- |
| AC-01 | Approved account: review `terraform plan` before apply; no secrets in the repo | Partial | `terraform-plan.yml` OIDC + artifact when `AWS_PLAN_ROLE_ARN` set. Validate-only on PR. Never apply |
| AC-02 | Deployment probes only authorized test endpoints | Blocked for staging | Local health and demo fixtures only |
| AC-03 | Restart or scale keeps state; no second scheduler | Partial | ECS desired 1; K8s Recreate; Demo Lab API + DynamoDB restart tests in `demo-lab.spec.ts`. No live cluster |
| AC-04 | API/deploy failure has logs, alarms, rollback | Partial | Runbooks + CW dashboard/alarms (actions empty). No live rollback |
| AC-05 | Release evidence: tests, cost, security, limitations | Partial | Release workflow jobs; `known-limitations.md`. CI artifacts after Actions runs |
| AC-06 | Bad tokens / missing membership denied; no prod dev bypass | In tree | Auth + `/api/v1/me` |
| AC-07 | Viewer/operator/admin across two owners; audit no secrets | In tree | Demo Lab / memberships |
| AC-08 | Quota, rate limit, SSRF bounded | Updated | Atomic `CreateUnderQuota`; `heimdall-reconcile-monitor-quota` for pre-T010 counters |
| AC-09 | Migration dry-run non-mutating; resume; conflicts before ready | Updated | Checkpoint migrate job; scheduler deferred until ready; ECS/K8s `MIGRATION_REQUIRED` |
| AC-10 | Compose + non-root images; shutdown budget | Partial | Dockerfiles; UID `12345` smoke for API and web in CI |
| AC-11 | At most one scheduler; durable state/outbox | Partial | Recreate + deferred scheduler; Demo Lab DynamoDB restart |
| AC-12 | Terraform describes target; plan before apply | Partial | Plan workflow OIDC; validate on PR |
| AC-13 | Dependency failure in telemetry; no sensitive labels | Updated | Probe/reconcile/migration OTel metrics; RED route+status only |
| AC-14 | CI suites/scans; staging deploy manual | Workflow authored | Release + plan-only dispatch; Trivy via `aquasec/trivy:0.58.2`; DynamoDB Local healthy before API |
| AC-15 | Local load: throughput, latency, errors, resources | Job authored | `loadtests/api-smoke.js` + `sample-resources.sh` → k6-summary + resource-sample artifacts |
| AC-16 | Approved staging end-to-end | Blocked | Unverified |
| AC-17 | PR lists limitations; no unpaid production exposure | Met as docs | `known-limitations.md` |
| AC-18 | Same OCI; K8s validate; restricted UID; cluster smoke unverified | Partial | kubeconform + UID API/web CI; OpenShift smoke unverified |
| AC-19 | Local Keycloak login and isolation | In tree | Demo Lab Keycloak PKCE (not Dex) |
| AC-20 | Demo Compose Keycloak/console/API/persistence/fixtures | In tree | `demo-lab.yml` |
| AC-21 | Fault injection measured latency/incidents/webhooks | In tree | `demo-lab.spec.ts` |
| AC-22 | Fixture exceptions demo-only | In tree | demolab tag |
| AC-23 | Restart keeps history; seed idempotent; screenshots | Updated | DynamoDB restart + seed re-run tests; screenshots under `test-results/` uploaded by demo-lab workflow |
