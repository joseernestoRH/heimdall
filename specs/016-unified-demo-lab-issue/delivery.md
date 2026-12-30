# 016-unified-demo-lab-issue

**Feature**: 016-unified-demo-lab-issue
**Issue**: [#43 Unified Local Demo Lab](https://github.com/joseernestoRH/heimdall/issues/43), a cross-cutting task without a T-number
**Pull request**: [#44](https://github.com/joseernestoRH/heimdall/pull/44), `chore/unified-demo-lab` against `main`

## What changes and why

Each module had its own demo. One command now starts monitors, incidents, private agents, synthetic checks, APM and infrastructure behind one console, one API and one Keycloak sign-in, with shared DynamoDB Local and ClickHouse stores.

`infrastructure/local/docker-compose.unified.yml` extends the existing Demo Lab and reuses its fixtures and the producers and collector of the focused demos. `infrastructure/local/demo/lab.sh` starts, inspects, stops and resets the lab. No production code or API contract changes, and the focused demos are untouched. The guide is in `docs/operations/demo-lab.md`, and the governance documents record the acceptance of T015.

## Requirements covered

Condensed from `sindri trace`. The mapping to tests is in `docs/operations/unified-lab-ac-evidence.md` and `scenarios.json`.

| Requirement | Tasks | Work Units | Evidence | Done |
|---|---|---|---|---|
| FR-001 | T002, T003, T004 | WU-001 | passed | yes |
| FR-002 | T003, T005 | WU-001 | passed | yes |
| FR-003 | T002, T003, T005 | WU-001 | passed | yes |
| FR-004 | T006, T007 | WU-001 | passed | yes |
| FR-005 | T006, T007 | WU-001 | passed | yes |
| FR-006 | T006, T007 | WU-001 | passed | yes |
| FR-007 | T006, T007 | WU-001 | passed | yes |
| FR-008 | T001, T011 | WU-001 | passed | yes |
| FR-009 | T008, T009, T011 | WU-001 | passed | yes |
| NFR-001 | T004, T005 | WU-001 | passed | yes |
| NFR-002 | T001, T002 | WU-001 | passed | yes |
| NFR-003 | T003, T005 | WU-001 | passed | yes |
| NFR-004 | T001, T002 | WU-001 | passed | yes |
| NFR-005 | T010 | WU-001 | passed | yes |

GitHub CI passed on `3f44a2e`. The result for later commits is on the pull request.

## How to test

```bash
(cd backend && go test ./internal/infraprofile -run TestUnifiedLab)
./infrastructure/local/demo/lab.sh start
(cd frontend && npm run e2e:unified)
python3 -B infrastructure/local/demo/lab_check.py --lifecycle
./infrastructure/local/demo/lab.sh stop
```

`lab_check.py --reset` deletes all stored lab data, including that of the original Demo Lab.

### Observed on 2026-12-29

| Gate | Result |
|---|---|
| `sindri wu verify WU-001`, `sindri fix verify` for FX-001 to FX-006 | Passed |
| `sindri validate` | Passed |
| `sindri check --stage review` | Passed; the review was written by the implementing agent |
| Go policy and documentation tests | 5 passed |
| `lab_check.py --lifecycle` after F-010 and F-011 | 10 lifecycle checks passed; 12 data and isolation checks passed on a rerun |
| `npm run e2e:unified` after F-010 and F-011 | 2 passed |
| `lab_check.py --reset` before the repairs | 17 passed |
| Focused APM and infrastructure demos | Passed |
| `npm run e2e:demo` on the original Demo Lab | 11 passed |
| `sindri fix verify --all` | FX-001, FX-002 and FX-004 refreshed in 8 executions |
| GitHub Actions | Passed on `3f44a2e` |

The refresh used Sindri with SS-012 at commit `396599a` of [sindri-spec PR #22](https://github.com/joseernestoRH/sindri-spec/pull/22), an unmerged draft at that time, run from an isolated environment with the developer's authorization.

## Risks, migration and rollback

- Migration: none. The lab adds three local volumes for key material and the agent identity.
- Rollback: `lab.sh stop` keeps the data and the original Demo Lab command works again. Reverting the commit removes the feature.
- The lab shares ports and the DynamoDB volume with the original Demo Lab. They cannot run together, and `reset --yes` clears both.
- A new CI job builds the lab images on every pull request.
- The constrained workload uses half a CPU while the lab runs. Anyone with access to the local Docker daemon can read the ingest credential.
- Not verified: a cold build without cached images and sustained operation.
- Deferred non-blocking findings are listed in `review.md`; limitations in `docs/operations/known-limitations.md`.

## Checklist

- [x] `sindri validate` passes
- [x] The review is approved
- [x] Documentation is updated
- [ ] GitHub CI on the exact head, independent review, human acceptance and merge
