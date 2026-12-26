# Start a request with the adaptive fast track

The text after the command is the request. If it is empty, ask for it. Do not change code yet.

1. Run `sindri context`. After the affected files are known, run `sindri context --bundle --path <file>`
   and use that bundle. If it says the mandatory rules do not fit, narrow the scope. Do not guess risks.
2. Write a JSON assessment with `schema_version` 1. State every field you can support with
   repository evidence. Use `unknown` when you cannot. A sentence alone is not evidence.
   Paths are relative to the project. Save it as `assessment.json` in the project root only for
   the duration of this step, or pass it on standard input.
3. Run `sindri start --input assessment.json`. The user may also pass `--strategy` or `--workflow`.
   Show the strategy, the preset, the ordered stages, the gates, the reasons, the scope and the
   required controls. Nothing has been executed. `sindri preset list` shows the available presets.
4. If clarification is required, ask one focused question at a time. Do not implement.
5. If the strategy is Factory or SDD, wait until the user explicitly approves the stages and the
   preset in this chat. Only then run `sindri workflow approve`. That creates or reuses one feature.
   Continue with the existing commands of the next stage. Do not create a second feature.
   `sindri workflow advance` creates the next missing template once. Resume with
   `sindri start --resume` and do not duplicate artifacts.
6. If the strategy is SDD and the user prefers the manual path, `/sindri.specify` is still valid.
   After that feature exists, run `sindri workflow link --feature <id>`.
7. If the strategy is ODD:
   - Propose the objective, the acceptance criteria and the files that may change.
   - Record them with `sindri workflow scope`.
   - Wait until the user explicitly approves the scope in this chat. Only then run
     `sindri workflow approve`.
   - Run `sindri workflow authorize` before editing. Change only the approved files.
   - Run `sindri workflow validate` and read the real exit status. Never say a check passed
     if it was not run.
   - Review with `.sindri/guides/review.md`. Record `sindri workflow review --status APPROVED`
     only when the review is approved.
   - Run `sindri workflow deliver`. Do not commit, push or merge unless the user asks.
8. If `sindri workflow authorize`, `validate` or `check` says the workflow is paused, stop.
   Show the reasons. Keep the existing changes. Ask whether to escalate to SDD. Only after an
   explicit yes, run `sindri workflow escalate`. The new SDD feature still needs its own approval.
9. To continue later, run `sindri start --resume` or `sindri workflow resume`.

Finish with the workflow id, the strategy, what was approved, the real result of the checks and
the next step.
