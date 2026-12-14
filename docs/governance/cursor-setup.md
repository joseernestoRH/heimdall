# Cursor setup for Heimdall

This project ships **Cursor Project Rules** (`.cursor/rules/*.mdc`) and **reusable Markdown commands** (`.cursor/commands/*.md`) in version control.

## Onboarding

1. Review and merge [foundation PR #1](https://github.com/joseernestoRH/heimdall/pull/1).
2. In Cursor, open the repository **root**, not only `backend/`. Pull `main` so the `.cursor` directory is present.
3. Open Cursor Agent, inspect project rules in Cursor settings if necessary, and confirm it can access files in the workspace. Rules apply by their `alwaysApply` or `globs` conditions and are advisory instructions, **not** a security enforcement mechanism.
4. Start issue [T001 / GitHub #2](https://github.com/joseernestoRH/heimdall/issues/2) in Plan Mode or Agent planning using `/implement-issue T001`.
5. Approve the implementation plan before allowing edits; after code changes use `/review-changes T001`, then `/prepare-pr T001`.
6. Create the PR only after reviewing the changes and test evidence; send the real PR URL to ChatGPT for independent technical review.

## Included rules

- `00-project-governance.mdc`: always-on product process and T### sequencing.
- `10-hexagonal-architecture.mdc`: Go/backend and architecture files.
- `20-go-quality-and-testing.mdc`: Go/testing files.
- `30-security-and-cloud-portability.mdc`: always-on security and runtime portability.

## Commands

| Command | Outcome |
| --- | --- |
| `/implement-issue T001` | Read exact issue and specs, clarify ambiguities with independent questions, propose plan **before coding**, then implement only after José's approval. |
| `/review-changes T001` | Inspect diff and tests and provide severity-ranked local review. |
| `/prepare-pr T001` | Verify tests and scope, prepare PR body, wait for approval to push/open PR. |

**Version compatibility:** Cursor's custom Markdown slash-command workflows have historically been stored in `.cursor/commands/`, but newer releases emphasize *Agent Skills* and may not display every legacy command. If commands do not appear in your Cursor version, open the matching `.cursor/commands/<name>.md` file and attach it in Agent chat (or migrate it to a Cursor Agent Skill). Rules in `.cursor/rules/*.mdc` are independent of command discovery.

## Source of truth

- GitHub issues: [ordered backlog](ordered-backlog.md).
- Product/technical architecture: `docs/architecture/`, `docs/adr/`, `specs/`.
- Collaboration and review workflow: [working agreement](collaboration-workflow.md).

No special GitHub connector access is assumed in Cursor. If the Agent cannot read a GitHub issue, paste its **current full description** into the chat or provide it as a local file. Keep customer credentials and production details out of prompts and the public repository.
