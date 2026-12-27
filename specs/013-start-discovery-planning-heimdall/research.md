# Research: T013 OpenTelemetry Ingestion Platform

**Feature**: 013-start-discovery-planning-heimdall | **Date**: 2026-12-26

This note records repository evidence and official documentation used by the plan. AC-06 measurements below were recorded on 2026-12-26 from the local comparison harness.

## Current Heimdall baseline

- ADR-0009 instruments Heimdall itself. `backend/internal/platform/otel/otel.go` exports process traces and metrics when `HEIMDALL_OTEL_ENDPOINT` is set. That path is not customer ingest. `backend/go.mod` currently depends on OTLP HTTP exporters `go.opentelemetry.io/otel` v1.48.0, plus `google.golang.org/grpc` v1.85.0. There is no OTLP ingest receiver in the API process.
- ADR-0002 and `docs/architecture/dynamodb-data-model.md` keep DynamoDB as the control-plane store for monitors, checks, incidents, agents and secrets.
- ADR-0006 binds authorization to `ownerId` membership. ADR-0005 authenticates console/API users with OIDC. `backend/internal/adapters/inbound/http/auth.go` still allows the loopback-only `X-Heimdall-Owner-Id` stub.
- ADR-0007 sets per-owner monitor quota default 50. `backend/internal/platform/config/config.go` defaults HTTP rate limit to 20 rps / burst 40 and check retention to 7 days.
- T011 enrollment tokens are 32 random bytes, stored as SHA-256 hashes (`backend/internal/domain/agent/agent.go` `HashGrant`). T012 secrets are owner-scoped sealed ciphertext and never returned in plaintext after create.
- `infrastructure/local/docker-compose.yml` has DynamoDB Local, API, web and Demo Lab services. Every published host port is bound to `127.0.0.1`. There is no collector or telemetry store.
- `docs/api/openapi.yaml` version 0.7.0 has no telemetry ingest or query paths.
- Handbook T013 row is **planned**. After PR #39, `docs/governance/ordered-backlog.md` and `docs/roadmap.md` record T012 as accepted and T013 as next.
- Existing CI: Go 1.26 build/vet/test/race plus DynamoDB integration; frontend lint/typecheck/unit/build; Demo Lab. No telemetry job.

## Decision 1 — Telemetry storage

Issue #26 requires a comparison of Prometheus-compatible metrics plus Tempo/Loki against ClickHouse, then an ADR. Storage must not be chosen without evidence. Issue Definition of Ready also asks for a chosen local stack before coding; this plan resolves that by running AC-06 as the first implementation work and freezing the adapter only after the measured ADR.

| Candidate | What it is | License evidence | Operational shape |
|---|---|---|---|
| Prometheus | Metrics TSDB, pull-oriented; push needs a gateway | Apache 2.0, [Prometheus LICENSE](https://raw.githubusercontent.com/prometheus/prometheus/main/LICENSE) and [overview](https://prometheus.io/docs/introduction/overview/) | One metrics store; traces and logs still need other stores |
| Grafana Tempo | Trace store | Default AGPL-3.0-only, [Tempo LICENSING.md](https://raw.githubusercontent.com/grafana/tempo/main/LICENSING.md) | Separate trace service |
| Grafana Loki | Log store | Default AGPL-3.0-only, [Loki LICENSING.md](https://raw.githubusercontent.com/grafana/loki/main/LICENSING.md) | Separate log service |
| ClickHouse | Column store usable for metrics, traces and logs | Apache 2.0, [ClickHouse LICENSE](https://raw.githubusercontent.com/ClickHouse/ClickHouse/master/LICENSE) | One local service; Heimdall must own schema and tenant filters |
| DynamoDB | Current control plane | Existing ADR-0002 | Wrong hot-path shape for high-volume telemetry; rejected for this data plane |

**Recommendation for the plan, pending approval and AC-06**:

1. Keep DynamoDB for control-plane metadata only. An additive ingest-credential table is allowed; existing tables stay unchanged.
2. Benchmark both issue candidates locally with the same synthetic workload.
3. Do not freeze the telemetry adapter until the measured table exists.
4. If the measurements are close, prefer the candidate with the simpler local footprint and a license compatible with Heimdall's open-source distribution. ClickHouse is Apache-2.0 and can hold all three signals. The Prometheus+Tempo+Loki stack is proven for each signal, but Tempo and Loki are AGPL-3.0-only and add two extra services.

This recommendation is a planning preference, not a measured selection.

## Decision 2 — OTLP HTTP vs gRPC

Official OTLP:

- [OTLP specification 1.12.0](https://opentelemetry.io/docs/specs/otlp/) defines OTLP over gRPC and HTTP. Typical gRPC server receive default is 4 MiB; the spec RECOMMENDS 64 MiB and a configurable limit. Server components MUST support `none` and `gzip` compression.
- [OTLP exporter configuration](https://opentelemetry.io/docs/specs/otel/protocol/exporter/): OTLP/HTTP default endpoint `http://localhost:4318`; OTLP/gRPC default `http://localhost:4317`. Spec default protocol SHOULD be `http/protobuf` unless an SDK has a compatibility reason to keep `grpc`.
- Collector OTLP receiver reference: gRPC endpoint default `localhost:4317`; HTTP endpoint default `localhost:4318`; HTTP `max_request_body_size` default `20971520` (20 MiB). gRPC `max_recv_msg_size_mib` has no documented collector default in that table.

Java evidence:

- [Java agent configuration](https://opentelemetry.io/docs/zero-code/java/agent/configuration/): versions 2.0+ of the Java agent and the Spring Boot starter use `http/protobuf` by default.
- [Java SDK configuration](https://opentelemetry.io/docs/languages/java/configuration/): SDK autoconfigure still defaults `otel.exporter.otlp.protocol` to `grpc` and `http://localhost:4317`. AC-04 names a local Java agent, not the SDK.

**Recommendation**: accept both OTLP/HTTP on 4318 and OTLP/gRPC on 4317 in the local lab. AC-04 uses the Java agent default HTTP path. gRPC remains available for SDK producers. Both listeners require authentication and bind to loopback in development. HTTP ingest accepts gzip after authentication and bounds the decompressed body to the payload budget. gRPC keeps transport receive-size limits, then authenticates the ingest credential before application limits such as decoded record count.

Rejected: HTTP-only, because SDK producers still default to gRPC. Rejected: unauthenticated listeners. Rejected: exposing collector ports as the public trust boundary.

## Decision 3 — Revocable credentials

Options:

| Option | Fit | Risk |
|---|---|---|
| Reuse console OIDC access tokens for ingest | Familiar | Browser tokens are the wrong lifetime and audience for a Java agent |
| Reuse T011 agent mTLS | Strong machine identity | T011 certificates identify agents, not arbitrary application producers |
| Owner-scoped ingest tokens, hashed at rest, shown once | Matches T011 grant hashing | Token theft until revocation; HTTPS required outside loopback later |

**Recommendation**: create owner-scoped ingest tokens of 32 random bytes. Store only a SHA-256 hash plus metadata. Show plaintext once. Support create, list metadata, rotate and revoke. Query continues to use existing OIDC or the loopback dev owner stub. Ingest identity never comes from resource attributes.

Rotate policy recommendation: keep the previous secret valid for 5 minutes, matching T011 certificate overlap, then fail closed. Explicit revoke is immediate.

Rejected: trusting `X-Heimdall-Owner-Id` or OTLP resource attributes as tenant identity. Rejected: mTLS as the first T013 increment.

## Decision 4 — Budgets

These are proposed local defaults for the plan. They are not T013 measurements. Existing Heimdall defaults used as anchors: check retention 7 days, HTTP rate limit 20 rps / burst 40.

| Budget | Proposed local default | Evidence / why |
|---|---|---|
| Max ingest payload | 4 MiB compressed and decompressed | Typical gRPC receive default in the OTLP spec; tighter than Collector HTTP default 20 MiB; below the spec's 64 MiB recommendation |
| Max decoded records per request | 10,000 | Stops a small compressed body from exploding memory. Proposed, not measured |
| Max normalized batch bytes | 4 MiB | Caps resource-attribute copy and JSON expansion after decode. Same proposed lab cap as the payload budget, not a measurement |
| Per-owner ingest rate | 50 requests/s, burst 100 | Separate from the 20/40 API limiter; telemetry is burstier. Proposed |
| In-flight ingest requests per owner | 32 | Caps concurrent decode/export. Proposed |
| Export queue | 1,000 batches | Collector exporter helper default `queue_size` is 1000 |
| Retry budget | 3 attempts, `max_elapsed_time` 15s | Collector helper defaults retry enabled with `max_elapsed_time` 300s; T013 starts tighter and finite |
| OTLP HTTP write timeout | At least the configured retry elapsed budget; default 15s | HTTP ingest retries must be able to use the configured elapsed budget. The timeout stays finite |
| Active metric series per owner | 10,000 | Cardinality cap. ADR-0009 already forbids owner IDs and raw URLs as labels. Proposed |
| Trace retrieval page | 1 trace by ID; span list capped at 1,000 | Enough for AC-04, not an APM UI. Proposed |
| Retention | 7 days default, max 30 days for local lab | Aligns with current check-retention default; AC-05 tests a short fixture window |
| Collector memory | `memory_limiter` required; local hard limit 512 MiB; `check_interval` 1s; `GOMEMLIMIT` 80% of the hard limit | Collector `limit_mib` default is 0 and must be set. 512 MiB is a proposed lab cap |

AC-06 may change these numbers. Implementation must not silently raise them.

## Pipeline

Implemented local path after the 2026-12-26 review correction:

producer → authenticated Heimdall OTLP gateway → bind `ownerId` from credential → reject spoofed tenant fields → redact → `TelemetryStore` → owner-scoped query API.

The Compose collector remains lab evidence for `memory_limiter`, bounded queues and finite retry. [Collector architecture](https://opentelemetry.io/docs/collector/architecture/) supports receivers, processors and exporters as pipelines. Heimdall remains the policy owner: the collector is not a second authorization system and is not the live export path.

AC-06 comparison ingest runs on the Compose network. Unauthenticated comparison OTLP ports are not published on the host.

## Pinned implementation images (WU-001, 2026-12-26)

Verified against official GitHub releases and Docker Hub tags. Nightly and `main` tags are rejected.

| Component | Pin | Evidence |
|---|---|---|
| OpenTelemetry Collector Contrib | `otel/opentelemetry-collector-contrib:0.167.0` | GitHub release `v0.167.0` of `opentelemetry-collector-releases`; Docker Hub tag `0.167.0`. Manifest includes `otlpreceiver`, `otlpexporter`, `otlphttpexporter`, `memorylimiterprocessor`, `batch`, `prometheusremotewriteexporter` and `clickhouseexporter`. |
| Prometheus | `prom/prometheus:v3.17.0` | GitHub release `v3.17.0`; Docker Hub tag `v3.17.0`. |
| Grafana Tempo | `grafana/tempo:3.1.2` | GitHub release `v3.1.2`; Docker Hub tag `3.1.2`. Trace ingest uses OTLP. |
| Grafana Loki | `grafana/loki:3.7.11` | GitHub release `v3.7.11`; Docker Hub tag `3.7.11`. Contrib `0.167.0` has `lokireceiver` and no `lokiexporter`; log export uses OTLP HTTP to Loki. |
| ClickHouse | `clickhouse/clickhouse-server:26.8.77.10` | GitHub release `v26.8.77.10-lts`; Docker Hub tag `26.8.77.10`. |
| Java agent | `opentelemetry-javaagent.jar` `v2.34.0` | GitHub release `v2.34.0` of `opentelemetry-java-instrumentation`, asset `opentelemetry-javaagent.jar`, digest `sha256:da44154cea128257779c8a782b9651fd7c0c6aa177cd3810f9a867ac8509555d`. |

Implementation baseline: branch `feat/t013-otlp` from `main` @ `ee426bb` after [PR #39](https://github.com/joseernestoRH/heimdall/pull/39). No new GitHub issue was created.

## AC-06 measured comparison (2026-12-26)

Command:

```text
docker compose -f infrastructure/local/docker-compose.yml --profile telemetry up -d
HEIMDALL_RUN_TELEMETRY_COMPARE=1 go test ./internal/telemetrycompare -count=1 -v
```

Workload: `Build(now, 40)` produced 240 synthetic records for owners `owner-a` and `owner-b`, both using `service.name=checkout`. Each owner sent 40 spans, 40 gauge points and 40 logs. ClickHouse received OTLP/HTTP through the comparison collector. The Prometheus candidate received native OTLP/HTTP on Tempo, Prometheus and Loki. Published ports stayed on `127.0.0.1`. Prometheus used host port `19092` because Demo Lab already binds `19090`.

The seven-day store windows were not waited out. ClickHouse retention was observed with a two-second TTL fixture. Prometheus, Loki and Tempo retention values were read from the running process configuration.

| Candidate | Ingest | Ingest rate | Query | Disk | Resource use after ingest | Retention observed | License | Local operational shape |
|---|---|---|---|---|---|---|---|---|
| ClickHouse `26.8.77.10` plus collector `0.167.0` | 132599 µs | 1810.0 records/s | 21772 µs | 43010000 B | ClickHouse 24.27% CPU, 454.9 MiB; collector 2.49% CPU, 47.87 MiB | `otel_traces` TTL `toIntervalDay(7)`; two-second fixture left 1 of 2 rows | Apache-2.0 | One telemetry store plus collector |
| Prometheus `v3.17.0` + Tempo `3.1.2` + Loki `3.7.11` | 165047 µs | 1454.1 records/s | 14472 µs | 1467000 B | Prometheus 1.15% CPU, 44.07 MiB; Tempo 4.39% CPU, 239.3 MiB; Loki 25.57% CPU, 110.9 MiB | Prometheus `storage.tsdb.retention.time=1w`; Loki `retention_period: 1w`; Tempo `block_retention: 168h` | Prometheus Apache-2.0; Tempo and Loki AGPL-3.0-only | Three telemetry stores |

On this recorded run ClickHouse ingested faster and used more disk and memory. The Prometheus stack queried faster and used less disk. Query latency stayed in the same tens-of-milliseconds range. DynamoDB was not measured as a telemetry store.

Selection recorded in [ADR-0014](../../docs/adr/0014-telemetry-storage.md): ClickHouse.

## Open evidence still required

- Confirmation of the pinned collector's actual gRPC receive default.
- Later AC-01 through AC-05 ingest, isolation, overload, redaction, Java retrieval and expiry measurements.
