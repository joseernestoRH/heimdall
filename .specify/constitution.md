# Heimdall Engineering Constitution

**Version:** 0.1.0 (initial draft)

1. **Specifications before implementation.** Features start with user scenarios, acceptance criteria, and explicit out-of-scope decisions.
2. **Security by design.** HTTP(S) targets and webhook destinations are potentially hostile. Validate URLs and outbound connections, limit resource use, keep secrets out of logs, and document trust assumptions.
3. **Operational truthfulness.** Clearly distinguish implemented functionality, planned features, measured benchmarks, and aspirational goals.
4. **Modularity before distribution.** Favor small, testable modules and stable contracts over premature microservices.
5. **Deterministic verification.** Use automated unit tests, integration tests for persistence, race detection for concurrent Go code, and reproducible benchmarks.
6. **Explicit reliability semantics.** Define timeout, retries, backoff, deduplication, state transition thresholds, and shutdown behavior.
7. **Readable APIs and documentation.** Version APIs, document breaking changes, maintain ADRs, and provide English-language project instructions.
8. **Small reviewable changes.** Use feature branches, pull requests, CI checks, and release notes. Don't bypass checks solely to publish a demo.

## Review process
When a feature conflicts with these principles, document the decision in an ADR and describe the trade-offs in its pull request.

This is a project-specific constitution draft, not a claim that the GitHub Spec-Kit tooling has been installed.
