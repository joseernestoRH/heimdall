# Prepare the delivery

1. Run `sindri status`. If the review is not approved, stop and suggest `/sindri.review`.
2. Run `sindri validate` again, because the code may have changed since the last time.
3. Update the documentation affected by the change (`/sindri.docs`).
4. Record the change:
   `sindri changelog add <Added|Changed|Deprecated|Removed|Fixed|Security> "<summary for users>" --feature <id>`.
   Run `sindri changelog compile` only if the project uses the generated `CHANGELOG.md`.
5. Run `sindri artifact delivery` and complete `delivery.md`, the pull request description: what
   changes and why, the matrix from `sindri trace`, how to test it, risks, migration and rollback.
6. Run `sindri check --stage deliver` and fix what it reports.
7. Look at `git status` and the complete difference. Check that it has no secrets, generated files
   or unrelated changes.
8. Propose the commits with the convention in `git.commit_convention`, and the pull request against
   `git.base_branch`. Commit, push or open it only after the user confirms.

Finish with: the state of each check, the proposed commits and title, and what is left for a person.
