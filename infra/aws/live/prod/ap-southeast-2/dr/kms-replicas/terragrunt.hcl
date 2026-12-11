include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../../../modules//kms-replica"
}

dependency "kms" {
  config_path = "../../../ap-southeast-1/prod/kms"
  mock_outputs = {
    key_arns = { for k in ["eks", "ebs", "rds", "backup", "vault", "ecr", "alarms"] : k => "arn:aws:kms:ap-southeast-1:000000000000:key/mrk-mock" }
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

inputs = {
  primary_key_arns = dependency.kms.outputs.key_arns
}
