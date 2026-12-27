# Review: 013-start-discovery-planning-heimdall

**Feature**: 013-start-discovery-planning-heimdall | **Date**: 2026-12-27

**Status**: APPROVED

<!-- APPROVED | NEEDS_REVISION | REJECTED -->

## Summary

Independent review of uncommitted T013 work on `feat/t013-otlp` at `ee426bb`, the same commit as `main`. `sindri check --stage implement` passed. `sindri context` and the backend and frontend module contexts were read. `validation.md` is PASSED. `sindri status` reports 22 Work Units done.

The difference against `main` contains 13 tracked modifications and 63 untracked files. Those paths stay inside T013 backend, docs, Compose, CI and `specs/013-start-discovery-planning-heimdall/`. The previous unrelated paths are absent: T011 screenshots and `frontend/AGENTS.md` match `HEAD`, and `specs/012-advanced-synthetics/review.md` plus `.sindri/workflows/WF-003`–`WF-006` are not in the working tree. Stash `t013-scope-isolation-unrelated-2026-12-27` and backup `/Users/joserodriguezhenriquez/Documents/workspace/LABS/heimdall-t013-unrelated-backup-20261227` still hold those files, with matching SHA-256 hashes.

This review re-read the ingest, query, credential, store, config, Compose and CI paths, and re-ran the targeted tests listed under Checks. It did not re-run Playwright, Demo Lab e2e, the full backend race suite, or the AC-06 comparison harness. Demo Lab was running: container ingest on `127.0.0.1:4318` returned 401 without a credential, and host ports `4317`, `4318`, `14317`, `14318`, `19092` and `13100` refused connections.

An AI review does not replace the human review that the team requires.

## Findings

| Severity | File and line | Finding | Required change |
|---|---|---|---|

No critical, major or minor findings. The earlier scope, branch and gRPC authentication findings are closed on this working tree.

## Checks

- [x] Requirements: every FR and NFR is implemented and tested
- [x] Architecture: layers and boundaries are respected
- [x] Constitution: no principle is violated
- [x] Security: inputs, permissions, secrets and sensitive data
- [x] Quality: readable, no duplication, errors handled
- [x] Scope: no unrelated changes

Verified in this review:

- Scope: `git status --porcelain=v1 -u` and the name-only difference against `main` list only T013 files. Isolated copies remain in stash and backup. Checkout is `feat/t013-otlp`.
- FR-001 / FR-002 / FR-018 / SC-011: HTTP authenticates in `http.go` line 49 before `readPayload`. gRPC authenticates in `grpc.go` line 68 before the decoded record limit and `Reject()` at lines 77–79. Transport `MaxRecvMsgSize` remains in `server.go` line 32. `Ingest` binds `ownerId` from the verified credential. `TestOTLPGRPCRejectsMissingInvalidAndRevokedCredentialsAndStoresNothing`, `TestOTLPGRPCUnauthenticatedRecordOverflowReturnsUnauthorizedAndLeavesQuota`, `TestOTLPGRPCUnauthenticatedOversizedRequestDoesNotPersistOrConsumeQuota` and `TestOTLPGRPCAuthenticatedRecordOverflowRejectedAfterCredentialCheck` PASS.
- FR-003 / SC-001 / SC-002: `TestTwoOwnersWithCheckoutStayIsolated`, `TestTwoOwnersStayIsolatedOnClickHouse` and `TestOTLPGRPCTwoOwnersWithCheckoutStayIsolated` PASS. `BindOwner` keeps the credential owner.
- FR-004 / SC-005: `HEIMDALL_RUN_JAVA_PRODUCER=1 TestJavaProducerTraceRetrieval` PASS in 3.93s.
- FR-005 / FR-013: query routes use membership `ActionRead`. Query handlers read owner from request context.
- FR-006: credential routes require `ActionWriteMonitor`. `TestIngestCredentialRepositoryIntegration` PASS.
- FR-007 / FR-016 / SC-008: gzip accept, decompressed oversize, unsupported encoding and unauthenticated gzip tests PASS.
- FR-010 / SC-009: `TestClickHouseGetTraceReturnsSpansWhenSerializedResponseExceedsIngestBudget` PASS. Store reads use ClickHouse parameters and include `owner_id`.
- FR-011 / SC-006: ClickHouse TTL and expire tests PASS. Retention starts independently of the check scheduler in `main.go`.
- FR-012: ingest credentials use an additive DynamoDB table. Existing control-plane tables are not migrated in this diff.
- FR-014 / SC-007: ADR-0014 cites the recorded comparison table. This review did not re-run the comparison harness.
- FR-015: handbook, backlog and roadmap record T013 implemented and pending acceptance, with T014 blocked.
- FR-017 / SC-010: `TestClickHouseWriteBatchStoresAllOrNothing` PASS. `WriteBatch` rejects a missing owner before insert.
- NFR-001: domain and application telemetry files import no HTTP, gRPC, AWS or ClickHouse clients. `TestDomainAndApplicationImportBoundaries` ran with the application package PASS.
- NFR-003: config rejects a non-loopback ingest bind. Demo Lab logs show authenticated OTLP on loopback. Host comparison ingest ports refused connections. Comparison collector, Prometheus and Loki publish no host ingest ports.
- NFR-005: `.github/workflows/go.yml` keeps the DynamoDB integration gate and adds the ClickHouse store gate.
- Architecture and constitution: hexagonal ports, additive telemetry store, DynamoDB control plane unchanged. `go.mod` promotes existing `go.opentelemetry.io/proto/otlp` from indirect to direct.
