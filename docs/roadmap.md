# Roadmap

The items below are **planned**, not implemented.

## Sprint 0 — Product foundation
- [x] Agree on name Heimdall, purpose, initial MVP.
- [x] Draft functional specification and acceptance criteria.
- [x] Document initial architecture and ADR-0001.
- [ ] Review URL/SSRF threat model and decide trusted-deployment assumptions.
- [ ] Approve API contract and database schema.
- [ ] Bootstrap compilable Go backend and React/TypeScript frontend.
- [ ] Add baseline unit tests and GitHub Actions CI.

## Sprint 1 — Monitoring engine
- [ ] Monitor CRUD REST endpoints and validation.
- [ ] PostgreSQL migrations and storage adapters.
- [ ] HTTP checking with timeout, failure classification, cancellation.
- [ ] Scheduler with bounded worker pool.
- [ ] Deterministic tests for scheduling and retries.

## Sprint 2 — Operational visibility
- [ ] Status summary and monitor history APIs.
- [ ] React dashboard and monitor management.
- [ ] Latency trends, uptime calculations, accessible error/loading UI.

## Sprint 3 — Incidents and release
- [ ] Incident state machine and reliable event recording.
- [ ] Webhook configuration, retries, deduplication and security checks.
- [ ] Docker Compose, integration tests, CI, security review.
- [ ] Tagged MVP release, documented limitations, demo, benchmarks.

## Future
Distributed agents, multi-region checks, WebSockets, Prometheus integration, status pages, and paid hosted services.
