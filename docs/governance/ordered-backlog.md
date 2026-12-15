# Heimdall — Ordered implementation backlog

**Status:** Issues are specifications; the table below records delivery state. Source of truth for implementation is the issue body plus approved specification and ADRs.

**Delivery state (2026-12-15):** T001–T008 merged to `main` (verified in `git log origin/main`). T009 implemented on `feat/t009-operations-console`, pending review and merge authorization. T010 not started.

**Execution rule:** work in ascending **T-number order**, not GitHub issue number. Pull requests must reference their T-code and issue. Do not begin dependent implementation before predecessor acceptance. Security specification T002 may be reviewed while T001 code is developed, but all network probes are blocked until T002 requirements are implemented.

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
| **T010** | [#11](https://github.com/joseernestoRH/heimdall/issues/11) | AWS deployment, operations, production security release gates | T001–T009 and explicit review |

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
