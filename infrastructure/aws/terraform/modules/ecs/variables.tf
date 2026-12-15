variable "project" {
  type = string
}

variable "environment" {
  type = string
}

variable "aws_region" {
  type = string
}

variable "vpc_id" {
  type = string
}

variable "public_subnet_ids" {
  type = list(string)
}

variable "private_subnet_ids" {
  type = list(string)
}

variable "alb_security_group_id" {
  type = string
}

variable "api_security_group_id" {
  type = string
}

variable "web_security_group_id" {
  type = string
}

variable "api_image" {
  type = string
}

variable "web_image" {
  type = string
}

variable "api_cpu" {
  type = string
}

variable "api_memory" {
  type = string
}

variable "web_cpu" {
  type = string
}

variable "web_memory" {
  type = string
}

variable "web_desired_count" {
  type = number
}

variable "api_execution_role_arn" {
  type = string
}

variable "web_execution_role_arn" {
  type = string
}

variable "api_task_role_arn" {
  type = string
}

variable "web_task_role_arn" {
  type = string
}

variable "api_log_group_name" {
  type = string
}

variable "web_log_group_name" {
  type = string
}

variable "monitors_table_name" {
  type = string
}

variable "checks_table_name" {
  type = string
}

variable "incidents_table_name" {
  type = string
}

variable "alert_events_table_name" {
  type = string
}

variable "memberships_table_name" {
  type = string
}

variable "memberships" {
  type        = string
  description = "Bootstrap HEIMDALL_MEMBERSHIPS. Empty prefers existing DynamoDB rows."
  default     = ""
  sensitive   = true
}

variable "owner_monitor_quota" {
  type    = number
  default = 50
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

variable "acm_certificate_arn" {
  type = string
}

variable "deletion_protection" {
  type = bool
}

variable "oidc_issuer" {
  type = string
}

variable "oidc_jwks_uri" {
  type = string
}

variable "oidc_audience" {
  type = string
}

variable "oidc_client_id" {
  type = string
}

variable "migration_required" {
  type        = bool
  description = "When true, API /health/ready stays closed and the scheduler stays deferred until the incident-owner migration marker exists."
  default     = true
}

variable "migrate_checkpoint_uri" {
  type        = string
  description = "HEIMDALL_MIGRATE_CHECKPOINT_URI for the API readiness poll (usually the incidents table name)."
  default     = ""
}
