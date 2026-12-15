# AWS cost assumptions (estimates only)

Assumes single-region `us-east-1` staging, low traffic.

| Component | Rough monthly (USD) | Notes |
| --- | --- | --- |
| ALB | ~16–25 | Always-on |
| NAT Gateway | ~32 + data | Dominant; consider VPC endpoints later |
| Fargate (2×0.5 vCPU/1GB) | ~30–50 | API + web |
| DynamoDB on-demand | variable | PITR storage extra |
| CloudWatch logs 30d | ~5–15 | Retention bounded |
| ECR | <5 | Immutable tags |

**Not a quote.** Review before apply. Budget alarms required in account.
