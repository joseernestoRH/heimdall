variable "project" {
  type        = string
  description = "Prefix for table names. Default project heimdall matches the API defaults."
}

variable "deletion_protection" {
  type = bool
}
