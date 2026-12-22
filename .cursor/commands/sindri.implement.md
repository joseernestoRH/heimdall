# Implement Work Units

The text the user wrote after the command may name units, such as `WU-003`. If it is empty, take
the first one from `sindri wu next`. Implement one unit at a time, unless the user asks for more.

For each unit:

1. Run `sindri wu show <id>` and `sindri wu start <id>`. If the units are not approved, show them
   and ask for approval. Never approve on your own.
2. Run `sindri context --file <a file of the unit>`. Read `spec.md` and `plan.md` for its
   requirements, the files it changes and the code around them.
3. Read `.sindri/guides/code-quality.md`. Read `testing.md` when writing tests, `debugging.md` when
   something fails and `refactoring.md` when restructuring code, all in the same folder.
4. Implement:
   - Follow, in this order: constitution, project configuration, plan, conventions of nearby code.
   - Complete every subtask and acceptance criterion. Leave no stubs or TODO comments.
   - Change only the files of the unit. If another one is needed, stop, explain why and ask. After
     the user agrees, update `work-units.json` and ask for approval again.
   - Do not add dependencies that the plan does not mention without asking.
5. Verify with `sindri run test` and the other commands the project defines, such as `lint`. In a
   monorepo add `--module <name>`. Read the output; never assume that it passed.
6. Review your own change against `.sindri/guides/review.md`. Fix and repeat, up to
   `quality.max_review_iterations` (see `sindri configure --show`). If it still fails, run
   `sindri wu block <id>`, explain what you tried and stop.
7. Run `sindri wu done <id>`. It also updates `tasks.md`; do not tick tasks by hand.

Never weaken, skip or delete a test to make it pass.
Do not commit or push unless the user asks for it.

Finish with: units completed, files changed, tests executed and their real result, deviations from
the plan, and the next step: the next unit, or `/sindri.validate` when all are done.
