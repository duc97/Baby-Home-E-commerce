include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../../modules//cloudtrail-org"
}

locals {
  log_archive = read_terragrunt_config("${get_terragrunt_dir()}/../../../log-archive/account.hcl").locals
}

# Apply log-archive/ap-southeast-1/{kms,log-buckets} first; the trail refuses to start without a writable bucket.
dependency "log_kms" {
  config_path = "../../../log-archive/ap-southeast-1/kms"
  mock_outputs = {
    key_arns = { logs = "arn:aws:kms:ap-southeast-1:000000000000:key/mrk-mock" }
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

inputs = {
  bucket_name = "nhabe-log-archive-${local.log_archive.account_id}"
  kms_key_arn = dependency.log_kms.outputs.key_arns["logs"]
}
