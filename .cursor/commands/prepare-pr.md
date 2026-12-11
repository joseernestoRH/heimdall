# Prepare Heimdall PR for technical review

Do **not** commit/push/create a PR until José explicitly authorizes those actions.

1. Identify T###, its GitHub issue number, acceptance criteria and target base `main`.
2. Verify the foundation dependencies are merged, current branch is `feat/t###-...`, no unexpected unstaged changes, no secrets/customer URLs and no out-of-scope files.
3. Examine the full diff against `main`; check `git diff --check`, gofmt and relevant checks. Run unit/integration/race/security/frontend tests as relevant; record real commands and results.
4. Prepare a PR title `feat(T###): concise description` (or `docs(T###): ...` for docs-only work) and a complete body using `.github/pull_request_template.md`.
5. PR body must include `Closes #N`, T###, spec/ADR links, AC-## evidence, test results, architecture and security impact, deployment notes, known limitations and any unchecked items.
6. **STOP** and show: changed files, diff summary, test results, suggested title/body, exact git commands and risks. Ask José's authorization before `git commit`, `git push` or `gh pr create`.
7. After José explicitly approves, execute only authorized actions and return the real PR URL. Request ChatGPT technical review with that URL; do not represent Cursor self-review as final approval or merge.
