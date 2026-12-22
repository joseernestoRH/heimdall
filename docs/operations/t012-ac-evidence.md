# T012 AC evidence (Advanced Synthetic Monitoring)

Head under test: uncommitted P1 corrections on `feat/t012-synthetics` @ `599c9ad` for PR #37. No cloud apply. Demo Lab is synthetic only. T012 remains in review, not accepted.

## Acceptance criteria

| AC | Evidence | Measured result |
| --- | --- | --- |
| AC-01 Protocol classification | `TestTCPRunnerRefusedAndPolicy`, `TestHTTPAssertAndMultiStep`, `TestDNSRunnerExpect`, domain probe tests in `go test ./...` | PASS on 2026-12-22 |
| AC-02 Multi-step budgets | Domain rejects >5 steps and interpolated URLs; runner total deadline `min(60s, monitor timeout)` | PASS on 2026-12-22 |
| AC-03 Secrets opaque | `TestSecretsAPINeverReturnsPlaintext`; origin-bound headers | PASS on 2026-12-22 |
| AC-04 Per-location results | `TestSummaryIndependentLocationsNoAverage`; after reduce-to-one, `TestSummaryReduceToOneLocationIgnoresRemoved` and `TestGetMonitorSummary_ReduceToOneLocationIgnoresRemoved` | PASS on 2026-12-22 |
| AC-05 Denied destination never dials | `TestTCPDeniedDestinationNeverDials`; policy before every step dial | PASS on 2026-12-22 |

Typed API roundtrip: `TestTypedProbeCRUDRoundtrip`, `TestTypedProbeRejectsInterpolatedStepURL` PASS on 2026-12-22.

## P1 corrections (2026-12-22)

Nested timeouts are `1s .. min(monitor timeout, 60s)`. Omitted nested timeouts inherit the monitor timeout. Negative or overflowing `timeoutSeconds` are rejected before conversion. Create/PATCH reject a nested timeout above the monitor budget. Persisted over-budget values are capped at execution. Cancellation and deadline expiry stop the typed probe and release the scheduler worker.

Measured:

- `TestValidateBudgetRejectsOverMonitorTimeout` PASS
- `TestNestedTimeoutRejectsOverflowAndHonorsBudget` PASS
- `TestTypedProbeRejectsNestedTimeoutAboveMonitorBudget` PASS
- `TestTypedProbeRejectsNegativeAndOverflowTimeout` PASS
- `TestTypedProbeOmittedTimeoutInheritsMonitorTimeout` PASS
- `TestCreateMonitorRejectsNestedTimeoutAboveBudget` PASS
- `TestRunDueCheck_TypedProbeHonorsMonitorTimeout` PASS
- `TestTCPRunnerHonorsParentDeadline` PASS
- `TestScheduler_TypedProbeTimeoutReleasesWorker` PASS

Current status, summary, overview and charts use only currently configured locations. After a location is removed or rebound, retained checks from that location stay labeled history and do not change the remaining location’s current result. No schema migration.

Measured:

- `TestGetMonitorSummary_ReduceToOneLocationIgnoresRemoved` PASS
- `TestSummaryReduceToOneLocationIgnoresRemoved` PASS
- Frontend unit tests for isolated remaining-location summary and unjoined series PASS
- Local console at `http://127.0.0.1:15173/monitors/fx-payments?window=24h`: availability 99.51% (n=1,439), latency series “All 1,439 retained checks in the window for public”, history rows labeled `public`
- Same monitor at `window=1h`: 59 checks for `public`; status remained Healthy
- `fx-reporting` 24h: availability 98.26%, latest check HTTP 502, series labeled `public`

## T011 carryover gates

| Gate | Evidence | Measured result |
| --- | --- | --- |
| Snapshot commit vs rebind | `TestCommitSucceedsAfterMonitorRebindSnapshot` | PASS on 2026-12-22 |
| Atomic queued/busy capacity | `TestQueuedBusyTransferNeverUnderCountsInFlight` | PASS on 2026-12-22 |
| Enrolled agent Demo Lab lifecycle | `frontend/e2e/agent-lifecycle.spec.ts` | PASS on 2026-12-22 (1.9m) |

Lifecycle measured locally on 2026-12-22 against rebuilt Demo Lab + agents overlay: enroll, `online` with heartbeat and certificate expiry, private alias `private-health` check persisted, container restart/reconnect, certificate renew (`HEIMDALL_AGENT_RENEW_THRESHOLD=0.001`), revoke, restart after revoke stays `revoked`. Full Demo Lab suite: 11 passed in 5.4m.

Agent GET `online` requires persisted DynamoDB `lastBeat`. `TestAgentPresenceIntegration_RecordBeatAndKeepOnUpdate` PASS on 2026-12-22.

## Commands (local, 2026-12-22)

```bash
cd backend && go build ./... && go vet ./...
cd backend && go test -count=1 ./...
cd backend && go test -race -count=1 ./...
cd backend && HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1 go test -count=1 ./internal/adapters/outbound/dynamodb/ \
  -run 'TestMonitorRepositoryIntegrationContract|TestMonitorRepositoryInfrastructureFailures|TestUpdateErrorClassification|TestInfrastructureErrorsCreateAndUpdate|TestCheckRepositoryIntegration|TestIncidentRepositoryIntegration|TestIncidentReaderIntegration|TestAgentPresenceIntegration'

cd frontend && npm run lint && npm run typecheck && npm test && npm run build && npm run check:bundle
cd frontend && npm run e2e   # 14 passed (40.3s) after retrying the Next.js security nudge

# Demo Lab + agents overlay, rebuilt from this working tree
cd infrastructure/local && ./agent/setup-lab.sh
HEIMDALL_AGENT_RENEW_THRESHOLD=0.001 docker compose -f docker-compose.yml -f docker-compose.agents.yml \
  --profile demo --profile agents up -d --build
cd frontend && HEIMDALL_E2E_DEMO=1 HEIMDALL_E2E_AGENTS=1 HEIMDALL_AGENT_RENEW_THRESHOLD=0.001 npm run e2e:demo
# 11 passed (5.4m), including agent-lifecycle
```

Observed:

- Go build/vet/test/race: PASS
- DynamoDB named integration suite: PASS (22.5s)
- Frontend lint/typecheck/unit (121)/build/bundle (37 files): PASS
- Console Playwright: 14 passed (40.3s)
- Demo Lab Playwright: 11 passed (5.4m)

T010 local equivalents were last measured on 2026-12-21: Terraform 1.6.6 fmt/init/validate + `test_plan_summary.py` PASS; go-extra PASS; k8s singleton grep PASS; `docker build` API and web images PASS. That 2026-12-21 run did not have `gitleaks`, `k6`, `kubeconform` or Trivy on PATH; those remain GitHub T010 workflow jobs. No `terraform apply`.

## Limitations

- Non-HTTP probes remain public-worker only (ADR-0012).
- Demo Lab envelope key is created in-container (`HEIMDALL_SECRET_SEAL_KEY_FILE=/tmp/heimdall-seal.key`) and is not committed.
- Agent leaf lifetime is 24h; Demo Lab sets `HEIMDALL_AGENT_RENEW_THRESHOLD=0.001` so renew is observable without waiting 16h.
- Demo Lab seed must keep the agents overlay compose files; a base-profile `compose run demo-seed` recreates the API without gRPC.
- Fixture console monitors used for the 2026-12-22 UI check are public-only. Reduce-to-one and rebind isolation are covered by backend and frontend tests.
- Next.js 16.4.1 emits a security upgrade nudge that can stop `next build` / `next dev` on first run; retry continues the original command. No upgrade was applied in this correction.
