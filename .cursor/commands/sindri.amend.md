# Apply a scope change to an existing feature

The text the user wrote after the command is the change, or the path of a document that describes
it. If it is empty, ask for it. For a new feature, use `/sindri.specify`.

Only change planning artifacts. The code changes later, with `/sindri.implement`.
If the request is a confirmed defect against an approved requirement, stop and use `/sindri.fix`.
Do not create a task or a Work Unit for that defect.

1. Run `sindri feature paths`, `sindri wu list` and `sindri context`. Read every artifact.
2. Work out what is affected: specification, plan, contracts, data model, tasks, Work Units and,
   rarely, the constitution. Show it and list the conflicts before editing.
3. Update in order, touching only what is affected:
   - `spec.md`: keep the existing ids. New requirements take the next number. Never reuse the
     number of a removed one, and never remove what the change does not mention.
   - `plan.md`, `data-model.md` and `contracts/`: keep them consistent with each other.
   - `tasks.md` and `work-units.json`, with these rules:
     - Work that is done or in progress is not rewritten or deleted.
     - Pending work can be modified, or removed when it is obsolete.
     - New work takes the next numbers.
     - Changing something already done is a new task and a new unit that depends on the original,
       for example `- [ ] T030 [US1] Refactor the lookup in src/users.py, changes T012 (FR-004)`.
     - If a removed requirement was already implemented, add a unit that removes its code.
4. Keep the previous `review.md` and `delivery.md`. Mark them stale by leaving the files in place.
   They must be written again after the new scope is approved and implemented.
5. Run `sindri wu validate` and `sindri check --stage tasks`.
6. Show the new and modified units and ask for approval. Only after an explicit yes, run
   `sindri wu approve`.

Finish with: files changed, decisions, tasks added, modified, removed and preserved, open questions,
and the next step (`/sindri.implement`).
