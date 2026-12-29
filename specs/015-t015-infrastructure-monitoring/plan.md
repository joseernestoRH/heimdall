# Implementation Plan: T015 Infrastructure Monitoring

**Feature**: 015-t015-infrastructure-monitoring | **Date**: 2026-12-29 | **Spec**: [spec.md](spec.md)

## Summary

Classify catalogued infrastructure metrics while they pass through the existing OTLP ingest, store their identity in additive columns, and compute usage in a pure domain package behind a new query port. External OpenTelemetry collectors do all collection, so Heimdall gains no cluster client. Three sequential Work Units.

## Technical Context

**Language and version**: Go 1.26, TypeScript strict, Next.js 16, React 19, as pinned in the repository.
**Main dependencies**: no new Go module or npm package. Policy tests reuse `go.yaml.in/yaml/v3`. Images: `otel/opentelemetry-collector-contrib:0.167.0`, `registry.k8s.io/kube-state-metrics/kube-state-metrics:v2.21.0`.
**Storage**: ClickHouse 26.8.77.10 table `heimdall.telemetry_records`, or the in-memory adapter. DynamoDB is unchanged.
**Testing**: Go tests with `-race`, seeded property tests, shared adapter contract suite, Vitest, Playwright, local collector run.
**Constraints**: loopback-only ingest, owner from authentication, additive schema, no deployment, no CI workflow change.

## Constitution Check

| Principle | Complies | Notes |
|---|---|---|
| Specification-first | yes | Contracts precede code. |
| Hexagonal architecture | yes | `domain/infra` is pure; storage is behind `ports.InfraStore`. |
| NoSQL access-pattern discipline | yes | DynamoDB untouched; ClickHouse reads are owner and time bounded. |
| Cloud security by design | yes | Read-only RBAC, no stored credentials, no outbound calls from Heimdall. |
| Operational truthfulness | yes | Manifests are labelled unapplied and unverified on clusters. |
| Reliability semantics | yes | Deduplication, retries and gaps are specified. |
| Deterministic tests | yes | Injected clock and fixed seeds. |
| Small reviewable changes | yes | Three Work Units and one ADR. |
| Modularity before distribution | yes | Same monolith. |
| Deployment portability | yes | No Kubernetes or cloud dependency. |

## Design

1. **Domain** `backend/internal/domain/infra`: catalog, identity, counter intervals, formulas, aggregation, budgets.
2. **Ingest**: `decode.go` builds the classification from separate resource and point attributes. `telemetry_ingest.go` reserves the infrastructure budget together with the existing one.
3. **Storage**: `ports.InfraStore` lists resources, resolves pod ownership and streams points ordered by stream and time. ClickHouse uses bound parameters and `max_execution_time`.
4. **Query** `infra_query.go`: limits, owner-bound cursors and an injected clock. Group coverage keeps merged intervals per group and metric.
5. **HTTP** `infra.go` and console pages under `/infrastructure`.
6. **Collection**: profiles and manifests described in the collection contract.
7. **Demo**: a standalone Compose project like the APM demo. The collector and a standard-library Go fixture share the API network namespace. The collector reads real host metrics and scrapes the fixture through the same normalization as the shipped profiles. The fixture container is limited to 0.5 CPU and 128 MiB, burns CPU, and reports its own cgroup v2 usage and limits as one of the pods.

### Affected files

The exact list is in `work-units.json`.

| File | Action | Purpose | Requirements |
|---|---|---|---|
| `backend/internal/domain/infra/*.go` | create | identity, formulas, budgets | FR-002 to FR-008 |
| `backend/internal/adapters/inbound/otlp/decode.go`, `usecases/telemetry_ingest.go`, `ports/telemetry.go` | modify | classification and budgets | FR-002, FR-008 |
| `ports/infra.go`, `usecases/infra_query.go`, `{memory,telemetry,repocontract}/infra_store.go`, `http/infra.go` | create | queries | FR-001, FR-010 |
| `telemetry/store.go`, both `apm_store.go`, `cmd/heimdall/main.go`, `docs/api/openapi.yaml` | modify | schema, APM exclusion, wiring | FR-009, FR-010 |
| `infrastructure/collector/*`, `infrastructure/k8s/collector/**`, `backend/internal/infraprofile/*` | create | collection and policy | FR-011 to FR-015 |
| `frontend/app/(console)/infrastructure/**`, `frontend/src/features/infra/*`, `frontend/e2e/infra.spec.ts` | create | console | FR-016 |
| `infrastructure/local/docker-compose.infra.yml`, `telemetry/infra-fixture/*`, `demo/infra-demo.sh` | create | demo | FR-017 |
| `docs/adr/0016-infrastructure-monitoring.md`, `docs/operations/t015-ac-evidence.md` | create | decisions and evidence | FR-009 |

### Contracts and data

[research.md](research.md), [data-model.md](data-model.md), [contracts/metrics.md](contracts/metrics.md), [contracts/infra-api.md](contracts/infra-api.md), [contracts/collection.md](contracts/collection.md).

## Decisions

| Decision | Reason | Alternatives rejected |
|---|---|---|
| kube-state-metrics normalized in the collector | Named by the issue; narrow RBAC; one canonical model | `k8s_cluster`; parsing raw `kube_*` labels in Heimdall |
| Pod identity by name, uid as instance | A recreated StatefulSet pod keeps its history | Uid as identity splits it |
| CPU from `cpu.time` counters | One rate definition for hosts and pods | Mixing in the `cpu.usage` gauge |
| Proportional attribution to chart steps | Independent of scrape interval; avoids the T014 cadence defects | Attributing to the later point |
| Separate domain package | Different semantics from RED; T014 code stays put | Generalizing `apm.Accumulator` |
| Additive columns, aggregation in Go | Atomic insert and one implementation | New table; SQL aggregation |
| Half of the series budget for infrastructure | Pod churn cannot starve APM | One shared pool; raising the limit |
| Unclassifiable points stay ordinary telemetry | Accepted payloads stay accepted | Rejecting the batch |
| Namespace-scoped default, opt-in unprivileged DaemonSet | Least privilege | Cluster-wide DaemonSet by default |
| Ownership from `kube_pod_info` | No extra API watcher; testable locally | `k8s_attributes` processor |
| Fixture reads its own cgroup | Real saturation without the Docker socket | `docker_stats` receiver |
| Policy tests in Go | Run in existing CI | Editing workflows |

## Failure Modes

- **Authorization**: US1.15. Cursors embed the owner and filters.
- **Spoofed identity**: US1.13. Within one owner any ingest credential can report any resource; documented.
- **Stale state**: US1.10, US3.5.
- **Concurrency**: concurrent reservations never exceed a budget; a failed write releases both budgets.
- **Timeouts and partial failure**: US1.20. A store error mid-scan fails the query.
- **Lost acknowledgement**: US1.8.
- **Precision**: float64 arithmetic; counter values above 2^53 are invalid points.
- **Malformed input**: US1.14.
- **Resource limits**: US1.16, US1.19. A workload with heavy churn over 24 h can be too broad.
- **Clock skew**: evaluation stops at `min(to, now)`.
- **Rollback**: US1.18.

## Test Strategy

| Level | Proves | Requirements |
|---|---|---|
| Domain unit, test-first | Every formula, counter case and status | FR-003 to FR-007 |
| Property-based (`math/rand/v2`, fixed seeds printed on failure) | The nine invariants of the metric contract | FR-003, FR-005, FR-006 |
| Regression | Existing ingest, APM and OpenAPI suites; APM exclusion; rollback | FR-009, NFR-007, NFR-008 |
| Adapter contract | Same results on memory and ClickHouse, isolation, cancellation | FR-001, FR-010 |
| Integration | OTLP JSON, protobuf and gRPC through to HTTP | FR-002, FR-010 |
| Limits and race | Budgets, scan limits, deadlines | FR-008, NFR-001 to NFR-005 |
| Policy and fixtures | RBAC, pod security, TLS, recorded output | FR-011 to FR-015, NFR-006 |
| Vitest and Playwright | States, navigation, isolation | FR-016 |
| Local demo | Real collector end to end | FR-017 |

## Security

Owner comes only from authentication. Identifiers are validated and all SQL values are bound. Responses expose only catalogued attributes. Mount paths and host names can be sensitive and are visible only to their owner. Collectors hold no Secret permission; reading pods still reveals pod specs, including literal environment values, which the runbook states. The demo's unauthenticated kubelet fixture and development auth exist only in the demo files.

## Risks and Rollback

- OTLP ingest is loopback-only, so a remote cluster cannot reach Heimdall yet. Profiles target an operator-provided HTTPS endpoint. This limitation is inherited from T013.
- Kubelets with self-signed serving certificates need a CA bundle; verification is never disabled.
- The Deployment name heuristic can misattribute an unusual ReplicaSet name.
- Budgets are per process.
- Rollback: run the T014 binary. New columns are ignored and infrastructure records then count as unidentified in APM until retention. Revert commits; no data deletion.
