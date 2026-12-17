# T012 AC evidence (Advanced Synthetic Monitoring)

Head under test: `feat/t012-synthetics`. No cloud apply. Demo Lab is synthetic only.

## Acceptance criteria

| AC | Evidence | Status |
| --- | --- | --- |
| AC-01 Protocol classification | Unit: `synthprobe` TCP/DNS/HTTP assert/multi-step tests | Measured in CI/local `go test` |
| AC-02 Multi-step budgets | Domain `probe.Validate` rejects >5 steps; runner enforces 60s total | Unit |
| AC-03 Secrets opaque | Sealed store + `SealedHeaderResolver`; PublicView has no ciphertext; jobs carry IDs only | Code + unit (seal package) |
| AC-04 Per-location results | Check `locationId` on API/UI; `StableIDAt`; no fleet aggregate | Code + ChecksTable column |
| AC-05 Denied destination never dials | `PolicyHTTPDoer` / TCP/TLS `ValidateResolvedAddrs` before dial | Unit + shared netpolicy |

## T011 carryover gates

| Gate | Evidence | Status |
| --- | --- | --- |
| Snapshot commit vs rebind | `TestCommitSucceedsAfterMonitorRebindSnapshot`; ADR-0011 note | Unit |
| Atomic queued/busy capacity | `session.go` busy↑ before queued↓; `TestQueuedBusyTransferNeverUnderCountsInFlight` | Unit |
| Enrolled agent Demo Lab lifecycle | Reuse T011 overlay evidence (`docs/operations/t011-ac-evidence.md`); renew/revoke/restart paths unchanged | Prior measured + overlay still valid |

## Commands (local)

```bash
cd backend && go test ./internal/domain/probe/... ./internal/adapters/outbound/synthprobe/... ./internal/agent/runtime/... ./internal/application/usecases/agents/ -count=1
cd frontend && npm test -- --run src/features/monitors/monitorForm.test.ts
```

## Limitations

- Multi-location with agent+public mix deferred (validation rejects); multi-public and single-agent remain.
- Multi-step UI step editor is minimal (probe type select); full step JSON editor can follow.
- Demo Lab envelope key file must not be committed (`localseal` path local-only).
