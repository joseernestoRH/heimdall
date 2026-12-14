# Implement an ordered Heimdall issue in Cursor

Use the user's specified **T###** identifier or GitHub issue URL. If no task is provided, read `docs/governance/ordered-backlog.md` and ask for/identify the first unfinished *verified* task; do not assume earlier issues are done.

1. Resolve T### -> exact GitHub issue using the ordered backlog, not the native issue number. Retrieve the **full current issue body** with available GitHub access. If inaccessible, request a pasted copy of the description; do not invent specs.
2. Read `.specify/constitution.md`, `docs/architecture/overview.md`, `docs/governance/collaboration-workflow.md`, affected specs/ADRs, and relevant existing code.
3. Check branch/worktree status, dependency issues, required credentials (do not request secrets) and existing tests.
4. **CLARIFICATION CHECKPOINT (before the plan):** identify open decisions, ambiguities, contradictions, and missing acceptance detail that would change design, scope, tests, or security. Do **not** bury these as a defaulted list inside the plan.
   - Ask **independent questions**, one decision at a time (or at most 1–2 tightly related questions in the same turn). Prefer the structured question UI (`AskQuestion`) when available; otherwise ask in chat and wait.
   - For each question: state why it matters, give concrete options when possible, and **do not assume a default** until José answers or explicitly says to choose.
   - After each answer, apply the choice and ask the **next** remaining question. José may also paste extra context; incorporate it before continuing.
   - Only leave this step when blocking ambiguities are resolved, José says to proceed with stated assumptions, or no material questions remain.
5. **PLANNING CHECKPOINT:** output: goal, scope/exclusions, AC-01... mapping, exact files/modules, design/ports, edge cases, security implications and test commands. Reflect clarifications already decided; list only residual risks that do not need a choice. If new contradictions appear, return to step 4. **Stop and wait for explicit plan approval before editing.**
6. After approval, implement only approved scope in `feat/t###-short-description`; keep changes small and adhere to hexagonal rules.
7. Write tests for behavior and failure paths. Execute relevant commands and provide actual results; if a command cannot run, explain why.
8. Output AC-by-AC completion status, paths changed, test evidence, risks, and a proposed PR summary. Do not commit, push, open a PR, merge or deploy without José's authorization.

Start with: **Which T### task or GitHub issue should I implement?** (Unless the user already supplied one.)
