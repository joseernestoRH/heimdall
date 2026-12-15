output "api_execution_role_arn" {
  value = aws_iam_role.api_execution.arn
}

output "web_execution_role_arn" {
  value = aws_iam_role.web_execution.arn
}

output "api_task_role_arn" {
  value = aws_iam_role.api_task.arn
}

output "web_task_role_arn" {
  value = aws_iam_role.web_task.arn
}
