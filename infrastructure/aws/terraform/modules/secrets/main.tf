# Shells only. Do not put secret versions in Terraform. Populate them out of
# band (aws secretsmanager put-secret-value) before any task is started.
# Tasks that reference an empty secret will fail to start, which is intended.

resource "aws_secretsmanager_secret" "webhook" {
  name                    = "${var.project}/${var.environment}/webhook-url"
  description             = "Process-wide alert webhook URL. May contain a token. Value is not in Terraform."
  recovery_window_in_days = 7
}

resource "aws_secretsmanager_secret" "session" {
  name                    = "${var.project}/${var.environment}/session-secret"
  description             = "Console session signing key. Value is not in Terraform."
  recovery_window_in_days = 7
}

resource "aws_secretsmanager_secret" "oidc_client" {
  name                    = "${var.project}/${var.environment}/oidc-client-secret"
  description             = "OIDC client secret for a confidential console client. Value is not in Terraform."
  recovery_window_in_days = 7
}
