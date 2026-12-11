# Heimdall — Technical learning standard

Every newly created **T### GitHub Issue must contain a mini-tutorial** alongside the actionable implementation specification. A mini-tutorial is a small training unit, not a separate oversized course.

## Required section: Mini-tutorial — Why and What to Learn

1. **Decision and rationale:** explain *why* each principal design/technology decision supports the user scenario and production constraints.
2. **Alternatives / trade-offs:** briefly contrast at least one credible option, and identify complexity, performance, cost, consistency or operational impacts.
3. **Core concepts to study:** 3–5 specific language, architecture or platform topics relevant to the task.
4. **Concrete example:** compact snippet, diagram, pseudo-code or architecture rule with meaningful terminology.
5. **Practical exercise / knowledge check:** a question or tiny coding exercise José can solve in Cursor and discuss in the PR.
6. **Further reading:** 1–3 authoritative documentation links; avoid claims of version or product capabilities without verification.

Keep tutorial concise (approximately 200–400 words by default), technical, accurate and targeted for an experienced Senior Java engineer learning more Go, hexagonal architecture, NoSQL and AWS. Explain analogies to Java/Spring when they are useful, while highlighting Go-specific conventions and pitfalls. **Do not invent benchmarks or claim tests executed.**

## Delivery expectations

- Create the implementation issue and its teaching section **together**, before asking José to work in Cursor.
- During the PR review, verify the requirements and give constructive explanations: *what is wrong, why it matters, what principle applies, and how to improve it*.
- Update the learning focus as the project evolves: DDD, SOLID, concurrency, data modeling, threat modeling, SRE/observability, distributed systems and cloud operations.
- If an important architectural choice changes, update its ADR and explain the rationale in the issue or review comments.
- Respect the existing T### dependency order. Do not attach irrelevant technologies solely for resume value.

## Example for T001

**Why hexagonal?** Keep monitor rules testable without DynamoDB or a web framework. **Alternative:** a direct handler-to-repository architecture is faster initially but couples use cases to transport/storage details. **Study:** Go interfaces, Dependency Inversion, composition root, cancellation, testing. **Practice:** implement a fake MonitorRepository and assert CreateMonitor behavior without importing the AWS SDK.

See the expanded tutorial embedded in [T001 / issue #2](https://github.com/joseernestoRH/heimdall/issues/2).
