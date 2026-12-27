# Quickstart: T013 local telemetry lab

**Status**: implemented on `feat/t013-otlp`, pending acceptance. Recorded commands and observed results live in [`docs/operations/t013-ac-evidence.md`](../../docs/operations/t013-ac-evidence.md).

1. Start from `main` after PR #39, on `feat/t013-otlp`.
2. Start the local Compose `telemetry` profile that includes the collector and the candidate telemetry stores. Do not provision AWS.
3. Create two owner ingest credentials.
4. Send the same `service.name` from both owners over OTLP/HTTP, including one gzip-compressed request. Confirm OTLP/gRPC rejects a missing credential before applying the decoded record limit.
5. Query each owner and confirm isolation.
6. Run the local Java agent producer for AC-04 and retrieve one trace.
7. Drive overload and confirm bounded memory plus accepted/rejected/retried/dropped counters.
8. Expire a short retention fixture and confirm deletion.
9. Run the AC-06 comparison workload on the Compose network and record only measured results. Do not publish unauthenticated comparison ingest ports.
