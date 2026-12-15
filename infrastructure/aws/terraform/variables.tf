variable "aws_region" {
  type        = string
  description = "AWS region for staging/production candidate."
  default     = "us-east-1"
}

variable "environment" {
  type        = string
  description = "Environment name (staging|prod)."
  default     = "staging"
}

variable "project" {
  type    = string
  default = "heimdall"
}

variable "vpc_cidr" {
  type    = string
  default = "10.40.0.0/16"
}

variable "api_desired_count" {
  type        = number
  description = "Must remain 1 until distributed scheduler coordination exists (ADR-0008)."
  default     = 1

  validation {
    condition     = var.api_desired_count == 1
    error_message = "api_desired_count must be 1 until scheduler fencing is production-ready."
  }
}

variable "web_desired_count" {
  type    = number
  default = 1
}

variable "oidc_issuer_url" {
  type        = string
  description = "OIDC issuer URL (empty until configured)."
  default     = ""
}
