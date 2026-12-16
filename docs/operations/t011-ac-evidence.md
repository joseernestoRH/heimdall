# T011 acceptance evidence (PR #36)

Head under test: see latest commit on `feat/t011-agent`. No cloud apply. Demo Lab is synthetic only.

## AC matrix

| AC | Criterion | Evidence (commands / artifacts) | Status |
| --- | --- | --- | --- |
| AC-01 | Cross-owner / revoked deny at lease/commit | `go test ./internal/application/usecases/agents/ -run 'SameOwner\|Authorize\|Revoke'` | Unit PASS |
| AC-02 | Policy deny before dial; no redirects | `go test -race ./internal/agent/policy ./internal/agent/probe` | Unit+race PASS |
| AC-03 | At-most-one result; expiry → OutcomeUnknown; streaks | `go test ./internal/application/usecases/agents/ -run 'Expire\|Concurrent\|AckReplay\|DispatchAccept'`; `go test ./internal/domain/check/ ./internal/application/usecases/ -run Missing` | Unit PASS |
| AC-04 | Renew reconnect; revoke wins | `go test ./internal/application/usecases/agents/ -run EnrollRenew`; runtime renew @ 66% | Unit PASS; lab manual pending |
| AC-05 | Lab private fixture + Playwright roles | `frontend/e2e/private-agents.spec.ts`; compose agents overlay | Spec written; live Demo Lab run / screenshots pending on CI |

## Local verification (measured on remediation head)

| Suite | Command | Result |
| --- | --- | --- |
| Agents unit | `go test ./internal/application/usecases/agents/ ./internal/domain/agent/ ...` | PASS |
| Race | `go test -race ./internal/application/usecases/agents/ ./internal/agent/{policy,probe,runtime} ./internal/adapters/inbound/grpcagent ./internal/adapters/outbound/memory/` | PASS |
| DynamoDB adapter | `HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1 go test ./internal/adapters/outbound/dynamodb/ -timeout 300s` | PASS (27.2s with Testcontainers / DynamoDB Local) |
| Demolab build | `go build -tags demolab ./cmd/heimdall ./cmd/heimdall-lab-ca` | BUILD_OK |
| Frontend | `npm run typecheck && npm run lint && npm test` | typecheck/lint clean; 115 tests PASS |

```bash
cd backend
go test ./internal/domain/agent/ ./internal/application/usecases/agents/ \
  ./internal/adapters/outbound/memory/ ./internal/adapters/inbound/grpcagent/ \
  ./internal/agent/... -count=1
go test -race ./internal/application/usecases/agents/ ./internal/agent/policy \
  ./internal/agent/probe ./internal/agent/runtime \
  ./internal/adapters/inbound/grpcagent ./internal/adapters/outbound/memory/ -count=1
go build -tags demolab -o /dev/null ./cmd/heimdall ./cmd/heimdall-lab-ca

cd ../frontend
npm run typecheck && npm run lint && npm test
```

## Demo Lab notes

- Base `--profile demo` does **not** require `./agent/pki`.
- Agents: `./infrastructure/local/agent/setup-lab.sh` then compose overlay `docker-compose.agents.yml`.
- Screenshots: attach under `docs/screenshots/` when Playwright demo project is green on the exact head.

## Limitations

- Exact-head CI may still flake on Docker Hub rate limits for DynamoDB Local / image pulls.
- Full AC-05 browser evidence requires a successful Demo Lab + Playwright run on the final SHA.
