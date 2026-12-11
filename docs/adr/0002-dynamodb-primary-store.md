# ADR-0002: Adopt Amazon DynamoDB for NoSQL persistence

- **Status:** Accepted for MVP design
- **Date:** 2026-12-10

## Context
The project requires durable monitor configuration, append-only check history, incident transitions and retriable alert events. The product is intended to run on AWS, and the owner requests a non-relational primary database.

## Decision
Use **Amazon DynamoDB** as the primary NoSQL store. Use **DynamoDB Local** for development. Define Go repository interfaces at the application boundary; implement all DynamoDB keys, SDK calls, conditional updates, transaction orchestration and serialization in the outbound persistence adapter.

Use access-pattern-first modeling (see [data model](../architecture/dynamodb-data-model.md)), paginated queries, TTL for check-result retention, conditional writes and atomic transactional outbox state where appropriate.

## Alternatives
- **MongoDB/DocumentDB:** familiar document model, flexible querying, but adds a different operating/cost profile and does not simplify the chosen AWS-native delivery target.
- **PostgreSQL:** strong relational transactions but conflicts with the agreed NoSQL-first requirement.

## Trade-offs
Limited ad hoc queries, careful GSI design, eventually consistent reads and asynchronous TTL expiration. Transaction and hot-partition constraints must be tested. A NoSQL schema is not a substitute for explicit incident consistency and idempotency.

## Revisit
If real query patterns, costs, data volume or analytical needs reveal material drawbacks, propose a new ADR; the hexagonal ports reduce persistence coupling.
