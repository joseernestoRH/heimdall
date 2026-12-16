variable "project" {
  type = string
}

variable "environment" {
  type = string
}

variable "api_repository_arn" {
  type = string
}

variable "web_repository_arn" {
  type = string
}

variable "monitors_table_arn" {
  type = string
}

variable "checks_table_arn" {
  type = string
}

variable "incidents_table_arn" {
  type = string
}

variable "alert_events_table_arn" {
  type = string
}

variable "memberships_table_arn" {
  type = string
}

variable "api_log_group_arn" {
  type = string
}

variable "web_log_group_arn" {
  type = string
}

variable "webhook_secret_arn" {
  type = string
}

variable "session_secret_arn" {
  type = string
}

variable "oidc_client_secret_arn" {
  type = string
}
