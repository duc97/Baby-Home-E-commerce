include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../../modules//identity-center"
}

locals {
  log_archive = read_terragrunt_config("${get_terragrunt_dir()}/../../../log-archive/account.hcl").locals
  prod        = read_terragrunt_config("${get_terragrunt_dir()}/../../../prod/account.hcl").locals
  nonprod     = read_terragrunt_config("${get_terragrunt_dir()}/../../../nonprod/account.hcl").locals
  management  = read_terragrunt_config("${get_terragrunt_dir()}/../../account.hcl").locals
}

inputs = {
  permission_sets = {
    InfraAdmin = {
      description         = "Full access for the infra team: short session, MFA enforced in Identity Center"
      managed_policy_arns = ["arn:aws:iam::aws:policy/AdministratorAccess"]
    }
    ReadOnly = {
      description         = "Read-only access for reviewers and auditors"
      session_duration    = "PT4H"
      managed_policy_arns = ["arn:aws:iam::aws:policy/ReadOnlyAccess"]
    }
  }
  groups = ["infra-admins", "readers"]
  assignments = flatten([
    for acct in [local.management.account_id, local.log_archive.account_id, local.prod.account_id, local.nonprod.account_id] : [
      { group = "infra-admins", permission_set = "InfraAdmin", account_id = acct },
      { group = "readers", permission_set = "ReadOnly", account_id = acct },
    ]
  ])
}
