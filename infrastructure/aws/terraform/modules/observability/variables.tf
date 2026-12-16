variable "project" {
  type = string
}

variable "environment" {
  type = string
}

variable "log_retention_days" {
  type    = number
  default = 30
}

variable "manage_log_groups" {
  type    = bool
  default = true
}

variable "manage_alarms" {
  type    = bool
  default = false
}

variable "alarm_actions" {
  type    = list(string)
  default = []
}

variable "cluster_name" {
  type    = string
  default = ""
}

variable "api_service_name" {
  type    = string
  default = ""
}

variable "web_service_name" {
  type    = string
  default = ""
}

variable "load_balancer_arn_suffix" {
  type    = string
  default = ""
}

variable "web_target_group_arn_suffix" {
  type    = string
  default = ""
}

variable "dynamodb_table_names" {
  type    = list(string)
  default = []
}
