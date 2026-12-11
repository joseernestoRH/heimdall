# Deployment portability and OpenShift integration

**Status:** Architecture policy / design. No OpenShift or AWS deployment has been implemented.

## Governing principle

**Heimdall can monitor applications running on OpenShift without Heimdall running on OpenShift.** Deploy-time integrations must remain adapters at the edge, not dependencies of domain/application code.

The customer's current workload runs on OpenShift. We will treat it as an **integration target**, not the product's required runtime or default cloud.

## Packaging and runtime portability

- Produce an OCI-compatible Go container and a static React frontend.
- Follow container-friendly principles: environment-injected configuration, structured stdout logs, readiness/liveness endpoints, graceful SIGTERM handling, immutable builds, and no dependency on a vendor-specific API at runtime.
- Make the HTTP API and probe execution independent of Kubernetes/OpenShift operators, routes, service accounts, CRDs, or cluster SDKs.
- Maintain Docker Compose for development, AWS ECS Fargate as the initial hosted target, and an optional Kubernetes/OpenShift deployment adapter if real customer requirements justify it.
- Keep IaC / manifests under `infrastructure/aws/` and optional `infrastructure/kubernetes/` so changing packaging does not change domain/application modules.
- Portability is not a guarantee of zero deployment changes: IAM, secrets, networking, ingress, logging, costs and data adapters require environment-specific configuration and acceptance tests.

## Integration strategies for an OpenShift-hosted customer

1. **Externally reachable endpoints:** an authorized Heimdall instance in AWS can probe approved public/API-gateway endpoints using restricted egress and explicit allowlists. Avoid exposing internal services to the internet just for monitoring.
2. **Private endpoints:** prefer a separately deployed, least-privilege **probe agent** inside an approved network or cluster. It performs outbound connections to the services and sends results outbound to Heimdall over authenticated TLS. This agent is a **later milestone**, not part of the currently drafted MVP.
3. **Network connectivity:** a private VPN/private link or equivalent can be assessed with customer network and security teams, but do not assume connectivity from AWS to OpenShift or propose unmanaged firewall exceptions.

No access to customer infrastructure, cluster credentials, code, endpoints, or network topology is assumed. Conduct a security and operational review before integrating real targets.

## Persistence portability

DynamoDB remains the **first supported production persistence adapter** for AWS. DynamoDB Local is only for development/testing and must not be treated as a production NoSQL database. A non-AWS self-hosted deployment may need a **separate production-grade NoSQL adapter**, for example MongoDB, with its own consistency, indexing, TTL, transaction and integration-test design. Domain and application must not import DynamoDB types. An adapter cannot promise equivalent semantics unless verified by contract tests.

## Integration seams / ports

- `ProbeClient`: execute a customer-authorized health check; later support remote agents without rewriting the use case.
- `MonitorRepository`, `CheckRepository`, `IncidentRepository`: data abstractions; production adapter capabilities/consistency documented explicitly.
- `NotificationPort`: configurable alert delivery adapters.
- `IdentityProvider` or identity mapping at inbound authentication: avoid embedding OpenShift-specific identity or AWS Cognito assumptions.
- `TelemetryExporter`: OpenTelemetry output independent of vendor-specific backends.

## Compatibility and release gates

- Unit tests for domain/application and adapter contract tests.
- OCI image runs under a non-root UID with read-only filesystem where possible, clear resource limits, and termination semantics.
- Network test plan: DNS, TLS, proxy, internal name resolution, customer-authorized URL allowlists, DNS rebinding/redirect protections.
- Document data residency, retention, secrets and customer approval explicitly.
- A customer PoC is separate from the public GitHub repository and must not contain sensitive configuration.
