# Review: 016-unified-demo-lab-issue

**Feature**: 016-unified-demo-lab-issue | **Date**: 2026-12-29

**Status**: APPROVED

<!-- APPROVED | NEEDS_REVISION | REJECTED -->

## Summary

Second review of the uncommitted change on `chore/unified-demo-lab` against `main`. The first review returned NEEDS_REVISION. Its major finding and the three minor in-scope findings are repaired. Only minor, non-blocking findings remain.

`APPROVED` here is the assessment of the coding agent that implemented the change and its repairs. It does not replace human review.

## Repaired findings

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-001 | major | in_scope | `infrastructure/local/demo/lab.py` | Repaired by FX-001. `start` reused producers left in the old namespace after an API restart and reported ready. `producers_attached` now requires every producer to have started after the API. `test_1b_start_reattaches_producers_after_an_api_restart` failed before the repair and passes. | None. |
| F-002 | minor | in_scope | `infrastructure/local/demo/lab.py` | Repaired by FX-002. `start` waits for a healthy check of the current agent, newer than a new enrollment. `test_1c_recovery_on_a_running_lab_waits_for_a_new_check` failed before the repair and passes. | None. |
| F-003 | minor | in_scope | `frontend/e2e/unified-lab.spec.ts` | Repaired by FX-003. The journey matches the exact `Healthy` label and confirms that the unhealthy row does not match. | None. |
| F-004 | minor | in_scope | `infrastructure/local/demo/lab.py`; `docs/operations/demo-lab.md` | Repaired by FX-004. `preflight` refuses to start beside running containers of other profiles and names the command that stops them. Covered in `test_2_stop_keeps_data_and_revokes_the_credential`. | None. |

## Deferred findings

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-005 | minor | non_blocking | `infrastructure/local/docker-compose.unified.yml:169` | The reused collector samples every 5 s. The host produced 37 series here, about 26,600 points per hour, so the 24 h detail view of the host exceeds the 500,000 point limit after roughly 19 hours. This is extrapolated from a short measurement. The default 1 h view, the inventory and the launcher's 15 minute window are unaffected. | Document it, or sample less often. |
| F-006 | minor | non_blocking | `docs/operations/demo-lab.md:40` | The host row says only that the data is measured on the Docker host. CPU and memory are, but the filesystem and network values describe the container, as the focused demo section explains. | Add that qualification. |
| F-007 | minor | non_blocking | `infrastructure/local/demo/lab.py:72` | When `docker compose up` fails, the launcher's own message names the last three arguments (`heimdall-web-demo demo-seed`) whichever service failed. The Compose output printed just before names the cause. | Name the failed operation. |
| F-009 | minor | non_blocking | `docs/operations/unified-lab-ac-evidence.md` | The record describes the run before the repairs. The later results are in the notes below. | Refresh it during delivery. |

## Deferred evidence

| ID | Severity | Class | File and line | Finding and evidence | Required change |
|---|---|---|---|---|---|
| F-008 | minor | non_blocking | `.github/workflows/unified-lab.yml`; `docs/operations/unified-lab-ac-evidence.md:32` | NFR-005 and AC-05 require the lab tests in CI and the exact-head CI status. The workflow exists and passes `actionlint`, but it has not run on GitHub, which needs a push. `sindri trace` shows NFR-005 as passed from local evidence only. | Record the exact-head CI result in the pull request before merge. |

## Checks

- [x] Requirements: every FR and NFR is implemented and tested
- [x] Architecture: layers and boundaries are respected
- [x] Constitution: no principle is violated
- [x] Security: inputs, permissions, secrets and sensitive data
- [x] Quality: readable, no duplication, errors handled
- [x] Scope: no unrelated changes

## Notes

- `sindri fix verify` passed for FX-001 to FX-004. `sindri validate` and `sindri check --stage implement` passed afterwards.
- After the repairs, `lab_check.py --lifecycle` passed 18 tests in 309 s and `npm run e2e:unified` passed 2, on a temporary lab with separate volumes. The reset check was not rerun; its code did not change.
- Verified in the first review without findings: producers listen only on loopback; the overlay adds no published port; re-enrollment is allowed for an expired certificate; ingest credentials have no per-owner cap; the agent quota returns 429 as handled; all changed files are in the approved scope.
- `lab-init` runs as root without dropped capabilities for short volume operations. The approved plan accepts this.
- The expired-certificate branch is exercised only indirectly, through a corrupted certificate.
