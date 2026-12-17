# T011 acceptance evidence (PR #36)

Head under test: see latest commit on `feat/t011-agent`. No cloud apply. Demo Lab is synthetic only.

## AC matrix

| AC | Criterion | Evidence (commands / artifacts) | Status |
| --- | --- | --- | --- |
| AC-01 | Cross-owner / revoked deny at lease/commit | `go test ./internal/application/usecases/agents/ -run 'SameOwner\|Authorize\|Revoke\|CommitDenied'` | Unit PASS |
| AC-02 | Policy deny before dial; no redirects | `go test -race ./internal/agent/policy ./internal/agent/probe` | Unit+race PASS |
| AC-03 | At-most-one result; expiry → OutcomeUnknown; streaks | `TestConcurrentCommitVersusExpire`, `TestAckReplayAfterCommit`; DynamoDB `TestAgentJobIntegration_CommitExpireRaceAndCounters` | Unit + DDB Local PASS |
| AC-04 | Renew reconnect; revoke wins; restart persistence | Unit renew/revoke; DDB revoke-between-lease-and-commit; Demo Lab: create agent → revoke → UI shows revoked (`docs/screenshots/t011/ac04-agent-revoked.png`); agents overlay started (`docker-compose.agents.yml`); runtime `Pending` replay across reconnect | PASS (measured) |
| AC-05 | Lab private fixture + Playwright roles + screenshots | `HEIMDALL_E2E_DEMO=1 npx playwright test --project=demo-lab e2e/private-agents.spec.ts` → **3 passed (3.6s)**; screenshots `ac05-agents-list.png`, `ac05-agent-detail.png`, `ac05-viewer-agents.png` | PASS (measured) |

## Second review remediation (P0/P1)

| Item | Change | Evidence |
| --- | --- | --- |
| Atomic commit | Removed `transactComplete(..., false)`; ACK only when terminal **and** check exists | `agent_job_repository.go` Commit; DDB integration |
| Transactional authz | `Principal` on Lease/Commit; fingerprint/revoke/deadline/version in TransactWrite | Lease/Commit conditions; revoke/expired/superseded tests |
| Counter CAS | Expire against exact status+fence; `openCount`/`leasedCount` ≥ 1; retries | `TestAgentJobIntegration_PendingExpireDoesNotLeakLeasedCount` |
| Runtime | Reserve before accept; capacity = workers−busy−queued−occupancy; `min(timeout, deadline)` | `session.go`; saturation + timeout tests |

## Local verification (measured)

| Suite | Command | Result |
| --- | --- | --- |
| Agents unit | `go test ./internal/application/usecases/agents/ …` | PASS |
| Race | `go test -race ./internal/application/usecases/agents/ ./internal/agent/runtime/ …` | PASS |
| DynamoDB AgentJob | `HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1 go test ./internal/adapters/outbound/dynamodb/ -run AgentJob` | PASS (~7–9s container suite) |
| Demolab build | `go build -tags demolab ./cmd/heimdall ./cmd/heimdall-lab-ca` | BUILD_OK |
| Frontend | `npm run typecheck && npm run lint && npm test` | typecheck/lint clean; vitest PASS |

```bash
cd backend
go test ./internal/domain/agent/ ./internal/application/usecases/agents/ \
  ./internal/adapters/outbound/memory/ ./internal/adapters/inbound/grpcagent/ \
  ./internal/agent/... -count=1
go test -race ./internal/application/usecases/agents/ ./internal/agent/runtime \
  ./internal/agent/policy ./internal/agent/probe \
  ./internal/adapters/inbound/grpcagent ./internal/adapters/outbound/memory/ -count=1
HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1 go test ./internal/adapters/outbound/dynamodb/ -run AgentJob -count=1 -timeout 300s
go build -tags demolab -o /dev/null ./cmd/heimdall ./cmd/heimdall-lab-ca

cd ../frontend
npm run typecheck && npm run lint && npm test
# With Demo Lab up:
HEIMDALL_E2E_DEMO=1 npm run e2e:demo
```

## Demo Lab notes (measured locally)

- Base `--profile demo` does **not** require `./agent/pki`.
- Overlay command used:
  `docker compose -f docker-compose.yml -f docker-compose.agents.yml --profile demo --profile agents up -d --build`
  → API/web healthy; `heimdall-agent-a` exits until enrollment token is issued (expected).
- Playwright private-agents: 3 passed in 3.6s; screenshots committed under `docs/screenshots/t011/` (no enrollment tokens).
- Private destination denial remains agent-local policy (SSRF controls unchanged).

## Screenshots

| File | AC |
| --- | --- |
| `docs/screenshots/t011/ac05-agents-list.png` | AC-05 admin list |
| `docs/screenshots/t011/ac05-agent-detail.png` | AC-05 detail without token |
| `docs/screenshots/t011/ac05-viewer-agents.png` | AC-05 viewer read-only |
| `docs/screenshots/t011/ac04-agent-revoked.png` | AC-04 revoke UI |

## Limitations

- Docker Hub 429 can flake Testcontainers / Demo Lab image pulls; rerun failed workflows.
- Live mTLS leaf renew soak still requires issuing a one-shot enrollment token to `heimdall-agent-a`; automated renew proof remains unit (`TestEnrollRenewAndRevokeSession`) plus transactional revoke integration.
