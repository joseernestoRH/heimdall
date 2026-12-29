# Review guide

Check in this order. A failure in an early level matters more than one in a later level.

| Level | Questions | If it fails |
|---|---|---|
| Requirements | Is every requirement and acceptance criterion implemented and proved by a test? | Critical |
| Security | Input validated? Ownership checked? No injection, secrets or personal data exposed? | Critical |
| Architecture | Right module and layer? Dependencies in the allowed direction? Plan followed? | Major |
| Constitution | Is every principle and project rule respected? | Major |
| Reliability | Errors, limits, timeouts, concurrency, transactions, migration and rollback? | Major |
| Tests | Would they fail if the behavior broke? Are the edge cases covered? | Major |
| Scope | Only approved files? No unrelated changes or unplanned dependencies? | Major |
| Maintainability | Clear names, small functions, no duplication or dead code? | Minor |

## Findings

- Give the file and line, what happens, in which case, and the change needed.
- Verify it in the code before writing it. Do not present a suspicion as a fact.
- Do not report personal taste, or what the formatter and linter already control.

## Classes

- `in_scope`: the approved requirement is not met. Repair it with `/sindri.fix`.
- `scope_change`: the contract, files, dependency or risk changed. Use `/sindri.amend`.
- `non_blocking`: an improvement or an unverified risk. Record it. Do not widen the scope.

Give each finding a stable id such as `F-001`. Do not raise severity because of preference.

## Verdict

- **REJECTED**: any critical finding.
- **NEEDS_REVISION**: any major finding.
- **APPROVED**: none, or only minor ones.
