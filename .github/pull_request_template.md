## Summary

What changed, and why?

## Product / spec

Closes #<!-- issue number -->
Spec: `specs/.../spec.md`

## Acceptance criteria

- [ ] The documented happy path works.
- [ ] Error, edge and cancellation cases are handled.
- [ ] Security and operational constraints are satisfied.

## Architectural impact

- Domain/application stay independent of AWS SDKs, HTTP frameworks and orchestrator-specific APIs.
- New ports/adapters or changed contracts:
- ADR required? (link or N/A):
- DynamoDB key/access patterns and consistency impact (if any):

## Verification evidence

- Unit tests (actual command/result):
- Integration/contract tests (actual command/result):
- Race detector / lint / security checks (actual command/result):
- Manual validation (steps/results):
- Frontend screenshots (if UI changed):

## Risk / operational checklist

- [ ] No customer credentials, private endpoints or secrets committed.
- [ ] No unapproved network probes or unsafe outbound requests.
- [ ] Timeouts, retries, idempotency and error handling considered.
- [ ] Logs/metrics contain no sensitive data.
- [ ] Deployment/configuration changes documented.
- [ ] Rollback or compatibility impact documented.

## Reviewer notes

Known limitations, trade-offs and questions.
