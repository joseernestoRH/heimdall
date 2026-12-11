# AWS deployment blueprint — target, not provisioned

## Recommended initial topology

```mermaid
flowchart TD
  USER[Browser] --> CF[CloudFront]
  CF --> S3[S3 static React assets]
  USER --> ALB[HTTPS Application Load Balancer]
  ALB --> ECS[ECS Fargate: Go API + single scheduler/worker instance]
  ECS --> DDB[(DynamoDB)]
  ECS --> CW[CloudWatch logs / metrics / alarms]
  GHA[GitHub Actions with AWS OIDC] --> ECR[Amazon ECR]
  ECR --> ECS
```

## Initial deployment decisions

- **Compute:** ECS Fargate to run Go API and bounded workers in a single task; start with one running scheduler instance until distributed coordination is ready.
- **Frontend:** build React static assets to an S3 bucket fronted by CloudFront; private bucket with Origin Access Control, cache policy and HTTPS.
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
