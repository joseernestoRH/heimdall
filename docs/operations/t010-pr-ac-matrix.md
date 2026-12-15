# T010 acceptance matrix (paste into the PR)

Source: GitHub issue [#11](https://github.com/joseernestoRH/heimdall/issues/11), body read 2026-12-15. This file is not a GitHub comment. Staging rows stay blocked. No `terraform apply`, paid resource, or OpenShift deploy was run.

Local Go evidence from this change (backend module):

- `go test -count=1 ./internal/platform/otel/ ./internal/adapters/inbound/scheduler/ ./internal/application/usecases/` — ok (0.342s, 0.802s, 0.887s)
- `go test -count=1 -race ./internal/platform/otel/` — ok (1.444s)
- `go test -count=1 ./internal/adapters/inbound/http/` — ok (2.906s)
- `go vet` on those packages plus `./cmd/heimdall`, and `go build ./cmd/heimdall` — exit 0

`k6` and `kubeconform` are not installed on this machine. No load-test numbers are recorded here. GitHub Actions for this SHA was not executed here.

| ID | Criterion | Status | Evidence |
| --- | --- | --- | --- |
| AC-01 | Approved account: review `terraform plan` before apply; no secrets in the repo | Partial | `terraform fmt/validate` job only. No plan and no apply in this session |
| AC-02 | Deployment probes only authorized test endpoints | Blocked for staging | Local health and demo fixtures only. Staging probes not authorized |
| AC-03 | Restart or scale keeps state and does not run a second scheduler | Partial | ECS `desired_count` 1 in Terraform (not applied). API Deployment `replicas: 1` and `strategy: Recreate`. No live restart |
| AC-04 | API or deploy failure has logs, alarms, and rollback steps | Partial | `docs/operations/runbooks.md`. Alarm actions are placeholders. No live rollback |
| AC-05 | Release evidence includes tests, cost controls, security checks, and known limitations | Partial | Workflow jobs below. `docs/operations/known-limitations.md`. CI artifacts do not exist until Actions runs |
| AC-06 | Bad, expired, or wrong-audience tokens and missing membership are denied; production cannot enable the dev owner bypass | In tree | Auth packages. Not re-run in this F6/F7 pass |
| AC-07 | Viewer, operator, and admin across two owners; audit has no secrets | In tree | Not re-run in this pass |
| AC-08 | Quota, rate limit, and SSRF rejection stay bounded | In tree | Not re-run in this pass |
| AC-09 | Migration dry-run is non-mutating; resume is idempotent; conflicts are reported before readiness | In tree | Not re-run in this pass |
| AC-10 | Clean checkout: Compose and non-root images; shutdown inside the documented budget | Partial | Dockerfiles exist. Arbitrary UID smoke is CI-only and was not run here |
| AC-11 | At most one scheduler across rollout; durable state and outbox survive | Partial | API `Recreate`, `preStop` `/bin/sleep 5`, `terminationGracePeriodSeconds: 35`. No cluster rollout |
| AC-12 | Terraform describes server-rendered Next.js, TLS, private tasks, least privilege, secrets, backups, and cost controls; plan before apply | Partial | Validate only. No apply |
| AC-13 | Dependency failure shows up in telemetry and runbooks; no sensitive or high-cardinality labels | Updated locally | OTLP HTTP when `HEIMDALL_OTEL_ENDPOINT` is set. Empty and invalid endpoints return a no-op shutdown. Route template and status class only. Tests listed above. No live collector |
| AC-14 | CI suites and scans pass for the SHA; staging deploy is manual | Workflow authored | Image build, Trivy, SBOM, gitleaks, kubeconform, UID smoke, k6 artifact. `workflow_dispatch` prints a plan-only notice and does not apply. Actions not run here |
| AC-15 | Reproducible local load test reports workload, latency, errors, resources, and limits; no invented benchmarks | Job authored, not measured here | `loadtests/smoke.js`. k6 is not installed locally, so this session has no p95, p99, or error rate |
| AC-16 | Approved staging: OIDC, CRUD, probe, incident, alert, migration, restart, restore, rollback | Blocked | Unverified. Release stays blocked |
| AC-17 | PR lists limitations and post-MVP scope; no production exposure or paid resources without approval | Met as docs | `known-limitations.md`, roadmap. No apply in this change |
| AC-18 | Same OCI images; Kubernetes manifests validate; restricted UID checked locally where possible; cluster smoke unverified | Partial | `infrastructure/k8s/api-deployment.yaml` Recreate + preStop. kubeconform and `docker run --user 12345:12345` are CI steps, not run here. OpenShift smoke unverified |
| AC-19 | Local Keycloak login and role/tenant isolation; no production dev bypass | In tree, gated | `HEIMDALL_E2E_DEMO=1`. Not run here |
| AC-20 | Demo Compose starts Keycloak, console, API, persistence, and fixtures; seeded monitors produce persisted checks | In tree | Not run here |
| AC-21 | Controller fault sequence produces measured latency, incidents, and real webhook deliveries | In tree | Not run here |
| AC-22 | Fixture exceptions stay on the demo build; production artifacts reject private targets | In tree | Not re-run here |
| AC-23 | Restart keeps history; seed is idempotent; reset is explicit; isolation holds; screenshots exist | Partial | Behavior is in tree. Screenshots and a restart drill were not produced here |
