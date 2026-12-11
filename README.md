# Heimdall

**The guardian that never sleeps.**

> **Status: Planning / specification.** Heimdall is not yet a runnable monitoring service. The API contract, architecture and milestones below are design artifacts, not implemented features.

Heimdall is a planned open-source, cloud-native monitoring and observability platform inspired by the vigilant guardian of the Bifröst in Norse mythology. Its initial purpose is simple: continuously check HTTP(S) services, capture meaningful health signals, detect incidents and notify operators.

## What we're building

- Configurable HTTP(S) availability checks with bounded concurrency.
- Response time history, uptime statistics and incident tracking.
- A React + TypeScript dashboard for monitoring and incident review.
- Webhook notifications on state transitions.
- Self-hostable local development and reproducible automated tests.

These are **MVP goals**, not current functionality.

## Proposed stack

| Area | Technology |
| --- | --- |
| Backend | Go (modular HTTP API, scheduler and worker pool) |
| Frontend | React, TypeScript |
| Database | PostgreSQL |
| Containers | Docker Compose |
| Testing | Go tests, React/TypeScript tests, PostgreSQL integration tests |
| Delivery | GitHub Actions (planned) |
| Later extensions | Redis, Prometheus, WebSockets, distributed agents |

We will start with a modular monolith and introduce distributed infrastructure only when justified by measured needs.

## Documentation

- [Product vision](docs/product/vision.md)
- [MVP specification and acceptance criteria](specs/001-http-monitoring/spec.md)
- [Architecture overview](docs/architecture/overview.md)
- [ADR-0001: modular monolith](docs/adr/0001-modular-monolith.md)
- [Draft API contract](docs/api/openapi.yaml)
- [Engineering constitution](.specify/constitution.md)
- [Roadmap](docs/roadmap.md)
- [Contribution guide](CONTRIBUTING.md)

## Current milestone

**Sprint 0 — Foundation:** finalize threat model, API contract, schema and initial buildable Go/React skeleton. Track progress in [the roadmap](docs/roadmap.md).

## Security note

Checking arbitrary URLs introduces server-side request forgery (SSRF) risks. Heimdall must not be publicly exposed as an unrestricted URL-fetch service. Outbound destination restrictions, DNS/IP validation, redirect handling, network egress controls and webhook policies are required before hosted deployment.

## License

[Apache License 2.0](LICENSE).

---

Created and maintained by [José Rodríguez](https://github.com/joseernestoRH).
