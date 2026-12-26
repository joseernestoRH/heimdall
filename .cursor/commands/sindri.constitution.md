# Create or amend the project constitution

The text the user wrote after the command is the input. It may be empty.

The constitution holds the principles that every specification, plan and change must respect.
It never repeats what `sindri.yaml` already says: stack, commands, paths and conventions.

1. Run `sindri context`. If it fails, show the error and stop.
2. If `.sindri/constitution.md` does not exist, run `sindri artifact constitution`. For a rule that
   only affects one module, use `sindri artifact constitution --module <name>`, which creates
   `.sindri/constitutions/<name>.md`.
3. Collect principles from the user input, the README and existing decisions in the repository.
   Ask for what you cannot infer. Never invent a principle or a legal requirement.
4. Write each principle so that a reviewer can answer yes or no: use MUST or SHOULD, and give the
   reason. Prefer five strong principles to fifteen vague ones.
5. When amending, change only what was requested and update the version: MAJOR if existing work may
   stop complying, MINOR for a new principle, PATCH for wording. Update the amendment date.
6. If a principle contradicts `sindri.yaml` or an existing specification, list the conflict. Do not
   resolve it silently.

Finish with: the version, what changed, conflicts found, and the next step (`/sindri.specify`).
