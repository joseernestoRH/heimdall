# Keys and GSI names match the DynamoDB adapter (table.go, item.go,
# incident_repository.go, check_repository.go). Billing is on-demand.
# DynamoDB Local remains development-only and is not created here.
# The delivery index is deliveryDue-index (the name the adapter queries).

locals {
  monitors     = "${var.project}-monitors"
  checks       = "${var.project}-checks"
  incidents    = "${var.project}-incidents"
  alert_events = "${var.project}-alert-events"
  memberships  = "${var.project}-memberships"
}

resource "aws_dynamodb_table" "monitors" {
  name                        = local.monitors
  billing_mode                = "PAY_PER_REQUEST"
  hash_key                    = "monitorId"
  deletion_protection_enabled = var.deletion_protection

  attribute {
    name = "monitorId"
    type = "S"
  }
  attribute {
    name = "ownerId"
    type = "S"
  }
  attribute {
    name = "ownerCreatedSk"
    type = "S"
  }
  attribute {
    name = "dueBucket"
    type = "S"
  }
  attribute {
    name = "dueSk"
    type = "S"
  }

  global_secondary_index {
    name            = "ownerId-createdAt-index"
    hash_key        = "ownerId"
    range_key       = "ownerCreatedSk"
    projection_type = "ALL"
  }

  global_secondary_index {
    name            = "due-nextCheckAt-index"
    hash_key        = "dueBucket"
    range_key       = "dueSk"
    projection_type = "ALL"
  }

  point_in_time_recovery {
    enabled = true
  }

  server_side_encryption {
    enabled = true
  }
}

resource "aws_dynamodb_table" "checks" {
  name                        = local.checks
  billing_mode                = "PAY_PER_REQUEST"
  hash_key                    = "monitorId"
  range_key                   = "checkSk"
  deletion_protection_enabled = var.deletion_protection

  attribute {
    name = "monitorId"
    type = "S"
  }
  attribute {
    name = "checkSk"
    type = "S"
  }

  ttl {
    attribute_name = "expiresAt"
    enabled        = true
  }

  point_in_time_recovery {
    enabled = true
  }

  server_side_encryption {
    enabled = true
  }
}

resource "aws_dynamodb_table" "incidents" {
  name                        = local.incidents
  billing_mode                = "PAY_PER_REQUEST"
  hash_key                    = "monitorId"
  range_key                   = "incidentSk"
  deletion_protection_enabled = var.deletion_protection

  attribute {
    name = "monitorId"
    type = "S"
  }
  attribute {
    name = "incidentSk"
    type = "S"
  }
  attribute {
    name = "ownerId"
    type = "S"
  }
  attribute {
    name = "openOwnerId"
    type = "S"
  }

  global_secondary_index {
    name            = "ownerOpenedAt-index"
    hash_key        = "ownerId"
    range_key       = "incidentSk"
    projection_type = "ALL"
  }

  global_secondary_index {
    name            = "ownerOpen-index"
    hash_key        = "openOwnerId"
    range_key       = "incidentSk"
    projection_type = "ALL"
  }

  point_in_time_recovery {
    enabled = true
  }

  server_side_encryption {
    enabled = true
  }
}

resource "aws_dynamodb_table" "alert_events" {
  name                        = local.alert_events
  billing_mode                = "PAY_PER_REQUEST"
  hash_key                    = "eventId"
  deletion_protection_enabled = var.deletion_protection

  attribute {
    name = "eventId"
    type = "S"
  }
  attribute {
    name = "dueBucket"
    type = "S"
  }
  attribute {
    name = "dueSk"
    type = "S"
  }

  global_secondary_index {
    name            = "deliveryDue-index"
    hash_key        = "dueBucket"
    range_key       = "dueSk"
    projection_type = "ALL"
  }

  point_in_time_recovery {
    enabled = true
  }

  server_side_encryption {
    enabled = true
  }
}

resource "aws_dynamodb_table" "memberships" {
  name                        = local.memberships
  billing_mode                = "PAY_PER_REQUEST"
  hash_key                    = "pk"
  range_key                   = "sk"
  deletion_protection_enabled = var.deletion_protection

  attribute {
    name = "pk"
    type = "S"
  }
  attribute {
    name = "sk"
    type = "S"
  }

  point_in_time_recovery {
    enabled = true
  }

  server_side_encryption {
    enabled = true
  }
}
