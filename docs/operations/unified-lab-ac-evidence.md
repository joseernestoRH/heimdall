# Unified local Demo Lab AC evidence (issue #43)

Branch `chore/unified-demo-lab`, specification `specs/016-unified-demo-lab-issue`. No production code, API contract or deployment changed.

## Environment

Run on 2026-12-29 from a clean copy of the working tree on macOS (arm64) with Docker Desktop (12 CPUs, 8 GB, cgroup v2), Docker Compose v5.7.0 and Python 3.9.6. Images were already built in the local cache.

| Observation | Result |
| --- | --- |
| `lab.sh start` from empty volumes | 75 s |
| `lab.sh stop` | 4 s |
| `lab.sh start` with stored data | 57 s |
| Memory of the running lab | about 2.2 GiB |
| CPU of the constrained workload | 0.5 cores |

## Commands

| Command | Result |
| --- | --- |
| `go test ./internal/infraprofile -run TestUnifiedLab` | 5 tests passed |
| `npm run e2e:unified` | 2 passed |
| `python3 -B infrastructure/local/demo/lab_check.py --reset` | 17 passed in 214 s |
| `./infrastructure/local/demo/apm-demo.sh` | exit 0 |
| `./infrastructure/local/demo/infra-demo.sh` | exit 0 |
| `npm run e2e:demo` on the original Demo Lab with the agents overlay | 11 passed |
| `actionlint` on `.github/workflows/unified-lab.yml` | no findings |
| `gitleaks dir` on the changed files | no leaks |

The mandatory Go and frontend checks are recorded in `specs/016-unified-demo-lab-issue/evidence/WU-001.json`.

**Not run:** GitHub CI, including the new `unified-lab` job, because this record was written before the branch was pushed. The exact-head CI status belongs in the pull request. A cold build without cached images was not measured.

## Acceptance criteria

| AC | Evidence |
| --- | --- |
| AC-01 | `test_one_console_one_backend_and_shared_stores`, `test_1_repeated_start_changes_nothing`, `test_service_that_stays_unhealthy_fails_the_start`, Playwright journey |
| AC-02 | `test_monitors_incident_agent_and_synthetic`, `test_apm_and_infrastructure`; data origin in the [lab guide](demo-lab.md#where-the-data-comes-from) |
| AC-03 | `Isolation` checks, `test_ports_are_loopback_and_ingest_is_private`, `TestUnifiedLabOverlay`, `TestUnifiedLabBase`, Playwright isolation test |
| AC-04 | `Lifecycle` and `Reset` checks, `TestUnifiedLabReusesFocusedDemos`, focused demo runs |
| AC-05 | `frontend/e2e/unified-lab.spec.ts`, `test_2_stop_keeps_data_and_revokes_the_credential`, observations above, [known limitations](known-limitations.md). CI pending. |
| AC-06 | `TestUnifiedLabDocs`, `TestUnifiedLabRecordsT015Acceptance` |

## Limits of the evidence

- An expired agent certificate is covered by corrupting the stored certificate. An expired certificate authority is simulated by backdating its creation time.
- The timeout for an unhealthy service is tested with a stubbed container state.
- Revoking the agent in the lifecycle checks uses one of the 10 agent slots of owner-a.

## Review repairs

Run on 2026-12-29 in the same environment, with separate data volumes.

| Finding | Repair | Regression check |
| --- | --- | --- |
| F-001 | `start` recreates producers that are older than the current API start. | `test_1b_start_reattaches_producers_after_an_api_restart` |
| F-002 | `start` waits for a healthy check of the current agent, newer than a new enrollment. | `test_1c_recovery_on_a_running_lab_waits_for_a_new_check` |
| F-003 | The browser journey matches the exact `Healthy` label. | The failing monitor's row must not match. |
| F-004 | `start` refuses to run beside containers of other profiles and names the command that stops them. | `test_2_stop_keeps_data_and_revokes_the_credential` |

`lab_check.py --lifecycle` passed 18 tests in 309 s and `npm run e2e:unified` passed 2. The reset check was not rerun; its code did not change.

## PR #44 repairs

GitHub CI passed on `3f44a2e`, including the [`unified-lab` job](https://github.com/joseernestoRH/heimdall/actions/runs/52665737564/job/162984755698) in 12 min 18 s. The status for later commits is on the pull request.

F-010 and F-011 were repaired together. Each regression check failed before the repair and passed after it.

| Finding | Repair | Regression checks |
| --- | --- | --- |
| F-010 | `start` and `status` require running producers and count only telemetry of the current run from the last 3 minutes. | `test_1d_stopped_producer_fails_status`, `test_1e_start_ignores_telemetry_of_earlier_runs`, `test_1f_status_ignores_telemetry_of_earlier_runs` |
| F-011 | `start` checks the certificate authority also on a running lab, and replaces it through a restart that enrolls the agent again. | `test_1g_expired_authority_is_replaced_on_a_running_lab` |

All 10 lifecycle checks of `lab_check.py --lifecycle` passed, covering restart, recovery, idempotency and credential revocation. In that run `test_one_console_one_backend_and_shared_stores` failed because the image tag of the running API had been rebuilt by an earlier test iteration. A rerun of the 12 data and isolation checks passed. `npm run e2e:unified` passed 2 tests. The reset check was not rerun locally.
