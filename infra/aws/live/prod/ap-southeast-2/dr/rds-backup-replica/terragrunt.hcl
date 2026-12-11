include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../../../modules//rds-backup-replication"
}

dependency "rds" {
  config_path = "../../../ap-southeast-1/prod/rds"
  mock_outputs = {
    instance_arn = "arn:aws:rds:ap-southeast-1:000000000000:db:mock"
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

dependency "kms_replicas" {
  config_path = "../kms-replicas"
  mock_outputs = {
    key_arns = { rds = "arn:aws:kms:ap-southeast-2:000000000000:key/mrk-mock" }
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

inputs = {
  source_db_instance_arn = dependency.rds.outputs.instance_arn
  kms_key_arn            = dependency.kms_replicas.outputs.key_arns["rds"]
}
