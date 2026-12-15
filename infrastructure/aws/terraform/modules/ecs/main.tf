resource "aws_ecs_cluster" "this" {
  name = "${var.project}-${var.environment}"

  setting {
    name  = "containerInsights"
    value = "enabled"
  }
}

resource "aws_service_discovery_private_dns_namespace" "this" {
  name        = "${var.project}.local"
  description = "Private DNS for Heimdall tasks"
  vpc         = var.vpc_id
}

resource "aws_service_discovery_service" "api" {
  name = "api"

  dns_config {
    namespace_id = aws_service_discovery_private_dns_namespace.this.id

    dns_records {
      ttl  = 10
      type = "A"
    }

    routing_policy = "MULTIVALUE"
  }

  health_check_custom_config {
    failure_threshold = 1
  }
}

resource "aws_ecs_task_definition" "api" {
  family                   = "${var.project}-api"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = var.api_cpu
  memory                   = var.api_memory
  execution_role_arn       = var.api_execution_role_arn
  task_role_arn            = var.api_task_role_arn

  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = "X86_64"
  }

  container_definitions = jsonencode([{
    name      = "api"
    image     = var.api_image
    essential = true
    user      = "65532:65532"
    portMappings = [{
      containerPort = 8080
      protocol      = "tcp"
    }]
    environment = [
      { name = "HEIMDALL_HTTP_ADDR", value = ":8080" },
      { name = "HEIMDALL_LOG_LEVEL", value = "info" },
      { name = "HEIMDALL_MONITOR_STORE", value = "dynamodb" },
      { name = "HEIMDALL_DYNAMODB_LOCAL", value = "false" },
      { name = "HEIMDALL_DYNAMODB_REGION", value = var.aws_region },
      { name = "HEIMDALL_DYNAMODB_MONITORS_TABLE", value = var.monitors_table_name },
      { name = "HEIMDALL_DYNAMODB_CHECKS_TABLE", value = var.checks_table_name },
      { name = "HEIMDALL_DYNAMODB_INCIDENTS_TABLE", value = var.incidents_table_name },
      { name = "HEIMDALL_DYNAMODB_ALERT_EVENTS_TABLE", value = var.alert_events_table_name },
      { name = "HEIMDALL_DYNAMODB_MEMBERSHIPS_TABLE", value = var.memberships_table_name },
      { name = "HEIMDALL_MEMBERSHIP_STORE", value = "dynamodb" },
      { name = "HEIMDALL_MEMBERSHIPS", value = var.memberships },
      { name = "HEIMDALL_OWNER_MONITOR_QUOTA", value = tostring(var.owner_monitor_quota) },
      { name = "HEIMDALL_DEV_OWNER_AUTH", value = "false" },
      { name = "HEIMDALL_HOSTED", value = "true" },
      { name = "HEIMDALL_AUTH_MODE", value = "oidc" },
      { name = "HEIMDALL_DEMO_LAB", value = "false" },
      # ADR-0008: one scheduler. Process defers start while migration_required and not ready.
      { name = "HEIMDALL_SCHEDULER_ENABLED", value = "true" },
      { name = "HEIMDALL_MIGRATION_REQUIRED", value = var.migration_required ? "true" : "false" },
      { name = "HEIMDALL_MIGRATE_CHECKPOINT_URI", value = var.migrate_checkpoint_uri != "" ? var.migrate_checkpoint_uri : var.incidents_table_name },
      { name = "HEIMDALL_PROBE_TLS_INSECURE", value = "false" },
      { name = "HEIMDALL_OIDC_ISSUER", value = var.oidc_issuer },
      { name = "HEIMDALL_OIDC_JWKS_URL", value = var.oidc_jwks_uri },
      { name = "HEIMDALL_OIDC_AUDIENCE", value = var.oidc_audience },
      { name = "HEIMDALL_OIDC_CLIENT_ID", value = var.oidc_client_id },
    ]
    secrets = [{
      name      = "HEIMDALL_WEBHOOK_URL"
      valueFrom = var.webhook_secret_arn
    }]
    logConfiguration = {
      logDriver = "awslogs"
      options = {
        awslogs-group         = var.api_log_group_name
        awslogs-region        = var.aws_region
        awslogs-stream-prefix = "api"
      }
    }
    healthCheck = {
      command     = ["CMD", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8080/health/live"]
      interval    = 30
      timeout     = 5
      retries     = 3
      startPeriod = 20
    }
  }])
}

resource "aws_ecs_task_definition" "web" {
  family                   = "${var.project}-web"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = var.web_cpu
  memory                   = var.web_memory
  execution_role_arn       = var.web_execution_role_arn
  task_role_arn            = var.web_task_role_arn

  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = "X86_64"
  }

  container_definitions = jsonencode([{
    name      = "web"
    image     = var.web_image
    essential = true
    user      = "65532:65532"
    portMappings = [{
      containerPort = 3000
      protocol      = "tcp"
    }]
    environment = [
      { name = "NODE_ENV", value = "production" },
      { name = "PORT", value = "3000" },
      { name = "HOSTNAME", value = "0.0.0.0" },
      { name = "HEIMDALL_AUTH_MODE", value = "oidc" },
      { name = "HEIMDALL_API_PROXY", value = "http://api.${var.project}.local:8080" },
      { name = "HEIMDALL_OIDC_ISSUER", value = var.oidc_issuer },
      { name = "HEIMDALL_OIDC_CLIENT_ID", value = var.oidc_client_id },
    ]
    secrets = [
      { name = "HEIMDALL_SESSION_SECRET", valueFrom = var.session_secret_arn },
      { name = "HEIMDALL_OIDC_CLIENT_SECRET", valueFrom = var.oidc_client_secret_arn },
    ]
    logConfiguration = {
      logDriver = "awslogs"
      options = {
        awslogs-group         = var.web_log_group_name
        awslogs-region        = var.aws_region
        awslogs-stream-prefix = "web"
      }
    }
    healthCheck = {
      command     = ["CMD", "node", "-e", "fetch('http://127.0.0.1:3000/').then((r)=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))"]
      interval    = 30
      timeout     = 5
      retries     = 3
      startPeriod = 20
    }
  }])
}

resource "aws_ecs_service" "api" {
  name            = "${var.project}-api"
  cluster         = aws_ecs_cluster.this.id
  task_definition = aws_ecs_task_definition.api.arn
  # Fixed at 1. A second task would run a second scheduler (ADR-0008).
  desired_count                      = 1
  launch_type                        = "FARGATE"
  platform_version                   = "1.4.0"
  deployment_minimum_healthy_percent = 0
  deployment_maximum_percent         = 100
  health_check_grace_period_seconds  = 60
  enable_execute_command             = false
  propagate_tags                     = "SERVICE"

  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }

  network_configuration {
    subnets          = var.private_subnet_ids
    security_groups  = [var.api_security_group_id]
    assign_public_ip = false
  }

  load_balancer {
    target_group_arn = aws_lb_target_group.api.arn
    container_name   = "api"
    container_port   = 8080
  }

  service_registries {
    registry_arn = aws_service_discovery_service.api.arn
  }

  depends_on = [aws_lb_listener.api]
}

resource "aws_ecs_service" "web" {
  name                               = "${var.project}-web"
  cluster                            = aws_ecs_cluster.this.id
  task_definition                    = aws_ecs_task_definition.web.arn
  desired_count                      = var.web_desired_count
  launch_type                        = "FARGATE"
  platform_version                   = "1.4.0"
  deployment_minimum_healthy_percent = 100
  deployment_maximum_percent         = 200
  health_check_grace_period_seconds  = 60
  enable_execute_command             = false
  propagate_tags                     = "SERVICE"

  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }

  network_configuration {
    subnets          = var.private_subnet_ids
    security_groups  = [var.web_security_group_id]
    assign_public_ip = false
  }

  load_balancer {
    target_group_arn = aws_lb_target_group.web.arn
    container_name   = "web"
    container_port   = 3000
  }

  depends_on = [
    aws_lb_listener.http_forward,
    aws_lb_listener.http_redirect,
    aws_lb_listener.https,
  ]
}
