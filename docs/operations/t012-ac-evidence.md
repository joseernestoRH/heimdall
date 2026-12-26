# T012 AC evidence (Advanced Synthetic Monitoring)

Accepted reviewed head: `fc3cfb3a6ceceefd46dc0ca7476a122fdd3eac05`. [PR #37](https://github.com/joseernestoRH/heimdall/pull/37) merged to `main` at `b676128f3110669b70318b132ad30b8abde44dab` on 2026-12-26 with José's authorization. Demo Lab is synthetic only. No cloud apply.

## Acceptance criteria

| AC | Evidence | Measured result |
| --- | --- | --- |
| AC-01 Protocol classification | `TestTLSRunnerExpiryFixtures`, `TestHTTPAssertSemanticFailures`, `TestTCPRunnerRefusedAndPolicy`, `TestHTTPAssertAndMultiStep`, `TestDNSRunnerExpect` | PASS on 2026-12-26 |
| AC-02 Multi-step budgets | `TestMultiStepTotalDeadline` (`min(60s, monitor timeout)`); domain rejects >5 steps and interpolated URLs | PASS on 2026-12-26 |
| AC-03 Secrets opaque | `TestSecretsAPINeverReturnsPlaintext`; origin-bound headers | PASS on 2026-12-22 |
| AC-04 Per-location results | `TestSummaryIndependentLocationsNoAverage`; after reduce-to-one, `TestSummaryReduceToOneLocationIgnoresRemoved` and `TestGetMonitorSummary_ReduceToOneLocationIgnoresRemoved`; incident `locationId` on list/detail/window reads | PASS on 2026-12-22 / window `locationId` PASS on 2026-12-26 |
| AC-05 Denied destination never dials | `TestTCPDeniedDestinationNeverDials`, `TestMultiStepDeniedDestinationNeverDials` | PASS on 2026-12-26 |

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

## P1 incident attribution (2026-12-22)

Incident list, detail and monitor-window reads include `locationId`. Empty stored location is returned as `public`. Location charts overlay only that location’s incidents. Retained incident history stays labeled. Overview looks up open incidents for currently configured locations only, returns the oldest current incident, and treats an incomplete location read as unknown.

Measured in this increment:

- `TestIncidents_ReadsIncludeLocationID` PASS
- `TestIncidents_LegacyEmptyLocationReadsAsPublic` PASS
- `TestOverview_PublicHealthyAgentIncidentReportsAgent` PASS
- `TestOverview_RemovedLocationOpenIncidentIgnored` PASS
- `TestOverview_LegacyPublicMonitorOpenIncident` PASS
- `TestOverview_TwoCurrentOpenIncidentsReturnsOldest` PASS
- `TestOverview_IncompleteLocationReadDoesNotReportNone` PASS
- Frontend unit tests for per-location incident markers, labeled history and legacy `locationId` PASS (`adapters.test.ts`, `MonitorDetailPage.test.tsx`, `IncidentsPage.test.tsx`)
- Named original/timeout/summary regression: `TestTCPRunnerRefusedAndPolicy`, `TestHTTPAssertAndMultiStep`, `TestDNSRunnerExpect`, `TestTCPDeniedDestinationNeverDials`, `TestSecretsAPINeverReturnsPlaintext`, `TestTypedProbeCRUDRoundtrip`, `TestSummaryIndependentLocationsNoAverage`, `TestSummaryReduceToOneLocationIgnoresRemoved`, `TestGetMonitorSummary_ReduceToOneLocationIgnoresRemoved`, `TestValidateBudgetRejectsOverMonitorTimeout` PASS
- `cd backend && go test ./...` PASS after the backend incident-read changes
- `cd backend && go test -race ./...` PASS after the backend incident-read changes
- `cd frontend && npm test` PASS (125 tests)
- `cd frontend && npm run lint` PASS
- `cd frontend && npm run typecheck` PASS

Not re-run in the 2026-12-22 incident-attribution increment: Playwright, Demo Lab, DynamoDB named integration suite, frontend production build, exact-head GitHub CI.

## Rejected-review corrections (2026-12-26)

Expired TLS certificates that fail verification are classified as `tls_expiry` without disabling certificate checks. HTTP 200 with a mismatched status, header or JSON assertion is `assert_failed`. Multi-step execution is capped at `min(60s, monitor timeout)`. A denied first or later multi-step destination produces no extra dial. Monitor-window incident reads assert `locationId`, including a legacy empty location as `public`. The overview health matrix shows `Incident status unknown` when the incident lookup is incomplete. Window and detail views label incident identity and location.

Measured:

- `TestTLSRunnerExpiryFixtures` PASS
- `TestHTTPAssertSemanticFailures` PASS
- `TestMultiStepTotalDeadline` PASS
- `TestMultiStepDeniedDestinationNeverDials` PASS
- `TestIncidents_ReadsIncludeLocationID` PASS, including monitor-window `locationId`
- `TestIncidents_LegacyEmptyLocationReadsAsPublic` PASS, including the monitor-window read
- Frontend unit tests PASS (129), including overview-matrix unknown incident, window identity/location labels, and incident-detail public/agent/legacy location labels
- `sindri run test --module backend` (`go test ./...` and `go test -race ./...`) PASS
- `sindri run lint --module backend` (`go vet ./...`) PASS
- `sindri run test --module frontend` PASS
- `sindri run lint --module frontend` PASS
- `sindri run typecheck --module frontend` PASS
- `sindri run build --module frontend` PASS on Next.js 16.5.3

Not independently re-run locally on 2026-12-26: Playwright, Demo Lab, `npm run check:bundle`. Exact-head CI subsequently completed successfully (see acceptance below). No local console was listening on 15173 or 5173, so the matrix unknown state was verified by the overview unit test rather than a live browser session.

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
- The console now builds with Next.js 16.5.3. The earlier 16.4.1 security-nudge limitation is no longer the measured frontend version.
- Incident charts filter the existing bounded monitor-window incident list. A truncated page can omit an older incident of one location; the existing truncation notice remains.
- Exact-head CI passed on the reviewed commit; T013 is the next authorized discovery/plan. No production deployment.


## Technical acceptance (2026-12-26)

| Exact-head workflow | Result |
| --- | --- |
| [Go CI](https://github.com/joseernestoRH/heimdall/actions/runs/52008814146) | Success |
| [Frontend CI](https://github.com/joseernestoRH/heimdall/actions/runs/52008814187) | Success |
| [Demo Lab](https://github.com/joseernestoRH/heimdall/actions/runs/52008814134) | Success |
| [T010 release checks](https://github.com/joseernestoRH/heimdall/actions/runs/52008814129) | Success (no cloud apply) |

Final focused technical acceptance: [review](https://github.com/joseernestoRH/heimdall/pull/37#pullrequestreview-6517130679). All outstanding blocking findings resolved. Non-blocking frontend consistency item: the overview Zod schema does not yet preserve the optional open-incident locationId; detail and history label stored locations, and current-incident lookups use the correct configured locations. Retain locationId when touching this contract again. The reviewer verified GitHub CI and source, not independent local execution. PR #38 was automatically integrated as an ancestor of PR #37; it did not require a separate merge. No production certification or AWS/OpenShift deployment authorized.
