include "root" {
  path = find_in_parent_folders("root.hcl")
}

locals {
  account = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
}

terraform {
  source = "../../../../modules//s3-secure-bucket"
}

dependency "kms" {
  config_path = "../kms"
  mock_outputs = {
    key_arns = { logs = "arn:aws:kms:ap-southeast-1:000000000000:key/mrk-mock" }
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

inputs = {
  bucket_name      = "nhabe-log-archive-${local.account.account_id}"
  kms_key_arn      = dependency.kms.outputs.key_arns["logs"]
  object_lock_mode = "GOVERNANCE" # switch to COMPLIANCE only when you are sure: it cannot be shortened, even by root
  object_lock_days = 365
  # Delivery from CloudTrail and VPC Flow Logs (tighten with aws:SourceOrgID once the organization ID is known).
  extra_policy_json = [jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid       = "LogDeliveryAclCheck"
        Effect    = "Allow"
        Principal = { Service = ["cloudtrail.amazonaws.com", "delivery.logs.amazonaws.com"] }
        Action    = ["s3:GetBucketAcl", "s3:ListBucket"]
        Resource  = "arn:aws:s3:::nhabe-log-archive-${local.account.account_id}"
      },
      {
        Sid       = "LogDeliveryWrite"
        Effect    = "Allow"
        Principal = { Service = ["cloudtrail.amazonaws.com", "delivery.logs.amazonaws.com"] }
        Action    = ["s3:PutObject"]
        Resource  = "arn:aws:s3:::nhabe-log-archive-${local.account.account_id}/AWSLogs/*"
        Condition = { StringEquals = { "s3:x-amz-acl" = "bucket-owner-full-control" } }
      },
      {
        Sid       = "ConfigDeliveryAclCheck"
        Effect    = "Allow"
        Principal = { Service = "config.amazonaws.com" }
        Action    = ["s3:GetBucketAcl", "s3:ListBucket"]
        Resource  = "arn:aws:s3:::nhabe-log-archive-${local.account.account_id}"
      },
      {
        Sid       = "ConfigDeliveryWrite"
        Effect    = "Allow"
        Principal = { Service = "config.amazonaws.com" }
        Action    = ["s3:PutObject"]
        Resource  = "arn:aws:s3:::nhabe-log-archive-${local.account.account_id}/AWSConfig/*"
        Condition = { StringEquals = { "s3:x-amz-acl" = "bucket-owner-full-control" } }
      },
    ]
  })]
}
