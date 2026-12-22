# Document an existing codebase

The text the user wrote after the command may be a directory, relative to the project root.

1. Run `sindri discover [directory]`. It writes `.sindri/discovery/index.json` (languages, files,
   imports, modules) and `graph.json` (dependencies). It is a static approximation: imports that
   could not be resolved are missing from the graph.
2. Read the statistics and the module level of the graph first. The files can be large, so search
   inside them instead of loading them completely.
3. Confirm in the source code everything you are going to state. Read the manifests, entry points,
   configuration, and representative files of each module.
4. Write in `.sindri/discovery/`:
   - `architecture.md`: style, layers, dependency rules, entry points, data stores, integrations and
     cross-cutting concerns. Include a Mermaid diagram when it helps.
   - `modules.md`: a table with path, responsibility, key files, and what it uses and is used by.
   - `bounded-contexts.md`: business areas, their terms and their boundaries. Skip it if the code
     has no recognizable business domain.
5. Cite the file behind each important statement. Separate facts from inferences, and say what you
   could not determine. Never copy secrets, credentials or personal data found in the code.
6. Compare the result with `sindri.yaml`. Propose missing profiles, modules, paths, commands or
   architecture rules, and apply them only if the user agrees. Then run `sindri configure`.

Finish with: the main findings, risks, open questions, and the next step (`/sindri.constitution`).
