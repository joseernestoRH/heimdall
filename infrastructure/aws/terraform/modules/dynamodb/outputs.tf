output "table_names" {
  value = {
    monitors     = aws_dynamodb_table.monitors.name
    checks       = aws_dynamodb_table.checks.name
    incidents    = aws_dynamodb_table.incidents.name
    alert_events = aws_dynamodb_table.alert_events.name
  }
}

output "table_name_list" {
  value = [
    aws_dynamodb_table.monitors.name,
    aws_dynamodb_table.checks.name,
    aws_dynamodb_table.incidents.name,
    aws_dynamodb_table.alert_events.name,
  ]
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
