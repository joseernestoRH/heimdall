# Create the technical plan

The text the user wrote after the command may contain technical preferences.

Only write planning artifacts. Do not write source code.

1. Run `sindri check --stage specify`. If it fails, stop and suggest `/sindri.clarify`.
2. Run `sindri context`, adding `--module <name>` for each module in scope. Read `spec.md` and,
   if they exist, the files in `.sindri/discovery/`.
3. Read the code that will change and similar features already in the repository. Reuse their
   patterns before proposing new ones.
4. Run `sindri artifact plan` and complete it:
   - Fill the Constitution Check with one row per principle. A violation needs a justification in
     Complexity Tracking, or a different design.
   - Name the exact files to create, modify or delete, and the requirements each one serves.
   - Record each relevant decision with its reason and the rejected alternatives.
   - Cover security, migration, rollback and tests.
   - Before implementation, review failure modes in proportion to the risk: authorization,
     stale state, concurrency, timeouts, partial failure, lost acknowledgement, precision,
     malformed input, resource limits and rollback. For each applicable case, add a Given/When/Then
     scenario. Mark a case not applicable with a reason. Do not invent a requirement.
5. Create other files in the same directory only when they add something:
   `research.md` (open questions investigated), `data-model.md` (entities, fields, rules, states),
   `contracts/` (API or event contracts in the format the project uses) and
   `quickstart.md` (how to try the feature).
6. Verify versions and APIs in the project's own files or official documentation. Never invent a
   library, version or API. Say so when something could not be verified.
7. Run `sindri check --stage plan` and fix what it reports.

Finish with: the approach in a few sentences, the main decisions and risks, the artifacts created,
and the next step (`/sindri.tasks`).
