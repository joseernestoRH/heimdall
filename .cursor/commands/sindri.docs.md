# Create or update the technical documentation

The text the user wrote after the command may name a module or a document. If it is empty, update
only the documentation affected by the current change.

1. Run `sindri context`. Documentation lives in `paths.docs` of the module, or of the project.
2. Get the changed files with git. Changes that only touch tests do not need documentation.
3. Update what applies, following the format already used in the project:
   - **API contract**: for HTTP APIs, `openapi.yaml`, unless the project generates it. Read routes,
     input and output types, status codes and authentication from the code. Keep existing
     descriptions and examples.
   - **Architecture**: `architecture.md`, when components, boundaries or integrations change.
   - **Data**: `data-structures.md`, when entities, relations or persistent rules change.
   - **README**: when installation, configuration or usage changes.
4. Make small edits. Do not rewrite sections that are still correct, or delete text written by people.
5. Document only what the code does today. Mark what you could not verify. Use fictitious data in
   examples, never real credentials, internal addresses or personal data.
6. Validate the format with the tools the project already has.

Finish with: the documents changed and why, and what needs a person to confirm it.
