# T010 acceptance matrix — [PR #23](https://github.com/joseernestoRH/heimdall/pull/23)

Source: [T010](https://github.com/joseernestoRH/heimdall/issues/11). Staging stays blocked. No live AWS plan, apply, paid resource, production exposure or OpenShift deployment. Demo Lab uses Keycloak.

Third-review implementation evidence: [`0f928fa7a27286a5f42c26ef8cd47cd92aaa2019`](https://github.com/joseernestoRH/heimdall/commit/0f928fa7a27286a5f42c26ef8cd47cd92aaa2019). The [PR checks](https://github.com/joseernestoRH/heimdall/pull/23/checks) and PR description record CI for the head including this matrix. Previous green baseline: `3a0dbbceed16bf0e3d01c36c2a38195bc3b17afb`.

- Locally passed: `cd backend && go build ./... && go vet ./... && HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1 go test -race -count=1 ./...` with isolated DynamoDB Local. Policy validation used offline SDK fixtures, not AWS.
- Locally passed: `python3 infrastructure/aws/terraform/test_plan_summary.py` and YAML/Bash syntax checks. [Plan prerequisites](terraform-plan.md) remain external; no dispatch.

| ID | Criterion | Status | Evidence |
| --- | --- | --- | --- |
| AC-01 | Approved account: review `terraform plan` before apply; no secrets in the repo | Partial | Protected main + Environment gate, scoped OIDC trust requirements, secret inputs via environment, SHA/counts only. No live plan |
| AC-02 | Deployment probes only authorized test endpoints | Blocked for staging | Local health and demo fixtures only |
| AC-03 | Restart or scale keeps state; no second scheduler | Partial | ECS desired 1; K8s Recreate; Demo Lab API + DynamoDB restart tests in `demo-lab.spec.ts`. No live cluster |
| AC-04 | API/deploy failure has logs, alarms, rollback | Partial | Runbooks + CW dashboard/alarms (actions empty). No live rollback |
| AC-05 | Release evidence: tests, cost, security, limitations | Partial | Release workflow jobs; `known-limitations.md`. CI artifacts after Actions runs |
| AC-06 | Bad tokens / missing membership denied; no prod dev bypass | In tree | Auth + `/api/v1/me` |
| AC-07 | Viewer/operator/admin across two owners; audit no secrets | In tree | Demo Lab / memberships |
| AC-08 | Quota, rate limit, SSRF bounded | Locally tested | `TestQuotaMigrationIntegration`: legacy rows, zero/stale owners, interruption/resume, competing writes, deleted rows, malformed records, missing counters and explicit onboarding. AWS legacy-writer denial still requires staging |
| AC-09 | Migration dry-run non-mutating; resume; conflicts before ready | Locally tested | Incident history + index recount and quota checkpoint + independent recount. Both versioned physical dataset proofs required. Incomplete, foreign and lost evidence block protected API and workers |
| AC-10 | Compose + non-root images; shutdown budget | Partial | Dockerfiles; UID `12345` smoke for API and web in CI |
| AC-11 | At most one scheduler; durable state/outbox | Partial | Recreate + deferred scheduler; Demo Lab DynamoDB restart |
| AC-12 | Terraform describes target; plan before apply | Partial | Backend-free fmt/validate and sanitizer tests on PR. Protected manual plan requires separate configuration and approval |
| AC-13 | Dependency failure in telemetry; no sensitive labels | Updated | Probe/reconcile/migration OTel metrics; RED route+status only |
| AC-14 | CI suites/scans; staging deploy manual | Per SHA | Go CI, Frontend CI, Demo Lab and T010 release checks must all succeed on the review head. Manual staging remains blocked |
| AC-15 | Local load: throughput, latency, errors, resources | CI evidence | `k6-smoke` artifact: `k6-summary.json`, `k6-console.txt`, `resource-sample.json`; not a staging capacity claim |
| AC-16 | Approved staging end-to-end | Blocked | Unverified |
| AC-17 | PR lists limitations; no unpaid production exposure | Met as docs | `known-limitations.md` |
| AC-18 | Same OCI; K8s validate; restricted UID; cluster smoke unverified | Partial | kubeconform + UID API/web CI; OpenShift smoke unverified |
| AC-19 | Local Keycloak login and isolation | In tree | Demo Lab Keycloak PKCE |
| AC-20 | Demo Compose Keycloak/console/API/persistence/fixtures | In tree | `demo-lab.yml` |
| AC-21 | Fault injection measured latency/incidents/webhooks | In tree | `demo-lab.spec.ts` |
| AC-22 | Fixture exceptions demo-only | In tree | demolab tag |
| AC-23 | Restart keeps history; seed idempotent; screenshots | Updated | DynamoDB restart + seed re-run tests; screenshots under `test-results/` uploaded by demo-lab workflow |
