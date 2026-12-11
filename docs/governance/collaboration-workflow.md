# Collaboration workflow — Product Owner, Technical Lead and Cursor

**Status:** Team working agreement (v1). The human developer owns implementation, credentials, environment access, and final merge/deployment approval.

## Roles

| Role | Owner | Responsibility |
| --- | --- | --- |
| Product Owner | ChatGPT (GitHub Portfolio Architect) | Maintain product vision, prioritized backlog, user stories, measurable acceptance criteria, constraints, release scope and trade-offs. |
| Technical Lead / Architect | ChatGPT (advisory role) | Propose and document architecture, review changes and PR diffs, identify risks, test gaps, performance, operational and security issues. Propose ADRs and sequencing. |
| Developer / Engineering owner | José, working in Cursor | Implement features, run builds/tests locally, make engineering decisions in code, push branches, respond to reviews, approve merges and production deployments. |

ChatGPT decisions are **proposals tracked as specifications or ADRs**, not authority to override José or customer policies. Any scope/cost/data-exposure change requires human review.

## Delivery loop

1. **Product selection:** select the next issue from the prioritized backlog; confirm target users and production scenario without referencing confidential customer systems.
2. **Specification:** maintain `specs/<id>-<feature>/spec.md` with scenarios, acceptance criteria, edge cases, non-functional constraints, security and explicitly out-of-scope behavior.
3. **Technical plan:** write short architecture/design notes, API contracts, data access patterns, interfaces and an ADR only for consequential trade-offs.
4. **Cursor development:** José opens the GitHub repo in Cursor, checks out a `feat/<issue-id>-<description>` branch, and implements the approved spec. Cursor may generate code but is not allowed to treat generated output as tested.
5. **Verification:** José runs tests, race detector where relevant, lint, contract/integration tests and reports actual outcomes.
6. **PR:** submit a small PR using the repository template with issue link, changed files, evidence, security/deployment considerations and screenshots when relevant.
7. **Review:** ChatGPT inspects the actual PR diff through GitHub when requested or on the scheduled review; categorizes findings as BLOCKER, MAJOR, MINOR or SUGGESTION, with file/line and actionable explanation when available. No fabricated tests or inferred review approval.
8. **Merge/release:** José retains final review/merge and deployment authority. Re-review after significant changes; update specs, ADR and README as necessary.

## Definition of Ready

- User value and scope clear.
- Given/When/Then or equivalent testable acceptance criteria.
- Non-functional impact (security, reliability, observability, costs) understood.
- Dependencies, test strategy and rollback implications known.

## Definition of Done

- Behavior satisfies acceptance criteria and the hexagonal dependency rule.
- All new logic includes unit tests; adapters have integration or contract tests.
- CI succeeds, relevant lint/security checks pass and actual evidence is linked.
- Error paths, timeout/cancellation, logging/metrics and operational constraints are covered when applicable.
- API contract, migration/configuration and documentation updated.
- PR reviewed; no unresolved blockers; human approves merge.

## Standing architectural constraints

- Go hexagonal architecture and independently testable domain/application.
- DynamoDB is the first production NoSQL adapter; DynamoDB Local for development only.
- AWS ECS Fargate is the first cloud deployment target, not a runtime dependency of core logic.
- OpenShift is a monitored customer environment, **not** a dependency of Heimdall.
- Customer information, endpoints, secrets and proprietary code do not belong in the public repository.
- No access or probes into customer infrastructure without authorization.

## Review limitations

GitHub review is possible only when the relevant PR and commits are accessible. A scheduled check is not a continuous live reviewer; notify ChatGPT with the PR URL when immediate feedback is needed. Never assume a PR is approved because no review was posted.
