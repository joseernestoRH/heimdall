# ADR-0001: Begin with a modular monolith

- **Status:** Accepted for initial MVP
- **Date:** 2026-12-10
- **Updated:** 2026-12-10

## Context
Heimdall should demonstrate production-oriented engineering while avoiding premature distributed-service complexity. The codebase must remain testable and adaptable to NoSQL and AWS.

## Decision
Start with one Go deployable for REST, scheduling, health checks and incident processing, **organized using hexagonal architecture**: pure domain and application use cases, inbound adapters, outbound ports and infrastructure adapters. Use React/TypeScript for the frontend and Amazon DynamoDB for persistence (via an outbound adapter). The deployment target is AWS ECS Fargate.

A modular monolith is a **deployment topology**, not an alternative to Ports & Adapters. No domain logic may directly depend on AWS SDK, DynamoDB schema, or HTTP frameworks.

## Consequences
**Benefits:** focused development, unit-testable use cases, explicit contracts, and a path to AWS without splitting into services.
**Trade-offs:** API and scheduler share capacity and failures; limit initial scheduler to a single running instance to avoid duplicate work.

## Revisit when
Distributed monitoring or multiple schedulers are required, or measured capacity justifies separating workers. Introduce coordination and delivery semantics before horizontal scaling.

Related: [ADR-0002: DynamoDB](0002-dynamodb-primary-store.md), [ADR-0003: AWS](0003-aws-deployment.md).
