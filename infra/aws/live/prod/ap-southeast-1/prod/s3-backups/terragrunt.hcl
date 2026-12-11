include "root" {
  path = find_in_parent_folders("root.hcl")
}

include "envcommon" {
  path   = "${find_in_parent_folders("_envcommon/s3-backups.hcl")}"
  expose = true
}

# Replicate backups to the DR Region (the replica bucket and key are created first in ap-southeast-2).
dependency "dr_bucket" {
  config_path = "../../../ap-southeast-2/dr/s3-replica"
  mock_outputs = {
    bucket_arn = "arn:aws:s3:::mock-dr"
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

dependency "dr_kms" {
  config_path = "../../../ap-southeast-2/dr/kms-replicas"
  mock_outputs = {
    key_arns = { backup = "arn:aws:kms:ap-southeast-2:000000000000:key/mrk-mock" }
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

inputs = {
  replication = {
    destination_bucket_arn  = dependency.dr_bucket.outputs.bucket_arn
    destination_kms_key_arn = dependency.dr_kms.outputs.key_arns["backup"]
  }
}
