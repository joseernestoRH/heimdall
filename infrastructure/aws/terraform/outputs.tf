output "vpc_id" {
  value = aws_vpc.main.id
}

output "ecr_api_url" {
  value = aws_ecr_repository.api.repository_url
}

output "ecr_web_url" {
  value = aws_ecr_repository.web.repository_url
}

output "alb_dns_name" {
  value = aws_lb.main.dns_name
}

output "ecs_cluster_name" {
  value = aws_ecs_cluster.main.name
}

output "apply_status" {
  value = "NOT_APPLIED — plan-only until José authorizes terraform apply"
}
