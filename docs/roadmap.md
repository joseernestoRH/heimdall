# Heimdall Roadmap

**Status (2026-12-15):** T001–T008 are implemented and merged to `main` (PRs [#13](https://github.com/joseernestoRH/heimdall/pull/13), [#14](https://github.com/joseernestoRH/heimdall/pull/14), [#15](https://github.com/joseernestoRH/heimdall/pull/15), [#16](https://github.com/joseernestoRH/heimdall/pull/16), [#17](https://github.com/joseernestoRH/heimdall/pull/17), [#19](https://github.com/joseernestoRH/heimdall/pull/19), [#20](https://github.com/joseernestoRH/heimdall/pull/20), [#21](https://github.com/joseernestoRH/heimdall/pull/21)). T009 is implemented on `feat/t009-operations-console` and awaits review. T010 is not started. For authoritative acceptance criteria and tests, open each linked issue. Follow the T-code rather than GitHub issue number.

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
10. **T010** — [#11 AWS deployment, operational hardening and release gates](https://github.com/joseernestoRH/heimdall/issues/11)

See [ordered backlog and issue standard](governance/ordered-backlog.md).

## Confirmed architecture

- Hexagonal Ports & Adapters in Go, modular-monolith runtime initially.
- DynamoDB is the first production NoSQL adapter; DynamoDB Local for tests.
- AWS is the first hosted deployment target; OpenShift is a monitored environment **not** a required platform.
- Customer integration requires explicit authorization and private-network controls.
- Backend (T001–T008) and the T009 console run locally only. No AWS resources exist; production exposure is blocked until T010 (authentication, authorization, deployment and release gates).
- Console read models: [ADR-0004](adr/0004-console-read-models.md).

## Subsequent phases

Private OpenShift-compatible probe agents (without coupling to OpenShift), other NoSQL storage adapters when needed for non-AWS self-hosting, multi-scheduler coordination, SQS/DLQ, advanced metrics, status pages and SaaS productization. New work must receive sequential numbered tasks and clear specs before Cursor implementation.
