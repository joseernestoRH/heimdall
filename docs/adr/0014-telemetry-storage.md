# ADR-0014: Telemetry storage selection

**Status:** Accepted for T013 implementation on `feat/t013-otlp`, 2026-12-26. [Issue](https://github.com/joseernestoRH/heimdall/issues/26)

## Context

T013 needs a local telemetry store for metrics, traces and logs. Issue #26 requires a measured comparison of Prometheus-compatible metrics plus Tempo/Loki against ClickHouse before the adapter is frozen. DynamoDB remains the control-plane store for monitors, checks, incidents, agents, secrets and ingest-credential hashes. Existing DynamoDB tables are not migrated.

The comparison ran on 2026-12-26 with the same 240-record synthetic workload against both candidates. Commands and raw results are in [research.md](../../specs/013-start-discovery-planning-heimdall/research.md) and [t013-ac-evidence.md](../operations/t013-ac-evidence.md).

## Measured results

| Candidate | Ingest | Rate | Query | Disk | Memory after ingest |
|---|---|---|---|---|---|
| ClickHouse + collector | 132599 µs | 1810.0 records/s | 21772 µs | 43010000 B | 454.9 MiB + 47.87 MiB collector |
| Prometheus + Tempo + Loki | 165047 µs | 1454.1 records/s | 14472 µs | 1467000 B | 44.07 + 239.3 + 110.9 MiB |

ClickHouse ingested faster. The Prometheus stack queried faster and used less disk. Both query times were tens of milliseconds on this workload. Seven-day expiry was not waited out. ClickHouse showed a seven-day table TTL and deleted an expired two-second fixture row. Prometheus and Loki reported one-week retention. Tempo reported `block_retention: 168h`.

## Decision

Use **ClickHouse** as the T013 telemetry store, behind the `TelemetryStore` port. The live export path is the authenticated Heimdall OTLP gateway writing accepted records to `TelemetryStore`. The Compose collector remains lab evidence for bounded pipeline mechanics and the AC-06 comparison. Keep DynamoDB on the control plane only.

Reasons grounded in the recorded run and the issue constraints:

- One store holds metrics, traces and logs.
- ClickHouse is Apache-2.0. Tempo and Loki are AGPL-3.0-only, which is a distribution cost for this open-source platform.
- Heimdall must apply `ownerId` on every write and read. A SQL store makes that tenant filter explicit.
- Ingest on the recorded run was faster than the three-store candidate.
- Query latency stayed in the same range, even though this run favored the Prometheus stack.

The higher ClickHouse disk and memory use on this small workload is accepted for the local lab. It is not a production sizing claim.

## Rejected alternatives

- **Prometheus + Tempo + Loki:** measured and viable, with lower disk use and faster query on this run. Rejected as the T013 store because it needs three services and Tempo/Loki are AGPL-3.0-only.
- **DynamoDB as the telemetry hot path:** rejected for access-pattern mismatch. It was not part of the AC-06 timed comparison.
- **Custom storage engine:** out of scope.

## Consequences

- WU-005 implements only the ClickHouse adapter.
- Every telemetry write and read includes `ownerId`.
- The authenticated Heimdall gateway owns ingest policy and writes to `TelemetryStore`. The collector is not the live export path.
- Local Compose keeps ClickHouse query on loopback. Unauthenticated comparison OTLP ingest stays unpublished; AC-06 ingest runs on the Compose network.
- The comparison collector config is lab evidence, not the authenticated Heimdall ingest path.

## Rollback

Stop the `telemetry` Compose profile and delete the local ClickHouse volume. Revert T013 adapter commits. Monitors, checks, incidents, agents and secrets stay in the existing DynamoDB tables.
