# T010 known limitations

1. **AWS apply not authorized** — Terraform is validate-only; no paid/live resources created (AC-16 staging unverified; release blocked).
2. **In-process rate limits** are per-replica (ADR-0007); not cluster-wide.
3. **Monitor quota** count is best-effort under concurrent creates (documented single-writer assumption).
4. **OIDC console session** — Keycloak is the reference IdP; Next.js Authorization Code+PKCE session + Go JWT membership are wired for Demo Lab. Existing Playwright console e2e still uses loopback `HEIMDALL_DEV_OWNER_AUTH` + synthetic fixtures. Demo Lab e2e is gated by `HEIMDALL_E2E_DEMO=1`.
5. **OTel OTLP exporters** are endpoint-gated stubs with bounded queue tests; full collector sidecar is optional at apply time.
6. **Non-AWS production NoSQL adapter** deferred (no production self-host parity claim).
7. **Scheduler** remains single-task; distributed leases are follow-up (post-MVP / epic #18).
