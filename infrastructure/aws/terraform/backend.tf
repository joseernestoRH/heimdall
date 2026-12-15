# Remote state example. Leave this commented until José authorizes apply.
#
# Bootstrap (separate from this stack, still not applied from this repo):
# 1. Create an S3 bucket with versioning and default encryption.
# 2. Create a DynamoDB table for locks: partition key "LockID" (String).
# 3. Replace the placeholders below. Do not commit a real account id, bucket
#    name that identifies a private account, or any secret.
# 4. Uncomment the block and run: terraform init -migrate-state
# 5. Review the plan. Do not run terraform apply without explicit approval.
#
# terraform {
#   backend "s3" {
#     bucket         = "REPLACE_WITH_STATE_BUCKET"
#     key            = "heimdall/staging/terraform.tfstate"
#     region         = "us-east-1"
#     encrypt        = true
#     dynamodb_table = "REPLACE_WITH_LOCK_TABLE"
#   }
# }
