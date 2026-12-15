terraform {
  required_version = ">= 1.6.0"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
  }
  # Remote state bootstrap (create bucket/lock table out-of-band before apply):
  # backend "s3" {
  #   bucket         = "heimdall-tfstate-EXAMPLE"
  #   key            = "staging/terraform.tfstate"
  #   region         = "us-east-1"
  #   encrypt        = true
  #   dynamodb_table = "heimdall-tf-locks"
  # }
}
