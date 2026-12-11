locals {
  env          = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
  account      = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
  boundary_arn = "arn:aws:iam::${local.account.account_id}:policy/nhabe-workload-boundary"
}

terraform {
  source = "../../../../../modules//s3-secure-bucket"
}

dependency "kms" {
  config_path = "../kms"
  mock_outputs = {
    key_arns = { for k in ["eks", "ebs", "rds", "backup", "vault", "ecr", "alarms"] : k => "arn:aws:kms:ap-southeast-1:000000000000:key/mrk-mock" }
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

inputs = {
  bucket_name      = "nhabe-${local.env.env}-backups-${local.account.account_id}"
  kms_key_arn      = dependency.kms.outputs.key_arns["backup"]
  object_lock_mode = "GOVERNANCE"
  object_lock_days = 7
}
