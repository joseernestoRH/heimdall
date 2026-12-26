# Resolve ambiguities in the specification

The text the user wrote after the command narrows what to clarify. It may be empty.

1. Run `sindri feature paths` and `sindri context`, then read `spec.md`. If it does not exist, send
   the user to `/sindri.specify`.
2. Look for gaps that would change the design, the tests or the acceptance of the feature:
   - scope, roles and permissions
   - data: entities, identity, lifecycle, volume, retention
   - flows: errors, empty states, concurrency, limits
   - qualities: performance, availability, security, privacy, observability, compliance
   - integrations: contracts, failures, versions
   - terms used with more than one meaning, and adjectives without a number
   - the testing strategy, which must always be explicit
3. Ask at most five questions, one at a time, the most impactful first. For each one give two to
   four options, recommend one and explain why in one sentence. Accept a short free answer.
   Do not ask what the documents already answer, or implementation details.
4. After each answer, save before asking again:
   - add `- Q: ... → A: ...` under `## Clarifications`, in a `### <date>` heading
   - update the requirement, scenario or section it affects
   - remove the marker and any text that the answer contradicts
5. Stop when nothing important is open or when the user says so.
6. Run `sindri check --stage specify`.

Finish with: the decisions taken, the sections changed, what was left open and its risk, and the
next step (`/sindri.plan`).
