# T010 — protected Terraform plan only

PR and push checks run `fmt`, backend-free initialization, validation and
offline summary tests. They cannot assume the plan role. The separate
`terraform-plan.yml` workflow is manual and has no apply step. Do not
dispatch until the following prerequisites are independently approved.
Neither AWS nor GitHub settings are provisioned by this workflow.

## Trust and approvals

1. Protect `main` and require reviewed changes to workflows, scripts, the
   provider lock file and IaC. Pre-create the `terraform-plan` GitHub
   Environment. Require independent reviewers, prevent self-review, disable
   administrator bypass, and select **protected branches only**. Protect only
   trusted release branches. Never store the plan settings at repository scope.
2. Dispatch from protected `main` only, `confirm=plan-only`. A separate job
   without OIDC permission checks the Environment via the GitHub API. Missing
   settings, unreadable rules or an unprotected branch must stop the run.
   Review the exact SHA before approving the Environment deployment. Reject
   any other workflow attempting to use it. An Environment subject does not
   itself restrict the branch or the workflow.
3. Require the GitHub OIDC provider in the intended AWS account, audience
   `sts.amazonaws.com`, and this **exact** subject, without repository,
   branch or environment wildcards. Replace only the account placeholder.
   If using customized GitHub subjects, stop and review the exact trust first.

```json
{
  "Version": "2012-10-17",
  "Statement": [{
    "Effect": "Allow",
    "Principal": {"Federated": "arn:aws:iam::<ACCOUNT_ID>:oidc-provider/token.actions.githubusercontent.com"},
    "Action": "sts:AssumeRoleWithWebIdentity",
    "Condition": {"StringEquals": {
      "token.actions.githubusercontent.com:aud": "sts.amazonaws.com",
      "token.actions.githubusercontent.com:sub": "repo:joseernestoRH/heimdall:environment:terraform-plan"
    }}
  }]
}
```

## Environment inputs

- Variable `AWS_REGION`: approved target region; also sets `TF_VAR_aws_region`.
- Secret `AWS_PLAN_ROLE_ARN`: dedicated short-lived plan role, never the
  application, migration or deployment role. No long-lived AWS keys.
- Secret `TF_BACKEND_CONFIG`: JSON object with exactly four nonempty strings:
  `bucket`, `key` (existing staging state object), `region` (bucket region),
  `dynamodb_table` (existing lock table, string partition key `LockID`).
  Use a private versioned encrypted bucket. No credentials, endpoints or
  arbitrary HCL. Check that the expected state exists before approval.
  The runner adds a temporary S3 backend with encryption enabled; no local
  fallback, bootstrapping, workspace creation or state migration.
- Secret `TF_PLAN_VARS_JSON`: required JSON object of approved input values.
  All [root variables](../../infrastructure/aws/terraform/variables.tf) have
  defaults; `{}` is a defaults-only preview. For a meaningful staging review
  set `project`, `environment`, `vpc_cidr`, restrictive `alb_ingress_cidrs`,
  `acm_certificate_arn`, immutable `image_tag`, `oidc_issuer`, `oidc_jwks_uri`,
  `oidc_audience`, `oidc_client_id`, `owner_monitor_quota`, `alarm_actions`
  and review capacity, retention, deletion protection and migration defaults.
  Do not include `aws_region`, `memberships`, credentials or secret values.
  Defaults include placeholders and are not a release configuration.

## Plan role permissions and evidence

Scope `s3:ListBucket` to the state prefixes, `s3:GetObject` to the state key,
and KMS decrypt, if needed, to its key via S3. Permit DynamoDB
`DescribeTable`, `GetItem`, `PutItem`, `DeleteItem` only for backend locking
on the existing lock table (restrict item access to this state’s lock and
checksum keys). Do not allow state writes, role passing, role chaining, secret
value retrieval, policy changes or infrastructure mutation. Provide only
the reads needed for provider refresh: STS caller identity, EC2 availability
zones/network descriptions, and scoped Describe/List/Get metadata for ECS,
Cloud Map, ELB, ECR, IAM roles/policies, DynamoDB, Secrets Manager metadata,
CloudWatch and Logs. Validate those reads against the reviewed state; stop on
missing access rather than granting administrator permissions.

Terraform 1.6.6 streams JSON UI events directly to `plan-summary.jq`.
Only SHA and integer add/change/remove counts leave the runner. No saved
plan, full JSON, raw diagnostics, state or variables in logs or artifacts.
The `terraform-plan-<sha>` artifact contains only `plan-summary.json` for
seven days. A missing or ambiguous summary fails the job. Review counts
alongside the source diff; counts alone do not authorize deployment.
For failures, investigate in an approved restricted workspace, never by
publishing raw output. No staging or release acceptance follows from this job.
