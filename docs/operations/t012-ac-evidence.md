# T012 AC evidence (Advanced Synthetic Monitoring)

Head under test: `feat/t012-synthetics` remediations for PR #37. No cloud apply. Demo Lab is synthetic only. T012 remains in review, not accepted.

## Acceptance criteria

| AC | Evidence | Measured result |
| --- | --- | --- |
| AC-01 Protocol classification | `go test ./internal/adapters/outbound/synthprobe/...` plus domain probe tests | PASS in `go test ./...` |
| AC-02 Multi-step budgets | Domain rejects >5 steps and interpolated URLs; runner enforces 60s total | PASS |
| AC-03 Secrets opaque | `TestSecretsAPINeverReturnsPlaintext`; Settings secrets panel; origin-bound headers | PASS |
| AC-04 Per-location results | Summary `locations[]`; `TestSummaryIndependentLocationsNoAverage`; detail UI | PASS |
| AC-05 Denied destination never dials | `TestTCPDeniedDestinationNeverDials`; policy before every step dial | PASS |

Typed API roundtrip: `TestTypedProbeCRUDRoundtrip`, `TestTypedProbeRejectsInterpolatedStepURL`.

## T011 carryover gates

| Gate | Evidence | Measured result |
| --- | --- | --- |
| Snapshot commit vs rebind | `TestCommitSucceedsAfterMonitorRebindSnapshot` | PASS |
| Atomic queued/busy capacity | `TestQueuedBusyTransferNeverUnderCountsInFlight` | PASS |
| Enrolled agent Demo Lab lifecycle | `frontend/e2e/agent-lifecycle.spec.ts` | PASS (see commands) |

Lifecycle measured locally on 2026-12-21 against Demo Lab + agents overlay: enroll, `online` with heartbeat and certificate expiry, private alias `private-health` check persisted, container restart/reconnect, certificate renew (`HEIMDALL_AGENT_RENEW_THRESHOLD=0.001`), revoke, restart after revoke stays `revoked`. Duration of the isolated lifecycle test: 1.8m. Full Demo Lab suite: 11 passed in 4.8m.

Agent GET `online` requires persisted DynamoDB `lastBeat`. Process-local sessions alone left enrolled agents `offline`. `RecordPresence` writes `lastBeat` without bumping revision (`TestAgentPresenceIntegration_RecordBeatAndKeepOnUpdate` PASS).

## Commands (local, 2026-12-21)

```bash
cd backend && go build ./... && go vet ./...
cd backend && HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1 go test -count=1 ./...
cd backend && go test -race -count=1 ./...
cd backend && HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1 go test -count=1 ./internal/adapters/outbound/dynamodb/ \
  -run 'TestMonitorRepositoryIntegrationContract|TestMonitorRepositoryInfrastructureFailures|TestUpdateErrorClassification|TestInfrastructureErrorsCreateAndUpdate|TestCheckRepositoryIntegration|TestIncidentRepositoryIntegration|TestIncidentReaderIntegration|TestAgentPresenceIntegration'

cd frontend && npm run lint && npm run typecheck && npm test && npm run build && npm run check:bundle
cd frontend && npm run e2e   # 14 passed

# Demo Lab + agents overlay
cd infrastructure/local && ./agent/setup-lab.sh
HEIMDALL_AGENT_RENEW_THRESHOLD=0.001 docker compose -f docker-compose.yml -f docker-compose.agents.yml \
  --profile demo --profile agents up -d --build
cd frontend && HEIMDALL_E2E_DEMO=1 HEIMDALL_E2E_AGENTS=1 HEIMDALL_AGENT_RENEW_THRESHOLD=0.001 npm run e2e:demo
# 11 passed (4.8m), including agent-lifecycle
```

Observed:

- Go build/vet/test/race: PASS
- DynamoDB named integration suite: PASS
- Frontend lint/typecheck/unit (118)/build/bundle: PASS
- Console Playwright: 14 passed (42.6s)
- Demo Lab Playwright: 11 passed (4.8m)

T010 local equivalents run: Terraform 1.6.6 fmt/init/validate + `test_plan_summary.py` PASS; go-extra PASS; k8s singleton grep PASS; `docker build` API and web images PASS. Local machine did not have `gitleaks`, `k6`, `kubeconform` or Trivy on PATH; those remain GitHub T010 workflow jobs. No `terraform apply`.

## Limitations

- Non-HTTP probes remain public-worker only (ADR-0012).
- Demo Lab envelope key is created in-container (`HEIMDALL_SECRET_SEAL_KEY_FILE=/tmp/heimdall-seal.key`) and is not committed.
- Agent leaf lifetime is 24h; Demo Lab sets `HEIMDALL_AGENT_RENEW_THRESHOLD=0.001` so renew is observable without waiting 16h.
- Demo Lab seed must keep the agents overlay compose files; a base-profile `compose run demo-seed` recreates the API without gRPC.
