# Quickstart: T013 local telemetry lab

**Status**: implemented on `feat/t013-otlp`, pending acceptance. Recorded commands and observed results live in [`docs/operations/t013-ac-evidence.md`](../../docs/operations/t013-ac-evidence.md).

1. Start from `main` after PR #39, on `feat/t013-otlp`.
2. Start the local Compose `telemetry` profile that includes the collector and the candidate telemetry stores. Do not provision AWS.
3. Create two owner ingest credentials.
4. Send the same `service.name` from both owners over OTLP/HTTP, including one gzip-compressed request. Confirm OTLP/gRPC rejects a missing credential before applying the decoded record limit. Confirm a revoked credential cannot ingest after a completed revoke.
5. Query each owner through the owner API and confirm isolation. Confirm owner `GET /signals` returns metric datapoint values, timestamps, labels and trace correlation. Ingest two distinct datapoints over authenticated OTLP/HTTP with the same trace identity, then retrieve both through owner `GET /signals` without writing the telemetry store directly. Confirm an OIDC viewer can query and cannot manage ingest credentials. Confirm an ingest credential cannot query through OIDC.
6. Run the local Java agent producer for AC-04 and retrieve one trace plus the related metric value and log through the owning operator query API.
7. Drive overload and confirm bounded memory plus accepted/rejected/retried/dropped counters. Confirm a slow store cannot retry past the elapsed budget, that the OTLP HTTP write timeout is at least that budget, and that a committed write with a lost acknowledgement does not duplicate rows. Confirm a rejected mixed metric batch does not consume `MaxSeries`, a later valid series still succeeds, failed persistence releases reserved series, and concurrent requests cannot exceed `MaxSeries`.
8. Expire a short retention fixture and confirm deletion.
9. Run the AC-06 comparison workload on the Compose network and record only measured results. Do not publish unauthenticated comparison ingest ports.
