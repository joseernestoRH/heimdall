# Make a small change without a specification

The text the user wrote after the command describes the change. If it is empty, ask what must
change and what must stay the same.

Use this for a bug fix, a rename, a better test, a dependency update or an internal restructuring.
Stop and suggest `/sindri.specify` when the change adds business behavior, alters a public contract,
crosses module boundaries or needs an architecture decision.

1. Run `sindri context --file <affected file>` and read the code and its tests.
2. For a bug, find the cause and reproduce it, with a failing test when possible.
3. Show a short proposal: cause or reason, files to change, what will not change, and how it will be
   verified. Wait for the user to confirm it.
4. Apply it with `.sindri/guides/refactoring.md` and `.sindri/guides/code-quality.md`. If you
   discover that more files are needed, stop and ask.
5. Run `sindri run test` and the other checks the project defines, and read the results.
6. Review the difference with `.sindri/guides/review.md`.
7. If users notice the change, run `sindri changelog add <type> "<summary>"`.

Finish with: what changed, the real result of the checks and the remaining risks. Do not commit
unless the user asks for it.
