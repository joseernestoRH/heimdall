# ADR-0003: Target AWS for the first hosted deployment

- **Status:** Accepted; IaC authored in T010 (not applied without José approval)
- **Date:** 2026-12-10 (updated 2026-12-15)

## Context
Heimdall is an open-source Go/React monitoring system whose first hosted environment should be on AWS. The MVP is a containerized, single-scheduler application, not a serverless batch pipeline.

## Decision
Deploy the Go API/scheduler initially on **Amazon ECS with AWS Fargate**, using **Amazon ECR** for images and an **Application Load Balancer** for HTTPS ingress. Host the **Next.js App Router** console on a **Node-compatible runtime** in the same ECS/ALB plane (sibling task or shared service mesh) — not a static S3 export, because the console includes a same-origin `/api/v1` proxy and Server Actions (see [ADR-0004](0004-console-read-models.md)). CloudFront may still front the ALB. Use **DynamoDB** for state, **CloudWatch** for logs/metrics and **IAM roles** for authorization. Use **GitHub Actions with OIDC** for delivery and **Terraform** as infrastructure as code, subject to review.

Start with **one scheduler task**; scaling requires SQS or another durable dispatch mechanism with scheduler leases, retries and deduplication. Exact console hosting topology is decided in T010.

## Consequences
AWS-native IAM and managed runtime reduce infrastructure administration, while ALB, networking, containers and DynamoDB incur ongoing costs. A working deployment requires account access, domain/TLS choices, budget alerts, application security and operations tests. The console is no longer a pure static asset bundle; T010 must budget a Node runtime and keep Go as the only business-logic layer.

## Revisit
Measured traffic or costs may favor App Runner, Lambda or alternative compute. Adopt only with a new ADR and a documented scheduler design.

See [AWS blueprint](../architecture/aws-deployment.md).
