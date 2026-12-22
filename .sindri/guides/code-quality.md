# Code quality guide

The project configuration, the constitution and nearby code take priority over this guide.

## Before writing

- Find how the project solves the same problem today, and reuse it.
- Choose the simplest design that meets the requirement. Add an abstraction when it has a second
  real use, not before.

## While writing

- Each function does one thing at one level of abstraction. Names explain the intention.
- Dependencies follow the direction defined by the architecture. Business rules do not depend on
  transport, framework or storage details, unless the project decided otherwise.
- Handle errors where something useful can be done about them. Never swallow them. Add context and
  keep the original cause.
- Use the type system to make invalid states hard to represent.
- Put a timeout on every network call, and a limit on every list and retry.
- Close files, connections and subscriptions on every path.
- Comments explain why. Delete dead code and commented code.

## Security

- Validate external input on the server against an allowlist or a schema.
- Use parameterized queries. Never build SQL, shell commands, paths or templates from user input.
- Check authentication and ownership of the object on every access.
- Never write secrets, tokens or personal data in code, logs, errors or tests.
- Return generic errors to the client and keep the detail in the server log.
- Return explicit response objects instead of persistence entities.
- Check that a dependency exists, is maintained and is really needed.

## Before finishing

- Every acceptance criterion is met and has evidence.
- There are no unrelated changes, debug output or temporary files.
