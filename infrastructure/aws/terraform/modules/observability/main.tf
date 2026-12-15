data "aws_region" "current" {}

locals {
  api_log_group     = "/ecs/${var.project}-${var.environment}-api"
  web_log_group     = "/ecs/${var.project}-${var.environment}-web"
  create_alb_alarms = var.manage_alarms && var.load_balancer_arn_suffix != "" && var.web_target_group_arn_suffix != ""
  create_ecs_alarms = var.manage_alarms && var.cluster_name != "" && var.api_service_name != ""
  create_web_alarms = var.manage_alarms && var.cluster_name != "" && var.web_service_name != ""
}

resource "aws_cloudwatch_log_group" "api" {
  count = var.manage_log_groups ? 1 : 0

  name              = local.api_log_group
  retention_in_days = var.log_retention_days
}

resource "aws_cloudwatch_log_group" "web" {
  count = var.manage_log_groups ? 1 : 0

  name              = local.web_log_group
  retention_in_days = var.log_retention_days
}

resource "aws_cloudwatch_metric_alarm" "api_running_tasks" {
  count = local.create_ecs_alarms ? 1 : 0

  alarm_name          = "${var.project}-${var.environment}-api-running-tasks"
  alarm_description   = "Placeholder. API running tasks below 1. Wire alarm_actions before paging."
  comparison_operator = "LessThanThreshold"
  evaluation_periods  = 2
  metric_name         = "RunningTaskCount"
  namespace           = "ECS/ContainerInsights"
  period              = 60
  statistic           = "Minimum"
  threshold           = 1
  treat_missing_data  = "breaching"
  alarm_actions       = var.alarm_actions
  ok_actions          = var.alarm_actions

  dimensions = {
    ClusterName = var.cluster_name
    ServiceName = var.api_service_name
  }
}

resource "aws_cloudwatch_metric_alarm" "api_cpu" {
  count = local.create_ecs_alarms ? 1 : 0

  alarm_name          = "${var.project}-${var.environment}-api-cpu"
  alarm_description   = "Placeholder. API CPU above 80 percent."
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = 3
  metric_name         = "CPUUtilization"
  namespace           = "AWS/ECS"
  period              = 300
  statistic           = "Average"
  threshold           = 80
  treat_missing_data  = "notBreaching"
  alarm_actions       = var.alarm_actions
  ok_actions          = var.alarm_actions

  dimensions = {
    ClusterName = var.cluster_name
    ServiceName = var.api_service_name
  }
}

resource "aws_cloudwatch_metric_alarm" "web_cpu" {
  count = local.create_web_alarms ? 1 : 0

  alarm_name          = "${var.project}-${var.environment}-web-cpu"
  alarm_description   = "Placeholder. Console CPU above 80 percent."
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = 3
  metric_name         = "CPUUtilization"
  namespace           = "AWS/ECS"
  period              = 300
  statistic           = "Average"
  threshold           = 80
  treat_missing_data  = "notBreaching"
  alarm_actions       = var.alarm_actions
  ok_actions          = var.alarm_actions

  dimensions = {
    ClusterName = var.cluster_name
    ServiceName = var.web_service_name
  }
}

resource "aws_cloudwatch_metric_alarm" "web_unhealthy" {
  count = local.create_alb_alarms ? 1 : 0

  alarm_name          = "${var.project}-${var.environment}-web-unhealthy-hosts"
  alarm_description   = "Placeholder. Console target group has unhealthy hosts."
  comparison_operator = "GreaterThanOrEqualToThreshold"
  evaluation_periods  = 2
  metric_name         = "UnHealthyHostCount"
  namespace           = "AWS/ApplicationELB"
  period              = 60
  statistic           = "Maximum"
  threshold           = 1
  treat_missing_data  = "notBreaching"
  alarm_actions       = var.alarm_actions
  ok_actions          = var.alarm_actions

  dimensions = {
    LoadBalancer = var.load_balancer_arn_suffix
    TargetGroup  = var.web_target_group_arn_suffix
  }
}

resource "aws_cloudwatch_metric_alarm" "web_target_5xx" {
  count = local.create_alb_alarms ? 1 : 0

  alarm_name          = "${var.project}-${var.environment}-web-target-5xx"
  alarm_description   = "Placeholder. Console target 5xx count."
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = 1
  metric_name         = "HTTPCode_Target_5XX_Count"
  namespace           = "AWS/ApplicationELB"
  period              = 300
  statistic           = "Sum"
  threshold           = 10
  treat_missing_data  = "notBreaching"
  alarm_actions       = var.alarm_actions
  ok_actions          = var.alarm_actions

  dimensions = {
    LoadBalancer = var.load_balancer_arn_suffix
    TargetGroup  = var.web_target_group_arn_suffix
  }
}

resource "aws_cloudwatch_metric_alarm" "dynamodb_system_errors" {
  for_each = var.manage_alarms ? toset(var.dynamodb_table_names) : toset([])

  alarm_name          = "${var.project}-${var.environment}-${each.value}-system-errors"
  alarm_description   = "Placeholder. DynamoDB system errors on ${each.value}."
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = 1
  metric_name         = "SystemErrors"
  namespace           = "AWS/DynamoDB"
  period              = 300
  statistic           = "Sum"
  threshold           = 0
  treat_missing_data  = "notBreaching"
  alarm_actions       = var.alarm_actions
  ok_actions          = var.alarm_actions

  dimensions = {
    TableName = each.value
  }
}

resource "aws_cloudwatch_dashboard" "this" {
  count = var.manage_alarms && var.cluster_name != "" ? 1 : 0

  dashboard_name = "${var.project}-${var.environment}"
  dashboard_body = jsonencode({
    widgets = [
      {
        type   = "text"
        width  = 24
        height = 3
        properties = {
          markdown = <<-EOT
            Heimdall `${var.environment}` (plan-only dashboard). Alarm actions stay empty until `alarm_actions` is set.
            OTel (when `HEIMDALL_OTEL_ENDPOINT` is set): `http.server.request.duration` / `.count` (route + status class),
            `heimdall.probe.duration` (outcome), `heimdall.scheduler.lag` / `.ticks`, `heimdall.reconcile.ticks`,
            `heimdall.migration.examined|updated|conflicts`, `heimdall.outbox.due_batch`. Export via OTLP — not native CW EMF.
            Apply is not authorized by this file.
          EOT
        }
      },
      {
        type   = "metric"
        width  = 12
        height = 6
        properties = {
          title  = "API CPU"
          region = data.aws_region.current.name
          metrics = [
            ["AWS/ECS", "CPUUtilization", "ClusterName", var.cluster_name, "ServiceName", var.api_service_name],
          ]
          period = 300
          stat   = "Average"
        }
      },
      {
        type   = "metric"
        width  = 12
        height = 6
        properties = {
          title  = "API memory"
          region = data.aws_region.current.name
          metrics = [
            ["AWS/ECS", "MemoryUtilization", "ClusterName", var.cluster_name, "ServiceName", var.api_service_name],
          ]
          period = 300
          stat   = "Average"
        }
      }
    ]
  })
}
