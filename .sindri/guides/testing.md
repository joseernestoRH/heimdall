# Testing guide

Use the framework, structure and naming that the project already has.

## What to test

- Each acceptance criterion and each functional requirement has at least one test.
- Cover the normal case, the limits, the invalid input and the failure of each dependency.
- A bug fix starts with a test that fails because of the bug.
- Test observable behavior. A refactor that keeps the behavior should not break tests.

## Levels

- **Unit**: business rules. Fast and without network, disk or clock.
- **Integration**: real boundaries such as the database, messages or HTTP.
- **End to end**: a few critical journeys.

Choose the lowest level that can really prove the requirement.

## How

- One reason to fail per test: arrange, act, assert. The name says the case and the expected result.
- Tests do not depend on each other, on the order or on the real date. Control time and randomness.
- Replace only external boundaries with doubles. Do not mock the code under test.
- Use fictitious data. Never use production data or credentials.
- Do not wait a fixed time; wait for a condition with a limit.

## With TDD

1. Write one test and see it fail for the expected reason.
2. Write the minimum code to pass it.
3. Improve the design with the tests passing.

Never weaken an assertion, skip a test or edit a snapshot only to get a green result. If the test is
wrong, explain why before changing it.
