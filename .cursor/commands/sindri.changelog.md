# Manage the changelog

The text the user wrote after the command says what to do. Without it, run `sindri changelog show`.

- Record a change: `sindri changelog add <type> "<summary>" [--feature <id>]`. The type is `Added`,
  `Changed`, `Deprecated`, `Removed`, `Fixed` or `Security`. Write the summary for people who use the
  product, not for people who read the code.
- Write `CHANGELOG.md`: `sindri changelog compile`. If a file already exists without the Sindri
  markers, the command stops and explains how to add them. Ask the user before adding them.
- Close a version: `sindri changelog release <version>`. Confirm the version with the user first.

The history is in `.sindri/history/changelog.jsonl`. Never edit or reorder it. Correct a mistake with
a new entry.
