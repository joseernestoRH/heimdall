variable "aws_region" {
  type        = string
  description = "AWS region. No account id is hardcoded."
  default     = "us-east-1"
}

variable "project" {
  type        = string
  description = "Name prefix. With the default, DynamoDB tables are heimdall-monitors and the other canonical names."
  default     = "heimdall"
}

variable "environment" {
  type        = string
  description = "Deployment name, for example staging."
  default     = "staging"
}

variable "vpc_cidr" {
  type        = string
  description = "VPC CIDR. Tasks run in private subnets inside this range."
  default     = "10.40.0.0/16"
}

variable "alb_ingress_cidrs" {
  type        = list(string)
  description = "CIDRs allowed to reach the public ALB on 80 and 443."
  default     = ["0.0.0.0/0"]
}

variable "acm_certificate_arn" {
  type        = string
  description = "ACM certificate ARN for the HTTPS listener. Empty keeps HTTP only so a plan does not require a certificate."
  default     = ""
}

variable "image_tag" {
  type        = string
  description = "Image tag in ECR. Placeholder until CI publishes an immutable tag."
  default     = "placeholder"
}

variable "api_cpu" {
  type        = string
  description = "Fargate CPU units for the API task."
  default     = "256"
}

variable "api_memory" {
  type        = string
  description = "Fargate memory (MiB) for the API task."
  default     = "512"
}

variable "web_cpu" {
  type        = string
  description = "Fargate CPU units for the console task."
  default     = "512"
}

variable "web_memory" {
  type        = string
  description = "Fargate memory (MiB) for the console task."
  default     = "1024"
}

variable "web_desired_count" {
  type        = number
  description = "Console task count. The API count is fixed at 1 in the ECS module."
  default     = 1
}

variable "deletion_protection" {
  type        = bool
  description = "Protect the ALB and DynamoDB tables from deletion."
  default     = true
}

variable "log_retention_days" {
  type        = number
  description = "CloudWatch log retention in days."
  default     = 30
}

variable "alarm_actions" {
  type        = list(string)
  description = "Alarm notification ARNs. Empty means the alarms exist and notify nobody."
  default     = []
}

variable "oidc_issuer" {
  type        = string
  description = "OIDC issuer URL placeholder. Not a live provider."
  default     = "https://oidc.example.invalid"
}

variable "oidc_jwks_uri" {
  type        = string
  description = "JWKS URI placeholder."
  default     = "https://oidc.example.invalid/keys"
}

variable "oidc_audience" {
  type        = string
  description = "Expected access-token audience placeholder."
  default     = "heimdall-api"
}

variable "oidc_client_id" {
  type        = string
  description = "OIDC client id placeholder. Not a secret."
  default     = "heimdall-console"
}

variable "owner_monitor_quota" {
  type        = number
  description = "Per-owner monitor quota passed as HEIMDALL_OWNER_MONITOR_QUOTA."
  default     = 50

  validation {
    condition     = var.owner_monitor_quota > 0 && var.owner_monitor_quota <= 10000
    error_message = "owner_monitor_quota must be between 1 and 10000."
  }
}

variable "memberships" {
  type        = string
  description = "Bootstrap HEIMDALL_MEMBERSHIPS (subject:ownerId:role, comma-separated). Default empty. Prefer DynamoDB membership rows. The hosted API does not write this value into the memberships table."
  default     = ""
  sensitive   = true
}

variable "migration_required" {
  type        = bool
  description = "Explicit migration gate on the API task. Hosted mode always requires verified incident-owner and quota migrations."
  default     = true
}
