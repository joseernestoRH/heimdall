# Heimdall

**The guardian that never sleeps.**

> **Status: Planning / specification.** Heimdall is not yet a runnable monitoring service. The contracts and diagrams below describe planned functionality, not deployed features.

Heimdall is an open-source monitoring and observability platform named after the guardian of the Bifröst in Norse mythology. Its first release will check HTTP(S) endpoints, track latency and availability, detect incidents, and deliver webhook notifications.

## Architectural decisions

- **Hexagonal architecture (Ports & Adapters)**: domain logic and use cases stay independent of HTTP, AWS SDKs, and persistence technology.
- **NoSQL**: Amazon DynamoDB is the primary durable datastore, with DynamoDB Local for development and integration tests.
- **AWS deployment target**: containerized Go application on Amazon ECS Fargate, images in Amazon ECR, frontend on S3/CloudFront, CloudWatch for logs/metrics, with infrastructure described as code.
- **Modular monolith first**: the Go API, scheduler and workers may start in one deployable; hexagonal architecture does not require microservices.

## Planned MVP

- Register, update, pause and remove HTTP(S) monitors.
- Run bounded-concurrency scheduled probes with timeouts and SSRF defenses.
- Save check history, calculate uptime and show latency trends.
- Detect incidents on consecutive failures/recoveries.
- Send durable, deduplicated webhook alerts with retries.
- Display history and incidents in a React/TypeScript dashboard.

## Planned technology stack

| Layer | Technology |
| --- | --- |
| Core | Go, domain entities and application use cases |
| Inbound adapters | HTTP/REST API, internal scheduler |
| Outbound adapters | AWS SDK for Go v2 (DynamoDB), HTTP probe, webhook sender |
| Data store | Amazon DynamoDB / DynamoDB Local |
| Web | React + TypeScript |
| Local development | Docker Compose + DynamoDB Local |
| AWS deployment | ECS Fargate, ECR, ALB, S3, CloudFront, IAM, CloudWatch |
| CI/CD | GitHub Actions; AWS OIDC role assumption (planned) |
| Later | Distributed agents, SQS, Redis, Prometheus, WebSockets |

## Documentation

- [Product vision](docs/product/vision.md)
- [Monitoring specification](specs/001-http-monitoring/spec.md)
- [Hexagonal architecture](docs/architecture/overview.md)
- [DynamoDB access patterns](docs/architecture/dynamodb-data-model.md)
- [AWS deployment blueprint](docs/architecture/aws-deployment.md)
- [ADR-0001: modular monolith](docs/adr/0001-modular-monolith.md)
- [ADR-0002: DynamoDB](docs/adr/0002-dynamodb-primary-store.md)
- [ADR-0003: AWS ECS Fargate](docs/adr/0003-aws-deployment.md)
- [Draft OpenAPI specification](docs/api/openapi.yaml)
- [Engineering constitution](.specify/constitution.md)
- [Roadmap](docs/roadmap.md)
- [Contributing](CONTRIBUTING.md)

## Security

Untrusted monitor URLs and webhook destinations create SSRF risks. Hosted operation **must not** become an unrestricted URL-fetch proxy. Restrict egress, DNS/IP resolution, redirects, timeouts, payload sizes, and per-account usage before exposure.

No AWS account, infrastructure, or application has been provisioned by this documentation PR. No application tests have run yet.

## License

[Apache 2.0](LICENSE).

Maintained by [José Rodríguez](https://github.com/joseernestoRH).
