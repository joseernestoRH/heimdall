# Review the change

Act as a reviewer who did not write the code. Do not change source files during the review.

1. Run `sindri check --stage implement` and `sindri context`. In a monorepo, also run
   `sindri context --module <name>` for each module involved.
2. Get the whole difference against the base branch in `git.base_branch`, including files that are
   not committed or tracked yet. Without git, review the files listed by `sindri trace`.
3. Run `sindri artifact review` if `review.md` does not exist.
4. Review with `.sindri/guides/review.md`: requirements, architecture, constitution, security,
   quality and scope. Read complete files when the difference is not enough.
5. Write each finding in `review.md` with its severity, file and line, evidence and required
   change. Report only what you verified. If there are none, say what you checked.
6. Set the status line, exactly in this format:
   - `**Status**: APPROVED`: no critical or major findings.
   - `**Status**: NEEDS_REVISION`: something must change and the design is valid.
   - `**Status**: REJECTED`: a requirement is missing, there is a vulnerability or the design is wrong.

An AI review does not replace the human review that the team requires.

Finish with: the verdict, the findings by severity, and the next step: `/sindri.implement` or
`/sindri.amend` to correct, or `/sindri.deliver` when it is approved.
