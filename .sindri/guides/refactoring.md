# Refactoring guide

Refactoring changes the structure and keeps the behavior. If the behavior must change, that is a
different change.

1. Check that the current tests pass. If they do not cover the code, add tests that record what it
   does today, including the odd cases.
2. Name the concrete problem: duplication, a mixed responsibility, a dependency in the wrong
   direction, or a name that misleads. "Cleaner" is not a reason.
3. Move in small steps, and run the tests after each one.
4. Keep public interfaces. If one must change, stop: it needs a specification.
5. Find every use before renaming or deleting, including configuration, reflection, templates and
   text references.
6. Do not mix it with format changes, updates or improvements that nobody asked for.

Stop when the named problem is solved. If a step makes the design worse, undo only that step.
