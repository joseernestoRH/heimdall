# Review: 013-start-discovery-planning-heimdall

**Feature**: 013-start-discovery-planning-heimdall | **Date**: 2026-12-27

**Status**: APPROVED

<!-- APPROVED | NEEDS_REVISION | REJECTED -->

## Summary

Reviewed the T013 difference against `main` @ `ee426bb`, including uncommitted WU-023 through WU-028 work on `feat/t013-otlp`. The previous Major finding, series budget consumed by a rejected or failed metric ingest, is closed. Complete-batch validation now happens before reservation, reservations commit only after successful persistence, and rollback releases only the failed request. Isolation, fail-closed revocation, admission, retry/idempotency, OIDC RBAC, metric datapoint retrieval and cardinality overflow remain in place. No critical or major findings were verified.

## Findings

| Severity | File and line | Finding | Required change |
|---|---|---|---|
| Minor | `docs/learning/HEIMDALL_ENGINEERING_HANDBOOK.md:550` | Module 3 still describes cardinality as a label-aware series budget. It does not record that a complete batch is validated first, new series are reserved, and the reservation is committed only after successful persistence or rolled back on failure. | Update the handbook cardinality paragraph to the implemented reserve/commit/rollback path. |
| Minor | `docs/adr/0013-telemetry-ingestion.md:89` | ADR-0013 still says cardinality counts each decoded metric point by canonical series identity. FR-027 and the WU-028 tests treat a repeated existing series as capacity-neutral. | Align the ADR cardinality sentence with unique series identity, reservation, commit after persistence, and rollback that keeps committed series. |

## Checks

- [x] Requirements: every FR and NFR is implemented and tested
- [x] Architecture: layers and boundaries are respected
- [x] Constitution: no principle is violated
- [x] Security: inputs, permissions, secrets and sensitive data
- [x] Quality: readable, no duplication, errors handled
- [x] Scope: no unrelated changes

Verified:

- FR-027 / US2.11: `IngestAdmitted` validates every record, then `SeriesBudget.Reserve`, then persists, then `Commit`. Failure paths `Rollback`. Re-ran the WU-028 tests; they passed. Mixed rejected batch, failed persistence, cancellation, concurrent `MaxSeries=1`, successful commit and repeated series are covered.
- Tenant isolation and spoof rejection on HTTP and gRPC; query remains owner-scoped and independent of ingest credentials.
- Fail-closed revoke: hash lookup then current `Get`; conditional rotate/revoke.
- HTTP authenticates and reserves admission before decode; gRPC authenticates before transforming records.
- OIDC viewer can query and cannot manage credentials; ingest Bearer on the OIDC query API is unauthorized.
- Owner `GET /signals` returns two OTLP/HTTP datapoints without writing the store directly.
- ClickHouse reads and writes include `ownerId` and use parameterized query parameters.
- `docs/architecture/dynamodb-data-model.md` now records hash lookup followed by a current credential read.
- `sindri check --stage implement` passed. `validation.md` is PASSED.

Residual, not blocking:

- `TestJavaProducerTraceRetrieval` and `TestCompareCandidatesWhenEnabled` skip unless their environment gates are set. Earlier evidence records those runs.
- US4 scenario 2 proof of a >4 MiB serialized retrieval is store-level `GetTrace`, not the HTTP operator route. The query path uses the same store method and does not apply the ingest 4 MiB cap.
- Retention expiry is proved on ClickHouse `Expire`. The poller itself has no dedicated test.
- OpenAPI contract tests cover credential create/list, not the trace or signals routes. Those routes are published in `docs/api/openapi.yaml` and covered by query tests.
- gRPC two-datapoint round-trip is proved at `ListSignals`. Operator `GET /signals` is proved for OTLP/HTTP.
