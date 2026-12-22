# Create a feature specification

The text the user wrote after the command describes the feature. If it is empty, ask for it.

Only write the specification. Do not write source code or decide technology.

1. Run `sindri context`.
2. If the user is refining the active feature, reuse it. Otherwise run
   `sindri feature new "<one-sentence description>" --name "<two to four words>"`.
   Quote the values for the shell and never paste user text unquoted.
3. Read the generated `spec.md` and fill in every section:
   - **Scope**: what is included and, explicitly, what is not. In a monorepo, name the modules.
   - **User stories**: ordered by priority. Each one is valuable and testable on its own.
   - **Acceptance scenarios**: one line each, `**Given** ... **When** ... **Then** ...`,
     covering failures as well as the happy path.
   - **Requirements**: `- **FR-001**: The system MUST ...` for behavior and `- **NFR-001**: ...`
     for qualities, with numbers instead of adjectives such as "fast".
   - **Success criteria**: `- **SC-001**: ...`, measurable and free of technology.
   - **Testing strategy**: TDD, unit tests, hybrid or none, with the reason.
   - **Assumptions**: every default you chose.
4. Use reasonable defaults for minor gaps and record them as assumptions. Use
   `[NEEDS CLARIFICATION: question]` only when the answer changes scope, security or user
   experience and has no sensible default. Three at most.
5. Delete optional sections that do not apply, including their placeholders.
6. Run `sindri artifact checklist`, evaluate each item honestly and tick those that hold.
7. Run `sindri check --stage specify` and fix what it reports. Open clarifications are the only
   acceptable failure.

Finish with: the feature id, the path of the specification, assumptions the user should confirm,
and the next step: `/sindri.clarify` if questions remain, otherwise `/sindri.plan`.
