# T010 known limitations

1. **AWS apply not authorized** — Terraform is validate-only; no paid/live resources created (AC-16 staging unverified; release blocked).
2. **In-process rate limits** are per-replica (ADR-0007); not cluster-wide.
3. **Monitor quota** is atomic per owner (memory lock / DynamoDB conditional counter). DynamoDB rows written only through repository `Create` are outside that counter. Rate limits stay per-replica.
4. **OIDC console session** — Keycloak is the reference IdP; Next.js Authorization Code+PKCE session + Go JWT membership are wired for Demo Lab. Existing Playwright console e2e still uses loopback `HEIMDALL_DEV_OWNER_AUTH` + synthetic fixtures. Demo Lab e2e stays gated by `HEIMDALL_E2E_DEMO=1` and runs in `.github/workflows/demo-lab.yml`.
5. **OTel** — when `HEIMDALL_OTEL_ENDPOINT` is set the API installs OTLP HTTP trace/metric exporters and low-cardinality RED metrics (route template + status class only). Without an endpoint the SDK stays no-op. Collector/sidecar and CloudWatch dashboards remain apply-time.
6. **Non-AWS production NoSQL adapter** deferred (no production self-host parity claim).
7. **Scheduler** remains single-task; distributed leases are follow-up (post-MVP / epic #18).
