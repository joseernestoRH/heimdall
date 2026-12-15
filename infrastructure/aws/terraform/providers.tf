provider "aws" {
  region = var.aws_region
  default_tags {
    tags = {
      Project   = "heimdall"
      ManagedBy = "terraform"
      Env       = var.environment
    }
  }
}
