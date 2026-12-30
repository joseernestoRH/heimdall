# Heimdall Roadmap

**MVP accepted locally (2026-12-16):** José confirmed local acceptance of T001–T010. All ten tasks are merged to `main`, with T010 integrated via [PR #23](https://github.com/joseernestoRH/heimdall/pull/23).

**Release remains blocked:** AWS is plan-only. The [release checklist](operations/release-gate-checklist.md) still requires staging evidence. Terraform apply, paid resources, live AWS or OpenShift deployments, production exposure and customer probes require separate authorization.

## Ordered MVP execution

1. **T001** — [#2 Go hexagonal backend foundation](https://github.com/joseernestoRH/heimdall/issues/2)
2. **T002** — [#4 SSRF threat model and HTTP probe contract](https://github.com/joseernestoRH/heimdall/issues/4) (policy docs; probe implementation is T005)
3. **T003** — [#3 DynamoDB NoSQL persistence adapter](https://github.com/joseernestoRH/heimdall/issues/3)
4. **T004** — [#5 Monitor CRUD API](https://github.com/joseernestoRH/heimdall/issues/5)
5. **T005** — [#6 Hardened HTTP probe](https://github.com/joseernestoRH/heimdall/issues/6)
6. **T006** — [#7 Single-instance scheduler / bounded worker pool](https://github.com/joseernestoRH/heimdall/issues/7)
7. **T007** — [#8 Monitoring history, metrics and uptime](https://github.com/joseernestoRH/heimdall/issues/8)
8. **T008** — [#9 Incident state machine and durable alert outbox](https://github.com/joseernestoRH/heimdall/issues/9)
9. **T009** — [#10 React/TypeScript dashboard](https://github.com/joseernestoRH/heimdall/issues/10)
10. **T010** — [#11 Production readiness, security and AWS deployment planning](https://github.com/joseernestoRH/heimdall/issues/11)

## Post-MVP roadmap

[Epic #18](https://github.com/joseernestoRH/heimdall/issues/18) extends Heimdall from HTTP monitoring to an open, self-hostable observability platform. Review this roadmap and the [ordered backlog](governance/ordered-backlog.md) together before each next implementation. The backlog records priorities and dependencies; each linked issue defines its acceptance criteria and tests.

- **T011–T012 · Private and synthetic monitoring.** [T011 private monitoring agents](https://github.com/joseernestoRH/heimdall/issues/24) connect outbound and check only locally approved destinations (merged). [T012 advanced synthetic monitoring](https://github.com/joseernestoRH/heimdall/issues/25) was accepted and [merged via PR #37](https://github.com/joseernestoRH/heimdall/pull/37) on 2026-12-26.
- **T013–T015 · Telemetry and applications.** [T013 OpenTelemetry ingestion](https://github.com/joseernestoRH/heimdall/issues/26) delivers authenticated OTLP ingest, owner-scoped query and basic trace retrieval; it was accepted and [merged via PR #40](https://github.com/joseernestoRH/heimdall/pull/40) on 2026-12-28. [T014 application performance monitoring](https://github.com/joseernestoRH/heimdall/issues/27) was accepted and [merged via PR #41](https://github.com/joseernestoRH/heimdall/pull/41) on 2026-12-29. [T015 infrastructure and Kubernetes monitoring](https://github.com/joseernestoRH/heimdall/issues/28) adds infrastructure context without making Kubernetes a runtime requirement; it was accepted and [merged via PR #42](https://github.com/joseernestoRH/heimdall/pull/42) on 2026-12-29.
- **T016–T018 · Diagnosis and reliability.** [T016 distributed tracing and service maps](https://github.com/joseernestoRH/heimdall/issues/29) was accepted and [merged via PR #45](https://github.com/joseernestoRH/heimdall/pull/45) (`85a21b8`). [Issue #29](https://github.com/joseernestoRH/heimdall/issues/29) is closed. It adds trace search, hierarchical detail and a service map built only from stored parent-child spans. [T017 centralized logs](https://github.com/joseernestoRH/heimdall/issues/30) is in progress on `feat/t017-logs` and is not accepted. [T018 service objectives, agreements and error budgets](https://github.com/joseernestoRH/heimdall/issues/31) stays planned.
- **T019–T021 · User experience and operations.** Follow [T019 browser and real user monitoring](https://github.com/joseernestoRH/heimdall/issues/32) with [T020 AI-powered incident intelligence](https://github.com/joseernestoRH/heimdall/issues/33) and [T021 multi-tenancy, billing and enterprise management](https://github.com/joseernestoRH/heimdall/issues/34).

## Confirmed architecture

- Hexagonal Ports & Adapters in Go, modular-monolith runtime initially.
- DynamoDB remains the control-plane store; DynamoDB Local is for development and tests. T013 selects ClickHouse for local telemetry storage ([ADR-0014](adr/0014-telemetry-storage.md)). Existing DynamoDB control-plane tables are not migrated.
- AWS is the first hosted deployment target; OpenShift is a monitored environment **not** a required platform.
- Customer integration requires explicit authorization and private-network controls.
- Preserve [tenant isolation](adr/0006-rbac-tenant-isolation.md) from the first private agent and before any multi-tenant ingestion. T021 adds enterprise management; it does not defer access controls.
- Console read models: [ADR-0004](adr/0004-console-read-models.md).
