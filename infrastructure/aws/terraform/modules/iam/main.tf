data "aws_caller_identity" "current" {}

locals {
  # Memberships stay off this list: the API task may read grants, not write them.
  table_arns = [
    var.monitors_table_arn,
    var.checks_table_arn,
    var.incidents_table_arn,
    var.alert_events_table_arn,
  ]
  index_arns = [for arn in local.table_arns : "${arn}/index/*"]
}

data "aws_iam_policy_document" "ecs_tasks_assume" {
  statement {
    effect  = "Allow"
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }

    # SourceAccount only. ArnLike on aws:SourceArn is omitted: the ECS tasks
    # service does not reliably pass that key on AssumeRole, and a missing key
    # would deny every task launch.
    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [data.aws_caller_identity.current.account_id]
    }
  }
}

resource "aws_iam_role" "api_execution" {
  name               = "${var.project}-${var.environment}-api-execution"
  assume_role_policy = data.aws_iam_policy_document.ecs_tasks_assume.json
}

resource "aws_iam_role" "web_execution" {
  name               = "${var.project}-${var.environment}-web-execution"
  assume_role_policy = data.aws_iam_policy_document.ecs_tasks_assume.json
}

resource "aws_iam_role" "api_task" {
  name               = "${var.project}-${var.environment}-api-task"
  assume_role_policy = data.aws_iam_policy_document.ecs_tasks_assume.json
}

# Console task role has no AWS permissions. Session material is injected by
# the execution role into the task definition, not fetched by the process.
resource "aws_iam_role" "web_task" {
  name               = "${var.project}-${var.environment}-web-task"
  assume_role_policy = data.aws_iam_policy_document.ecs_tasks_assume.json
}

data "aws_iam_policy_document" "api_execution" {
  statement {
    sid    = "EcrAuth"
    effect = "Allow"
    # GetAuthorizationToken does not support a resource ARN.
    actions   = ["ecr:GetAuthorizationToken"]
    resources = ["*"]
  }

  statement {
    sid    = "EcrPull"
    effect = "Allow"
    actions = [
      "ecr:BatchCheckLayerAvailability",
      "ecr:GetDownloadUrlForLayer",
      "ecr:BatchGetImage",
    ]
    resources = [var.api_repository_arn]
  }

  statement {
    sid    = "Logs"
    effect = "Allow"
    actions = [
      "logs:CreateLogStream",
      "logs:PutLogEvents",
    ]
    resources = [
      var.api_log_group_arn,
      "${var.api_log_group_arn}:*",
    ]
  }

  statement {
    sid       = "WebhookSecret"
    effect    = "Allow"
    actions   = ["secretsmanager:GetSecretValue"]
    resources = [var.webhook_secret_arn]
  }
}

data "aws_iam_policy_document" "web_execution" {
  statement {
    sid       = "EcrAuth"
    effect    = "Allow"
    actions   = ["ecr:GetAuthorizationToken"]
    resources = ["*"]
  }

  statement {
    sid    = "EcrPull"
    effect = "Allow"
    actions = [
      "ecr:BatchCheckLayerAvailability",
      "ecr:GetDownloadUrlForLayer",
      "ecr:BatchGetImage",
    ]
    resources = [var.web_repository_arn]
  }

  statement {
    sid    = "Logs"
    effect = "Allow"
    actions = [
      "logs:CreateLogStream",
      "logs:PutLogEvents",
    ]
    resources = [
      var.web_log_group_arn,
      "${var.web_log_group_arn}:*",
    ]
  }

  statement {
    sid    = "ConsoleSecrets"
    effect = "Allow"
    actions = [
      "secretsmanager:GetSecretValue",
    ]
    resources = [
      var.session_secret_arn,
      var.oidc_client_secret_arn,
    ]
  }
}

data "aws_iam_policy_document" "api_task" {
  statement {
    sid    = "TableData"
    effect = "Allow"
    actions = [
      "dynamodb:GetItem",
      "dynamodb:PutItem",
      "dynamodb:UpdateItem",
      "dynamodb:DeleteItem",
      "dynamodb:Query",
      "dynamodb:BatchGetItem",
      "dynamodb:TransactGetItems",
      "dynamodb:TransactWriteItems",
      "dynamodb:ConditionCheckItem",
      "dynamodb:DescribeTable",
    ]
    resources = concat(local.table_arns, local.index_arns)
  }

  # The API may read/condition-check migration evidence but cannot attest
  # completion. Only the separately authorized offline jobs write these keys.
  statement {
    sid       = "ProtectMigrationEvidence"
    effect    = "Deny"
    actions   = ["dynamodb:PutItem", "dynamodb:UpdateItem", "dynamodb:DeleteItem"]
    resources = [var.monitors_table_arn, var.incidents_table_arn]
    condition {
      test     = "ForAnyValue:StringLike"
      variable = "dynamodb:LeadingKeys"
      values   = ["MIGRATION#*"]
    }
  }

  # Normal reservations use conditional UpdateItem, never PutItem/DeleteItem.
  statement {
    sid       = "ProtectQuotaProvisioning"
    effect    = "Deny"
    actions   = ["dynamodb:PutItem", "dynamodb:DeleteItem"]
    resources = [var.monitors_table_arn]
    condition {
      test     = "ForAnyValue:StringLike"
      variable = "dynamodb:LeadingKeys"
      values   = ["QUOTA#*", "QUOTA-OWNER#*"]
    }
  }

  # Owner grants are read on each authenticated request. Writes stay outside the API task.
  statement {
    sid    = "MembershipRead"
    effect = "Allow"
    actions = [
      "dynamodb:DescribeTable",
      "dynamodb:GetItem",
      "dynamodb:Query",
    ]
    resources = [var.memberships_table_arn]
  }

  # Reconcile and the owner-attribute migration scan monitors and incidents only.
  statement {
    sid    = "BoundedScans"
    effect = "Allow"
    actions = [
      "dynamodb:Scan",
    ]
    resources = [
      var.monitors_table_arn,
      var.incidents_table_arn,
    ]
  }
}

resource "aws_iam_role_policy" "api_execution" {
  name   = "api-execution"
  role   = aws_iam_role.api_execution.id
  policy = data.aws_iam_policy_document.api_execution.json
}

resource "aws_iam_role_policy" "web_execution" {
  name   = "web-execution"
  role   = aws_iam_role.web_execution.id
  policy = data.aws_iam_policy_document.web_execution.json
}

resource "aws_iam_role_policy" "api_task" {
  name   = "api-dynamodb"
  role   = aws_iam_role.api_task.id
  policy = data.aws_iam_policy_document.api_task.json
}
