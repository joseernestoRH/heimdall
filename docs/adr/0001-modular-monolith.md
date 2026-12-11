# ADR-0001: Begin with a modular monolith

- **Status:** Accepted for initial MVP
- **Date:** 2026-12-10

## Context
Heimdall aims to demonstrate concurrent monitoring and operational rigor without incurring the deployment and consistency cost of premature microservices.

## Decision
Use a single Go deployable for REST, scheduling, checks, and incident processing, with independently testable internal modules. Use PostgreSQL for durable state and a React/TypeScript frontend. Add Redis, streaming, separate agents, and WebSockets only when validated requirements justify them.

## Consequences
**Benefits:** simpler local setup, integration testing, transactional incident state changes, lower hosting costs.

**Trade-offs:** scheduler and API initially scale together; one deployable shares failure domains; later agent extraction requires clear module contracts.

## Revisit when
Multi-region monitoring or multiple cooperating scheduler instances become actual requirements, or measured throughput exceeds safe single-node operation.
