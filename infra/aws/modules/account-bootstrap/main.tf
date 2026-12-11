data "aws_caller_identity" "current" {}

locals {
  account_id = data.aws_caller_identity.current.account_id
  bucket     = "nhabe-tfstate-${var.account_name}-${var.primary_region}"
  bucket_dr  = "nhabe-tfstate-${var.account_name}-${var.dr_region}"
  state_allow = concat(
    ["arn:aws:iam::${local.account_id}:role/nhabe-tf-*", "arn:aws:iam::${local.account_id}:role/workload/${local.bucket}-replication"],
    var.break_glass_principal_patterns,
  )
}

module "kms" {
  source = "../kms-keys"

  keys = {
    tfstate = { description = "OpenTofu state, plans and lock files for ${var.account_name}" }
  }
}

module "kms_dr" {
  source    = "../kms-replica"
  providers = { aws = aws.dr }

  primary_key_arns = module.kms.key_arns
}

module "bucket_dr" {
  source    = "../s3-secure-bucket"
  providers = { aws = aws.dr }

  bucket_name                = local.bucket_dr
  kms_key_arn                = module.kms_dr.key_arns["tfstate"]
  noncurrent_expiration_days = null
  restrict_to_principal_arns = local.state_allow
}

module "bucket" {
  source = "../s3-secure-bucket"

  bucket_name                = local.bucket
  kms_key_arn                = module.kms.key_arns["tfstate"]
  noncurrent_expiration_days = null # state history is the recovery path; keep every version
  restrict_to_principal_arns = local.state_allow

  replication = {
    destination_bucket_arn  = module.bucket_dr.bucket_arn
    destination_kms_key_arn = module.kms_dr.key_arns["tfstate"]
  }
}

module "ci_roles" {
  source = "../github-oidc-role"

  github_repo             = var.github_repo
  apply_environment       = var.apply_environment
  apply_workflow_ref      = var.apply_workflow_ref
  state_bucket_arn        = module.bucket.bucket_arn
  state_kms_key_arn       = module.kms.key_arns["tfstate"]
  denied_read_bucket_arns = var.denied_read_bucket_arns
}
