include "root" {
  path = find_in_parent_folders("root.hcl")
}

locals {
  account = read_terragrunt_config(find_in_parent_folders("account.hcl")).locals
}

terraform {
  source = "../../../../../modules//s3-secure-bucket"
}

dependency "kms_replicas" {
  config_path = "../kms-replicas"
  mock_outputs = {
    key_arns = { backup = "arn:aws:kms:ap-southeast-2:000000000000:key/mrk-mock" }
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

inputs = {
  bucket_name = "nhabe-prod-backups-${local.account.account_id}-dr"
  kms_key_arn = dependency.kms_replicas.outputs.key_arns["backup"]
}
