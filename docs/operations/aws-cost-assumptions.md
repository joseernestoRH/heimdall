# AWS cost assumptions

These are **estimates**, not a quote and not a bill. They describe the staging-shaped stack in `infrastructure/aws/terraform/` for one region (`us-east-1`), about 730 hours in a month, and low request volume. Check the AWS pricing pages before any apply. This repository does not create resources and does not promise free-tier operation.

| Component | What the stack creates | Rough monthly estimate (USD) |
| --- | --- | --- |
| Application Load Balancer | One ALB | **Estimate** $22 base plus a few dollars of LCU at low traffic, about $25–40 |
| NAT Gateway | One NAT (single AZ) plus data processing | **Estimate** $32 plus about $0.045 per GB. Probe and webhook egress is the variable part |
| Fargate API | 0.25 vCPU, 0.5 GB, desired count fixed at 1 | **Estimate** about $9 |
| Fargate console | 0.5 vCPU, 1 GB, desired count 1 | **Estimate** about $18 |
| DynamoDB | Four on-demand tables, GSIs, point-in-time recovery | **Estimate** $5–30 while tables stay small. Check history (`heimdall-checks`) grows with monitors × interval × retention and is the cost driver. PITR adds storage cost on top of table size |
| CloudWatch Logs | 30-day retention on the API and console log groups | **Estimate** $5–20 at low volume |
| Container Insights | Enabled on the cluster so the running-task alarm has a metric | **Estimate** a few dollars at this size |
| ECR | Two repositories, scan on push | **Estimate** under $5 |
| S3 and DynamoDB gateway endpoints | Used for image layers and DynamoDB | **Estimate** $0 hourly charge |

**Estimate** for this pilot, excluding probe bandwidth and check-history growth: about **$90–150 per month**.

Not in this stack, and not in that range:

- A second NAT gateway (about another $32 plus data).
- Interface VPC endpoints (often cited around $7 per endpoint per AZ, plus data). The design uses one NAT instead.
- CloudFront, WAF, Route 53, and data transfer out to the internet.
- A budget alarm. Create one in the account before apply. This stack does not create it.

Alarm actions are empty by default, so the CloudWatch alarms do not page anyone until `alarm_actions` is set.
