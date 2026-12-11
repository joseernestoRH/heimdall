# Review local changes against the active Heimdall task

Review **without modifying files** unless José separately requests fixes.

1. Identify the T### task from the user's input, current branch or PR description; locate the corresponding issue in `docs/governance/ordered-backlog.md` and retrieve its exact body. If unavailable, ask for it rather than guessing.
2. Compare the working tree / staged diff / target PR diff against AC-01... acceptance criteria, relevant specs, ADRs and `.specify/constitution.md`.
3. Review domain isolation, adapter boundaries, API contracts, validation, DynamoDB consistency, timeouts/cancellation, race conditions, SSRF protections, auth and redaction, operational limits, and tests where relevant.
4. Run permitted tests/static checks **if possible**; report each executed command and real output. Do not claim a passing CI run without seeing it.
5. Produce an actionable review with findings ordered: **BLOCKER**, **MAJOR**, **MINOR**, **SUGGESTION**. Each finding includes file/line (when available), consequence, and specific fix. Distinguish verified problems from risks needing confirmation.
6. Include AC checklist PASS/FAIL/NOT VERIFIED, test evidence, residual risk, and **REVIEW READY / CHANGES REQUESTED** recommendation. This command is a local self-review, **not** an approval from ChatGPT's external technical review.
7. Do not auto-merge, deploy, edit issues or silently fix findings.
