# ADR-0008: ECS topology for Go API and Next.js console

- **Status:** Accepted (T010)
- **Date:** 2026-12-15

## Context
ADR-0003/0004 require a Node runtime for the App Router console (proxy + Server Actions). Exact sibling vs shared-task layout was deferred to T010.

## Decision
1. **Two ECS Fargate services** behind one ALB:
   - `heimdall-api`: Go API + **single** scheduler/worker (`desiredCount = 1`, deployment circuit to avoid overlapping schedulers).
   - `heimdall-web`: Next.js standalone Node server; proxies `/api/v1/*` to the API service over the private network.
2. Optional CloudFront in front of the ALB for TLS edge / static asset caching — **not** an S3-only static export of Next.js.
3. Private tasks, controlled egress; NAT or VPC endpoints documented with cost notes.
4. Scheduler fencing: ECS count=1 + `minimumHealthyPercent=0` / `maximumPercent=100` for API service rolling replace, plus optional DynamoDB lease for hard fencing tests.

## Alternatives
| Option | Trade-off |
| --- | --- |
| Single task (API+Node) | Simpler; couples scale and failure domains |
| App Runner | Less control over networking/IAM |
| EC2 | Potentially cheaper at sustained load; more ops |

## Consequences
Frontend scales independently of the singleton scheduler. Terraform encodes this; apply remains unauthorized until José approves.
