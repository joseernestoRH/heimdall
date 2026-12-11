# Heimdall Roadmap

**Design status only.** Checked items represent documentation decisions, not shipping features.

## Sprint 0 — Architecture foundation
- [x] Select Heimdall and public repository.
- [x] Draft HTTP monitoring user stories and acceptance criteria.
- [x] Adopt hexagonal architecture with inbound/outbound adapters.
- [x] Select DynamoDB as primary non-relational store; draft access patterns.
- [x] Choose AWS ECS Fargate / S3 + CloudFront as hosting target.
- [ ] Review threat model, SSRF policies and allowed target scopes.
- [ ] Confirm DynamoDB indexes, scheduling acquisition and consistency requirements.
- [ ] Bootstrap buildable Go project with domain, use cases, ports, adapters and tests.
- [ ] Bootstrap React/TypeScript UI.
- [ ] Add CI and local DynamoDB integration test service.

## Sprint 1 — Monitoring
- [ ] Monitor CRUD REST handlers and app use cases.
- [ ] DynamoDB repository adapter: access patterns, pagination, conditional writes.
- [ ] HTTP probe with deadlines and safe destination handling.
- [ ] Single-instance scheduler and bounded worker pool.
- [ ] Deterministic unit and DynamoDB Local integration tests.

## Sprint 2 — Visibility
- [ ] History and incident read APIs.
- [ ] React dashboard for monitor state and history.
- [ ] Latency trends, uptime windows and retention controls.

## Sprint 3 — Reliability and AWS release
- [ ] Incident transitions and conditional, atomic alert outbox writes.
- [ ] Webhook retries, idempotency key and SSRF protection.
- [ ] GitHub Actions, image builds, security and load tests.
- [ ] Terraform AWS blueprint and deployment with reviewed cost/permissions.
- [ ] Demo, user guide, tagged release and documented caveats.

## Later
Separate scheduler/workers, SQS, distributed leases, multi-region agents, public status pages, advanced metrics, notifications and SaaS features.
