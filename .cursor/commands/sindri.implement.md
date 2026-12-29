# Implement Work Units

The text after the command selects the mode. Modes are mutually exclusive.

- Empty, or `--next`: implement one next ready unit. This is the legacy behavior.
- `WU-001`: implement only that unit. Several ids stay one unit at a time.
- `--all`: implement every remaining approved unit in dependency order. Do not ask again while the approved scope is unchanged.
- `--resume`: recover interrupted work. Inspect in-progress changes, revalidate, then continue. Never reset a blocked unit or discard changes.
- `--parallel`: ask `sindri wu plan --parallel --json`. If parallel execution is unavailable, say so and offer `--all`. Do not pretend that units ran concurrently.

Reject an unknown mode or a combination of modes before changing files.

1. Run `sindri wu plan --json` with the same mode. If the plan is not approved, show the units and ask. Never approve on your own.
2. If the plan is complete, do not write code. Report the recorded validation status. An in-scope defect found later goes to `/sindri.fix`, not to a new Work Unit. Review and delivery stay separate.
3. Take only the first selected unit. If it is already in progress, resume it. Do not start it again.
4. Run `sindri wu show <id>` and, only when it is pending, `sindri wu start <id>`.
5. Run `sindri context --file <a file of the unit>`. Read `spec.md` and `plan.md`.
6. Read `.sindri/guides/code-quality.md`. Read `testing.md` when writing tests, `debugging.md` when something fails and `refactoring.md` when restructuring code, all in the same folder.
7. Implement only the files of the unit. If another file is needed, stop and ask. After the user agrees, update `work-units.json` and ask for approval again.
8. Run `sindri wu verify <id>`. In a monorepo the unit's module checks are included. Read the real exit status. Never say a check passed if it was not run or if it failed.
9. Review the change against `.sindri/guides/review.md`. Fix and repeat, up to `quality.max_review_iterations`. If it still fails, run `sindri wu block <id>`, explain what you tried and stop.
10. Run `sindri wu done <id>` only after verify passed. It updates `tasks.md`.
11. For `--all` or `--resume`, run `sindri wu plan` again and continue with the next selected unit. Stop on a failed check, a blocked unit, an approval change or an out-of-scope edit.
12. For `--resume`, run `sindri wu reconcile` first so `tasks.md` matches the Work Unit status.
13. When every unit is done, run `sindri validate` and report its real result. A failed final validation stays visible even if every unit is done.

Do not run `/sindri.review` or `/sindri.deliver` automatically. Do not commit or push unless the user asks. Never weaken, skip or delete a test to make it pass.

Finish with: units completed, files changed, checks executed and their real result, deviations, and the next step.
