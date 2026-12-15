# AWS deployment blueprint — target, not provisioned

## Recommended initial topology

```mermaid
flowchart TD
  USER[Browser] --> CF[CloudFront]
  CF --> ALB[HTTPS Application Load Balancer]
  ALB --> WEB[ECS Fargate: Next.js console]
  ALB --> API[ECS Fargate: Go API + single scheduler/worker instance]
  WEB --> API
  API --> DDB[(DynamoDB)]
  API --> CW[CloudWatch logs / metrics / alarms]
  GHA[GitHub Actions with AWS OIDC] --> ECR[Amazon ECR]
  ECR --> WEB
  ECR --> API
```

## Initial deployment decisions

- **Compute:** ECS Fargate to run Go API and bounded workers in a single task; start with one running scheduler instance until distributed coordination is ready.
- **Frontend:** Next.js App Router console on a Node-compatible runtime (same ECS/ALB plane or a sibling task). Not a static S3 export — the app includes a same-origin `/api/v1` proxy and Server Actions. CloudFront may still front the ALB. Exact topology is T010.
- **Data:** DynamoDB with provisioned permissions via task IAM role; DynamoDB Local remains a development-only adapter target.
- **Network:** public ALB + private Fargate tasks where practical; TLS certificates via ACM; outbound egress rules are security-critical because the product probes external URLs.
- **Artifacts:** Amazon ECR; GitHub Actions assumes AWS roles with OIDC (short-lived credentials), not stored AWS access keys.
- **Observability:** structured JSON logs and service metrics in CloudWatch; alarms for task health, errors, and excessive DynamoDB usage.
- **Secrets:** AWS Secrets Manager/SSM Parameter Store for application secrets; IAM roles for native AWS access.
- **Infrastructure:** Terraform planned, with reviewed plans and cost estimates before apply.
- **Later:** separate workers, SQS queue, multi-AZ/replicas, DynamoDB conditional scheduler leases, route-based rate limiting and broader observability.

## Deployment gates

1. SSRF threat model and network restrictions reviewed, including redirection, DNS rebinding, private/link-local/metadata addresses and webhook endpoints.
2. Authentication/authorization, per-owner monitor quotas and audit events implemented before multi-user public access.
3. DynamoDB access patterns load tested; idempotent incident/outbox writes and scheduler recovery verified.
4. CI lint/tests, Go race detector, image scanning, IaC validation and least-privilege policies passing.
5. Budget alarms, capacity limits, DynamoDB TTL retention, logs retention and rollback steps approved.

**Cost note:** AWS services including ALB, NAT Gateway, Fargate, CloudFront and DynamoDB can incur charges. Design includes no promise of free-tier operation. No resources or AWS permissions have been created by this repository change.
