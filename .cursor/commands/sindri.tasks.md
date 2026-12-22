# Split the plan into tasks and Work Units

The text the user wrote after the command may contain preferences. It may be empty.

Only write `tasks.md` and `work-units.json`. Do not write source code.

1. Run `sindri check --stage plan`. If it fails, stop and report it.
2. Run `sindri context` and read `spec.md`, `plan.md` and any other artifact of the feature.
3. If `work-units.json` already has units in progress or done, stop and suggest `/sindri.amend`.
4. Run `sindri artifact tasks` and complete it with this exact format:

   ```text
   - [ ] T001 [P] [US1] Action with the exact file path (FR-001)
   ```

   `[P]` means it can run in parallel; `[US1]` is the user story. Order: setup, foundation, one
   phase per story by priority, polish. Each story must be deliverable on its own. Follow the
   testing strategy of the specification: with TDD, the test comes before the code it proves.
5. Group the tasks into Work Units in `work-units.json`:

   ```json
   {
     "work_units": [
       {
         "id": "WU-001",
         "title": "Transfer between own accounts",
         "module": "api",
         "tasks": ["T001", "T002"],
         "requirements": ["FR-001"],
         "depends_on": [],
         "files": [
           {"path": "src/transfer.py", "action": "create"},
           {"path": "tests/test_transfer.py", "action": "create"}
         ],
         "subtasks": ["Reject amounts of zero or less"],
         "acceptance": ["A transfer larger than the balance is rejected"],
         "tests": ["tests/test_transfer.py"]
       }
     ]
   }
   ```

   - One unit is one reviewable change: the code, its tests and its wiring together.
   - Paths are relative to the project root. `action` is `create`, `modify` or `delete`.
   - `files` is the complete list of what may be touched.
   - `depends_on` only lists real dependencies. `module` is optional, for monorepos.
   - A unit without tests needs `"tests_waived": "<reason>"`.
   - Do not add `status` or `approval`: the CLI manages them.
6. Run `sindri wu validate` and `sindri check --stage tasks`, and fix what they report.
7. Show the units in order, with files, dependencies and acceptance, and ask the user to approve
   them. Only after an explicit yes, run `sindri wu approve`. Any later change to the scope
   cancels the approval, so ask again.

Finish with the next step (`/sindri.implement`).
