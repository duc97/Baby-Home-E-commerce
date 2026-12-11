include "root" {
  path = find_in_parent_folders("root.hcl")
}

include "envcommon" {
  path   = "${find_in_parent_folders("_envcommon/backup.hcl")}"
  expose = true
}

# Copy every recovery point to the DR vault.
dependency "dr_vault" {
  config_path = "../../../ap-southeast-2/dr/backup-vault"
  mock_outputs = {
    vault_arn = "arn:aws:backup:ap-southeast-2:000000000000:backup-vault:mock"
  }
  mock_outputs_allowed_terraform_commands = ["validate"]
}

inputs = {
  destination_vault_arn = dependency.dr_vault.outputs.vault_arn
}
