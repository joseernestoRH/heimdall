# Implementation Plan: Unified Demo Lab

**Feature**: 016-unified-demo-lab-issue | **Date**: 2026-12-29 | **Spec**: [spec.md](spec.md)

## Summary

Add a Compose overlay and a launcher to the existing Demo Lab. The overlay connects the demo API to ClickHouse, enables the agent channel and attaches the existing producers and collector to the API network namespace. The launcher prepares local key material, seeds examples through the public API and issues a revocable ingest credential. No production code changes.

## Technical Context

**Language and version**: POSIX shell and Python 3 standard library for the launcher, Go 1.26 and TypeScript for tests.
**Main dependencies**: Docker Compose. No new Go, npm or Python package. Images and build contexts are those already pinned in `infrastructure/local`.
**Storage**: existing DynamoDB Local and ClickHouse volumes, plus lab volumes for key material and the agent identity.
**Testing**: Go policy test, Python integration checks against the running lab, Playwright.
**Constraints**: loopback-only ingest, unchanged allowlist, unchanged focused demos and base Compose file.

## Constitution Check

| Principle | Complies | Notes |
|---|---|---|
| Specification-first | yes | This plan precedes code. |
| Hexagonal architecture | yes | No backend code changes. |
| NoSQL access-pattern discipline | yes | No storage changes. |
| Cloud security by design | yes | Local only; credentials are issued per run and revoked. |
| Operational truthfulness | yes | Simulated and measured data are labelled. |
| Reliability semantics | yes | Idempotent start, bounded waits, ordered stop. |
| Deterministic tests | yes | The policy test is static; runtime checks poll with deadlines. |
| Small reviewable changes | yes | One Work Unit in one PR, as the issue asks. No principle or infrastructure choice changes, so no new ADR. |
| Modularity before distribution | yes | One backend process. |
| Deployment portability | yes | Hosted deployment is untouched. |

## Design

1. **Overlay** `docker-compose.unified.yml`, used with `docker-compose.yml --profile demo --profile unified`:
   - adds the `unified` profile to `telemetry-clickhouse` and joins it to the `demo` network;
   - sets ClickHouse and agent gRPC settings on `heimdall-api-demo`, without publishing 9443;
   - adds an init container, the `lab-ca` generator, an agent with its own identity volume and a private fixture;
   - adds `apm-java`, `apm-go`, the infrastructure fixture and collector, and a traffic generator, all with `network_mode: service:heimdall-api-demo`.
2. **Launcher** `lab.sh` is a thin entry point for `lab.py`, which implements `start`, `status`, `stop` and `reset --yes`.
3. **Start**: check prerequisites and ports; prepare key material; start the base services and wait for health and the existing seed; ensure the agent; ensure the extra monitors; revoke leftover lab credentials and issue one; start producers; wait until data is visible.
4. **Examples**: an `http_assert` check on `/inventory/health` of the existing fixture, a private monitor on the `private-health` alias, and a monitor on a missing path of the same fixture that opens an incident.
5. **Traffic**: a container reusing the curl image calls `/ok`, `/pay` and `/fail` on both producers at a fixed pace of at most 3 requests per second.
6. **Stop**: remove producers, revoke the lab credential, then `docker compose down` without `-v`.
7. **Reset**: stop and remove only the named volumes the lab uses.

### Affected files

| File | Action | Purpose | Requirements |
|---|---|---|---|
| `infrastructure/local/docker-compose.unified.yml` | create | overlay | FR-001, FR-003, NFR-002, NFR-004 |
| `infrastructure/local/demo/lab.sh`, `lab.py` | create | lifecycle and seeding | FR-001 to FR-007, NFR-003 |
| `infrastructure/local/demo/lab_check.py` | create | integration checks | FR-001 to FR-007, NFR-001, NFR-003 |
| `backend/internal/infraprofile/unified_lab_test.go` | create | policy and documentation checks | FR-008, FR-009, NFR-002 |
| `frontend/e2e/unified-lab.spec.ts` | create | browser journey | FR-001, NFR-001 |
| `frontend/playwright.config.ts`, `frontend/package.json` | modify | `unified-lab` project and script | NFR-005 |
| `.github/workflows/unified-lab.yml` | create | CI job | NFR-005 |
| `README.md`, `docs/operations/demo-lab.md`, `docs/operations/known-limitations.md` | modify | usage and limits | FR-009 |
| `docs/operations/unified-lab-ac-evidence.md` | create | evidence | FR-009 |
| `docs/governance/ordered-backlog.md`, `docs/roadmap.md`, `docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md` | modify | T015 status | FR-009 |

### Contracts and data

No contract or data model changes. The launcher uses the operations in `docs/api/openapi.yaml`.

## Decisions

| Decision | Reason | Alternatives rejected |
|---|---|---|
| Overlay on the base Compose file | Existing entry points and CI stay identical | Editing `docker-compose.yml`; a separate full stack |
| Shared network namespace | The mechanism already used by both focused demos | A relay, or a non-loopback ingest bind |
| Python launcher on the host | `python3` is already required by the focused demos; JSON handling is safer than shell | Shell only; a new Go command |
| Key material in a named volume, generated by the `lab-ca` image | No Go toolchain on the host and no world-readable keys | Reusing `setup-lab.sh` |
| Separate agent service and identity volume | Independent of the existing agents profile | Reusing `heimdall-agent-a` |
| New credential per start, revoked on stop | Nothing secret is stored between runs | Persisting the token |
| Own Playwright project and CI job | The existing suite restarts the API and revokes its agent | Extending `demo-e2e` |

## Failure Modes

- **Authorization**: US2.1 to US2.3.
- **Stale state**: US3.3. An expired agent certificate or lab CA leads to new key material or enrollment and, when needed, rebinding the private monitor. Leftover lab credentials are revoked on start.
- **Concurrency**: a lock prevents two launcher commands from running together.
- **Timeouts**: US1.5. Every wait has a deadline.
- **Partial failure**: a failed start leaves what was created; the next start completes it and `stop` cleans up. If revocation fails on stop, the launcher warns and the next start revokes it.
- **Lost acknowledgement**: US3.1. Examples are matched by name.
- **Malformed input**: unknown commands and flags are rejected.
- **Resource limits**: producers have memory limits and traffic is paced. The existing quota of 10 agents per owner bounds replacements; when it is reached the launcher says that a reset is needed.
- **Precision**: not applicable; the lab computes no measurements.
- **Rollback**: US3.5.

## Test Strategy

| Level | Proves | Requirements |
|---|---|---|
| Go policy test, written first | Ports, namespaces, privileges, allowlist, credential sources, limits, documentation | FR-008, FR-009, NFR-002, NFR-004 |
| Integration checks | Data in every module, isolation, viewer, revocation, no leaked credential | FR-001 to FR-003, NFR-001, NFR-003 |
| Lifecycle checks | Repeat start, stop, persistence, agent recovery, reset | FR-004 to FR-007 |
| Playwright | One sign-in across modules; isolation in the browser | FR-001, NFR-001 |
| Existing suites and focused demos | No regression | FR-008, NFR-005 |

## Security

The launcher authenticates with the existing fixture users and the test-only `heimdall-seed` client. Tokens travel through the process environment, never on a command line or in output. As in the focused demos, a local user with Docker access can read container environments. The development owner header stays off. CI has read-only permissions and uploads no producer environment.

## Risks and Rollback

- The first build downloads Maven and image dependencies and takes several minutes.
- While the lab runs, the constrained workload uses half a CPU.
- The existing `dynamodb-local` service and the volume init container run as root without `privileged`.
- The lab shares volumes with the existing Demo Lab.
- Rollback: `lab.sh stop` keeps the data and the previous Demo Lab command works again. Reverting the commits removes the feature. The additive ClickHouse schema and agent rows are the ones the existing backend already writes.
