# Heimdall Roadmap

**Planning only.** Completed checkmarks below refer to design decisions, not implemented features.

## Sprint 0 — Architecture foundation
- [x] Select Heimdall and public repository.
- [x] Draft HTTP monitoring acceptance criteria.
- [x] Adopt hexagonal architecture and Go modular monolith.
- [x] Select DynamoDB as first NoSQL backend and AWS as first hosted target.
- [x] Establish platform portability: OpenShift is a monitored environment, not an application dependency.
- [ ] Review SSRF threat model, authorized destination policies and customer network boundaries.
- [ ] Validate DynamoDB keys/indexes, scheduling semantics and conditional incident writes.
- [ ] Bootstrap compilable Go application with ports/adapters and automated tests.
- [ ] Bootstrap React + TypeScript UI and CI.

## Sprint 1 — Monitoring engine
- [ ] Monitor CRUD and validation.
- [ ] DynamoDB adapter, query pagination, conditional updates and integration tests.
- [ ] Safe HTTP probes with timeout, cancellation and failure classification.
- [ ] Single scheduler and bounded workers with recovery behavior.

## Sprint 2 — Visibility
- [ ] History/status APIs, uptime and latency measures.
- [ ] React dashboard and monitor detail.
- [ ] Alert/incident state machine and durable outbox.

## Sprint 3 — Production candidate on AWS
- [ ] Authentication/authorization, rate/quota policy, audit trail.
- [ ] Webhook delivery, retry semantics and idempotency.
- [ ] OCI image, Terraform AWS environment, least-privilege IAM and CI deployment.
- [ ] Load/security testing, demo, runbook and release.

## Future — Authorized customer integration
- [ ] Identify externally reachable endpoints and permitted probes.
- [ ] Design optional private probe agent for OpenShift-hosted or other internal services, with outbound authenticated communication.
- [ ] If needed, add portable Kubernetes manifests without binding the core to OpenShift APIs.
- [ ] Evaluate additional production-grade NoSQL adapters for non-AWS self-hosting.
- [ ] Design multi-scheduler coordination, SQS/DLQ and multi-region agents.

## Future product
Public status pages, SLO reports, notifications and SaaS features.
