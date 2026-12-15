# Heimdall — Product Vision

## Purpose
Heimdall is an open-source monitoring and observability platform that helps teams discover HTTP service outages and degraded performance early.

**Tagline:** The guardian that never sleeps.

## Primary users
- Individual developers managing services.
- Small engineering teams with API availability responsibilities.
- Platform engineers who want lightweight, cloud-ready uptime monitoring.

## MVP outcome
An operator configures an HTTP(S) monitor, sees its recent checks and latency, and receives a webhook when incident thresholds are crossed.

## In scope
1. Create, list, update, pause and delete monitors.
2. Run scheduled HTTP checks with bounded workers, deadline and failure categorization.
3. Persist monitors, checks, incidents and notification events through NoSQL repository adapters.
4. Render dashboard status, history, uptime and latency.
5. Open/resolve incidents using consecutive failure/recovery thresholds.
6. Deliver asynchronous webhook events with retries and deduplication.
7. Run locally with DynamoDB Local and plan a secure hosted AWS deployment.

## Explicit engineering direction
Hexagonal architecture separates domain/application from HTTP, DynamoDB and AWS. Amazon DynamoDB is the primary NoSQL database. AWS ECS Fargate (Go API + Next.js console) behind an ALB/CloudFront is the target hosting stack, not yet deployed.

## Out of scope for MVP
Multi-region agents, tracing/log ingestion, subscription billing, SSO, Kubernetes, multi-scheduler high availability, ML anomaly detection and public status pages.

## Success criteria (targets to verify)
- The single-instance local MVP can monitor at least 20 test endpoints.
- A failed monitor updates after its next scheduled check.
- An incident transition records one durable event per transition despite repeated processing.
- Restart does not permanently lose persisted monitor definitions.
- CI validates domain/application tests and DynamoDB Local persistence tests.

## Naming
Heimdall is named after the guardian of Bifröst in Norse mythology. The codebase uses clear English module responsibilities even if marketing themes are mythological.
