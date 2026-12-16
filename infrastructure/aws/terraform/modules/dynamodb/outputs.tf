output "table_names" {
  value = {
    monitors     = aws_dynamodb_table.monitors.name
    checks       = aws_dynamodb_table.checks.name
    incidents    = aws_dynamodb_table.incidents.name
    alert_events = aws_dynamodb_table.alert_events.name
    memberships  = aws_dynamodb_table.memberships.name
  }
}

output "table_name_list" {
  value = [
    aws_dynamodb_table.monitors.name,
    aws_dynamodb_table.checks.name,
    aws_dynamodb_table.incidents.name,
    aws_dynamodb_table.alert_events.name,
    aws_dynamodb_table.memberships.name,
  ]
}

output "memberships_table_arn" {
  value = aws_dynamodb_table.memberships.arn
}

output "memberships_table_name" {
  value = aws_dynamodb_table.memberships.name
}

output "monitors_table_arn" {
  value = aws_dynamodb_table.monitors.arn
}

output "checks_table_arn" {
  value = aws_dynamodb_table.checks.arn
}

output "incidents_table_arn" {
  value = aws_dynamodb_table.incidents.arn
}

output "alert_events_table_arn" {
  value = aws_dynamodb_table.alert_events.arn
}
