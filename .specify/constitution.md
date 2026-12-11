# Heimdall Engineering Constitution

**Version:** 0.2.0 (project-specific draft; Spec-Kit tooling not yet installed)

1. **Specification-first:** document behavior, acceptance criteria, risks and out-of-scope items before implementation.
2. **Hexagonal architecture:** domain and use cases have no imports from web frameworks, database SDKs or AWS infrastructure. Infrastructure adapters depend on internal ports.
3. **NoSQL access-pattern discipline:** model DynamoDB around queries, consistency, capacity, idempotency, TTL and recovery; avoid table scans on hot paths.
4. **Cloud security by design:** IAM least privilege, no static credentials, secure egress, protection against SSRF, rate limits and reviewed cost controls.
5. **Operational truthfulness:** label plans, implemented functionality, measurements and deployments accurately.
6. **Reliability semantics:** document retries, backoff, deduplication, transactions, eventual consistency and graceful shutdown.
7. **Deterministic tests:** use fakes/mocks for core logic, DynamoDB Local for adapter tests, Go race detector for concurrent workers.
8. **Small reviewable changes:** feature branches, pull requests, CI, ADRs and clear release notes.
9. **Modularity before distribution:** one deployable can satisfy hexagonal boundaries; add remote services only after evidence.

When changing a principle or infrastructure choice, update the corresponding ADR and notify reviewers.
