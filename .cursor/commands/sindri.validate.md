# Validate the implementation

1. Run `sindri validate --dry-run` to see which commands will run, then `sindri validate`. It runs
   the build, lint, typecheck and test commands of the project, checks traceability and writes
   `validation.md`. Do not edit that file.
2. Run `sindri trace`. For each requirement, open its tests and confirm that they really prove it.
   A test that exists but does not check the requirement is a finding.
3. Go through the acceptance scenarios of `spec.md` and name the test, or the manual check, that
   covers each one.
4. If something fails, find the cause with `.sindri/guides/debugging.md`. If the defect is inside
   an approved requirement, use `/sindri.fix`. If it needs a new requirement or file, report it.
   Then validate again. A test that passes without asserting the acceptance criterion is a finding.
5. If a command is missing from `sindri.yaml`, propose it to the user. Do not work around it.

Finish with: the real result of each command, requirements without convincing evidence, checks the
user must do by hand, and the next step (`/sindri.review`).
