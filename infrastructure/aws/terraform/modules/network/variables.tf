variable "project" {
  type = string
}

variable "environment" {
  type = string
}

variable "vpc_cidr" {
  type = string
}

variable "alb_ingress_cidrs" {
  type = list(string)
}
