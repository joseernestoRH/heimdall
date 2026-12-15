output "vpc_id" {
  value       = module.network.vpc_id
  description = "VPC id."
}

output "alb_dns_name" {
  value       = module.ecs.alb_dns_name
  description = "Public ALB DNS name. HTTP until acm_certificate_arn is set."
}

output "ecr_api_repository_url" {
  value       = module.ecr.api_repository_url
  description = "API image repository."
}

output "ecr_web_repository_url" {
  value       = module.ecr.web_repository_url
  description = "Console image repository."
}

output "ecs_cluster_name" {
  value       = module.ecs.cluster_name
  description = "ECS cluster name."
}

output "dynamodb_table_names" {
  value       = module.dynamodb.table_names
  description = "Canonical table names."
}

output "secret_arns" {
  value       = module.secrets.secret_arns
  description = "Secret ARNs. Values are not in Terraform."
}

output "apply_status" {
  description = "This stack is authored only. Apply is not authorized."
  value       = "NOT_APPLIED — do not run terraform apply until José authorizes it. Staging acceptance is unverified."
}
