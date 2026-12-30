# Heimdall — Ordered implementation backlog

**Status:** The current issue body, approved specification and ADRs define each task. This backlog records delivery state and execution order.

**MVP accepted locally (2026-12-16):** José confirmed local acceptance of T001–T010. All ten tasks are merged to `main`, including T009 via [PR #22](https://github.com/joseernestoRH/heimdall/pull/22) and T010 via [PR #23](https://github.com/joseernestoRH/heimdall/pull/23).

**Release remains blocked:** T010 integrated AWS infrastructure definitions on a plan-only basis. Local acceptance does not authorize Terraform apply, paid resources, live AWS or OpenShift deployments, production exposure or customer probes. See the [release checklist](../operations/release-gate-checklist.md).

**Execution rule:** work in ascending **T-number order**, not GitHub issue number or priority. Pull requests must reference their T-code and issue. Accept each predecessor before starting the next task, even where the listed technical dependencies are narrower.

**T013 accepted (2026-12-28):** OpenTelemetry ingest and query were merged via [PR #40](https://github.com/joseernestoRH/heimdall/pull/40) with green exact-head CI, and [issue #26](https://github.com/joseernestoRH/heimdall/issues/26) is closed as completed. The acceptance record is in [epic #18](https://github.com/joseernestoRH/heimdall/issues/18). No AWS deploy.

**T014 accepted (2026-12-29):** Application performance monitoring was technically approved and merged via [PR #41](https://github.com/joseernestoRH/heimdall/pull/41) (`50837bc`) with green exact-head CI, and [issue #27](https://github.com/joseernestoRH/heimdall/issues/27) is closed as completed. No deployment.

**T015 accepted (2026-12-29):** Infrastructure and Kubernetes monitoring was merged via [PR #42](https://github.com/joseernestoRH/heimdall/pull/42) (`e2685ca`) with green exact-head CI, and [issue #28](https://github.com/joseernestoRH/heimdall/issues/28) is closed as completed. The [unified local Demo Lab](../operations/demo-lab.md#unified-lab) ([issue #43](https://github.com/joseernestoRH/heimdall/issues/43)) is a cross-cutting task without a T-number. No deployment.

## MVP — T001–T010

| Task order | GitHub issue | Delivery scope | Blocking dependency |
| --- | --- | --- | --- |
| **T001** | [#2](https://github.com/joseernestoRH/heimdall/issues/2) | Go hexagonal backend skeleton, domain, ports, tests, CI | Merge foundation PR #1 |
| **T002** | [#4](https://github.com/joseernestoRH/heimdall/issues/4) | SSRF threat model, outbound request security spec (`docs/security/`, `specs/002-probe-security/`) | T001 ports identified |
| **T003** | [#3](https://github.com/joseernestoRH/heimdall/issues/3) | DynamoDB monitor adapter, Local integration tests | T001 |
| **T004** | [#5](https://github.com/joseernestoRH/heimdall/issues/5) | Monitor CRUD use cases and REST API | T001, T002 policy, T003 |
| **T005** | [#6](https://github.com/joseernestoRH/heimdall/issues/6) | Hardened HTTP probe, SSRF tests | T002 |
| **T006** | [#7](https://github.com/joseernestoRH/heimdall/issues/7) | Scheduler, bounded worker pool, persisted checks | T003, T005 |
| **T007** | [#8](https://github.com/joseernestoRH/heimdall/issues/8) | History, latency and uptime calculation APIs | T006 |
| **T008** | [#9](https://github.com/joseernestoRH/heimdall/issues/9) | Incidents, DynamoDB atomic outbox, alert delivery | T006, T007 |
| **T009** | [#10](https://github.com/joseernestoRH/heimdall/issues/10) | React dashboard and monitor management | T004, T007; T008 for incident UI |
| **T010** | [#11](https://github.com/joseernestoRH/heimdall/issues/11) | Production readiness, security and AWS deployment planning | T001–T009 and explicit review |

## Post-MVP — T011–T021

[Epic #18](https://github.com/joseernestoRH/heimdall/issues/18) tracks delivery of this backlog and the [roadmap](../roadmap.md). Local MVP acceptance is complete. T011–T015 have been accepted.

| Task order | Priority | GitHub issue | Dependencies from the issue |
| --- | --- | --- | --- |
| **T011** | P0 | [#24 Private Monitoring Agents](https://github.com/joseernestoRH/heimdall/issues/24) — accepted, [PR #36 merged](https://github.com/joseernestoRH/heimdall/pull/36) | T010 |
| **T012** | P0 | [#25 Advanced Synthetic Monitoring](https://github.com/joseernestoRH/heimdall/issues/25) — accepted 2026-12-26, [PR #37 merged](https://github.com/joseernestoRH/heimdall/pull/37) | T011 |
| **T013** | P0 | [#26 OpenTelemetry Ingestion Platform](https://github.com/joseernestoRH/heimdall/issues/26) — accepted 2026-12-28, [PR #40 merged](https://github.com/joseernestoRH/heimdall/pull/40) | T010; T012 accepted in sequence |
| **T014** | P0 | [#27 Application Performance Monitoring](https://github.com/joseernestoRH/heimdall/issues/27) — accepted 2026-12-29, [PR #41 merged](https://github.com/joseernestoRH/heimdall/pull/41) | T013 |
| **T015** | P1 | [#28 Infrastructure & Kubernetes Monitoring](https://github.com/joseernestoRH/heimdall/issues/28) — accepted 2026-12-29, [PR #42 merged](https://github.com/joseernestoRH/heimdall/pull/42) | T013; T014 accepted in sequence |
| **T016** | P1 | [#29 Distributed Tracing & Service Maps](https://github.com/joseernestoRH/heimdall/issues/29) — accepted, [PR #45 merged](https://github.com/joseernestoRH/heimdall/pull/45) (`85a21b8`); issue #29 closed | T013, T014 |
| **T017** | P1 | [#30 Centralized Log Management](https://github.com/joseernestoRH/heimdall/issues/30) — in progress on `feat/t017-logs`, not accepted | T013, T016 |
| **T018** | P1 | [#31 SLO, SLA & Error Budgets](https://github.com/joseernestoRH/heimdall/issues/31) | T012, T014, T017 |
| **T019** | P2 | [#32 Browser & Real User Monitoring](https://github.com/joseernestoRH/heimdall/issues/32) | T013, T018 |
| **T020** | P2 | [#33 AI-Powered Incident Intelligence](https://github.com/joseernestoRH/heimdall/issues/33) | T014–T019 |
| **T021** | P1 | [#34 Multi-tenancy, Billing & Enterprise Management](https://github.com/joseernestoRH/heimdall/issues/34) | T013, T018, T020 |

## Required issue template

Every implementation issue must include:

1. **T### sequence number** and priority P0/P1/P2.
2. User/business goal, concise scope and **ordered implementation subtasks**.
3. Prerequisites, security and architectural boundaries.
4. **Given/When/Then or objectively verifiable acceptance criteria**, numbered AC-01… .
5. Unit/integration/contract/negative testing and evidence to include in PR.
6. Expected modules/files, explicit out-of-scope and Definition of Done.
7. A Cursor-ready suggested branch name, plus links to specs and ADRs.

The issue body is a directly executable task spec; longer cross-cutting specifications live under `specs/`, `docs/security/` or `docs/architecture/`. A large feature should be split into smaller numbered implementation tasks rather than bundling unrelated work. Add new tasks after existing sequence or insert with a documented versioned replan; never silently renumber existing tickets once development starts.

## Definition of Ready

The task is ready for Cursor only when purpose, acceptance criteria, API/data effects, architectural assumptions, dependencies, security constraints and tests are sufficiently explicit for a developer to implement without inventing business rules.

## Definition of Done

PR references the task, all ACs are evidenced, actual tests/CI checks are reported, security issues are addressed, architectural constraints preserved, docs synchronized, and José authorizes merge. No claim of completion solely from a generated PR.
