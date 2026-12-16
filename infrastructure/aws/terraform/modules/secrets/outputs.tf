output "webhook_secret_arn" {
  value = aws_secretsmanager_secret.webhook.arn
}

output "session_secret_arn" {
  value = aws_secretsmanager_secret.session.arn
}

output "oidc_client_secret_arn" {
  value = aws_secretsmanager_secret.oidc_client.arn
}

output "secret_arns" {
  value = {
    webhook     = aws_secretsmanager_secret.webhook.arn
    session     = aws_secretsmanager_secret.session.arn
    oidc_client = aws_secretsmanager_secret.oidc_client.arn
  }
}
