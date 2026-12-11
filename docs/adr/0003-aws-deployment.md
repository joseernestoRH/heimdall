# ADR-0003: Target AWS for the first hosted deployment

- **Status:** Accepted as deployment target; not implemented
- **Date:** 2026-12-10

## Context
Heimdall is an open-source Go/React monitoring system whose first hosted environment should be on AWS. The MVP is a containerized, single-scheduler application, not a serverless batch pipeline.

## Decision
Deploy the Go API/scheduler initially on **Amazon ECS with AWS Fargate**, using **Amazon ECR** for images and an **Application Load Balancer** for HTTPS ingress. Publish the React static frontend through **S3 and CloudFront**. Use **DynamoDB** for state, **CloudWatch** for logs/metrics and **IAM roles** for authorization. Use **GitHub Actions with OIDC** for delivery and **Terraform** as infrastructure as code, subject to review.

Start with **one scheduler task**; scaling requires SQS or another durable dispatch mechanism with scheduler leases, retries and deduplication.

## Consequences
AWS-native IAM and managed runtime reduce infrastructure administration, while ALB, networking, containers and DynamoDB incur ongoing costs. A working deployment requires account access, domain/TLS choices, budget alerts, application security and operations tests.

## Revisit
Measured traffic or costs may favor App Runner, Lambda or alternative compute. Adopt only with a new ADR and a documented scheduler design.

See [AWS blueprint](../architecture/aws-deployment.md).
