# T010 known limitations

1. **AWS apply not authorized** — Terraform is validate-only; no paid/live resources created (AC-16 staging unverified; release blocked).
2. **In-process rate limits** are per-replica (ADR-0007); not cluster-wide.
3. **Monitor quota** count is best-effort under concurrent creates (documented single-writer assumption).
4. **OIDC console session** — Go Resource Server + membership are implemented; Next.js Authorization Code+PKCE session wiring lands with Dex Compose fixture and continues to use loopback `HEIMDALL_DEV_OWNER_AUTH` for existing e2e until OIDC e2e fixtures are expanded.
5. **OTel OTLP exporters** are endpoint-gated stubs with bounded queue tests; full collector sidecar is optional at apply time.
6. **Non-AWS production NoSQL adapter** deferred (no production self-host parity claim).
7. **Scheduler** remains single-task; distributed leases are follow-up (post-MVP / epic #18).
