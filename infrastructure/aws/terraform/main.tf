# Wires the staging candidate (ADR-0003, ADR-0008). Plan and validate only.
# Do not terraform apply without José's explicit approval.

module "network" {
  source = "./modules/network"

  project           = var.project
  environment       = var.environment
  vpc_cidr          = var.vpc_cidr
  alb_ingress_cidrs = var.alb_ingress_cidrs
}

module "ecr" {
  source = "./modules/ecr"

  project = var.project
}

module "dynamodb" {
  source = "./modules/dynamodb"

  project             = var.project
  deletion_protection = var.deletion_protection
}

module "secrets" {
  source = "./modules/secrets"

  project     = var.project
  environment = var.environment
}

# Log groups are created here. Alarms are a second call so they can read ALB
# outputs without a dependency cycle back into the log groups the tasks need.
module "observability" {
  source = "./modules/observability"

  project            = var.project
  environment        = var.environment
  log_retention_days = var.log_retention_days
  manage_log_groups  = true
  manage_alarms      = false
}

module "iam" {
  source = "./modules/iam"

  project     = var.project
  environment = var.environment

  api_repository_arn = module.ecr.api_repository_arn
  web_repository_arn = module.ecr.web_repository_arn

  monitors_table_arn     = module.dynamodb.monitors_table_arn
  checks_table_arn       = module.dynamodb.checks_table_arn
  incidents_table_arn    = module.dynamodb.incidents_table_arn
  alert_events_table_arn = module.dynamodb.alert_events_table_arn
  memberships_table_arn  = module.dynamodb.memberships_table_arn

  api_log_group_arn = module.observability.api_log_group_arn
  web_log_group_arn = module.observability.web_log_group_arn

  webhook_secret_arn     = module.secrets.webhook_secret_arn
  session_secret_arn     = module.secrets.session_secret_arn
  oidc_client_secret_arn = module.secrets.oidc_client_secret_arn
}

module "ecs" {
  source = "./modules/ecs"

  project     = var.project
  environment = var.environment
  aws_region  = var.aws_region

  vpc_id                = module.network.vpc_id
  public_subnet_ids     = module.network.public_subnet_ids
  private_subnet_ids    = module.network.private_subnet_ids
  alb_security_group_id = module.network.alb_security_group_id
  api_security_group_id = module.network.api_security_group_id
  web_security_group_id = module.network.web_security_group_id

  api_image         = "${module.ecr.api_repository_url}:${var.image_tag}"
  web_image         = "${module.ecr.web_repository_url}:${var.image_tag}"
  api_cpu           = var.api_cpu
  api_memory        = var.api_memory
  web_cpu           = var.web_cpu
  web_memory        = var.web_memory
  web_desired_count = var.web_desired_count

  api_execution_role_arn = module.iam.api_execution_role_arn
  web_execution_role_arn = module.iam.web_execution_role_arn
  api_task_role_arn      = module.iam.api_task_role_arn
  web_task_role_arn      = module.iam.web_task_role_arn

  api_log_group_name = module.observability.api_log_group_name
  web_log_group_name = module.observability.web_log_group_name

  monitors_table_name     = module.dynamodb.table_names.monitors
  checks_table_name       = module.dynamodb.table_names.checks
  incidents_table_name    = module.dynamodb.table_names.incidents
  alert_events_table_name = module.dynamodb.table_names.alert_events
  memberships_table_name  = module.dynamodb.table_names.memberships
  memberships             = var.memberships
  owner_monitor_quota     = var.owner_monitor_quota
  migration_required      = var.migration_required
  migrate_checkpoint_uri  = module.dynamodb.table_names.incidents

  webhook_secret_arn     = module.secrets.webhook_secret_arn
  session_secret_arn     = module.secrets.session_secret_arn
  oidc_client_secret_arn = module.secrets.oidc_client_secret_arn

  acm_certificate_arn = var.acm_certificate_arn
  deletion_protection = var.deletion_protection
  oidc_issuer         = var.oidc_issuer
  oidc_jwks_uri       = var.oidc_jwks_uri
  oidc_audience       = var.oidc_audience
  oidc_client_id      = var.oidc_client_id
}

module "alarms" {
  source = "./modules/observability"

  project           = var.project
  environment       = var.environment
  manage_log_groups = false
  manage_alarms     = true
  alarm_actions     = var.alarm_actions

  cluster_name                = module.ecs.cluster_name
  api_service_name            = module.ecs.api_service_name
  web_service_name            = module.ecs.web_service_name
  load_balancer_arn_suffix    = module.ecs.alb_arn_suffix
  web_target_group_arn_suffix = module.ecs.web_target_group_arn_suffix
  dynamodb_table_names        = module.dynamodb.table_name_list
}
