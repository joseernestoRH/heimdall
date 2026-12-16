output "api_log_group_name" {
  value = var.manage_log_groups ? aws_cloudwatch_log_group.api[0].name : local.api_log_group
}

output "web_log_group_name" {
  value = var.manage_log_groups ? aws_cloudwatch_log_group.web[0].name : local.web_log_group
}

output "api_log_group_arn" {
  value = var.manage_log_groups ? aws_cloudwatch_log_group.api[0].arn : null
}

output "web_log_group_arn" {
  value = var.manage_log_groups ? aws_cloudwatch_log_group.web[0].arn : null
}
