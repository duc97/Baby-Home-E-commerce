include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../../modules//scp"
}

locals {
  root_id        = "r-REPLACE" # the organization root ID (aws organizations list-roots)
  prod_account   = read_terragrunt_config("${get_terragrunt_dir()}/../../../prod/account.hcl").locals.account_id
  break_glass    = "arn:aws:iam::*:role/aws-reserved/sso.amazonaws.com/*/AWSReservedSSO_InfraAdmin_*"
  allowed_region = ["ap-southeast-1", "ap-southeast-2"]
}

inputs = {
  policies = {
    # Only the two Regions of this system; global services are exempt.
    region-lock = {
      description = "Deny every Region except the primary and the DR Region"
      target_ids  = [local.root_id]
      policy_json = jsonencode({
        Version = "2012-10-17"
        Statement = [{
          Sid       = "DenyOtherRegions"
          Effect    = "Deny"
          NotAction = ["iam:*", "organizations:*", "sts:*", "route53:*", "cloudfront:*", "support:*", "budgets:*", "ce:*", "account:*", "health:*", "trustedadvisor:*", "waf:*", "wafv2:*"]
          Resource  = "*"
          Condition = { StringNotEquals = { "aws:RequestedRegion" = local.allowed_region } }
        }]
      })
    }

    # Nobody switches the audit and detection services off, not even tf-apply.
    security-services = {
      description = "Protect CloudTrail, GuardDuty, Config, Security Hub and org membership"
      target_ids  = [local.root_id]
      policy_json = jsonencode({
        Version = "2012-10-17"
        Statement = [{
          Sid    = "DenyDisablingSecurityServices"
          Effect = "Deny"
          Action = [
            "cloudtrail:StopLogging", "cloudtrail:DeleteTrail", "cloudtrail:UpdateTrail", "cloudtrail:PutEventSelectors",
            "guardduty:DeleteDetector", "guardduty:DisassociateFromMasterAccount", "guardduty:UpdateDetector", "guardduty:DeletePublishingDestination",
            "config:StopConfigurationRecorder", "config:DeleteConfigurationRecorder", "config:DeleteDeliveryChannel",
            "securityhub:DisableSecurityHub", "access-analyzer:DeleteAnalyzer", "organizations:LeaveOrganization",
          ]
          Resource  = "*"
          Condition = { ArnNotLike = { "aws:PrincipalArn" = [local.break_glass] } }
        }]
      })
    }

    # Written against explicit ARN patterns and key names, never against a tag alone (a tag can be removed first).
    # An SCP cannot see the deletion_protection argument of rds:ModifyDBInstance; conftest guards that (policy/protected.rego).
    data-protection = {
      description = "Protect the state, log and backup buckets, the database, KMS keys and the protected tag"
      target_ids  = [local.prod_account]
      policy_json = jsonencode({
        Version = "2012-10-17"
        Statement = [
          {
            Sid    = "DenyChangingStateAndLogBuckets"
            Effect = "Deny"
            Action = ["s3:DeleteBucket", "s3:DeleteObjectVersion", "s3:PutBucketVersioning", "s3:PutLifecycleConfiguration", "s3:PutBucketPolicy", "s3:PutBucketObjectLockConfiguration"]
            Resource = [
              "arn:aws:s3:::nhabe-tfstate-*", "arn:aws:s3:::nhabe-tfstate-*/*",
              "arn:aws:s3:::nhabe-log-archive-*", "arn:aws:s3:::nhabe-log-archive-*/*",
            ]
            Condition = { ArnNotLike = { "aws:PrincipalArn" = [local.break_glass] } }
          },
          {
            Sid       = "DenyDeletingBackups"
            Effect    = "Deny"
            Action    = ["s3:DeleteBucket", "s3:DeleteObjectVersion"]
            Resource  = ["arn:aws:s3:::nhabe-*-backups-*", "arn:aws:s3:::nhabe-*-backups-*/*"]
            Condition = { ArnNotLike = { "aws:PrincipalArn" = [local.break_glass] } }
          },
          {
            Sid       = "DenyDeletingDatabase"
            Effect    = "Deny"
            Action    = ["rds:DeleteDBInstance", "rds:DeleteDBCluster", "rds:DeleteDBSnapshot"]
            Resource  = ["arn:aws:rds:*:*:db:nhabe-*", "arn:aws:rds:*:*:cluster:nhabe-*", "arn:aws:rds:*:*:snapshot:nhabe-*"]
            Condition = { ArnNotLike = { "aws:PrincipalArn" = [local.break_glass] } }
          },
          {
            Sid       = "DenyKeyDestruction"
            Effect    = "Deny"
            Action    = ["kms:ScheduleKeyDeletion", "kms:DisableKey", "kms:PutKeyPolicy", "kms:DeleteImportedKeyMaterial"]
            Resource  = "*"
            Condition = { ArnNotLike = { "aws:PrincipalArn" = [local.break_glass] } }
          },
          {
            Sid      = "DenyRemovingProtectedTag"
            Effect   = "Deny"
            Action   = ["rds:RemoveTagsFromResource", "kms:UntagResource", "s3:PutBucketTagging"]
            Resource = "*"
            Condition = {
              "ForAnyValue:StringEquals" = { "aws:TagKeys" = ["protected"] }
              ArnNotLike                 = { "aws:PrincipalArn" = [local.break_glass] }
            }
          },
        ]
      })
    }
  }
}
