include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../../../modules//backup"
}

dependency "kms_replicas" {
  config_path = "../kms-replicas"
  mock_outputs = {
    key_arns = { backup = "arn:aws:kms:ap-southeast-2:000000000000:key/mrk-mock" }
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

inputs = {
  name        = "nhabe-prod-dr"
  kms_key_arn = dependency.kms_replicas.outputs.key_arns["backup"]
  create_plan = false
}
