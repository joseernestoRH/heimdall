# T010 known limitations

1. **AWS apply not authorized** — Terraform is validate-only; no paid/live resources created (AC-16 staging unverified; release blocked).
2. **In-process rate limits** are per-replica (ADR-0007); not cluster-wide.
3. **Monitor quota** is atomic per owner (memory lock / DynamoDB conditional counter). DynamoDB rows written only through repository `Create` are outside that counter. Rate limits stay per-replica.
4. **OIDC console session** — Keycloak is the reference IdP; Next.js Authorization Code+PKCE session + Go JWT membership are wired for Demo Lab. Existing Playwright console e2e still uses loopback `HEIMDALL_DEV_OWNER_AUTH` + synthetic fixtures. Demo Lab e2e stays gated by `HEIMDALL_E2E_DEMO=1` and runs in `.github/workflows/demo-lab.yml`.
5. **OTel** exports when `HEIMDALL_OTEL_ENDPOINT` is a usable http(s) URL or `host:port`. Empty and invalid endpoints stay no-op. Failed exports are dropped and counted. RED labels are route template and status class. Check duration, reconcile/migration gauges, the console JS SDK, a collector sidecar, and CloudWatch dashboards are not applied.
6. **Non-AWS production NoSQL adapter** deferred (no production self-host parity claim).
7. **Scheduler** remains single-task; distributed leases are follow-up (post-MVP / epic #18).
